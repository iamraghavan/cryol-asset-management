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

## Remaining implementation

- Tenant selector with separate QueryClient lifetime, Zustand for UI preference state only.
- Generic OIDC with PKCE, nonce, single-use state and explicitly provisioned issuer/subject bindings.
- Redis optional aggregate caching, PostgreSQL durable outbox and tenant-bound BullMQ worker.
- ECharts analytics and sqlc-generated maintenance query functions.
- Work orders, skills/certifications, storerooms/spares/stock ledger, logical asset hierarchy,
  financial/warranty fields, condition assessment and maintenance schedules.
- Tenant-specific browser, cache and queue tests as those components land.

Do not expose additional organizations through an existing browser build until the tenant selector ships.
No ISO/IEC 27001 certification or SOC report is claimed. Software controls support an organization's
security program; governance, risk assessment, operating evidence and independent assessment remain necessary.
