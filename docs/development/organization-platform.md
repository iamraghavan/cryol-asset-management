# Organization platform implementation

Decisions: shared PostgreSQL with enforced row-level security; generic OpenID Connect first.
Existing React/Vite, TanStack Table/Query, Radix, Zod, chi, pgx, sqlc and Goose remain the baseline.

## Delivered in this increment

Migration 8 preserves existing rows in the default organization using the installation UUID.
Private tables use ENABLE and FORCE ROW LEVEL SECURITY. Composite foreign keys include the organization.
Each organization has a separate fixed-context connection pool, cookie and API handler.
The server rejects SUPERUSER, BYPASSRLS, CREATEDB and CREATEROLE runtime roles.
The CLI can provision an organization; endpoint agent ZIP launchers carry its slug.
A separate PostgreSQL integration suite runs as a non-superuser and tests sessions, tokens, writes,
foreign keys, concurrency and missing context.

## Operator setup

Back up and verify the existing database before migrations. Run cryol-cli migrate with a migration role.
The runtime login must not bypass RLS. Use a separate restricted runtime role in production and grant
only required table/sequence privileges; do not grant schema creation or ownership to that role.
A table owner can still change policies despite FORCE RLS; use separate migration credentials.
Docker fresh installations now use a dedicated non-superuser application owner.
Existing Docker volumes need an administrator to provision a restricted role before startup; do not delete
existing volumes. Change CRYOL_DATABASE_URL to that role after granting the appropriate privileges.

Provision: cryol-cli organization-create SLUG "Organization name" ADMIN_USERNAME.
The password prompt requires at least 15 characters. Keep the printed organization UUID.
Set CRYOL_ORGANIZATIONS_FILE to a private JSON file with additional organizations:
[{"id":"UUID_FROM_CLI","slug":"example","name":"Example"}]
The default organization is automatic. Restart the server after changing the registry.
At most 15 additional organizations are supported (four database connections per additional pool).
Use X-Cryol-Organization: example on API and agent requests; omitted selects default.
Unknown slugs fail closed. Selecting a slug never grants access: a local account/session in that
organization is required. CRYOL_ORGANIZATION_ID scopes CLI bootstrap/recovery to another organization.
The organization catalog contains only configured public names/slugs, never records or credentials.

The legacy Windows NSIS installer is for the default organization. Use a downloaded organization-specific
ZIP launcher for additional organizations. An existing endpoint state directory cannot silently change
its origin or organization. Existing agents without a slug continue in default.

## Maintenance platform

Schema 11 and the Maintenance workspace add work orders, qualification expiry checks, storerooms,
stock movements, asset hierarchy/financial/warranty/specification records, plans and condition readings.
PostgreSQL durable outbox events are processed by organization-bound Redis/BullMQ queues with
idempotency, retries and lost-job reconciliation. The dashboard uses a sqlc-generated aggregate query.
See docs/operations/maintenance.md for operation and scope limits.

Automated checks cover tenant switching, responsive maintenance forms, inventory and qualification
rules, OIDC verification/replay, cache isolation/fallback, and background job tenant boundaries.
Provider-specific SSO credentials and trusted certificates still require operator configuration.

The browser selector now reloads the document to create a fresh QueryClient on organization changes.
Zustand contains only organization/sidebar preferences. ECharts provides endpoint platform analytics.
Set CRYOL_REDIS_URL for optional 30-second aggregate caching. Core APIs continue if Redis is unavailable.
Cache keys include the installation, organization, user, current permissions and mutation revision;
each cache hit still validates the PostgreSQL session and permissions.

## Generic OpenID Connect

Set CRYOL_OIDC_FILE to a private JSON object keyed by configured organization slug:
{"default":{"issuer":"https://idp.example.com","clientId":"cryol","clientSecretEnvironment":"CRYOL_OIDC_SECRET","origin":"https://cryol.example.com"}}
Set the referenced secret environment variable. For a public PKCE client omit clientSecretEnvironment.
Register the exact redirect URI:
https://cryol.example.com/api/v1/auth/oidc/callback?organization=default
Use the appropriate organization slug for each connection. Provider discovery is lazy so an IdP outage
does not prevent local authentication or offline inventory operation.
Each user must first have a local Cryol account. In User access, edit the account and save its provider
subject identifier. No account is created by matching an email address. Linking/unlinking revokes that
account's sessions. Existing local credentials and administrative recovery remain available.
SSO uses authorization code, S256 PKCE, nonce, browser-bound one-time state expiring after 10 minutes,
and issuer/audience/signature/expiry verification through coreos/go-oidc. Configure MFA at the provider.
Provider and app origins require HTTPS except a loopback-only development configuration.
No ISO/IEC 27001 certification or SOC report is claimed. Software controls support an organization's
security program; governance, risk assessment, operating evidence and independent assessment remain necessary.
