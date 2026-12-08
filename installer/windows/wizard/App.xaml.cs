using Microsoft.UI.Xaml;
namespace Cryol.Setup;
public partial class App : Application
{
    private Window? window;
    public App() {
        UnhandledException += (_, args) => RecordFailure(args.Exception);
        try { InitializeComponent(); } catch (Exception error) { RecordFailure(error); throw; }
    }
    protected override void OnLaunched(LaunchActivatedEventArgs args) { try { window = new MainWindow(); window.Activate(); } catch (Exception error) { RecordFailure(error); throw; } }
    private static void RecordFailure(Exception error) { try { File.WriteAllText(Path.Combine(Path.GetTempPath(),"CryolSetup-wizard-error.log"),error.ToString()); } catch { } }
}
