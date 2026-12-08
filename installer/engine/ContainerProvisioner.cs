using System.Diagnostics;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;

namespace Cryol.Installation;

public static class ContainerProvisioner
{
    public static async Task Apply(SetupConfig config, string release, IProgress<ProgressEvent> progress, CancellationToken cancel)
    {
        var origin = new Uri(config.PublicUrl);
        if (origin.Scheme != "https") throw new SetupException("HTTPS_REQUIRED", "The enterprise profile requires an HTTPS public URL.");
        var executable = OperatingSystem.IsWindows() ? "docker.exe" : "docker";
        var runtime = (await Preflight.Execute(executable, ["info", "--format", "{{.OSType}}"], cancel)).Trim();
        if (runtime != "linux") throw new SetupException("LINUX_RUNTIME_REQUIRED", "The enterprise profile requires a running Linux container engine.");
        if (OperatingSystem.IsWindows() && config.AutoStart) throw new SetupException("BOOT_RUNTIME_REQUIRED", "For boot-time enterprise services use a Linux server runtime. Docker Desktop starts its Linux environment at user sign-in; choose manual startup for that local profile.");
        var data = config.DataDirectory == "" ? Path.Combine(config.Directory, "data") : Path.GetFullPath(config.DataDirectory);
        Directory.CreateDirectory(data);
        if (OperatingSystem.IsWindows()) await Preflight.Execute("icacls.exe", [data, "/inheritance:r", "/grant:r", Environment.UserName + ":(OI)(CI)F", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F"], cancel);
        else File.SetUnixFileMode(data, UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.UserExecute);
        var settings = Path.Combine(data, "configuration"); Directory.CreateDirectory(settings);
        var credentialsPath = Path.Combine(data, "credentials.private.json");
        var secrets = File.Exists(credentialsPath) ? SetupJson.Load<Dictionary<string, string>>(credentialsPath) : new Dictionary<string, string>();
        foreach (var name in new[] { "POSTGRES_ADMIN_PASSWORD", "MIGRATION_PASSWORD", "RUNTIME_PASSWORD", "KEYCLOAK_PASSWORD", "KEYCLOAK_ADMIN_PASSWORD", "CACHE_PASSWORD", "RABBIT_PASSWORD", "SEARCH_PASSWORD", "USER_PASSWORD", "RECOVERY_PASSWORD" }) if (!secrets.ContainsKey(name)) secrets[name] = "Cr!" + Convert.ToHexString(RandomNumberGenerator.GetBytes(24));
        if (!secrets.ContainsKey("USER_SUBJECT")) secrets["USER_SUBJECT"] = Guid.NewGuid().ToString();
        SetupJson.Save(credentialsPath, secrets);
        Certificates.Prepare(Path.Combine(data, "tls"), origin.Host);
        File.Copy(Packages.Inside(release, "deploy/compose.enterprise.yaml"), Path.Combine(data, "compose.yaml"), true);
        File.Copy(Packages.Inside(release, "deploy/init-roles.sh"), Path.Combine(settings, "init-roles.sh"), true);
        File.Copy(Packages.Inside(release, "deploy/nginx.conf"), Path.Combine(settings, "nginx.conf"), true);
        var composeEnvironment = new Dictionary<string, string>(secrets) { ["PUBLIC_URL"] = config.PublicUrl.TrimEnd('/'), ["PUBLIC_HOST"] = origin.Host, ["PUBLIC_PORT"] = origin.Port.ToString(), ["KEYCLOAK_CLIENT_ID"] = config.KeycloakClientId };
        composeEnvironment["CRYOL_RESTART_POLICY"] = config.AutoStart ? "unless-stopped" : "no";
        var imageFile = Packages.Inside(release, "images/images.env");
        if (!File.Exists(imageFile)) throw new SetupException("IMAGE_MANIFEST_MISSING", "The enterprise release must include signed, digest-pinned image references.");
        foreach (var line in File.ReadAllLines(imageFile)) {
            var parts = line.Split('=', 2); if (parts.Length != 2 || !parts[0].StartsWith("CRYOL_") || !parts[0].EndsWith("_IMAGE") || (!parts[1].Contains("@sha256:") && !(config.Offline && parts[1].StartsWith("sha256:")))) throw new SetupException("INVALID_IMAGE_MANIFEST", "Container image references must be digest pinned.");
            composeEnvironment[parts[0]] = parts[1];
        }
        static string DotEnv(Dictionary<string, string> values) => string.Join('\n', values.Select(pair => pair.Key + "='" + pair.Value.Replace("'", "\\'") + "'")) + "\n";
        File.WriteAllText(Path.Combine(data, ".env"), DotEnv(composeEnvironment));
        File.WriteAllText(Path.Combine(data, "search-health.env"), DotEnv(new() { ["SEARCH_PASSWORD"] = secrets["SEARCH_PASSWORD"] }));
        File.WriteAllText(Path.Combine(settings, "rabbitmq.conf"), "listeners.tcp = none\nlisteners.ssl.default = 5671\nssl_options.cacertfile = /tls/ca.pem\nssl_options.certfile = /tls/server.pem\nssl_options.keyfile = /tls/server-key.pem\nssl_options.verify = verify_peer\nssl_options.fail_if_no_peer_cert = false\n");
        var realm = new { realm = "cryol", displayName = "Cryol Asset Management", enabled = true, registrationAllowed = false, loginTheme = "cryol", clients = new[] { new { clientId = config.KeycloakClientId, enabled = true, publicClient = true, standardFlowEnabled = true, directAccessGrantsEnabled = false, redirectUris = new[] { config.PublicUrl.TrimEnd('/') + "/api/v1/auth/oidc/callback" }, webOrigins = new[] { config.PublicUrl.TrimEnd('/') }, attributes = new Dictionary<string, string> { ["pkce.code.challenge.method"] = "S256" } } }, users = new[] { new { id = secrets["USER_SUBJECT"], username = "admin", firstName = "Cryol", lastName = "Administrator", email = "admin@cryol.invalid", enabled = true, credentials = new[] { new { type = "password", value = secrets["USER_PASSWORD"], temporary = false } } } } };
        SetupJson.Save(Path.Combine(settings, "realm.json"), realm);
        CopyTree(Packages.Inside(release, "deploy/keycloak/themes"), Path.Combine(settings, "themes"));
        var secret = Path.Combine(settings, "hash-password.tmp");
        var cli = Packages.Inside(release, "bin/cryol-cli" + (OperatingSystem.IsWindows() ? ".exe" : ""));
        string hash;
        try { File.WriteAllText(secret, secrets["SEARCH_PASSWORD"]); if (!OperatingSystem.IsWindows()) File.SetUnixFileMode(secret, UnixFileMode.UserRead | UnixFileMode.UserWrite); hash = (await Preflight.Execute(cli, ["hash-secret-file", secret], cancel)).Trim(); } finally { File.Delete(secret); }
        var security = Path.Combine(settings, "opensearch-security"); Directory.CreateDirectory(security);
        void SecurityFile(string file, string type, Dictionary<string, object> values) { values["_meta"] = new { type, config_version = 2 }; SetupJson.Save(Path.Combine(security, file), values); }
        SecurityFile("internal_users.yml", "internalusers", new() { ["cryol-search"] = new { hash, reserved = false, backend_roles = new[] { "cryol_writer" } } });
        SecurityFile("roles.yml", "roles", new() { ["cryol_writer"] = new { cluster_permissions = new[] { "cluster_monitor", "indices:data/write/bulk" }, index_permissions = new[] { new { index_patterns = new[] { "cryol-*" }, allowed_actions = new[] { "indices_all" } } } } });
        SecurityFile("roles_mapping.yml", "rolesmapping", new() { ["cryol_writer"] = new { backend_roles = new[] { "cryol_writer" }, users = new[] { "cryol-search" } } });
        SecurityFile("config.yml", "config", new() { ["config"] = new { dynamic = new { http = new { anonymous_auth_enabled = false }, authc = new { basic_internal_auth_domain = new { http_enabled = true, transport_enabled = true, order = 0, http_authenticator = new { type = "basic", challenge = true }, authentication_backend = new { type = "intern" } } } } } });
        SecurityFile("action_groups.yml", "actiongroups", new()); SecurityFile("tenants.yml", "tenants", new()); SecurityFile("nodes_dn.yml", "nodesdn", new()); SecurityFile("allowlist.yml", "allowlist", new() { ["config"] = new { enabled = false, requests = new { } } });
        var project = "cryol-" + Convert.ToHexString(SHA256.HashData(Encoding.UTF8.GetBytes(Path.GetFullPath(config.Directory).ToLowerInvariant())))[..12].ToLowerInvariant();
        var prefix = new[] { "compose", "--project-name", project, "--project-directory", data, "--env-file", Path.Combine(data, ".env"), "-f", Path.Combine(data, "compose.yaml") };
        async Task<string> Compose(params string[] arguments) => await Preflight.Execute(executable, prefix.Concat(arguments), CancellationToken.None);
        progress.Report(new("images", "Loading or downloading the pinned service images", 30));
        if (config.Offline) {
            var images = Directory.GetFiles(Packages.Inside(release, "images"), "*.tar");
            if (images.Length == 0) throw new SetupException("OFFLINE_IMAGES_MISSING", "The offline enterprise package has no service image archives.");
            foreach (var image in images) await Preflight.Execute(executable, ["load", "--input", image], cancel);
        } else await Compose("pull");
        var rabbitIdentity=(await Preflight.Execute(executable,["run","--rm","--network","none","--entrypoint","sh",composeEnvironment["CRYOL_RABBITMQ_IMAGE"],"-c","id -u rabbitmq; id -g rabbitmq"],cancel)).Split((char[]?)null,StringSplitOptions.RemoveEmptyEntries);
        if(rabbitIdentity.Length!=2 || rabbitIdentity.Any(x=>!System.Text.RegularExpressions.Regex.IsMatch(x,@"^\d{1,10}$")))throw new SetupException("RABBITMQ_IDENTITY","Cannot determine the packaged RabbitMQ service account.");
        await Preflight.Execute(executable,["run","--rm","--network","none","--user","0:0","--entrypoint","sh","-v",Path.Combine(data,"tls")+":/tls",composeEnvironment["CRYOL_POSTGRES_IMAGE"],"-c","set -eu; chmod 600 /tls/app-key.pem /tls/opensearch-key.pem /tls/rabbitmq-key.pem; chown 10001:10001 /tls/app-key.pem; chown 1000:1000 /tls/opensearch-key.pem; chown "+string.Join(':',rabbitIdentity)+" /tls/rabbitmq-key.pem"],cancel);
        progress.Report(new("database", "Starting the managed database", 40, false));
        await Compose("up", "-d", "--wait", "--wait-timeout", "180", "postgres");
        await Compose("stop", "worker", "app", "nginx", "keycloak");
        var backups = Path.Combine(data, "backups"); Directory.CreateDirectory(backups);
        var backup = Path.Combine(backups, "before-" + DateTimeOffset.UtcNow.ToString("yyyyMMdd-HHmmss") + ".dump");
        var dump = new[] { "exec", "-T", "postgres", "sh", "-c", "PGPASSWORD=\"$CRYOL_MIGRATION_PASSWORD\" pg_dump -w -U cryol_migrator -d cryol -Fc" };
        await ExecuteToFile(executable, prefix.Concat(dump), backup);
        await ExecuteWithInput(executable, prefix.Concat(new[] { "exec", "-T", "postgres", "pg_restore", "--list" }), File.OpenRead(backup));
        var identityBackup = Path.Combine(backups, "keycloak-" + DateTimeOffset.UtcNow.ToString("yyyyMMdd-HHmmss") + ".dump");
        await ExecuteToFile(executable, prefix.Concat(new[] { "exec", "-T", "postgres", "sh", "-c", "PGPASSWORD=\"$CRYOL_KEYCLOAK_PASSWORD\" pg_dump -w -U cryol_keycloak -d keycloak -Fc" }), identityBackup);
        await ExecuteWithInput(executable, prefix.Concat(new[] { "exec", "-T", "postgres", "pg_restore", "--list" }), File.OpenRead(identityBackup));
        progress.Report(new("migrate", "Applying versioned database migrations", 55, false));
        await Compose("run", "--rm", "migrate");
        await Compose("exec", "-T", "postgres", "sh", "-c", "PGPASSWORD=\"$CRYOL_MIGRATION_PASSWORD\" psql -v ON_ERROR_STOP=1 -U cryol_migrator -d cryol -c 'GRANT USAGE ON SCHEMA public TO cryol; GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO cryol; GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO cryol'");
        await ExecuteWithInput(executable, prefix.Concat(new[] { "run", "--rm", "--no-deps", "--user", "0:0", "-T", "app", "sh", "-c", "umask 077; cat > /tmp/installation.json; cryol-cli configure-installation /tmp/installation.json; result=$?; rm -f /tmp/installation.json; exit $result" }), new MemoryStream(JsonSerializer.SerializeToUtf8Bytes(config, SetupJson.Options)));
        {
            // Bootstrap is attempted only for a fresh application database.
            var count = (await Compose("exec", "-T", "postgres", "sh", "-c", "PGPASSWORD=\"$CRYOL_MIGRATION_PASSWORD\" psql -At -U cryol_migrator -d cryol -c 'SELECT count(*) FROM app_user'")).Trim();
            if (count == "0") {
                await ExecuteWithInput(executable, prefix.Concat(new[] { "run", "--rm", "--no-deps", "--user", "0:0", "-T", "app", "sh", "-c", "umask 077; cat > /tmp/bootstrap-password; cryol-cli bootstrap-admin-file admin /tmp/bootstrap-password; result=$?; rm -f /tmp/bootstrap-password; exit $result" }), new MemoryStream(Encoding.UTF8.GetBytes(secrets["RECOVERY_PASSWORD"])));
                await Compose("run", "--rm", "--no-deps", "app", "cryol-cli", "link-oidc", "admin", config.PublicUrl.TrimEnd('/') + "/identity/realms/cryol", secrets["USER_SUBJECT"]);
                File.WriteAllText(Path.Combine(data, "access.local.txt"), "Cryol username: admin\nKeycloak password: " + secrets["USER_PASSWORD"] + "\n");
            }
        }
        progress.Report(new("services", "Starting Keycloak, caching, messaging, search, workers and HTTPS", 75, false));
        await Compose("up", "-d", "--wait", "--wait-timeout", "300", "valkey", "rabbitmq", "opensearch", "keycloak", "app", "worker", "nginx");
        await UpdateIdentityClient(config, data, secrets);
        if (config.AutoStart && OperatingSystem.IsLinux()) await Preflight.Execute("systemctl", ["enable", "docker.service"], cancel);
    }

    private static async Task UpdateIdentityClient(SetupConfig config, string data, Dictionary<string,string> secrets)
    {
        using var client=Certificates.Client(Path.Combine(data,"tls/ca.pem"));
        client.Timeout=TimeSpan.FromSeconds(15);
        var identity=config.PublicUrl.TrimEnd('/')+"/identity";
        string? token=null;
        for(var i=0;i<60;i++) {
            try {
                using var response=await client.PostAsync(identity+"/realms/master/protocol/openid-connect/token",new FormUrlEncodedContent(new Dictionary<string,string>{["grant_type"]="password",["client_id"]="admin-cli",["username"]="cryol-operator",["password"]=secrets["KEYCLOAK_ADMIN_PASSWORD"]}));
                if(response.IsSuccessStatusCode) {token=JsonNode.Parse(await response.Content.ReadAsStringAsync())?["access_token"]?.GetValue<string>();if(token!=null)break;}
            }catch(HttpRequestException){}catch(TaskCanceledException){}
            await Task.Delay(2000);
        }
        if(token==null)throw new SetupException("IDENTITY_ADMIN_UNAVAILABLE","Keycloak administrative access is unavailable; existing accounts were preserved. Inspect the identity service before retrying.");
        client.DefaultRequestHeaders.Authorization=new("Bearer",token);
        var endpoint=identity+"/admin/realms/cryol/clients";
        using var found=await client.GetAsync(endpoint+"?clientId="+Uri.EscapeDataString(config.KeycloakClientId));
        if(!found.IsSuccessStatusCode)throw new SetupException("IDENTITY_CLIENT_UNAVAILABLE","Cannot read the managed Keycloak client.");
        var clients=JsonNode.Parse(await found.Content.ReadAsStringAsync())!.AsArray();
        if(clients.Count>1)throw new SetupException("IDENTITY_CLIENT_AMBIGUOUS","Keycloak returned multiple matching clients.");
        var representation=clients.Count==1?clients[0]!.AsObject():new JsonObject { ["clientId"]=config.KeycloakClientId,["enabled"]=true,["publicClient"]=true,["standardFlowEnabled"]=true,["directAccessGrantsEnabled"]=false,["attributes"]=new JsonObject{["pkce.code.challenge.method"]="S256"} };
        representation["redirectUris"]=new JsonArray(config.PublicUrl.TrimEnd('/')+"/api/v1/auth/oidc/callback");
        representation["webOrigins"]=new JsonArray(config.PublicUrl.TrimEnd('/'));
        using var request=new HttpRequestMessage(clients.Count==1?HttpMethod.Put:HttpMethod.Post,clients.Count==1?endpoint+"/"+representation["id"]!.GetValue<string>():endpoint){Content=new StringContent(representation.ToJsonString(),Encoding.UTF8,"application/json")};
        using var updated=await client.SendAsync(request);
        if(!updated.IsSuccessStatusCode)throw new SetupException("IDENTITY_CLIENT_UPDATE_FAILED","Cannot update Keycloak redirect URLs. Existing users and credentials were preserved.");
    }

    private static void CopyTree(string source, string destination) { Directory.CreateDirectory(destination); foreach (var file in Directory.GetFiles(source, "*", SearchOption.AllDirectories)) { var target = Path.Combine(destination, Path.GetRelativePath(source, file)); Directory.CreateDirectory(Path.GetDirectoryName(target)!); File.Copy(file, target, true); } }
    private static async Task ExecuteToFile(string executable, IEnumerable<string> arguments, string file)
    {
        var start = new ProcessStartInfo(executable) { UseShellExecute = false, RedirectStandardOutput = true, RedirectStandardError = true, CreateNoWindow = true }; foreach (var argument in arguments) start.ArgumentList.Add(argument);
        using var process = Process.Start(start) ?? throw new SetupException("BACKUP_FAILED", "Could not start the database backup.");
        await using var output = File.Create(file); var copy = process.StandardOutput.BaseStream.CopyToAsync(output); var errors = process.StandardError.ReadToEndAsync();
        await process.WaitForExitAsync(); await copy; await errors;
        if (process.ExitCode != 0 || output.Length == 0) throw new SetupException("BACKUP_FAILED", "Database backup failed. Migrations were not started.");
    }
    private static async Task ExecuteWithInput(string executable, IEnumerable<string> arguments, Stream input)
    {
        using (input) {
            var start = new ProcessStartInfo(executable) { UseShellExecute = false, RedirectStandardInput = true, RedirectStandardOutput = true, RedirectStandardError = true, CreateNoWindow = true }; foreach (var argument in arguments) start.ArgumentList.Add(argument);
            using var process = Process.Start(start) ?? throw new SetupException("PROCESS_FAILED", "Cannot start the required container operation.");
            var output = process.StandardOutput.ReadToEndAsync(); var errors = process.StandardError.ReadToEndAsync();
            await input.CopyToAsync(process.StandardInput.BaseStream); process.StandardInput.Close(); await process.WaitForExitAsync(); await output; await errors;
            if (process.ExitCode != 0) throw new SetupException("PROCESS_FAILED", "A container backup or provisioning operation failed. Inspect the installation journal.");
        }
    }
}
