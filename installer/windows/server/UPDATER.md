# Cryol Windows updater

Double-click **CryolUpdate.exe**, accept Windows administrator access, and enter
the folder containing your existing Cryol checkout and `.env`. Internet access
and GitHub access to `iamraghavan/cryol-asset-management` are required. This is a
single executable with embedded scripts, using Windows PowerShell 5.1 and .NET
Framework 4.8 on Windows 10/11 x64. It does not need the .NET SDK.

The EXE is unsigned, so Windows may show an unknown-publisher warning. Administrator
access is requested by its embedded `requireAdministrator` application manifest.

## Updating an existing installation

```powershell
.\CryolUpdate.exe -ProjectPath 'F:\Projects\Cryol'
```

To check the current branch against GitHub without building, stopping Cryol, or
changing the database:

```powershell
.\CryolUpdate.exe -ProjectPath 'F:\Projects\Cryol' -CheckOnly
```

Optional arguments: `-Branch main` (must match the checked-out branch),
`-PostgresBin 'C:\Program Files\PostgreSQL\18\bin'`, and `-NoBrowser`.

The folder must be a clean Git checkout. Commit and push development changes
before using the updater; it never discards, automatically stashes, or force
resets local work. GitHub updates are fetched and applied by fast-forward only.
Local changes that have not been pushed cannot reach other users through GitHub.
If elevation runs under a different Windows account from the checkout owner,
the updater scopes Git trust to that checkout and its Git directory for each
command, including the staging clone. It does not change global `safe.directory`.

## What happens

1. Validate the repository, branch and installation paths; lock out another update.
2. Fetch the latest commit from GitHub and check that this is a forward update.
3. Install/upgrade missing supported Git, Go, Node and Corepack prerequisites using
   the existing setup helpers. Windows package installation policies still apply.
4. Build the frontend, server, CLI and all five agent download targets in a separate
   staging checkout. Restore JavaScript dependencies with the frozen lockfile and
   Go dependencies using the module lockfile. Build failure leaves Cryol running.
5. Verify the configured local PostgreSQL database is Cryol, reject schema
   downgrades, and reject edits to migrations already applied to that database.
6. Copy existing application binaries, generated web files, agent downloads and
   `.env` into a restricted backup directory. Stop only this installation's server
   and any local agent running from its managed download directory.
7. Create a PostgreSQL custom-format database backup and verify its archive index.
   This verification checks archive readability; it is not a full restore rehearsal.
8. Fast-forward the checkout, run pending versioned migrations and check the schema.
   Existing application records stay in the existing database. Only explicit
   migration logic changes stored values; the updater never invents replacement
   values or runs a reset/seed script against the existing database.
9. Deploy the generated files, restart Cryol, wait for HTTP readiness, and restart
   the local agent using its existing identity and command-line settings.

`.env` is preserved byte-for-byte, including database credentials and Keycloak
settings. Existing Keycloak binaries, realm data, credentials and PostgreSQL data
directories are not replaced. The updater does not upgrade Keycloak or PostgreSQL
major versions. Both must already be running; connection failures stop the update.

The local agent is restarted with the new executable when it uses the managed
download folder. Other endpoint agents are not remotely upgraded; the new agent
downloads become available for installing on those endpoints.

## Supported deployments

This updater handles existing loopback HTTP installations using local PostgreSQL
URLs with an explicit port and `?sslmode=disable`. It supports both standard setup
and this project's local SSO installation, including PostgreSQL on port 55432.
Web output must be `apps\web\dist` or `.cryol-local\web`. Agent downloads must be
`.cryol-local\agent-binaries` or `.cryol-local\agent-downloads`.

Remote/TLS databases, custom generated-output paths, junctions, and running Windows
services stop with guidance instead of being silently reconfigured. For a fresh
installation without a database, use the separate **CryolSetup.exe** installer.
Running the updater again at the same commit rebuilds and repairs that version.

## Backups and recovery

Each attempt has a folder under `PROJECT\.cryol-local\updates\TIMESTAMP-ID`:

- `update.log`: installation/build output.
- `status.json`: last completed phase, old/new Git commit and database identity.
- `backup\database.dump`: pre-update database archive, when backup completed.
- `backup\.env`, previous binaries, `web`, and `agents`: original configuration
  and generated application files.
- `server.out.log` and `server.err.log`: new server startup logs.

The directory inherits the restricted runtime ACL. Keep backups; they contain
private business data and credentials. Backups are not automatically pruned.

Before migration starts, a failed update restarts the previous server if it was
running. After migration starts, a failed update leaves the server stopped and
retains all backup files. It does not automatically run an older executable against
a potentially upgraded database, or destructively restore data over newer records.
Correct the reported problem and rerun the updater to resume forward migrations.

If restoration is required, an administrator should restore `database.dump` to a
**new, empty** database using PostgreSQL `createdb` and `pg_restore --exit-on-error`.
Verify its schema and records, point a copy of the saved `.env` to that database,
and restore the matching saved binaries, web and agent files. Review the recorded
old Git commit and use a separate checkout of that revision if source is needed.
Do not apply old binaries to the current database or overwrite the live database
without explicitly choosing to discard any writes made after the backup.

After a successful update, start the application later with:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File 'F:\Projects\Cryol\.cryol-local\Start-Cryol.ps1'
```

This starts Cryol; PostgreSQL and Keycloak must be running. No automatic startup
task or Windows service is installed.

## Build and validate

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File installer/windows/server/Test-Updater.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File installer/windows/server/Build-Updater.ps1
```

Output: `dist\CryolUpdate-win-x64\CryolUpdate.exe`, a README, and SHA256 checksum.
The EXE can be distributed by itself; keep the README for operational guidance.
The build uses the Windows .NET Framework compiler and makes no network requests.
The separate database test supports an explicitly selected disposable PostgreSQL
instance; it never selects the live application's database automatically.

`Test-UpdaterDatabase.ps1` checks schema 5 to the latest schema, preservation of
existing asset/user/installation values, migration reruns, and an actual archive
restore. `Test-UpdaterFlow.ps1` exercises real Git fetch/fast-forward, PostgreSQL
backup/migration, and server stop/start using prebuilt application artifacts and
an isolated fixture. It injects build, backup, and migration failures and checks
the corresponding recovery behavior. It substitutes the administrator check and
network build steps only inside the test process; the distributed updater always
requires elevation. Interactive UAC, private GitHub sign-in, and missing-tool
installation still require testing on the target Windows machine.

Both integration tests require `CRYOL_UPDATE_TEST_PASSWORD`, `-PostgresBin` and
`-Port`. They create and drop only uniquely named test databases. The flow test
uses port 18083 by default and retains its fixture logs under `.cryol-local`.
