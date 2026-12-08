using System.Diagnostics;
using System.Net.NetworkInformation;
using System.Runtime.InteropServices;
using System.Security.Principal;
using System.Text.Json;

namespace Cryol.Installation;

public static class Preflight
{
    public static string Platform => (OperatingSystem.IsWindows() ? "windows" : OperatingSystem.IsLinux() ? "linux" : "macos") + "-" + RuntimeInformation.OSArchitecture.ToString().ToLowerInvariant();
    public static bool Administrator => OperatingSystem.IsWindows() ? new WindowsPrincipal(WindowsIdentity.GetCurrent()).IsInRole(WindowsBuiltInRole.Administrator) : Environment.UserName == "root";

    public static async Task<List<SetupCheck>> Check(SetupConfig config, CancellationToken cancel = default)
    {
        var result = new List<SetupCheck>();
        try { config.Validate(); } catch (SetupException error) { result.Add(new(error.Code, "blocker", error.Message)); }
        var supported = OperatingSystem.IsWindows() ? Environment.OSVersion.Version.Build >= 19041 : OperatingSystem.IsLinux() || OperatingSystem.IsMacOS();
        result.Add(new("OS", supported ? "pass" : "blocker", RuntimeInformation.OSDescription));
        result.Add(new("ARCHITECTURE", RuntimeInformation.OSArchitecture is Architecture.X64 or Architecture.Arm64 ? "pass" : "blocker", "Detected " + RuntimeInformation.OSArchitecture + "; server payloads require a matching supported architecture."));
        result.Add(new("CPU", Environment.ProcessorCount >= 2 ? "pass" : "warning", Environment.ProcessorCount + " logical processors."));
        long memory = 0;
        if (OperatingSystem.IsLinux())
        {
            var line = File.ReadLines("/proc/meminfo").FirstOrDefault(x => x.StartsWith("MemTotal:"));
            if (line != null && long.TryParse(line.Split(' ', StringSplitOptions.RemoveEmptyEntries)[1], out var kb)) memory = kb * 1024;
        }
        if (OperatingSystem.IsWindows())
        {
            var raw = await Execute("powershell.exe", ["-NoProfile", "-Command", "Get-CimInstance Win32_ComputerSystem | Select-Object -ExpandProperty TotalPhysicalMemory"], cancel);
            long.TryParse(raw.Trim(), out memory);
            var restart = await Execute("powershell.exe", ["-NoProfile", "-Command", "[bool]((Test-Path 'HKLM:\\SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Component Based Servicing\\RebootPending') -or (Test-Path 'HKLM:\\SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\WindowsUpdate\\Auto Update\\RebootRequired') -or (Get-ItemProperty 'HKLM:\\SYSTEM\\CurrentControlSet\\Control\\Session Manager' -Name PendingFileRenameOperations -ErrorAction SilentlyContinue).PendingFileRenameOperations)"], cancel);
            result.Add(new("RESTART", restart.Trim().Equals("True", StringComparison.OrdinalIgnoreCase) ? "warning" : "pass", restart.Trim().Equals("True", StringComparison.OrdinalIgnoreCase) ? "Windows has a pending restart; finish it before installing runtime dependencies." : "No pending Windows update restart detected."));
        }
        long minimum = config.Profile == "enterprise" ? 16L << 30 : config.Profile == "standard" ? 8L << 30 : 2L << 30;
        result.Add(new("MEMORY", memory == 0 ? "warning" : memory >= minimum ? "pass" : "blocker", memory == 0 ? "Memory could not be measured; validate manually." : $"{memory / (1L << 30)} GiB RAM; this profile requires {minimum / (1L << 30)} GiB."));
        try
        {
            var disk = new DriveInfo(Path.GetPathRoot(Path.GetFullPath(config.Directory))!);
            var minimumDisk = config.Profile == "enterprise" ? 40L << 30 : config.Profile == "standard" ? 15L << 30 : 1L << 30;
            result.Add(new("DISK", disk.AvailableFreeSpace >= minimumDisk ? "pass" : "blocker", $"{disk.AvailableFreeSpace / (1L << 30)} GiB free; allow {minimumDisk / (1L << 30)} GiB for this profile and backups."));
        }
        catch { result.Add(new("DISK", "blocker", "Cannot access the selected installation drive.")); }
        result.Add(new("GPU", "pass", "No dedicated GPU is required."));
        if (config.Profile=="enterprise") {
            try {var engine=await Execute(OperatingSystem.IsWindows()?"docker.exe":"docker",["info","--format","{{.OSType}}"],cancel);result.Add(new("CONTAINER_RUNTIME",engine.Trim()=="linux"?"pass":"blocker",engine.Trim()=="linux"?"Linux container engine is ready.":"Enterprise services require a Linux container engine."));}
            catch {result.Add(new("CONTAINER_RUNTIME","blocker","No running Linux container engine was found. Configure a Linux server runtime before selecting this profile."));}
        }
        result.Add(new("ADMINISTRATOR", config.Profile == "client" || Administrator ? "pass" : "blocker", Administrator ? "Administrator access available." : "Server installation requires administrator/root access."));
        var existing = File.Exists(Path.Combine(config.Directory, "installation.json"));
        result.Add(new("EXISTING_VERSION", "pass", existing ? "Existing managed installation detected; update preserves configuration and data." : "No managed installation found at this location."));
        if (config.Profile != "client")
        {
            var occupied = IPGlobalProperties.GetIPGlobalProperties().GetActiveTcpListeners().Any(x => x.Port == config.Port);
            result.Add(new("PORT", occupied && !existing ? "blocker" : "pass", occupied ? "The chosen port is in use; only an identified Cryol service may be stopped." : "Application port is available."));
            if(OperatingSystem.IsWindows() && config.Profile=="standard" && !existing) {
                var listeners=IPGlobalProperties.GetIPGlobalProperties().GetActiveTcpListeners();
                foreach(var dependency in new[]{(Name:"PostgreSQL",Port:15432,Managed:config.DatabaseUrl==""),(Name:"Keycloak",Port:18180,Managed:config.KeycloakIssuer=="")})
                    if(dependency.Managed && listeners.Any(x=>x.Port==dependency.Port))result.Add(new("DEPENDENCY_PORT","blocker",$"Managed {dependency.Name} port {dependency.Port} is already in use. Select the existing managed installation or configure an existing service."));
            }
        }
        var browser = OperatingSystem.IsWindows() ? DetectWindowsBrowser() : null;
        result.Add(new("BROWSER", browser == null ? "warning" : "pass", browser ?? "No supported browser was detected automatically. Install a current Edge, Chrome, Firefox or Safari before opening the application."));
        if (!config.Offline && config.ReleaseUrl != "")
        {
            try { using var client = new HttpClient { Timeout = TimeSpan.FromSeconds(10) }; using var response = await client.SendAsync(new(HttpMethod.Head, config.ReleaseUrl), cancel); result.Add(new("NETWORK", response.IsSuccessStatusCode ? "pass" : "blocker", response.IsSuccessStatusCode ? "Release server is reachable." : "Release download is unavailable.")); }
            catch { result.Add(new("NETWORK", "blocker", "Cannot reach the release server. Check DNS, proxy and Internet connectivity, or choose an offline bundle.")); }
        }
        return result;
    }

