using System;
using System.Diagnostics;
using System.IO;
using System.IO.Compression;
using System.Reflection;
using System.Drawing;
using System.Windows.Forms;

internal static class Bootstrap
{
    [STAThread]
    public static int Main(string[] args)
    {
        string root = Path.Combine(Path.GetTempPath(), "CryolSetup-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(root);
        Form splash = null;
        try
        {
            bool silent = args.Length == 2 && args[0] == "--silent";
            if (args.Length != 0 && !silent) throw new InvalidOperationException("Usage: CryolSetup.exe [--silent CONFIG.json]");
            ProgressBar preparation = null;
            if (!silent)
            {
                Application.EnableVisualStyles();
                splash = new Form { Text = "Cryol Setup", Width = 460, Height = 190, StartPosition = FormStartPosition.CenterScreen, FormBorderStyle = FormBorderStyle.FixedDialog, MaximizeBox = false, MinimizeBox = false, Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath) };
                splash.Controls.Add(new Label { Text = "Preparing Cryol Setup", Left = 26, Top = 24, Width = 390, Height = 32, Font = new Font("Segoe UI", 16) });
                splash.Controls.Add(new Label { Text = "Asset Management 0.2.0", Left = 28, Top = 63, Width = 390, Height = 24 });
                preparation = new ProgressBar { Left = 28, Top = 100, Width = 390, Height = 18, AccessibleName = "Setup preparation progress" };
                splash.Controls.Add(preparation); splash.Show(); Application.DoEvents();
            }
            using (Stream stream = Assembly.GetExecutingAssembly().GetManifestResourceStream("wizard.zip"))
            using (var zip = new ZipArchive(stream, ZipArchiveMode.Read))
            {
                string prefix = Path.GetFullPath(root) + Path.DirectorySeparatorChar;
                int completed = 0;
                foreach (ZipArchiveEntry entry in zip.Entries)
                {
                    if (splash != null) { if (splash.IsDisposed) return 1; preparation.Value = ++completed * 100 / zip.Entries.Count; Application.DoEvents(); }
                    string target = Path.GetFullPath(Path.Combine(root, entry.FullName));
                    if (!target.StartsWith(prefix, StringComparison.OrdinalIgnoreCase)) throw new InvalidOperationException("Invalid embedded package path.");
                    if (entry.FullName.EndsWith("/")) { Directory.CreateDirectory(target); continue; }
                    Directory.CreateDirectory(Path.GetDirectoryName(target)); entry.ExtractToFile(target);
                }
            }
            var prerequisites = new ProcessStartInfo { FileName = Path.Combine(Environment.SystemDirectory, @"WindowsPowerShell\v1.0\powershell.exe"), UseShellExecute = false, CreateNoWindow = true, Arguments = "-NoProfile -ExecutionPolicy Bypass -File \"" + Path.Combine(root, @"payload\install\Install-Prerequisites.ps1") + "\" -Redistributable \"" + Path.Combine(root, @"payload\prerequisites\vc_redist.x64.exe") + "\"" };
            if (splash != null) splash.ControlBox = false;
            using (Process process = Process.Start(prerequisites))
            {
                while (!process.WaitForExit(100)) if (splash != null) Application.DoEvents();
                if (process.ExitCode == 3010) { if (!silent) MessageBox.Show("The Microsoft Windows runtime was installed. Restart Windows, then run Cryol Setup again.", "Restart required", MessageBoxButtons.OK, MessageBoxIcon.Information); return 3010; }
                if (process.ExitCode != 0) throw new InvalidOperationException("The Microsoft Windows runtime prerequisite could not be installed. Run Cryol Setup as administrator and check the complete package.");
            }
            if (splash != null) { splash.Close(); splash.Dispose(); splash = null; }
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
            if (splash != null) splash.Dispose();
            string temp = Path.GetFullPath(Path.GetTempPath()).TrimEnd(Path.DirectorySeparatorChar) + Path.DirectorySeparatorChar;
            string full = Path.GetFullPath(root);
            if (full.StartsWith(temp, StringComparison.OrdinalIgnoreCase) && Path.GetFileName(full).StartsWith("CryolSetup-")) try { Directory.Delete(full, true); } catch (IOException) { }
        }
    }
}
