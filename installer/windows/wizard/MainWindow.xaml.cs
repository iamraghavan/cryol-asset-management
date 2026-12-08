using Cryol.Installation;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Automation.Peers;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using System.Diagnostics;
using System.Text.Json;

namespace Cryol.Setup;

public sealed partial class MainWindow : Window
{
    private readonly string[] titles = ["Welcome", "License agreement", "System requirements", "Installation mode", "Components", "Location", "Host and services", "Additional tasks", "Ready to install", "Installing", "Finished"];
    private SetupConfig config = new() { Profile = "standard", Components = ["client", "server", "postgres", "keycloak"], Directory = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "Cryol"), Offline = true, PackageDirectory = Path.Combine(AppContext.BaseDirectory, "payload") };
    private int page;
    private bool busy;
    private bool canCancel = true;
    private CancellationTokenSource? cancellation;
    private readonly List<string> log = [];

    public MainWindow()
    {
        InitializeComponent();
        Root.SizeChanged += (_, _) => { var narrow=Root.ActualWidth<820; NavigationColumn.Width=new GridLength(narrow?0:236); NavigationPane.Visibility=narrow?Visibility.Collapsed:Visibility.Visible; Body.Padding=narrow?new Thickness(16):new Thickness(36,32,36,32); StepCount.Visibility=narrow?Visibility.Collapsed:Visibility.Visible; };
        AppWindow.Resize(new Windows.Graphics.SizeInt32(1080, 780));
        SystemBackdrop = new MicaBackdrop();
        if (File.Exists(Path.Combine(AppContext.BaseDirectory, "assets/cryol.ico"))) AppWindow.SetIcon(Path.Combine(AppContext.BaseDirectory, "assets/cryol.ico"));
        Steps.ItemsSource = titles;
        Closed += (_, _) => { if (!busy) cancellation?.Cancel(); };
        AppWindow.Closing += (_, args) => { if (busy) { args.Cancel = true; if (canCancel) cancellation?.Cancel(); else Error("Setup is in the protected migration phase. Wait for it to finish before closing."); } };
        ShowPage();
    }

    private void Text(string label, string value, Action<string> update, bool password = false)
    {
        if (password) { var input = new PasswordBox { Header = label, Password = value }; AutomationProperties.SetName(input,label); input.PasswordChanged += (_, _) => update(input.Password); Fields.Children.Add(input); }
        else { var input = new TextBox { Header = label, Text = value, HorizontalAlignment = HorizontalAlignment.Stretch }; AutomationProperties.SetName(input,label); input.TextChanged += (_, _) => update(input.Text); Fields.Children.Add(input); }
    }
    private void Choice(string label, string[] options, string selected, Action<string> update)
    {
        var input = new ComboBox { Header = label, ItemsSource = options, SelectedItem = selected, HorizontalAlignment = HorizontalAlignment.Stretch };
        AutomationProperties.SetName(input,label);
        input.SelectionChanged += (_, _) => { if (input.SelectedItem is string value) update(value); }; Fields.Children.Add(input);
    }
    private void Toggle(string label, bool value, Action<bool> update)
    {
        var input = new CheckBox { Content = label, IsChecked = value }; input.Checked += (_, _) => update(true); input.Unchecked += (_, _) => update(false); Fields.Children.Add(input);
    }
    private void Paragraph(string value) => Fields.Children.Add(new TextBlock { Text = value, TextWrapping = TextWrapping.Wrap });
    private void SelectProfile(string value) {
        config = config with { Profile = value, Components = value == "client" ? ["client"] : value == "standard" ? ["client", "server", "postgres", "keycloak"] : ["client", "server", "postgres", "keycloak", "valkey", "rabbitmq", "worker", "opensearch", "nginx"] };
        if (value == "enterprise" && config.PublicUrl == "http://127.0.0.1:8080") config = config with { PublicUrl = "https://localhost:8443", Hostname = "localhost", Port = 8443, AutoStart = false };
        else if (value == "standard" && config.PublicUrl == "https://localhost:8443") config = config with { PublicUrl = "http://127.0.0.1:8080", Hostname = "127.0.0.1", Port = 8080, AutoStart = true };
    }
    private void Error(string message) { Notice.Message = message; Notice.IsOpen = true; }
    private void LoadExisting() {
        try {
            var folder=Path.GetFullPath(config.Directory);
            using var installation=JsonDocument.Parse(File.ReadAllText(Path.Combine(folder,"installation.json")));
            var path=installation.RootElement.GetProperty("configuration").GetString()!;
            if(!Path.GetFullPath(path).StartsWith(folder.TrimEnd(Path.DirectorySeparatorChar)+Path.DirectorySeparatorChar,StringComparison.OrdinalIgnoreCase))throw new SetupException("INVALID_REGISTRATION","The saved configuration is outside this managed installation.");
            var loaded=SetupJson.Load<SetupConfig>(path);
            config=loaded with {Directory=folder,Action=config.Action=="install"?"update":config.Action,AcceptLicense=false,Offline=config.Offline,PackageDirectory=config.PackageDirectory,ReleaseUrl=config.ReleaseUrl};
            ShowPage();
        }catch(Exception error){Error(error is SetupException?error.Message:"No saved managed configuration was found. Choose the managed installation folder or use custom settings.");}
    }

    private void ShowPage()
    {
        Fields.Children.Clear(); Notice.IsOpen = false; Heading.Text = titles[page]; Description.Text = "";
        Steps.SelectedIndex = page; StepCount.Text = $"Step {page + 1} of {titles.Length}";
        Back.IsEnabled = page > 0 && page < 9; Cancel.IsEnabled = page != 9; Next.IsEnabled = page != 9;
        Next.Content = page == 8 ? "Install" : page == 10 ? "Open Cryol" : "Next";
        switch (page)
        {
            case 0:
                Description.Text = "Set up, update or repair Cryol Asset Management.";
                Text("Organization name", config.OrganizationName, value => config = config with { OrganizationName = value });
                Paragraph("Your assets, endpoint inventory and business history remain yours. Setup verifies the computer and release package before changing the installation.");
                Choice("Operation", ["install", "update", "repair"], config.Action, value => config = config with { Action = value });
                Choice("Install for", ["client", "standard", "enterprise"], config.Profile, SelectProfile);
                Text("Managed installation folder",config.Directory,value=>config=config with {Directory=value});
                var load=new Button {Content="Load existing settings"};load.Click+=(_,_)=>LoadExisting();Fields.Children.Add(load);
                Paragraph("For an existing installation, choose its managed application folder. Source-code checkouts use the separate developer updater.");
                break;
            case 1:
                Description.Text = "Review the supplied application terms and third-party notices.";
                Paragraph(File.Exists(Path.Combine(AppContext.BaseDirectory, "EULA.txt")) ? File.ReadAllText(Path.Combine(AppContext.BaseDirectory, "EULA.txt")) : "Distribution terms are missing. Obtain the complete setup package before continuing.");
                Toggle("I accept the supplied distribution terms and third-party notices", config.AcceptLicense, value => config = config with { AcceptLicense = value });
                break;
            case 2:
                Description.Text = "Validating this computer. Requirements depend on the selected installation profile.";
                var ring = new ProgressRing { IsActive = true, Width = 32, Height = 32, HorizontalAlignment = HorizontalAlignment.Left }; Fields.Children.Add(ring);
                _ = Probe();
                break;
            case 3:
                Choice("Installation mode", ["express", "custom"], config.Mode, value => config = config with { Mode = value });
                Choice("Profile", ["client", "standard", "enterprise"], config.Profile, SelectProfile);
                Toggle("Offline installation — use the included verified payload", config.Offline, value => config = config with { Offline = value });
                Text("Offline package folder", config.PackageDirectory, value => config = config with { PackageDirectory = value });
                Text("Online release ZIP URL (HTTPS)", config.ReleaseUrl, value => config = config with { ReleaseUrl = value });
                break;
            case 4:
                Description.Text = "Choose local components or configure existing services on the next screens. Package availability is checked before installation.";
                foreach (var component in new[] { "client", "server", "postgres", "keycloak", "valkey", "rabbitmq", "worker", "opensearch", "nginx" })
                    Toggle(component, config.Components.Contains(component), enabled => config = config with { Components = enabled ? config.Components.Append(component).Distinct().ToArray() : config.Components.Where(x => x != component).ToArray() });
                break;
            case 5:
                Text("Application folder", config.Directory, value => config = config with { Directory = value });
                Text("Data and backup folder (blank uses the application data folder)", config.DataDirectory, value => config = config with { DataDirectory = value });
                Paragraph("Program files, persistent business data, configuration and backups are maintained separately. Repair replaces application files and preserves data.");
                break;
            case 6:
                Text("Application hostname", config.Hostname, value => config = config with { Hostname = value });
                Text("Public application URL", config.PublicUrl, value => config = config with { PublicUrl = value });
                Text("Application port", config.Port.ToString(), value => { if (int.TryParse(value, out var port)) config = config with { Port = port }; });
                Paragraph("Use the same hostname and port in the public URL. Network access requires the enterprise HTTPS profile.");
                Text("Existing PostgreSQL runtime URL (optional)", config.DatabaseUrl, value => config = config with { DatabaseUrl = value }, true);
                Text("Existing PostgreSQL migration URL (optional)", config.MigrationDatabaseUrl, value => config = config with { MigrationDatabaseUrl = value }, true);
                Text("Keycloak realm URL (optional when installing Keycloak)", config.KeycloakIssuer, value => config = config with { KeycloakIssuer = value });
                Text("Keycloak client ID", config.KeycloakClientId, value => config = config with { KeycloakClientId = value });
                Text("Existing Valkey/Redis URL", config.CacheUrl, value => config = config with { CacheUrl = value }, true);
                Text("Existing RabbitMQ URL", config.RabbitMqUrl, value => config = config with { RabbitMqUrl = value }, true);
                Text("Existing OpenSearch URL", config.OpenSearchUrl, value => config = config with { OpenSearchUrl = value });
                break;
            case 7:
                Toggle("Create a desktop shortcut", config.DesktopShortcut, value => config = config with { DesktopShortcut = value });
                Toggle("Create Start menu shortcuts", config.StartMenuShortcut, value => config = config with { StartMenuShortcut = value });
                if(config.Profile!="client") Toggle("Start application services automatically when Windows boots", config.AutoStart, value => config = config with { AutoStart = value });
                Paragraph("Service startup does not launch a browser or sign a user in. Keycloak authentication is required when someone opens Cryol.");
                break;
            case 8:
                Paragraph($"Operation: {config.Action}\nMode: {config.Mode}\nProfile: {config.Profile}\nVersion: 0.2.0\nComponents: {string.Join(", ", config.Components)}\nLocation: {config.Directory}\nApplication: {config.PublicUrl}\nSource: {(config.Offline ? "Offline package" : "Verified online release")}\nAutomatic startup: {config.AutoStart}");
                Paragraph("Setup revalidates requirements, verifies package signatures, backs up existing databases before migration, and checks service readiness. Runtime or virtualization changes may require a restart.");
                break;
            case 10:
                Description.Text = "Installation completed and readiness checks passed.";
                Paragraph("Cryol is ready at " + config.PublicUrl + ". Open the application to sign in with Keycloak.");
                Paragraph("Setup logs and upgrade recovery information are retained in the installation's setup-history folder.");
                break;
        }
    }

    private async Task Probe()
    {
        Next.IsEnabled = false;
        try {
            var checks = await Preflight.Check(config);
            if (page != 2) return;
            Fields.Children.Clear();
            foreach (var check in checks) Fields.Children.Add(new InfoBar { Title = check.Code, Message = check.Message, IsOpen = true, IsClosable = false, Severity = check.Status == "blocker" ? InfoBarSeverity.Error : check.Status == "warning" ? InfoBarSeverity.Warning : InfoBarSeverity.Success });
            Next.IsEnabled = !checks.Any(x => x.Status == "blocker" && x.Code is "OS" or "ARCHITECTURE" or "MEMORY" or "ADMINISTRATOR");
        } catch (Exception) { Error("System checks failed. Verify that Windows management services are available and retry."); }
    }
    private async void NextClick(object sender, RoutedEventArgs args)
    {
        if (busy) return;
        if (page == 1 && !config.AcceptLicense) { Error("Accept the supplied terms to continue."); return; }
        if (page == 10) { Process.Start(new ProcessStartInfo(config.PublicUrl) { UseShellExecute = true }); Close(); return; }
        if (page != 8) { page = page == 3 && config.Mode == "express" ? 7 : page + 1; ShowPage(); return; }
        try { config.Validate(); } catch (SetupException error) { Error(error.Message); return; }
        page = 9; ShowPage(); busy = true; cancellation = new();
        var progressBar = new ProgressBar { Minimum = 0, Maximum = 100 }; var status = new TextBlock { TextWrapping = TextWrapping.Wrap }; var details = new TextBox { IsReadOnly = true, AcceptsReturn = true, TextWrapping = TextWrapping.Wrap, MinHeight = 180 };
        AutomationProperties.SetName(progressBar, "Installation progress"); AutomationProperties.SetLiveSetting(status, AutomationLiveSetting.Polite);
        Fields.Children.Add(progressBar); Fields.Children.Add(status); Fields.Children.Add(new Expander { Header = "Installation details", Content = details, HorizontalAlignment = HorizontalAlignment.Stretch });
        var progress = new Progress<ProgressEvent>(entry => { canCancel = entry.CanCancel; progressBar.Value = entry.Percent; status.Text = entry.Message; Cancel.IsEnabled = entry.CanCancel; log.Add(entry.Phase + ": " + entry.Message); details.Text = string.Join(Environment.NewLine, log); });
        try { await new InstallationEngine(progress).Apply(config, cancellation.Token); page = 10; busy = false; ShowPage(); }
        catch (OperationCanceledException) { busy = false; page = 8; ShowPage(); Error("Installation cancelled before the protected service/migration phase."); }
        catch (Exception error) { busy = false; page = 8; ShowPage(); Error(error is SetupException ? error.Message : "Installation did not finish. Review the setup-history journal before retrying."); }
    }
    private void BackClick(object sender, RoutedEventArgs args) { if (!busy && page > 0) { page = page == 7 && config.Mode == "express" ? 3 : page - 1; ShowPage(); } }
    private void CancelClick(object sender, RoutedEventArgs args) { if (busy) cancellation?.Cancel(); else Close(); }
}
