using System.IO.Compression;
using System.Reflection;
using System.Security.Cryptography;
using System.Text.RegularExpressions;

namespace Cryol.Installation;

public static class Packages
{
    public static string Inside(string root, string relative)
    {
        if (string.IsNullOrWhiteSpace(relative) || Path.IsPathRooted(relative) || relative.Contains('\\') || relative.Contains(':')) throw new SetupException("UNSAFE_PACKAGE_PATH", "Package contains an unsafe path.");
        var prefix = Path.GetFullPath(root).TrimEnd(Path.DirectorySeparatorChar) + Path.DirectorySeparatorChar;
        var result = Path.GetFullPath(Path.Combine(prefix, relative));
        if (!result.StartsWith(prefix, OperatingSystem.IsWindows() ? StringComparison.OrdinalIgnoreCase : StringComparison.Ordinal)) throw new SetupException("UNSAFE_PACKAGE_PATH", "Package attempts to leave the installation folder.");
        for (var item = result; item != null && item.StartsWith(prefix, StringComparison.OrdinalIgnoreCase); item = Path.GetDirectoryName(item))
            if ((File.Exists(item) || System.IO.Directory.Exists(item)) && (File.GetAttributes(item) & FileAttributes.ReparsePoint) != 0) throw new SetupException("LINKED_PATH", "Setup does not write through symbolic links or junctions.");
        return result;
    }

    public static ReleaseManifest Verify(string directory, string? publicKey = null)
    {
        if (publicKey == null)
        {
            using var stream = Assembly.GetExecutingAssembly().GetManifestResourceStream("release-public.pem") ?? throw new SetupException("TRUST_KEY_MISSING", "The release verification key is missing.");
            using var reader = new StreamReader(stream); publicKey = reader.ReadToEnd();
        }
        using var rsa = RSA.Create(); rsa.ImportFromPem(publicKey);
        var manifestBytes = File.ReadAllBytes(Path.Combine(directory, "manifest.json"));
        var signature = Convert.FromBase64String(File.ReadAllText(Path.Combine(directory, "manifest.sig")).Trim());
        if (!rsa.VerifyData(manifestBytes, signature, HashAlgorithmName.SHA256, RSASignaturePadding.Pss)) throw new SetupException("INVALID_SIGNATURE", "The package signature is invalid. Installation stopped.");
        var manifest = SetupJson.Load<ReleaseManifest>(Path.Combine(directory, "manifest.json"));
        if (!Regex.IsMatch(manifest.Version, @"^\d{1,6}\.\d{1,6}\.\d{1,6}(?:-[a-zA-Z0-9][a-zA-Z0-9.-]{0,63})?$")) throw new SetupException("INVALID_VERSION", "The signed package has an invalid release version.");
        if (manifest.SchemaVersion != 1 || manifest.Lineage != "unified-v14" || manifest.Files.Length == 0 || manifest.Files.Length > 200000) throw new SetupException("UNSUPPORTED_RELEASE", "Unsupported release manifest or database lineage.");
        var seen = new HashSet<string>(OperatingSystem.IsWindows() ? StringComparer.OrdinalIgnoreCase : StringComparer.Ordinal);
        foreach (var file in manifest.Files)
        {
            var path = Inside(directory, file.Path);
            if (!seen.Add(path) || file.Size < 0 || !File.Exists(path) || new FileInfo(path).Length != file.Size) throw new SetupException("PACKAGE_CORRUPT", "A package file is missing, duplicated or has the wrong size.");
            using var source = File.OpenRead(path);
            if (!Convert.ToHexString(SHA256.HashData(source)).Equals(file.Sha256, StringComparison.OrdinalIgnoreCase)) throw new SetupException("PACKAGE_CORRUPT", "Package checksum verification failed.");
        }
        return manifest;
    }

    public static void Extract(string archive, string destination)
    {
        System.IO.Directory.CreateDirectory(destination);
        using var zip = ZipFile.OpenRead(archive);
        long total = 0;
        foreach (var entry in zip.Entries)
        {
            var path = Inside(destination, entry.FullName.TrimEnd('/'));
            if ((entry.ExternalAttributes >> 16 & 0xF000) == 0xA000) throw new SetupException("LINKED_PACKAGE", "Symbolic links are not allowed in release archives.");
            total = checked(total + entry.Length);
            if (total > 64L * 1024 * 1024 * 1024) throw new SetupException("PACKAGE_TOO_LARGE", "Package exceeds the extraction limit.");
            if (entry.FullName.EndsWith('/')) { System.IO.Directory.CreateDirectory(path); continue; }
            System.IO.Directory.CreateDirectory(Path.GetDirectoryName(path)!);
            entry.ExtractToFile(path, false);
        }
    }
}
