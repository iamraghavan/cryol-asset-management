using System.Diagnostics;
using System.Security.Cryptography;
using System.Text.Json;

namespace Cryol.Installation;

public sealed class InstallationEngine(IProgress<ProgressEvent> progress)
{
    public async Task Apply(SetupConfig config, CancellationToken cancel)
    {
        config.Validate();
        var checks = await Preflight.Check(config, cancel);
        if (checks.Any(x => x.Status == "blocker")) throw new SetupException("PREFLIGHT_FAILED", string.Join(" ", checks.Where(x => x.Status == "blocker").Select(x => x.Message)));
        var root = Path.GetFullPath(config.Directory).TrimEnd(Path.DirectorySeparatorChar);
        Directory.CreateDirectory(root);
        using var instanceLock = new FileStream(Path.Combine(root, "setup.lock"), FileMode.OpenOrCreate, FileAccess.ReadWrite, FileShare.None);
        var run = Path.Combine(root, "setup-history", DateTimeOffset.UtcNow.ToString("yyyyMMdd-HHmmss") + "-" + Guid.NewGuid().ToString("N")[..8]);
        Directory.CreateDirectory(run);
        if (!OperatingSystem.IsWindows()) File.SetUnixFileMode(run, UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.UserExecute);
        else await Preflight.Execute("icacls.exe", [run, "/inheritance:r", "/grant:r", Environment.UserName + ":(OI)(CI)F", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F"], cancel);
        var journal = Path.Combine(run, "journal.json");
        var savedConfiguration=Path.Combine(run,"configuration.json");SetupJson.Save(savedConfiguration,config);
        void Report(string phase, string message, int percent, bool canCancel = true) { SetupJson.Save(journal, new { phase, message, percent, canCancel, timestamp = DateTimeOffset.UtcNow }); progress.Report(new(phase, message, percent, canCancel)); }
        Report("verify", "Validating the signed release package", 5);
        string source = config.PackageDirectory;
        if (!config.Offline)
        {
            if (config.ReleaseUrl == "") throw new SetupException("RELEASE_URL_REQUIRED", "Configure an HTTPS release URL or select an offline bundle.");
            var download = Path.Combine(run, "release.zip");
            using var client = new HttpClient { Timeout = TimeSpan.FromMinutes(30) };
            using var response = await client.GetAsync(config.ReleaseUrl, HttpCompletionOption.ResponseHeadersRead, cancel); response.EnsureSuccessStatusCode();
            await using (var output = File.Create(download)) { await response.Content.CopyToAsync(output, cancel); }
            source = Path.Combine(run, "package"); Packages.Extract(download, source);
        }
        var manifest = Packages.Verify(source);
        if (manifest.Platform != Preflight.Platform) throw new SetupException("WRONG_ARCHITECTURE", "The package does not match this operating system and architecture.");
        foreach (var component in config.Components) if (!manifest.Components.Contains(component)) throw new SetupException("COMPONENT_UNAVAILABLE", "This signed package does not include the selected component: " + component);
        var installedPath=Path.Combine(root,"installation.json");
        if(File.Exists(installedPath)) {
            using var installed=JsonDocument.Parse(File.ReadAllText(installedPath));
            var previousVersion=installed.RootElement.GetProperty("version").GetString()!;
            var previousProfile=installed.RootElement.GetProperty("profile").GetString();
            if(previousProfile!=config.Profile)throw new SetupException("PROFILE_CHANGE_UNSUPPORTED","Update or repair using the existing installation profile. Create a separate installation to change server architecture.");
            var previous=Version.Parse(previousVersion.Split('-')[0]);var next=Version.Parse(manifest.Version.Split('-')[0]);
            if(next<previous || (next==previous && !previousVersion.Contains('-') && manifest.Version.Contains('-')))throw new SetupException("DOWNGRADE_BLOCKED","This package is older than the installed application. Business data and the current release were preserved.");
        }else if(config.Action is "update" or "repair")throw new SetupException("INSTALLATION_NOT_FOUND","Select an existing managed installation for update or repair.");
        var release = Packages.Inside(root, "releases/" + manifest.Version + "-" + Guid.NewGuid().ToString("N")[..8]);
        Directory.CreateDirectory(release);
        Report("stage", "Preparing the new application version", 20);
        foreach (var file in manifest.Files)
        {
            cancel.ThrowIfCancellationRequested();
            var destination = Packages.Inside(release, file.Path); Directory.CreateDirectory(Path.GetDirectoryName(destination)!);
            File.Copy(Packages.Inside(source, file.Path), destination, false);
            if (!OperatingSystem.IsWindows() && (file.Path.StartsWith("bin/") || file.Path.EndsWith(".sh"))) File.SetUnixFileMode(destination, UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.UserExecute | UnixFileMode.GroupRead | UnixFileMode.GroupExecute);
        }
        if (config.Profile == "client")
        {
            Report("shortcuts", "Creating application shortcuts", 80);
            await ClientShortcuts(config, root, cancel);
        }
        else
        {
            // The verified package supplies the version-matched, platform-specific
            // provisioner. It creates backups before migration and writes readiness.
            if (config.Profile == "enterprise" || OperatingSystem.IsLinux()) {
                await ContainerProvisioner.Apply(config, release, progress, cancel);
            } else {
            var script = Packages.Inside(release, OperatingSystem.IsWindows() ? "install/windows.ps1" : "install/linux.sh");
            if (!File.Exists(script)) throw new SetupException("PROVISIONER_MISSING", "The selected package has no server provisioner.");
            var configPath = Path.Combine(run, "configuration.json"); SetupJson.Save(configPath, config);
            Report("provision", "Provisioning services, backing up and applying database migrations", 40, false);
            var executable = OperatingSystem.IsWindows() ? "powershell.exe" : "/bin/sh";
            string[] arguments = OperatingSystem.IsWindows() ? ["-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script, "-ConfigPath", configPath, "-ReleaseDirectory", release] : [script, configPath, release];
            var output = await Preflight.Execute(executable, arguments, CancellationToken.None);
            File.WriteAllText(Path.Combine(run, "provisioner.log"), output);
            }
            var data = config.DataDirectory == "" ? Path.Combine(root,"data") : config.DataDirectory;
            using var web = Certificates.Client(Path.Combine(data,"tls/ca.pem"));
            using var response = await web.GetAsync(config.PublicUrl.TrimEnd('/') + "/api/v1/system/readiness", cancel);
            if (!response.IsSuccessStatusCode) throw new SetupException("NOT_READY", "Services were installed but Cryol is not ready. Inspect the setup logs.");
            await ClientShortcuts(config, root, cancel);
        }
        SetupJson.Save(Path.Combine(root, "installation.json"), new { version = manifest.Version, lineage = manifest.Lineage, release, configuration=savedConfiguration, config.Profile, config.PublicUrl, config.Components, installedAt = DateTimeOffset.UtcNow });
        Report("finished", "Cryol " + manifest.Version + " is ready", 100, false);
    }

    private static async Task ClientShortcuts(SetupConfig config, string root, CancellationToken cancel)
    {
        if(!config.DesktopShortcut && !config.StartMenuShortcut)return;
        if (OperatingSystem.IsWindows())
        {
            var shortcut = "[InternetShortcut]\r\nURL=" + config.PublicUrl + "\r\n";
            if (config.DesktopShortcut) File.WriteAllText(Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory), "Cryol.url"), shortcut);
            if (config.StartMenuShortcut) { var folder = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Programs), "Cryol"); Directory.CreateDirectory(folder); File.WriteAllText(Path.Combine(folder, "Cryol.url"), shortcut); }
        }
        else if (OperatingSystem.IsLinux())
        {
            var shortcut="[Desktop Entry]\nType=Link\nName=Cryol Asset Management\nURL=" + config.PublicUrl + "\nIcon=cryol\n";
            if(config.StartMenuShortcut){var folder=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.UserProfile),".local/share/applications");Directory.CreateDirectory(folder);File.WriteAllText(Path.Combine(folder,"cryol.desktop"),shortcut);}
            if(config.DesktopShortcut){var folder=Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory);if(folder=="")folder=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.UserProfile),"Desktop");Directory.CreateDirectory(folder);File.WriteAllText(Path.Combine(folder,"Cryol.desktop"),shortcut);}
        }
        else if (OperatingSystem.IsMacOS()) File.WriteAllText(Path.Combine(root, "Cryol.webloc"), "<?xml version=\"1.0\"?><plist version=\"1.0\"><dict><key>URL</key><string>" + System.Security.SecurityElement.Escape(config.PublicUrl) + "</string></dict></plist>");
        await Task.CompletedTask;
    }
}
