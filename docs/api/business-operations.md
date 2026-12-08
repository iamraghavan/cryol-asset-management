# Business operations APIs

All routes are beneath /api/v1, require an authenticated session, and enforce
permissions on the server. Mutations require application/json and same-origin
protection. SQL parameters are bound; resource names select fixed server queries.

## Directories and entitlements

GET /operations/{resource}?q=TEXT&page=1 returns items and hasNext, with up to 50
records per page. POST creates a record. PUT /operations/{resource}/{id} replaces
its editable fields. Use complete editable fields for PUT.

| Resource | Editable JSON fields | Permissions |
| --- | --- | --- |
| departments | name, code | people.read / people.manage |
| employees | name, code (employee number), email, departmentId (optional), active | people.read / people.manage |
| licenses | product, vendor, reference, seats, expiresOn (YYYY-MM-DD or empty), notes | licenses.read / licenses.manage |
| assignments | POST: assetId, employeeId, notes. PUT: empty object records return. | assets.read / assets.update, plus people.read |
| allocations | POST: licenseId, employeeId. PUT: empty object releases seat. | licenses.read / licenses.manage, plus people.read |

Writes return status and id. Duplicate references, invalid relationships, exhausted
seats, expired entitlements and ownership conflicts return 409. Employee
deactivation is rejected while assets or license seats remain allocated. Changes
are audited. Foreign keys and historical records are retained.

Seat allocation and entitlement changes lock the license row. Ownership writes
lock the asset row and enforce one active assignment per asset. Employee
deactivation serializes against assignments and allocations.

GET /operations/summary returns only modules permitted by the account:
employee/department counts, assignment counts, purchased and allocated seats,
expired licenses and renewals within 30 days.

## Asset lifecycle and ownership

GET /assets/{id} includes lifecycleState and, for people.read users, the active
ownership record. It is omitted when no current assignment exists or the caller
lacks directory read permission.

GET /assets/{id}/lifecycle returns up to 50 most recent lifecycle events.
POST /assets/{id}/lifecycle accepts state and notes (a required reason).
Both use asset read/update permissions respectively. Disposal additionally requires assets.archive.

Allowed manual transitions:
- available -> maintenance or retired
- in_use -> maintenance or retired
- maintenance -> available, in_use or retired, consistent with current assignment
- retired -> available or disposed

Assignment and return control available/in_use changes. Retirement closes a
current assignment. Disposed is terminal. Every recorded transition retains actor,
reason and timestamp; assignment records retain ownership history.

## Reports

GET /reports/hardware, /reports/software or /reports/changes accepts q and page.
reports.read is required together with hardware.read or software.read as
appropriate; changes requires both inventory permissions.

Hardware uses the latest scan per endpoint. Software uses its latest complete
software scan. Changes compare successive hardware observations and successive
complete software observations. Software entry ordering and free-space-only
changes are normalized away. The UI exports the displayed page as CSV, with
spreadsheet formula prefixes escaped.

## User access

GET /administration/accounts?q=TEXT&page=1 lists accounts and roles.
POST accepts username, password and role. Passwords require at least 15 characters
and at most 1024 UTF-8 bytes. PUT /administration/accounts/{id} requires role and
active and revokes that account's existing sessions.

All account routes require accounts.manage. Supported roles are
system-administrator, inventory-operator and inventory-auditor. Changes that would
remove the last active administrator are rejected. No password is returned in
account responses. CLI recover-admin remains the operator recovery path.

## Tags and enrollment policy

Assets accept tags as an array of up to 12 normalized labels. Omitting tags during
an update preserves the existing classification; an explicit empty array clears
it. GET /assets and GET /agents accept a tag filter. Agents additionally accept
status=online|offline|revoked.

GET /administration/enrollment-policy requires settings.read or agents.enroll.
PUT requires settings.manage and enrollmentTokenHours between 1 and 168.
The default is 5. Existing issued tokens retain their expiration.

Tag-filtered endpoint lists follow dashboard classification: the linked asset must
be unarchived, and revoked agents are excluded unless status=revoked is selected.
