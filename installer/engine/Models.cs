using System.Text.Json;
using System.Text.RegularExpressions;

namespace Cryol.Installation;

public sealed record SetupConfig
{
    public int SchemaVersion { get; init; } = 1;
    public string Action { get; init; } = "install";
    public string Mode { get; init; } = "express";
    public string Profile { get; init; } = "client";
    public string Directory { get; init; } = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Cryol");
    public string DataDirectory { get; init; } = "";
    public string PublicUrl { get; init; } = "http://127.0.0.1:8080";
    public string Hostname { get; init; } = "127.0.0.1";
    public int Port { get; init; } = 8080;
    public bool DesktopShortcut { get; init; } = true;
    public bool StartMenuShortcut { get; init; } = true;
    public bool AutoStart { get; init; } = true;
    public bool AcceptLicense { get; init; }
    public bool Offline { get; init; }
    public string PackageDirectory { get; init; } = "";
    public string ReleaseUrl { get; init; } = "";
    public string DatabaseUrl { get; init; } = "";
    public string MigrationDatabaseUrl { get; init; } = "";
    public string KeycloakIssuer { get; init; } = "";
    public string KeycloakClientId { get; init; } = "cryol";
    public string OrganizationName { get; init; } = "Cryol organization";
    public string CacheUrl { get; init; } = "";
    public string RabbitMqUrl { get; init; } = "";
    public string OpenSearchUrl { get; init; } = "";
    public string[] Components { get; init; } = ["client"];

    public void Validate()
    {
        if (SchemaVersion != 1 || !new[] { "install", "update", "repair" }.Contains(Action) || !new[] { "express", "custom" }.Contains(Mode) || !new[] { "client", "standard", "enterprise" }.Contains(Profile)) throw new SetupException("INVALID_CONFIG", "Unsupported setup configuration.");
        if (!AcceptLicense) throw new SetupException("LICENSE_REQUIRED", "Accept the distribution terms before installation.");
        if (PublicUrl.Any(char.IsControl) || !Uri.TryCreate(PublicUrl, UriKind.Absolute, out var origin) || origin.UserInfo != "" || origin.Query != "" || origin.Fragment != "" || origin.AbsolutePath != "/" || !new[] { "http", "https" }.Contains(origin.Scheme)) throw new SetupException("INVALID_PUBLIC_URL", "Enter an HTTP or HTTPS application origin without credentials, a path or a query.");
        if (origin.Scheme != "https" && !origin.IsLoopback) throw new SetupException("HTTPS_REQUIRED", "A network-accessible application requires HTTPS.");
        if (!Regex.IsMatch(Hostname, "^[a-zA-Z0-9][a-zA-Z0-9.-]{0,252}$") || Port < 1024 || Port > 65535) throw new SetupException("INVALID_HOST", "Choose a valid hostname and port from 1024 to 65535.");
        if(Profile!="client" && (!string.Equals(origin.Host,Hostname,StringComparison.OrdinalIgnoreCase) || origin.Port!=Port)) throw new SetupException("HOST_MISMATCH","The application hostname and port must match the public application URL.");
        if (!Path.IsPathRooted(Directory) || Directory.IndexOfAny(['\r', '\n', '"']) >= 0 || Path.GetFullPath(Directory).TrimEnd(Path.DirectorySeparatorChar) == Path.GetPathRoot(Directory)?.TrimEnd(Path.DirectorySeparatorChar)) throw new SetupException("INVALID_DIRECTORY", "Choose an absolute application folder, not a filesystem root.");
        ValidateFolder(Directory);
        if (DataDirectory != "") ValidateFolder(DataDirectory);
        var known = new[] { "client", "server", "postgres", "keycloak", "valkey", "rabbitmq", "opensearch", "nginx", "worker" };
        if (Components.Length == 0 || Components.Distinct().Count() != Components.Length || Components.Any(x => !known.Contains(x))) throw new SetupException("INVALID_COMPONENTS", "Select supported, distinct components.");
        if (Profile != "client" && (!Components.Contains("server") || (DatabaseUrl == "" && !Components.Contains("postgres")) || (KeycloakIssuer == "" && !Components.Contains("keycloak")))) throw new SetupException("MISSING_DEPENDENCY", "A server needs PostgreSQL and Keycloak: install them or configure existing endpoints.");
        if (OrganizationName.Trim().Length is < 1 or > 200 || OrganizationName.Any(char.IsControl)) throw new SetupException("INVALID_ORGANIZATION", "Enter an organization name of 1 to 200 characters.");
        if (!Regex.IsMatch(KeycloakClientId, "^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$")) throw new SetupException("INVALID_CLIENT", "Enter a valid Keycloak client identifier.");
        if (Profile == "enterprise" && (origin.Scheme != "https" || known.Any(x => !Components.Contains(x)))) throw new SetupException("ENTERPRISE_DEPENDENCIES", "The enterprise profile requires HTTPS and all managed services. Choose the standard profile for existing PostgreSQL or Keycloak endpoints.");
        if (Profile == "enterprise" && new[] { DatabaseUrl, MigrationDatabaseUrl, KeycloakIssuer, CacheUrl, RabbitMqUrl, OpenSearchUrl }.Any(x => x != "")) throw new SetupException("EXTERNAL_ENTERPRISE_SERVICES", "This enterprise bundle provisions its managed services. Clear existing-service URLs to avoid ignoring configuration.");
        if (Profile == "standard" && Components.Any(x => new[] { "valkey", "rabbitmq", "worker", "opensearch", "nginx" }.Contains(x))) throw new SetupException("ENTERPRISE_PROFILE_REQUIRED", "Select the enterprise profile to install caching, workers, messaging, search or the gateway.");
        if (Profile == "standard" && OperatingSystem.IsWindows() && (!origin.IsLoopback || origin.Scheme != "http")) throw new SetupException("NATIVE_ORIGIN", "The native standard profile serves this computer over loopback HTTP. Use the enterprise HTTPS profile for network access.");
        if (Profile == "standard" && !OperatingSystem.IsWindows()) throw new SetupException("LINUX_ENTERPRISE_PROFILE", "Choose the enterprise profile for a Linux server or the client profile to connect to an existing server.");
        if (Profile == "client" && (Components.Length != 1 || Components[0] != "client")) throw new SetupException("CLIENT_COMPONENTS", "The client profile installs the application shortcut. Choose a server profile to provision services.");
        if (Offline && PackageDirectory == "") throw new SetupException("OFFLINE_PAYLOAD_MISSING", "Select the offline package directory.");
        if (!Offline && (!Uri.TryCreate(ReleaseUrl, UriKind.Absolute, out var release) || release.Scheme != "https" || release.UserInfo != "")) throw new SetupException("INVALID_RELEASE_URL", "Online installation requires an HTTPS release URL.");
    }

