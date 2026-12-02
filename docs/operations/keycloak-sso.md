# Keycloak SSO

Cryol supports optional OpenID Connect sign-in with Keycloak. The backend uses authorization code flow with PKCE, single-use state, nonce validation, and verified ID tokens. The browser receives an opaque Cryol session cookie. Cryol permissions come from its existing role assignments.

## This Windows workspace

The local development setup has Keycloak 26.8.2, a portable Java 25 runtime, and a separate PostgreSQL 18 cluster in the ignored `.cryol-local` directory. PostgreSQL listens on `127.0.0.1:55432`; the previously installed PostgreSQL service is separate. Keycloak uses its persistent development H2 database. These services bind only to loopback.

- Cryol: <http://127.0.0.1:8080>
- Keycloak administration: <http://127.0.0.1:8180/admin>
- Realm: `cryol`; public client: `cryol`, with PKCE S256 required.
- Cryol and Keycloak sign-in username: `admin`.
- Generated SSO, recovery, and Keycloak administration passwords: `.cryol-local/access.local.txt`.
- The Keycloak administration username is `keycloak-admin`.

Use the exact `127.0.0.1` origins so browser cookies and redirect URIs match. Select **Sign in with Keycloak** on Cryol's login screen.

From the repository root in PowerShell:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File ./scripts/local-sso.ps1 Start
powershell.exe -NoProfile -ExecutionPolicy Bypass -File ./scripts/local-sso.ps1 Status
powershell.exe -NoProfile -ExecutionPolicy Bypass -File ./scripts/local-sso.ps1 Stop
```

The script resumes this provisioned workspace; it does not install dependencies or recreate accounts. Data persists when stopped. Logs are `.cryol-local/cryol-error.log`, `.cryol-local/keycloak.log`, and `.cryol-local/postgres.log`. Keep `.env` and `.cryol-local` private, including the realm import, which contains the initial development password. Do not copy or commit them as deployment configuration.

After changing the code, stop the services, rebuild the web frontend with `corepack pnpm build`, and rebuild the server from `apps/server` with `go build -o ../../.cryol-local/cryol-server.exe ./cmd/cryol-server`. Apply pending migrations before restarting; build `cryol-cli` in the same way and run `migrate` with `CRYOL_DATABASE_URL` loaded.

## Configure another installation

Create a Keycloak OpenID Connect client with standard authorization code flow enabled and PKCE S256 required. Disable direct access grants. Register the exact callback URI, for example `https://cryol.example/api/v1/auth/sso/callback`. For a public client, leave the client secret empty; for a confidential client, configure its secret on the backend.

```dotenv
CRYOL_OIDC_ISSUER=https://keycloak.example/realms/cryol
CRYOL_OIDC_CLIENT_ID=cryol
CRYOL_OIDC_CLIENT_SECRET=
CRYOL_OIDC_REDIRECT_URL=https://cryol.example/api/v1/auth/sso/callback
```

All URLs require HTTPS except for loopback development. The issuer must exactly match Keycloak discovery. Keycloak must be available when Cryol starts. An incomplete OIDC configuration fails startup. When SSO is configured, Keycloak is the only sign-in option and the password login endpoint returns 403. Leaving all four settings empty disables SSO and enables local sign-in. Docker Compose passes these optional settings from `.env` to the app container; the issuer must be reachable from both the browser and that container.

Apply the latest schema migrations with `cryol-cli migrate`. Provision the Cryol account and roles through operator tooling, then explicitly link the Keycloak user's immutable ID (the token's `sub`, available as the user ID in Keycloak) to that account:

```sh
cryol-cli link-oidc admin https://keycloak.example/realms/cryol KEYCLOAK_USER_ID
```

The command requires database access and an existing active Cryol user. Existing links cannot be overwritten by this command. Accounts are never automatically linked by email, username, or realm role. An unlinked or disabled account cannot sign in. Administrator bootstrap and recovery tooling remain available to operators, but local passwords cannot be used for web sign-in while SSO is configured.

**Sign out** revokes the Cryol session. The Keycloak SSO session remains active, so returning through Keycloak can sign in without another password prompt. To end that shared session, sign out in Keycloak or close the browser session. Keycloak global logout and back-channel session revocation are not implemented; Cryol sessions otherwise expire after eight hours.

For a deployment beyond this laptop, use Keycloak's production configuration, HTTPS, and a production database rather than `start-dev` and H2. See the [official Keycloak setup guide](https://www.keycloak.org/getting-started/getting-started-zip).

## Verification

Run `go test ./...` and `go vet ./...` from `apps/server`, plus the frontend build, lint, and tests. OIDC callback tests reject missing or mismatched state, expired state, replay, cancelled login, bad nonce, wrong audience/issuer, expired tokens, and invalid signatures. Set `CRYOL_OIDC_TEST_DATABASE_URL` to a disposable empty database to test explicit account mapping, existing-link protection, session rotation, and account deactivation.