    private static string? DetectWindowsBrowser()
    {
        var locations = new[] { Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), Environment.GetEnvironmentVariable("ProgramFiles(x86)"), Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData) };
        foreach (var directory in locations.Where(x => !string.IsNullOrEmpty(x)))
        foreach (var (name, relative) in new[] { ("Microsoft Edge", "Microsoft/Edge/Application/msedge.exe"), ("Google Chrome", "Google/Chrome/Application/chrome.exe"), ("Mozilla Firefox", "Mozilla Firefox/firefox.exe") }) {
            var file = Path.Combine(directory!, relative);
            if (File.Exists(file)) return name + " " + FileVersionInfo.GetVersionInfo(file).ProductVersion + " detected. Keep the browser updated for supported security and accessibility features.";
        }
        return null;
    }

    public static async Task<string> Execute(string executable, IEnumerable<string> args, CancellationToken cancel)
    {
        var start = new ProcessStartInfo(executable) { UseShellExecute = false, RedirectStandardOutput = true, RedirectStandardError = true, CreateNoWindow = true };
        foreach (var arg in args) start.ArgumentList.Add(arg);
        using var process = Process.Start(start) ?? throw new SetupException("PROCESS_FAILED", "Could not start a required installation operation.");
        var output = process.StandardOutput.ReadToEndAsync(cancel); var error = process.StandardError.ReadToEndAsync(cancel);
        try { await process.WaitForExitAsync(cancel); } catch { if (!process.HasExited) process.Kill(true); throw; }
        var text = await output; await error; // Never include command arguments or stderr credentials in GUI errors.
        if(process.ExitCode==3010)throw new SetupException("REBOOT_REQUIRED","A Windows prerequisite was installed and requires a restart. Restart Windows, then run setup again. Existing business data was preserved.");
        if (process.ExitCode != 0) throw new SetupException("PROCESS_FAILED", Path.GetFileName(executable) + " failed with exit code " + process.ExitCode + ".");
        return text;
    }
}
