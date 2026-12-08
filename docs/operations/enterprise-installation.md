# Cryol 0.2 installation and upgrades

Windows setup contains a native Fluent UI wizard, a self-contained engine and a
signed offline payload. It requests administrator access. Payloads use RSA-PSS
signatures and per-file SHA-256 verification. Development executables do not have
an Authenticode publisher signature.
The offline Windows bundle includes a Microsoft-signed Visual C++ redistributable.
Setup installs it only when the bundled runtime version is required. If Windows
reports that a restart is needed, setup returns 3010 and can be rerun afterward;
it does not reboot the computer automatically.

| Profile | Installation |
| --- | --- |
| Client | Shortcut to an existing Cryol server, with Keycloak sign-in. |
| Windows standard | Native PostgreSQL, Keycloak and Cryol on this computer, using loopback HTTP. |
| Enterprise | PostgreSQL, Keycloak, Valkey, RabbitMQ, OpenSearch, worker and NGINX on a Linux container engine, with public HTTPS. |

Enterprise requires 16 GiB RAM and 40 GiB free storage; Windows standard requires
8 GiB RAM and 15 GiB free storage, including space for backups. Windows x64 is
built locally. ARM64 builds need matching vendor runtime packages and validation
on ARM64 hardware. x86 is detected and rejected. Windows standard supports local
use; choose enterprise for network access.

Only NGINX publishes a port in the enterprise stack. PostgreSQL stores business
data. Valkey caches API responses. RabbitMQ transports event identifiers; workers
reload their tenant-scoped data from PostgreSQL. OpenSearch candidates are
reloaded through PostgreSQL row policies and application permissions.

Docker Desktop starts its Linux environment at user sign-in. For unattended
enterprise boot, use a Linux Docker server. Setup does not install WSL or reboot
Windows automatically.

## Running setup

Run `CryolSetup-0.2.0-windows-x64.exe`. Choose express or custom settings, review
requirements and the installation summary, then install. Native Windows services
run as LocalService. Data and backups are separate from versioned releases.
Initial credentials are stored in the protected `data/access.local.txt` file.

For deployment, create a JSON configuration using `installer/engine/Models.cs`:

```powershell
.\CryolSetup-0.2.0-windows-x64.exe --silent C:\Deployment\cryol.json
```

Set `acceptLicense` explicitly. Silent setup uses the embedded payload. A
successful run returns 0. Journals are retained under `setup-history`. Keep
credential-bearing configuration files out of source control and deployment logs.

Bootstrap scripts support HTTPS downloads with a separately supplied published
SHA-256 checksum. Publish the release through your trusted channel first:

```powershell
curl.exe -fsSL https://YOUR-RELEASE-HOST/install.ps1 -o install.ps1
.\install.ps1 -ReleaseUrl https://YOUR-RELEASE-HOST/CryolSetup.exe -Sha256 PUBLISHED_SHA256
```

```sh
curl -fsSL https://YOUR-RELEASE-HOST/install.sh -o install.sh
sh install.sh --url https://YOUR-RELEASE-HOST/CryolSetup.tar.gz --sha256 PUBLISHED_SHA256 --config /etc/cryol/setup.json
```

PowerShell `irm` can retrieve the same script; save it and invoke it with the
release URL and checksum. These URLs are placeholders, not a published service.

## Updates and recovery

Choose the existing managed installation folder and select update or repair.
Setup stages a release, verifies database backups, applies forward migrations and
checks readiness. Repair restores verified application files and retains data.
PostgreSQL major-version upgrades require an explicit data migration.

On migration failure, retain journals, configuration, releases and backups. Do
not run an older binary against a newer schema. Correct the failure and rerun
repair. Restore a verified backup only through an explicit operator procedure,
using its matching release; setup never silently erases newer business records.

Source checkouts use `CryolUpdate.exe`. It builds separately, fast-forwards the
selected branch and checks published migration contents. Original peripheral
migrations are retained under `migrations/lineages/peripherals`; the bridge keeps
business records and migration history. The updater creates a restricted runtime
role when the existing connection is administrative and stores its private
registration separately, preserving the original `.env`.

## Building and testing

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1 -IncludeNativeRuntime
```

Use verified PostgreSQL, JDK and Keycloak distributions. The release signing key
stays in ignored local storage; the matching public key is embedded in setup.
Production signing keys must be managed separately from CI validation keys.

On a matching Linux Docker host with Go, Node and .NET 10:

```sh
bash scripts/build-enterprise-release.sh linux-x64
```

The offline enterprise bundle contains content-addressed service images covered
by the signed manifest. The enterprise CI workflow validates actual containers,
Keycloak and indexed search. A Windows build alone does not validate that stack.

Local checks cover both migration lineages, restricted database roles, tenant
isolation, custody, dynamic classifications, peripheral history and alerts,
Keycloak browser sign-in, corruption rejection and client repair. Live cache and
broker integration and Windows service registration require their corresponding
runtime and privileges.
