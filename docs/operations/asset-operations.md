# Asset operations

Open Cryol at <http://127.0.0.1:8080>. Device management is consolidated under **Endpoint agents**. Open an endpoint to see its devices, alerts, and connection history; **All peripherals** opens a cross-endpoint view. Keycloak remains the only sign-in method in this configured installation.

## Classification and bulk updates

The generated asset number is the unique asset tag. Assets can also have up to 32 classification labels, such as `type:laptop`, `department:finance`, `location:chennai`, or `critical`. Labels are lowercase, deduplicated, sorted, and limited to 48 ASCII characters. Letters, digits, dots, underscores, colons, slashes, and hyphens are supported; the first character must be a letter or digit.

Choose a category and value in the classification dropdown. Type, Department, Location, Environment, Priority, and General labels include starter options. **New tag** creates another reusable value; **Add a category** creates a custom namespace such as Cost center or Project. Display names and stable tag keys are stored in a shared database catalog. Existing manually entered tags are also available as options. Manual comma-separated entry remains available.

The registry supports exact filtering, tag search, and CSV export. The classification catalog switches between assets, endpoints, and user peripherals. Linked asset tags flow to the endpoint and its devices; inherited labels have a distinct appearance and cannot be overwritten from the child. Endpoint and peripheral records can have their own additional labels, protected by record revisions. Asset details link back to endpoint monitoring.

Select registry rows to add/remove tags together. Bulk updates handle up to 100 assets atomically, validate every revision, reject archived records, and write audit events. A conflict rolls back the batch. Taxonomy creation requires asset creation/update, endpoint management, or peripheral management permission. Category/option keys are unique; creating another label does not silently rename existing classifications.

## Checkout and return

Open an asset's details and choose **Check out asset**. Record assignee, department, location, optional due date, condition, and notes. Assignees are named custodians and need no Cryol login. Due dates use UTC, as labeled in the interface.

- One active checkout is allowed per asset. Concurrent operations serialize on the asset row and increment its revision.
- Archived assets cannot be checked out. Checked-out assets must be returned before archiving.
- Conditions are `new`, `good`, `fair`, or `damaged`. Damage requires notes at checkout or return.
- Returns preserve original custody details and add return time, condition, notes, and operator. Duplicate returns are rejected.
- The assignment list supports search, active/overdue/returned filters, and pagination. Overdue status is calculated from the due date.
- `assignments.read` plus `assets.read` permit viewing; `assignments.manage` plus `assets.read` permit custody changes. The system administrator receives these permissions through migration 7.

Custody records and audit events commit together. Refresh after a revision conflict before retrying.

## Connected devices and alerts

Updated agents send full inventory periodically and check lightweight peripheral inventory every five seconds. Direct-run full inventory defaults to 15 minutes; downloaded setup launchers retain their existing five-minute interval. Set `-peripheral-interval 5s` to customize change detection (minimum two seconds).

The agent uses frequent polling, not OS event subscriptions. After upload, authenticated server-sent events notify open consoles of user-peripheral changes; the stream checks for committed events every two seconds. Five-second UI refresh remains as fallback. Collection/network delays apply, short attachments between checks can be missed, and offline endpoints cannot send immediate alerts.

| Platform | Native source | Coverage |
| --- | --- | --- |
| Windows | `Get-PnpDevice -PresentOnly`, backed by Plug and Play | Keyboard, mouse, HID, USB, Bluetooth, monitor, audio, camera, printer, storage, port, smart card classes |
| Linux | USB and input sysfs trees | USB nodes and input devices, including USB/Bluetooth input devices |
| macOS | I/O Registry `IOUSBHostDevice` and `IOHIDDevice` | USB and HID nodes, including OS-exposed Bluetooth input devices |

Rows represent OS device nodes. Composite devices can produce multiple rows, and internal controllers also appear. Presence is not a universal physical-link guarantee: Windows can retain paired Bluetooth/software device nodes. Devices not exposed by these sources are not reported. Native serials are stored when available; fallback port/path identities can change after moving a device or rebooting. No keystrokes, mouse activity, or peripheral contents are captured.

