using System.Net;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;

namespace Cryol.Installation;
public static class Certificates
{
    public static void Prepare(string folder, string hostname)
    {
        Directory.CreateDirectory(folder);
        var existing = File.Exists(Path.Combine(folder, "ca.pem"));
        using var rootKey = RSA.Create(3072);
        if (existing) rootKey.ImportFromPem(File.ReadAllText(Path.Combine(folder, "ca-key.pem")));
        var rootRequest = new CertificateRequest("CN=Cryol Installation CA", rootKey, HashAlgorithmName.SHA256, RSASignaturePadding.Pkcs1);
        rootRequest.CertificateExtensions.Add(new X509BasicConstraintsExtension(true, false, 0, true));
        rootRequest.CertificateExtensions.Add(new X509KeyUsageExtension(X509KeyUsageFlags.KeyCertSign | X509KeyUsageFlags.CrlSign, true));
        using var root = existing ? X509Certificate2.CreateFromPemFile(Path.Combine(folder,"ca.pem"),Path.Combine(folder,"ca-key.pem")) : rootRequest.CreateSelfSigned(DateTimeOffset.UtcNow.AddMinutes(-5), DateTimeOffset.UtcNow.AddYears(5));
        if (root.NotAfter.ToUniversalTime() < DateTime.UtcNow.AddDays(2)) throw new SetupException("CA_EXPIRED", "The installation certificate authority needs operator renewal before setup can continue.");
        if (!existing) {File.WriteAllText(Path.Combine(folder, "ca.pem"), root.ExportCertificatePem());File.WriteAllText(Path.Combine(folder, "ca-key.pem"), rootKey.ExportPkcs8PrivateKeyPem());}
        void Issue(string name, string subject, string[] names)
        {
            using var key = RSA.Create(3072);
            var request = new CertificateRequest("CN=" + subject, key, HashAlgorithmName.SHA256, RSASignaturePadding.Pkcs1);
            request.CertificateExtensions.Add(new X509BasicConstraintsExtension(false, false, 0, true));
            request.CertificateExtensions.Add(new X509KeyUsageExtension(X509KeyUsageFlags.DigitalSignature | X509KeyUsageFlags.KeyEncipherment, true));
            var usages = new OidCollection { new("1.3.6.1.5.5.7.3.1"), new("1.3.6.1.5.5.7.3.2") };
            request.CertificateExtensions.Add(new X509EnhancedKeyUsageExtension(usages, true));
            var san = new SubjectAlternativeNameBuilder();
            foreach (var dns in names.Distinct()) { if (IPAddress.TryParse(dns, out var ip)) san.AddIpAddress(ip); else san.AddDnsName(dns); }
            san.AddIpAddress(IPAddress.Loopback); request.CertificateExtensions.Add(san.Build());
            using var certificate = request.Create(root, DateTimeOffset.UtcNow.AddMinutes(-5), DateTimeOffset.UtcNow.AddYears(1), RandomNumberGenerator.GetBytes(16));
            File.WriteAllText(Path.Combine(folder, name + ".pem"), certificate.ExportCertificatePem());
            File.WriteAllText(Path.Combine(folder, name + "-key.pem"), key.ExportPkcs8PrivateKeyPem());
        }
        Issue("server", "Cryol Gateway",[hostname,"localhost"]); Issue("app", "Cryol Application",["app","localhost"]); Issue("opensearch", "Cryol Search",["opensearch","localhost"]); Issue("rabbitmq", "Cryol Broker",["rabbitmq","localhost"]); Issue("admin", "Cryol Search Admin",["localhost"]);
        if (!OperatingSystem.IsWindows())
            foreach (var file in Directory.GetFiles(folder)) File.SetUnixFileMode(file, Path.GetFileName(file) == "ca-key.pem" ? UnixFileMode.UserRead | UnixFileMode.UserWrite : UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.GroupRead | UnixFileMode.OtherRead);
    }

    public static HttpClient Client(string? authority)
    {
        if (authority == null || !File.Exists(authority)) return new HttpClient { Timeout = TimeSpan.FromSeconds(10) };
        var ca = X509CertificateLoader.LoadCertificateFromFile(authority);
        var handler = new HttpClientHandler {
            ServerCertificateCustomValidationCallback = (_, certificate, _, errors) => {
                if (certificate == null || (errors & System.Net.Security.SslPolicyErrors.RemoteCertificateNameMismatch) != 0) return false;
                using var chain = new X509Chain(); chain.ChainPolicy.TrustMode = X509ChainTrustMode.CustomRootTrust; chain.ChainPolicy.CustomTrustStore.Add(ca); chain.ChainPolicy.RevocationMode = X509RevocationMode.NoCheck;
                return chain.Build(certificate);
            }
        };
        return new HttpClient(handler) { Timeout = TimeSpan.FromSeconds(10) };
    }
}
