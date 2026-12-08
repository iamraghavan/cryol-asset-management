using Cryol.Installation;
using System.IO.Compression;
using System.Security.Cryptography;
using System.Text;

var root = Path.Combine(Path.GetTempPath(), "cryol-engine-test-" + Guid.NewGuid().ToString("N"));
Directory.CreateDirectory(root);
int passed = 0;
void Assert(bool condition, string message) { if (!condition) throw new Exception(message); passed++; }
void Reject(Action action, string message) { try { action(); } catch (SetupException) { passed++; return; } throw new Exception(message); }
try
{
    foreach (var relative in new[] { "../outside", "/root", "C:/system", "folder\\file", "nested/../../escape" }) Reject(() => Packages.Inside(root, relative), "Unsafe path accepted: " + relative);
    Assert(Packages.Inside(root, "bin/server") == Path.Combine(root, "bin", "server"), "Safe path rejected");
    var config = new SetupConfig { AcceptLicense = true, Offline = true, PackageDirectory = root, Directory = Path.Combine(root, "installed"), DesktopShortcut = false, StartMenuShortcut = false };
    Reject(() => (config with { PublicUrl = "http://remote.example" }).Validate(), "Plain HTTP LAN origin accepted");
    Reject(() => (config with { PublicUrl = "http://localhost/\r\nIconFile=\\\\remote\\icon" }).Validate(), "Shortcut injection accepted");
    Reject(() => (config with { AcceptLicense = false }).Validate(), "Missing license accepted");
    Reject(() => (config with { DataDirectory = Path.GetPathRoot(root)! }).Validate(), "Data directory accepted a filesystem root");
    Reject(() => (config with { Directory = Environment.GetFolderPath(Environment.SpecialFolder.UserProfile) }).Validate(), "Application directory accepted a home root");
    Reject(() => (config with { Profile = "standard", Components = ["server"] }).Validate(), "Missing server dependencies accepted");
    using var rsa = RSA.Create(3072);
    var file = Path.Combine(root, "sample.txt"); File.WriteAllText(file, "verified package");
    var record = new PackageFile("sample.txt", Convert.ToHexString(SHA256.HashData(File.ReadAllBytes(file))), new FileInfo(file).Length);
    var manifest = new ReleaseManifest(1, "0.2.0", Preflight.Platform, "unified-v14", ["client"], [record]);
    void Sign(RSA key) { SetupJson.Save(Path.Combine(root, "manifest.json"), manifest); File.WriteAllText(Path.Combine(root, "manifest.sig"), Convert.ToBase64String(key.SignData(File.ReadAllBytes(Path.Combine(root, "manifest.json")), HashAlgorithmName.SHA256, RSASignaturePadding.Pss))); }
    Sign(rsa);
    Assert(Packages.Verify(root, rsa.ExportSubjectPublicKeyInfoPem()).Version == "0.2.0", "Valid signature rejected");
    File.WriteAllText(file, "corrupted file!"); Reject(() => Packages.Verify(root, rsa.ExportSubjectPublicKeyInfoPem()), "Corruption accepted");
    File.WriteAllText(file, "verified package");
    using var other = RSA.Create(3072); Reject(() => Packages.Verify(root, other.ExportSubjectPublicKeyInfoPem()), "Wrong signing key accepted");
    var zip = Path.Combine(root, "bad.zip");
    using (var archive = ZipFile.Open(zip, ZipArchiveMode.Create)) using (var writer = new StreamWriter(archive.CreateEntry("../outside.txt").Open())) writer.Write("escape");
    Reject(() => Packages.Extract(zip, Path.Combine(root, "extracted")), "ZIP traversal accepted");
    if (args.Length == 1)
    {
        using var releaseKey = RSA.Create(); releaseKey.ImportFromPem(File.ReadAllText(args[0])); Sign(releaseKey);
        var progress = new Recorder();
        await new InstallationEngine(progress).Apply(config, CancellationToken.None);
        Assert(File.Exists(Path.Combine(config.Directory, "installation.json")), "Client installation did not record the installed version");
        Assert(progress.Items.Last().Percent == 100, "Installation did not reach completed state");
        var before = File.ReadAllText(Path.Combine(config.Directory, "installation.json"));
        File.WriteAllText(file, "corrupted file!");
        try { await new InstallationEngine(progress).Apply(config with { Action = "repair" }, CancellationToken.None); throw new Exception("Corrupted repair accepted"); } catch (SetupException) { passed++; }
        Assert(File.ReadAllText(Path.Combine(config.Directory, "installation.json")) == before, "Failed repair changed installed metadata");
        File.WriteAllText(file, "verified package");
        manifest=manifest with {Version="0.1.0"}; Sign(releaseKey);
        try {await new InstallationEngine(progress).Apply(config with {Action="update"},CancellationToken.None);throw new Exception("Downgrade accepted");}catch(SetupException error){Assert(error.Code=="DOWNGRADE_BLOCKED","Unexpected downgrade failure");}
        Assert(File.ReadAllText(Path.Combine(config.Directory,"installation.json"))==before,"Blocked downgrade changed installed metadata");
    }
    Console.WriteLine($"PASS: {passed} installer signature, path, ZIP, configuration, installation and repair checks.");
    return 0;
}
finally
{
    var full = Path.GetFullPath(root);
    if (!full.StartsWith(Path.GetFullPath(Path.GetTempPath()), StringComparison.OrdinalIgnoreCase) || !Path.GetFileName(full).StartsWith("cryol-engine-test-")) throw new Exception("Unexpected cleanup target");
    Directory.Delete(full, true);
}
internal sealed class Recorder : IProgress<ProgressEvent> { public List<ProgressEvent> Items { get; } = []; public void Report(ProgressEvent value) => Items.Add(value); }
