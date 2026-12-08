# Implementation status

Current schema: 12. Existing single-organization records are preserved in the default organization.
This file describes implemented behavior and verification; it does not claim production certification
or successful installation on an untested customer laptop.

| Area | Delivered |
| --- | --- |
| Console | Responsive dashboard and drawers, TanStack inventory/maintenance tables, role-aware navigation, tag classification, endpoint counts and ECharts analytics |
| Endpoint inventory | Authenticated enrollment, hardware/device/network snapshots, Windows/Linux installed-software collection, heartbeat, scheduled scans, retry-safe uploads, revocation, linking and scan history |
| Asset register | Identity, serial/model/manufacturer, tags, purchase date, revision checks, archive/restore, logical hierarchy, location, responsible technician, specifications, acquisition cost, currency and warranty |
| People and ownership | Departments, employees/contractors, asset assignments/returns, lifecycle states, qualification/certificate references and expiry checks |
| Software management | Purchased entitlements, seat capacity, employee allocations/releases, expiry and renewal indicators |
| Reports | Hardware/software reports, snapshot-based change detection, paginated access and CSV exports; maintenance counts, elapsed repair duration and spend grouped by currency |
| Work orders | Planned/unplanned/reactive/corrective work, priority, qualified technician assignment, guarded status transitions, revisions, labor hours, costs, completion evidence and status history |
| Spares | Critical-part catalog, stock per storeroom, reorder thresholds, receipts/issues/transfers, negative-balance prevention and idempotent movement ledger |
| Maintenance | Interval plans, recent authenticated condition readings, threshold/cooldown checks, durable events, automatic work-order creation, in-app low-stock notifications and failed-job retry |
| Access | Local password sessions, generic OIDC with PKCE/nonce/one-time state and explicit subject links, account administration/recovery, scoped inventory/maintenance/stock/sensor roles |
| Organizations | Shared database with FORCE RLS, composite foreign keys, fixed-context pools, organization-specific cookies/agent bundles, isolated query-client lifetime, cache and BullMQ queues |
| Caching and jobs | Optional Go Redis aggregate cache with database authorization on every hit; PostgreSQL outbox, BullMQ retries/idempotency, lost-job reconciliation and worker readiness |
| Deployment | Native Windows setup launcher/agent packaging, Docker Compose, CLI migration/bootstrap/restore, built frontend serving and local/offline runtime after dependencies are prepared |

## Verification

The organization-platform change passed hosted CI with disposable PostgreSQL 17 and Redis:
- Go formatting, vet, unit/integration tests and Linux/Windows cross-builds.
- Upgrade from schema 7 preserving installation identity, asset fields, audit references and numbering.
- Non-superuser tenant tests covering missing context, sessions, enrollment tokens, writes, composite foreign keys, rollback and concurrent pool use.
- OIDC issuer/audience/signature/expiry/nonce verification, PKCE, linked-account enforcement, replay rejection and disabled accounts.
- Redis authorization/isolation, mutation invalidation and unavailable-cache fallback.
- Qualification expiry, work-order transitions/progress evidence, stock idempotency/transfers/balances, low-stock episodes, schedules, condition cooldowns and currency-separated aggregates.
- BullMQ processing/replay, reconciliation after a lost job and rejection of another organization's event.
- Frontend lint, unit tests and build; Chromium responsive dashboard/settings/maintenance workflows and organization switching.
- Docker startup with actual worker readiness, and Windows setup packaging/database integration checks.

Local terminal access was unavailable during this change. The current developer laptop was not migrated
or started by this implementation work. Hosted checks do not replace customer-device acceptance.

## Operational boundaries and remaining scope

- Generic OIDC is implemented; each deployment still needs its issuer/client/callback configuration,
  approved subject links, trusted certificates and provider MFA policy.
- Organizations are operator-provisioned through the CLI/private registry; there is no self-service
  tenant creation, per-department row scope or custom-role editor. Use direct PostgreSQL or session-mode
  connection pooling; transaction-mode proxies are unsupported by organization-pinned connections.
- Inventory collectors report what their platform exposes. See the endpoint operations guide for
  platform coverage. Native Windows installation/reboot/collector acceptance remains necessary on the
  target device; cross-builds and packaging do not prove every hardware model or OS distribution.
- Network inventory covers endpoint interfaces. Network discovery through Nmap/SNMP is not implemented.
- Software entitlements and allocations are recorded; automated vendor-license compliance decisions,
  a normalized cross-vendor software catalog and automatic purchase reconciliation remain separate work.
- Maintenance supports authenticated API ingestion, not a bundled connector for every sensor vendor.
  Sensor accounts are scoped to readings only. Qualification references require managerial verification.
- Stock uses whole units. Financial fields use two decimal places and explicit currencies; there is
  no depreciation, tax, payroll, currency conversion or full procurement/accounting ledger.
- History drawers show the latest 50 work-order transitions; PostgreSQL retains all recorded events.
  Notifications are in-app, not automatic email/SMS delivery.
- Attachments, centrally pushed scan commands, universal Linux packaging, production-scale benchmarks
  and fully disconnected first-time dependency installation remain outside this increment.
- Core local inventory can run without Redis or an IdP. Automatic maintenance dispatch requires Redis
  and the Node worker. Stage binaries, node_modules and web assets before disconnected operation.
- No ISO/IEC 27001 certificate, SOC report, formal audit opinion or production SLA is claimed.

See [organization platform](organization-platform.md), [maintenance operations](../operations/maintenance.md),
[endpoint operations](../operations/endpoint-agents.md) and [control readiness](../security/control-readiness.md).
