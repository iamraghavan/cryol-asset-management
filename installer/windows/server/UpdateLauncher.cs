using System;
using System.Diagnostics;
using System.IO;
using System.Reflection;
using System.Text;

internal static class UpdateLauncher
{
    internal static string Quote(string value)
    {
        var result = new StringBuilder("\"");
        int slashes = 0;
        foreach (char c in value)
        {
            if (c == '\\') { slashes++; continue; }
            result.Append('\\', c == '"' ? slashes * 2 + 1 : slashes);
            result.Append(c);
            slashes = 0;
        }
        result.Append('\\', slashes * 2);
        return result.Append('"').ToString();
    }
    public static int Main(string[] args)
    {
        if (Array.IndexOf(args, "--help") >= 0)
        {
            Console.WriteLine("CryolUpdate.exe [-ProjectPath PATH] [-Branch BRANCH] [-PostgresBin PATH] [-CheckOnly] [-NoBrowser]");
            Console.WriteLine("Requests administrator access. Updates an existing clean Cryol checkout, backs up its database, builds, migrates and restarts it.");
            return 0;
        }
        for (int i = 0; i < args.Length; i++)
        {
            string arg = args[i].ToLowerInvariant();
            if (arg == "-checkonly" || arg == "-nobrowser") continue;
            if ((arg == "-projectpath" || arg == "-branch" || arg == "-postgresbin") && i + 1 < args.Length && !args[i + 1].StartsWith("-")) { i++; continue; }
            Console.Error.WriteLine("Unsupported or incomplete argument: " + args[i]);
            return 2;
        }
        string directory = Path.Combine(Path.GetTempPath(), "CryolUpdate-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(directory);
        try
        {
            foreach (string name in new[] { "Update-Cryol.ps1", "Setup-Cryol.ps1", "Start-UpdatedCryol.ps1" })
            {
                using (Stream input = Assembly.GetExecutingAssembly().GetManifestResourceStream(name))
                {
                    if (input == null) throw new InvalidOperationException("Embedded updater resource missing: " + name);
                    using (FileStream output = File.Create(Path.Combine(directory, name))) input.CopyTo(output);
                }
            }
            var arguments = new StringBuilder("-NoProfile -ExecutionPolicy Bypass -File ");
            arguments.Append(Quote(Path.Combine(directory, "Update-Cryol.ps1")));
            foreach (string arg in args) arguments.Append(" ").Append(Quote(arg));
            var start = new ProcessStartInfo {
                FileName = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.System), @"WindowsPowerShell\v1.0\powershell.exe"),
                Arguments = arguments.ToString(), UseShellExecute = false
            };
            using (Process child = Process.Start(start))
            {
                child.WaitForExit();
                if (child.ExitCode != 0 && !Console.IsInputRedirected) { Console.WriteLine("Update failed. Review the error above. Press Enter to close."); Console.ReadLine(); }
                return child.ExitCode;
            }
        }
        catch (Exception error)
        {
            Console.Error.WriteLine(error.Message);
            if (!Console.IsInputRedirected) { Console.WriteLine("Press Enter to close."); Console.ReadLine(); }
            return 1;
        }
        finally
        {
            string full = Path.GetFullPath(directory);
            string temp = Path.GetFullPath(Path.GetTempPath()).TrimEnd(Path.DirectorySeparatorChar) + Path.DirectorySeparatorChar;
            if (full.StartsWith(temp, StringComparison.OrdinalIgnoreCase) && Path.GetFileName(full).StartsWith("CryolUpdate-"))
                try { Directory.Delete(full, true); } catch (IOException) { }
        }
    }
}
