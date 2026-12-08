using System.Text.Json;
using Cryol.Installation;
using System.ServiceProcess;

if (args.Length == 2 && args[0] == "service" && OperatingSystem.IsWindows()) { ServiceBase.Run(new ManagedService(Path.GetFullPath(args[1]))); return 0; }

if (args.Length == 1 && args[0] == "--version") { Console.WriteLine("0.2.0"); return 0; }
if (args.Length < 2 || args[0] is not ("probe" or "plan" or "apply")) { Console.WriteLine("cryol-setup probe|plan|apply CONFIG.json [--silent]"); return 2; }
try
{
    var config = SetupJson.Load<SetupConfig>(args[1]);
    var packageIndex = Array.IndexOf(args, "--package");
    if (packageIndex >= 0) {
        if (packageIndex + 1 >= args.Length) throw new SetupException("PACKAGE_REQUIRED", "Provide the verified offline package folder.");
        config = config with { Offline = true, PackageDirectory = Path.GetFullPath(args[packageIndex + 1]) };
    }
    if (args[0] is "probe" or "plan") { Console.WriteLine(JsonSerializer.Serialize(await Preflight.Check(config), SetupJson.Options)); return 0; }
    var progress = new ConsoleProgress();
    await new InstallationEngine(progress).Apply(config, CancellationToken.None);
    return 0;
}
catch (SetupException error) { Console.Error.WriteLine(JsonSerializer.Serialize(new { code = error.Code, message = error.Message })); return error.Code == "REBOOT_REQUIRED" ? 3010 : 1; }
catch { Console.Error.WriteLine("{\"code\":\"INSTALLATION_FAILED\",\"message\":\"Setup failed. Inspect the installation journal and diagnostic logs.\"}"); return 1; }

internal sealed class ConsoleProgress : IProgress<ProgressEvent>
{
    public void Report(ProgressEvent entry) => Console.WriteLine(JsonSerializer.Serialize(entry, new JsonSerializerOptions { PropertyNamingPolicy = JsonNamingPolicy.CamelCase }));
}
