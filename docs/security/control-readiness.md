# Security control readiness

This is an implementation/evidence register, not a certificate, attestation, audit opinion or claim of
ISO/IEC 27001 or SOC compliance. Certification and assurance require an organization's defined scope,
operating processes and independent assessment. SOC 1 concerns financial-reporting controls; SOC 2
addresses trust services criteria. Product features alone do not establish either report.

| Control area | Implemented support / evidence | Operator responsibility and limitations |
| --- | --- | --- |
| Identity and access | Tenant-bound sessions, scoped inventory, maintenance, stock and sensor-integration roles, OIDC issuer/subject provisioning, session revocation, last-administrator guard; identity and organization integration tests | Approve access, perform periodic reviews and joiner/mover/leaver processes; configure IdP MFA and retain approvals |
| Organization segregation | FORCE RLS, composite foreign keys, organization-pinned pools, isolated cookies/cache/queues; non-superuser integration and browser tests | Separate runtime and migration roles; restrict direct SQL and registry/secret access; table owners can alter policies |
| Asset accountability | Asset register, ownership, lifecycle, employee/contractor records, financial/warranty/hierarchy fields, hardware/software change reports | Maintain completeness, reconciliation, physical checks, disposal evidence and business ownership |
| Change control | Git history, CI Go/vet/tests/builds, Playwright and Windows packaging checks, Goose migrations | Review/approve changes, verify backups before migration, operate rollback and release procedures |
| Auditability | Actor events, stock ledger, work-order history through audited mutations, durable PostgreSQL outbox | Export to protected external audit storage, set retention, review events and monitor tampering; app DB owner is not tamper-proof |
| Transport and secrets | Non-loopback HTTP rejected, agent certificate validation, private environment files, hashed sessions/enrollment credentials, Redis authentication in Compose | Manage trusted certificates, rotation, secret store, host ACLs and encryption at rest; protect backups and storage volumes |
| Availability | Bounded pools/timeouts, durable outbox, retries/idempotency, Redis fallback, local runtime assets | Test restore/recovery and offline operation; define RPO/RTO, capacity and monitoring; prepare dependencies before disconnected deployment |
| Maintenance and competence | Qualified technician assignments, certification expiry checks, stock thresholds, planned/condition work | Validate qualification references, approve safety procedures, inspect sensors and confirm completion evidence |
| Incident response | Session/agent revocation, account recovery, audit evidence | Own response procedures, escalation, exercises and notification obligations |
| Privacy and suppliers | Organization-scoped employee/device records and configured IdP integration | Determine lawful collection, retention, employee notices, processor agreements and supplier risk reviews |

Keep real assessments, evidence exports, credentials and backups outside Git.
Primary references:
- https://www.iso.org/standard/27001
- https://www.aicpa-cima.com/resources/landing/system-and-organization-controls-soc-suite-of-services
- https://www.postgresql.org/docs/current/ddl-rowsecurity.html

An assessor must determine applicability and map evidence to the organization's selected controls and
statement of applicability. This document deliberately does not assert that every ISO Annex A control
or SOC criterion is implemented or satisfied.
