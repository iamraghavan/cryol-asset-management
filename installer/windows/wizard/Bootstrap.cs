using System;
using System.Diagnostics;
using System.IO;
using System.IO.Compression;
using System.Reflection;
using System.Windows.Forms;

internal static class Bootstrap
{
    [STAThread]
    public static int Main(string[] args)
    {
        string root = Path.Combine(Path.GetTempPath(), "CryolSetup-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(root);
        try
        {
            using (Stream stream = Assembly.GetExecutingAssembly().GetManifestResourceStream("wizard.zip"))
            using (var zip = new ZipArchive(stream, ZipArchiveMode.Read))
            {
                string prefix = Path.GetFullPath(root) + Path.DirectorySeparatorChar;
                foreach (ZipArchiveEntry entry in zip.Entries)
                {
                    string target = Path.GetFullPath(Path.Combine(root, entry.FullName));
                    if (!target.StartsWith(prefix, StringComparison.OrdinalIgnoreCase)) throw new InvalidOperationException("Invalid embedded package path.");
                    if (entry.FullName.EndsWith("/")) { Directory.CreateDirectory(target); continue; }
                    Directory.CreateDirectory(Path.GetDirectoryName(target)); entry.ExtractToFile(target);
                }
            }
            bool silent = args.Length == 2 && args[0] == "--silent";
            if (args.Length != 0 && !silent) throw new InvalidOperationException("Usage: CryolSetup.exe [--silent CONFIG.json]");
            var start = new ProcessStartInfo { FileName = Path.Combine(root, silent ? @"engine\cryol-setup.exe" : "CryolSetupWizard.exe"), UseShellExecute = false, CreateNoWindow = silent, WorkingDirectory = root };
            if (silent)
            {
                if (!Path.IsPathRooted(args[1]) || args[1].Contains("\"")) throw new InvalidOperationException("Silent configuration requires an absolute path without quotation marks.");
                start.Arguments = "apply \"" + args[1] + "\" --silent --package \"" + Path.Combine(root, "payload") + "\"";
            }
            using (Process process = Process.Start(start)) { process.WaitForExit(); return process.ExitCode; }
        }
        catch (Exception error) { if (args.Length == 0) MessageBox.Show(error.Message, "Cryol Setup", MessageBoxButtons.OK, MessageBoxIcon.Error); return 1; }
        finally
        {
            string temp = Path.GetFullPath(Path.GetTempPath()).TrimEnd(Path.DirectorySeparatorChar) + Path.DirectorySeparatorChar;
            string full = Path.GetFullPath(root);
            if (full.StartsWith(temp, StringComparison.OrdinalIgnoreCase) && Path.GetFileName(full).StartsWith("CryolSetup-")) try { Directory.Delete(full, true); } catch (IOException) { }
        }
    }
}
