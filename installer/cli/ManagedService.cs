using System.Diagnostics;
using System.ServiceProcess;
using System.Text.Json;
using System.Runtime.Versioning;

namespace Cryol.Installation;
[SupportedOSPlatform("windows")]
internal sealed class ManagedService : ServiceBase
{
    private readonly string root;
    private volatile bool stopping;
    public ManagedService(string directory) {
        root = Path.GetFullPath(directory).TrimEnd(Path.DirectorySeparatorChar);
        ServiceName = "Cryol-" + Convert.ToHexString(System.Security.Cryptography.SHA256.HashData(System.Text.Encoding.UTF8.GetBytes(root.ToLowerInvariant())))[..12];
        AutoLog = false; CanStop = true; CanShutdown = true;
    }
    private Process? child;
    protected override void OnStart(string[] args)
    {
        var runtime = SetupJson.Load<RuntimeRegistration>(Path.Combine(root, "runtime.json"));
        var script = Packages.Inside(runtime.Release, "install/start-windows.ps1");
        var start = new ProcessStartInfo("powershell.exe") { UseShellExecute = false, CreateNoWindow = true };
        foreach (var value in new[] { "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script, "-Root", root }) start.ArgumentList.Add(value);
        child = Process.Start(start) ?? throw new InvalidOperationException("Cannot start Cryol runtime.");
        child.EnableRaisingEvents = true;
        child.Exited += (_, _) => { if (!stopping) { if (child.ExitCode != 0) ExitCode = child.ExitCode; Stop(); } };
    }
    protected override void OnStop()
    {
        stopping = true;
        try {
            var runtime = SetupJson.Load<RuntimeRegistration>(Path.Combine(root, "runtime.json"));
            Preflight.Execute("powershell.exe", ["-NoProfile", "-ExecutionPolicy", "Bypass", "-File", Packages.Inside(runtime.Release, "install/stop-windows.ps1"), "-Root", root], CancellationToken.None).Wait(TimeSpan.FromSeconds(25));
        } finally { if (child is { HasExited: false }) child.Kill(true); child?.Dispose(); }
    }
    protected override void OnShutdown() => OnStop();
    private sealed record RuntimeRegistration(string Release);
}