    private static void ValidateFolder(string value)
    {
        if (!Path.IsPathRooted(value) || value.IndexOfAny(['\r', '\n', '"']) >= 0) throw new SetupException("INVALID_DIRECTORY", "Use an absolute local folder path.");
        var full = Path.GetFullPath(value).TrimEnd(Path.DirectorySeparatorChar);
        var comparer = OperatingSystem.IsWindows() ? StringComparison.OrdinalIgnoreCase : StringComparison.Ordinal;
        var reserved = new[] { Path.GetPathRoot(full), Environment.GetFolderPath(Environment.SpecialFolder.Windows), Environment.GetFolderPath(Environment.SpecialFolder.System), Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), Environment.GetFolderPath(Environment.SpecialFolder.UserProfile) };
        if (reserved.Where(x => !string.IsNullOrEmpty(x)).Any(x => full.Equals(Path.GetFullPath(x!).TrimEnd(Path.DirectorySeparatorChar), comparer))) throw new SetupException("INVALID_DIRECTORY", "Choose a dedicated application or data subfolder, not a system or home directory.");
        var windows = Environment.GetFolderPath(Environment.SpecialFolder.Windows);
        if (windows != "" && full.StartsWith(windows.TrimEnd(Path.DirectorySeparatorChar) + Path.DirectorySeparatorChar, comparer)) throw new SetupException("INVALID_DIRECTORY", "Do not install application files or business data under the Windows directory.");
    }
}

public sealed record SetupCheck(string Code, string Status, string Message);
public sealed record ProgressEvent(string Phase, string Message, int Percent, bool CanCancel = true);
public sealed record PackageFile(string Path, string Sha256, long Size);
public sealed record ReleaseManifest(int SchemaVersion, string Version, string Platform, string Lineage, string[] Components, PackageFile[] Files);
public sealed class SetupException(string code, string message) : Exception(message) { public string Code { get; } = code; }
public static class SetupJson
{
    public static readonly JsonSerializerOptions Options = new() { PropertyNamingPolicy = JsonNamingPolicy.CamelCase, PropertyNameCaseInsensitive = true, WriteIndented = true };
    public static T Load<T>(string path) => JsonSerializer.Deserialize<T>(File.ReadAllText(path), Options) ?? throw new SetupException("INVALID_JSON", "Setup configuration is empty.");
    public static void Save<T>(string path, T value) { var staging = path + ".partial"; File.WriteAllText(staging, JsonSerializer.Serialize(value, Options)); File.Move(staging, path, true); }
}
