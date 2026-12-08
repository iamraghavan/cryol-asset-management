# Cryol capability coverage

This release adds schema versions 6 and 7. Existing installations must back up and
verify their database before migrating, then restart the backend and rebuild the
frontend. The Windows setup launcher already backs up an existing Cryol schema.

## Requirements and delivered workflows

| Requirement | Implementation and operational boundary |
| --- | --- |
| Automatic hardware inventory | Windows, Linux and macOS agents collect hardware snapshots. Availability depends on OS access and collector support; unknown values are retained as unknown. |
| Automatic installed software inventory | Windows machine-wide uninstall entries and Linux dpkg/rpm packages. A failed collector never erases the last complete inventory. macOS installed-software collection, per-user Windows applications and mobile agents remain outside current collector coverage. |
| Endpoint agent management | Enrollment, agent status, version, last seen, inventory history, asset linking, and revocation under Endpoint agents. |
| Device and network information | Hostname, operating system, CPU, memory, firmware, supported fixed volumes, network interfaces and addresses appear in endpoint detail and the hardware report. |
| Hardware component tracking | Stored snapshots retain supported component attributes. The Inventory changes report compares CPU, memory, firmware, volume capacity and network attributes between scans. Independent procurement/serial-number records for each DIMM, peripheral or physical disk are not supplied by current collectors. |
| Software license management | Entitlements, vendor/reference, seat capacity, expiry dates and employee allocations. Expired licenses cannot receive new allocations; capacity changes and concurrent allocation are guarded by database transactions. Installed software does not by itself prove license compliance; vendor reconciliation remains a manual business process. |
| Manual asset management | Create, edit, search, classify, export, archive and restore records with revisions and audit history. |
| Employee and department management | Department directory, employee identity/contact, department membership and active status. Return assets and release allocated seats before offboarding an employee. |
| Asset assignment and ownership | One current employee owner per asset, recorded handovers and returns, and retained assignment history. Ownership workflows require asset and people permissions. |
| Asset lifecycle management | Available, in use, maintenance, retired and disposed states. Assignment/return control in-use ownership; retirement closes an assignment; disposal is final and requires archive permission. Changes require a reason and create lifecycle history. Archiving an assigned asset is rejected. |
| Hardware and software reports | Permission-controlled hardware, installed software and change reports with search, pagination and CSV export of the displayed page. |
| Role-based access control | System administrator, inventory operator and read-only auditor roles. User access administration supports creation, activation and role changes, protects the last active administrator and revokes sessions on changes. CLI account recovery remains available. |
| Scheduled inventory synchronization | Agent run/service mode schedules scans and retries uploads. Console-generated packages use a five-minute interval; direct CLI defaults to 24 hours and accepts -interval of at least one minute. Scan jitter spreads load. |
| Hardware/software change detection | Changes are derived from stored scan history; reordered software entries and free disk space fluctuations do not create component changes. Software comparisons use complete software snapshots; unavailable collection is not interpreted as removal. Changes are observations between scans, not a record of every event while a device was offline. |
| Agent deployment and maintenance | Console downloads, Windows service installer, startup/recovery, version/status inspection and revocation. HTTPS and a matching/trusted certificate are required for different computers. Automatic remote software distribution and fleet auto-updates are not implemented. |
| Local installation and offline operation | PostgreSQL and compiled server/frontend run locally without cloud services or a CDN. Browser tests block external runtime requests. Agents retain a pending snapshot and retry after reconnection. Initial source installation and downloading prerequisites require internet; prepare dependencies and deployment files beforehand for an offline environment. |

## Dashboard and classification

The dashboard combines registry counts, endpoint online/offline/revoked counts,
operating system distribution, unclassified assets, missing serial numbers,
unlinked endpoints, stale inventory and unused enrollment tokens. People and
entitlement summaries add active employees, departments, ownership coverage,
allocated seats, expired entitlements and renewals due within 30 days.

Assets accept up to twelve normalized tags of at most 32 characters each.
Examples: department:finance, site:chennai, critical. Spaces normalize to hyphens;
labels are lowercase and deduplicated. Tags are searchable and filterable in the
registry. Linked endpoints inherit the asset's classification; the dashboard's
tag cards link to filtered asset and endpoint lists. Multi-tag totals are not
additive. Top dashboard tags count unarchived assets and non-revoked linked agents.

Active assets means unarchived registry records; use the lifecycle column and
assignment workflows to distinguish deployed, available, maintenance and retired
equipment. Purchased seat totals include recorded expired entitlements; the
expiry indicators identify renewals that need review.

## Enrollment policy

Administration > Organization settings includes Agent enrollment policy.
The default token lifetime is five hours. Administrators can set an integer
between one and 168 hours. New tokens read the persisted database policy at issue
time, and already-issued tokens keep their expiry. Tokens are still single-use
and revocable. Token lifetime is separate from application session lifetime.

## Roles

| Role | Scope |
| --- | --- |
| System administrator | All current modules, organization/policy settings and user access administration. |
| Inventory operator | Asset registration/editing/assignment, enrollment, inventory, reporting, and directory/license read access. No people/license/account or organization-policy administration. |
| Inventory auditor | Read-only inventory, directory, entitlement, reporting and organization settings. No enrollment or modification. |

These are organization-wide roles. Branch- or department-specific row scopes,
custom role editing, approval chains and identity-provider federation are not
implemented. Authorization is enforced on the server as well as through UI controls.

## Validation

- PostgreSQL integration: normalized tags, legacy updates that preserve tags,
  dynamic token lifetimes, ownership, returns, lifecycle rules, employee
  offboarding, license capacity, account roles and session revocation.
- Inventory integration: real posted snapshots, hardware/software reports,
  change detection, and exclusion of free-space-only changes.
- Browser journeys at 320/390/768/1440 pixels for dashboard/settings; business
  forms at phone/desktop widths, CSV exports, lifecycle editing, tag editing and
  read-only controls. External requests are blocked during business journeys.
- Existing Go vet/tests/builds, frontend lint/tests/build, Docker readiness and
  Windows packaging remain part of CI.

These checks do not replace native testing of collectors, service installation,
UAC, OS permissions, certificate trust or a fresh laptop installation.
