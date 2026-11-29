# Recover an application administrator

Use the operator CLI when the application administrator username or password has
been forgotten. Direct access to the installation's database credentials and an
interactive terminal are required. This does not change PostgreSQL login passwords.

From apps/server with CRYOL_DATABASE_URL loaded for the correct installation:

~~~powershell
go run ./cmd/cryol-cli schema-check
go run ./cmd/cryol-cli recover-admin admin
~~~

Enter the new application password twice at the hidden prompts. It must contain at
least 15 characters and at most 1024 UTF-8 bytes. Passwords are not command-line
arguments and are not printed or written into source files.

The command updates the requested existing username or creates it if it does not
exist, activates that account, grants the system-administrator role, removes its
existing sessions, and records an administrator.recovered audit event in one
transaction. Other accounts, organization settings, asset data, and audit history
are preserved. Sign in again with the requested username and new password.

If the original username was forgotten, creating admin does not rename or delete
the original account. Review retained administrator accounts after recovering access.

The CLI checks schema compatibility before requesting the password. Use the
existing deployment's private .env to load its database URL; do not migrate, replace,
or recreate a database merely to recover a login. Keep database credentials out of
commits and shared console output. No unauthenticated HTTP password-reset endpoint
is provided.
