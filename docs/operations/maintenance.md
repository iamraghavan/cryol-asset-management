# Maintenance and stock operations

Schema 12 adds organization-scoped locations/storerooms, asset hierarchy and financial/warranty
details, technician qualifications, work orders, spare parts, stock balances and an immutable API ledger.
Stock quantities are whole units. Record a receipt, issue or transfer; do not edit a balance.
Each movement requires a client-generated UUID; identical retries are idempotent, conflicting retries fail.
Transfers conserve quantity and cannot change part identity. Negative stock is rejected.
Low-stock notifications are generated once per low-stock episode, rearmed after replenishment.
Initial empty stock at/below its reorder level is an episode.

Work orders support planned/unplanned/reactive/corrective types, priorities, technician assignments,
open/assigned/in_progress/on_hold/completed/cancelled states, optimistic revisions and completion notes.
An assigned technician must be active and hold the required unexpired qualification.
Completed/cancelled orders are retained unchanged. Status progress events retain actor, timestamp and completion evidence; a read-only history drawer is available even for closed orders. Complete or cancel open work before retiring an asset;
reassign active work before offboarding a technician. Retirement/disposal/archive disables maintenance plans; reactivation requires an administrator to re-enable appropriate plans.
Manual actual cost excludes spare-part issues; analytics include ledger issues separately and group currencies.
Repair elapsed hours include time on hold; they are elapsed duration, not technician effort.

Plans have an interval and optional metric/threshold/direction/unit. The interval is also the condition
alert cooldown. Readings require an authenticated maintenance manager or scoped condition-integration account, a UUID, a finite value,
matching unit and timestamp within the last 24 hours (up to five minutes of clock skew).
Sensor integrations must authenticate through an approved application integration; there is no public
anonymous sensor intake. Threshold crossings enqueue corrective work. Interval checks enqueue planned work.
Missed periodic intervals are coalesced into one order; next due is calculated from processing time.

## Worker and Redis

Go API writes events transactionally to PostgreSQL. Redis is optional for core inventory API availability.
To dispatch maintenance automatically, configure CRYOL_DATABASE_URL and CRYOL_REDIS_URL and run:
corepack pnpm --filter @cryol/worker start

The worker reads the same CRYOL_ORGANIZATIONS_FILE registry as the server. Each organization has a
fixed PostgreSQL pool and separate BullMQ queue prefix. Redis job data contains only an outbox UUID;
the worker reloads authoritative action details from PostgreSQL under RLS.
Jobs retry five times with exponential backoff. PostgreSQL processing is idempotent.
Pending events survive Redis downtime. Queued events older than 60 seconds are reconciled if Redis lost
their job. Completed Redis jobs retain 24 hours/10,000 jobs; failures retain seven days/10,000 jobs.
PostgreSQL event/audit/ledger history is not deleted by Redis retention.

Docker Compose includes authenticated private Redis with append-only persistence/noeviction and a worker.
Set CRYOL_REDIS_PASSWORD to a random hexadecimal secret in .env; do not publish Redis ports.
Native installations can use local Redis or a private Redis service; the worker requires Node.js.
No internet access is required at runtime after binaries, node_modules and assets are staged.
Initial dependency installation and SSO provider communication require their respective connections.

Use separate database migration and runtime credentials in production. The bundled Docker development
role owns the application schema but is not a superuser; FORCE RLS applies, although an owner can alter
policies. Runtime/service roles should only have required table, sequence and function privileges.

A reviewed [runtime role template](runtime-role.sql) is supplied for production privilege separation.

## Business roles and sensor integration

Maintenance manager can maintain work, qualifications, locations, plans and stock without account/settings
administration. Stock controller can manage parts, balances and movements while maintenance workflows
remain read-only. Condition integration has only conditions.write and cannot list assets, employees,
plans, jobs or maintenance records.

For a sensor connector, provision a condition-integration account with a unique long password and provide
only its organization slug and approved plan UUIDs. Authenticate POST /api/v1/auth/login using
X-Cryol-Organization and a standard HTTP cookie jar, then POST measurements to
/api/v1/maintenance/plans/PLAN_UUID/readings with the same organization header and session cookie.
Each reading body contains idempotencyKey (UUID), value (number, explicitly required), unit, observedAt
(RFC3339 timestamp). Sessions last eight hours; renew authentication through the login endpoint.
Use HTTPS outside loopback and store integration credentials privately. Do not use an administrator
account for a sensor connector. Disabling the integration account revokes access immediately.

The worker exposes a loopback-only readiness endpoint at http://127.0.0.1:9090/health
(configurable CRYOL_WORKER_HEALTH_PORT). Readiness requires recent successful dispatch polling,
a ready Redis connection and a running consumer for every configured organization.
Docker waits for this check; Go API readiness remains independent of optional Redis/worker availability.
