-- +goose Up
CREATE TABLE department (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 name text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
 code text NOT NULL UNIQUE CHECK (length(code) BETWEEN 1 AND 32)
);
CREATE TABLE employee (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 employee_number text NOT NULL UNIQUE CHECK (length(employee_number) BETWEEN 1 AND 64),
 name text NOT NULL CHECK (length(name) BETWEEN 1 AND 160),
 email text NOT NULL DEFAULT '' CHECK (length(email)<=254),
 department_id uuid REFERENCES department,
 active boolean NOT NULL DEFAULT true
);
ALTER TABLE asset ADD COLUMN lifecycle_state text NOT NULL DEFAULT 'available'
 CHECK (lifecycle_state IN ('available','in_use','maintenance','retired','disposed'));
CREATE TABLE asset_assignment (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 asset_id uuid NOT NULL REFERENCES asset,
 employee_id uuid NOT NULL REFERENCES employee,
 assigned_at timestamptz NOT NULL DEFAULT now(),
 returned_at timestamptz,
 notes text NOT NULL DEFAULT '' CHECK (length(notes)<=1000)
);
CREATE UNIQUE INDEX asset_one_active_assignment ON asset_assignment(asset_id) WHERE returned_at IS NULL;
CREATE TABLE asset_lifecycle_event (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 asset_id uuid NOT NULL REFERENCES asset,
 actor_id uuid NOT NULL REFERENCES app_user,
 previous_state text NOT NULL,
 state text NOT NULL,
 reason text NOT NULL,
 occurred_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE software_license (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 product text NOT NULL CHECK (length(product) BETWEEN 1 AND 200),
 vendor text NOT NULL DEFAULT '' CHECK (length(vendor)<=120),
 entitlement_reference text NOT NULL DEFAULT '' CHECK (length(entitlement_reference)<=200),
 seats integer NOT NULL CHECK (seats BETWEEN 1 AND 1000000),
 expires_on date,
 notes text NOT NULL DEFAULT '' CHECK (length(notes)<=2000)
);
CREATE TABLE license_allocation (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 license_id uuid NOT NULL REFERENCES software_license,
 employee_id uuid NOT NULL REFERENCES employee,
 assigned_at timestamptz NOT NULL DEFAULT now(),
 released_at timestamptz
);
CREATE UNIQUE INDEX license_one_active_employee ON license_allocation(license_id,employee_id) WHERE released_at IS NULL;
INSERT INTO app_permission VALUES
 ('people.read'),('people.manage'),('licenses.read'),('licenses.manage'),('reports.read'),('accounts.manage');
INSERT INTO role_permission SELECT 'system-administrator',code FROM app_permission
 WHERE code IN ('people.read','people.manage','licenses.read','licenses.manage','reports.read','accounts.manage');
INSERT INTO app_role VALUES ('inventory-operator'),('inventory-auditor');
INSERT INTO role_permission SELECT 'inventory-operator',code FROM app_permission WHERE code IN
 ('assets.read','assets.create','assets.update','agents.read','agents.enroll','devices.manage','hardware.read','software.read','people.read','licenses.read','reports.read');
INSERT INTO role_permission SELECT 'inventory-auditor',code FROM app_permission WHERE code IN
 ('assets.read','agents.read','hardware.read','software.read','people.read','licenses.read','reports.read','settings.read');

-- +goose Down
DELETE FROM role_permission WHERE role_code IN ('inventory-operator','inventory-auditor')
 OR permission_code IN ('people.read','people.manage','licenses.read','licenses.manage','reports.read','accounts.manage');
DELETE FROM user_role WHERE role_code IN ('inventory-operator','inventory-auditor');
DELETE FROM app_role WHERE code IN ('inventory-operator','inventory-auditor');
DELETE FROM app_permission WHERE code IN ('people.read','people.manage','licenses.read','licenses.manage','reports.read','accounts.manage');
DROP TABLE license_allocation, software_license, asset_lifecycle_event, asset_assignment, employee, department;
ALTER TABLE asset DROP COLUMN lifecycle_state;