The normal view shows user peripherals grouped into collapsible categories. Keyboards, mice, and displays open by default; audio and other categories can be expanded when needed. OS controllers, generic HID interfaces, hubs, and internal storage are retained under **System devices & interfaces**. **All OS devices** exposes the complete inventory. System events remain in history but do not inflate normal peripheral counts or live notifications. A device explicitly tagged `critical`, `required`, or `priority:critical` remains visible even if its native category is otherwise a system component.

The first observation establishes a quiet baseline. Later first attachments are labeled **New device connected**, while returning devices are labeled **Reconnected**. Disconnections are separate events. Only the latest state incident stays open; an opposite transition automatically resolves the previous incident without deleting it. Tagging a user peripheral or its parent as `critical`, `required`, or `priority:critical` raises subsequent disconnections to critical severity.

Alerts can be reviewed individually or by selecting visible alerts, with an optional review note. Reviews are shared and audited, and retain operator and time. History stores endpoint/classification context at observation time, so reclassification does not rewrite earlier events. Filters support endpoint, device identity, category, tag, and reviewed/resolved state. Email, OS push notifications, and device blocking are outside this module.

Offline/revoked agents retain their last observations. Failed collectors do not disconnect every device. Observations older than ten minutes, unavailable collectors, and offline endpoints are clearly shown as unconfirmed last-known state.

Failed collectors report `unavailable`, preserving previous connection states. Older reports cannot rewind state, and repeated report IDs are idempotent. Agents persist pending observations privately and retry them in order. The queue holds 512 observations; a full queue stops with an explicit error rather than overwriting history. Restore connectivity and restart. Reports older than the latest successful observation retain report metadata but do not create retroactive transitions.

`peripherals.read` grants device/history access; `peripherals.manage` grants acknowledgement. Uploads use existing agent credentials, revocation, and HTTPS enforcement. This workspace permits local-agent HTTP only on loopback.

## Local operation and deployment

This laptop's authorized Windows agent runs from `.cryol-local/agent-downloads/cryol-agent.exe`. Private identity/queue files are in `.cryol-local/agent-state`; logs are `.cryol-local/agent-error.log`. Initial live verification reported 61 OS nodes, including keyboard and mouse entries. The `local-sso.ps1` start/stop workflow also manages this workspace agent once its identity exists.

Updated Windows x64, Linux x64/ARM64, and macOS Intel/Apple silicon downloads are available through **Endpoint agents → setup**. Other computers require a reachable HTTPS Cryol origin and their matching updated agent; the current loopback deployment serves this laptop. Downloading does not install agents elsewhere.

Backups before the asset operations, endpoint context, and dynamic classification migrations are in `.cryol-local/backups`. Existing users, assets, SSO links, and device histories remain intact. Schema 8 adds inheritance/context/review history; schema 9 adds reusable classification definitions and fills missing native categories in older event records from known device identities.

## Validation

Set `CRYOL_OPERATIONS_TEST_DATABASE_URL` to a disposable empty database and run Go tests for tag normalization/filtering, bulk rollback, concurrent checkout, overdue status, returns, archive restrictions, permissions, discovery, connection history, acknowledgements, retries, older reports, collector failures, and revoked agents. Parser fixtures exercise Linux sysfs and macOS plists on any host. Windows collection was tested live. Linux/macOS builds pass, but live device validation on those systems remains required before deployment.

Set `CRYOL_CONTEXT_TEST_DATABASE_URL` to another disposable database for shared taxonomy creation, inherited classifications, critical alerts, resolution, permissions, live stream delivery, and user/system separation tests. Browser tests cover dropdown selection, custom category/value creation, bulk asset updates, custody, new I/O attachment, disconnect/reconnect, multi-alert review, and desktop/mobile layouts. They use the existing `CRYOL_E2E_*` variables and a disposable local-password fixture; production/local Cryol remains Keycloak-only.

Native source references: [Microsoft Plug and Play](https://learn.microsoft.com/en-us/powershell/module/pnpdevice/get-pnpdevice), [Linux USB sysfs ABI](https://github.com/torvalds/linux/blob/master/Documentation/ABI/testing/sysfs-bus-usb), and [Apple IOHIDDevice](https://developer.apple.com/documentation/iokit/iohiddevice_h_user-space).
