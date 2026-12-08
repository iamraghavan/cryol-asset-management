-- +goose Up
-- Canonical organization lineage + preserved peripheral lineage.
ALTER TABLE asset DROP CONSTRAINT asset_tags_count;
ALTER TABLE asset ADD CONSTRAINT asset_tags_count CHECK(cardinality(tags)<=32);
ALTER TABLE asset_assignment ALTER COLUMN employee_id DROP NOT NULL;
-- +goose StatementBegin
DO $$ DECLARE c record; BEGIN
 FOR c IN SELECT conname FROM pg_constraint WHERE conrelid='asset_assignment'::regclass AND contype='c' AND pg_get_constraintdef(oid) LIKE '%length(notes)%' LOOP
 EXECUTE format('ALTER TABLE asset_assignment DROP CONSTRAINT %I',c.conname);
 END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE asset_assignment ADD CONSTRAINT assignment_notes_length CHECK(length(notes)<=2000);
ALTER TABLE asset_assignment ADD COLUMN assignee text NOT NULL DEFAULT '';
ALTER TABLE asset_assignment ADD COLUMN department text NOT NULL DEFAULT '';
ALTER TABLE asset_assignment ADD COLUMN location text NOT NULL DEFAULT '';
ALTER TABLE asset_assignment ADD COLUMN due_date date;
ALTER TABLE asset_assignment ADD COLUMN condition_out text NOT NULL DEFAULT 'good' CHECK(condition_out IN ('new','good','fair','damaged'));
ALTER TABLE asset_assignment ADD COLUMN checked_out_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE asset_assignment ADD COLUMN checked_out_by uuid;
ALTER TABLE asset_assignment ADD COLUMN returned_by uuid;
ALTER TABLE asset_assignment ADD COLUMN condition_in text CHECK(condition_in IN ('new','good','fair','damaged'));
ALTER TABLE asset_assignment ADD COLUMN return_notes text NOT NULL DEFAULT '' CHECK(length(return_notes)<=2000);
ALTER TABLE asset_assignment ADD CONSTRAINT assignment_has_custodian CHECK(employee_id IS NOT NULL OR length(assignee) BETWEEN 1 AND 200);
UPDATE asset_assignment a SET checked_out_at=assigned_at,assignee=e.name FROM employee e WHERE a.employee_id=e.id AND a.organization_id=e.organization_id;
ALTER TABLE endpoint_agent ADD COLUMN IF NOT EXISTS peripheral_observed_at timestamptz;
CREATE TABLE IF NOT EXISTS peripheral_report (
    agent_id uuid NOT NULL,
    run_id uuid NOT NULL,
    scanned_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    status text NOT NULL CHECK (status IN ('complete','unavailable')),
    digest bytea NOT NULL,
    PRIMARY KEY(agent_id,run_id)
);
CREATE INDEX IF NOT EXISTS peripheral_report_latest_idx ON peripheral_report(agent_id,scanned_at DESC);
CREATE TABLE IF NOT EXISTS peripheral_device (
    agent_id uuid NOT NULL,
    device_key text NOT NULL,
    name text NOT NULL,
    class text NOT NULL,
    transport text NOT NULL,
    manufacturer text NOT NULL,
    serial text NOT NULL,
    health text NOT NULL,
    connected boolean NOT NULL,
    first_seen timestamptz NOT NULL,
    last_seen timestamptz NOT NULL,
    changed_at timestamptz NOT NULL,
    PRIMARY KEY(agent_id,device_key)
);
CREATE TABLE IF NOT EXISTS peripheral_event (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    agent_id uuid NOT NULL,
    device_key text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('discovered','connected','disconnected')),
    observed_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    acknowledged_at timestamptz,
    acknowledged_by uuid
);
CREATE INDEX IF NOT EXISTS peripheral_event_recent_idx ON peripheral_event(received_at DESC,id DESC);
INSERT INTO app_permission VALUES ('assignments.read'),('assignments.manage'),('peripherals.read'),('peripherals.manage') ON CONFLICT DO NOTHING;
INSERT INTO role_permission SELECT 'system-administrator',code FROM app_permission WHERE code IN ('assignments.read','assignments.manage','peripherals.read','peripherals.manage') ON CONFLICT DO NOTHING;

ALTER TABLE inventory_device ADD COLUMN IF NOT EXISTS tags text[] NOT NULL DEFAULT '{}';
ALTER TABLE inventory_device ADD COLUMN IF NOT EXISTS revision integer NOT NULL DEFAULT 1;

CREATE INDEX IF NOT EXISTS inventory_device_tags_idx ON inventory_device USING gin(tags);
ALTER TABLE peripheral_device ADD COLUMN IF NOT EXISTS tags text[] NOT NULL DEFAULT '{}';
ALTER TABLE peripheral_device ADD COLUMN IF NOT EXISTS revision integer NOT NULL DEFAULT 1;

CREATE INDEX IF NOT EXISTS peripheral_device_tags_idx ON peripheral_device USING gin(tags);
ALTER TABLE peripheral_event ADD COLUMN IF NOT EXISTS is_new boolean NOT NULL DEFAULT false;
ALTER TABLE peripheral_event ADD COLUMN IF NOT EXISTS severity text NOT NULL DEFAULT 'info' CHECK(severity IN ('info','warning','critical'));
ALTER TABLE peripheral_event ADD COLUMN IF NOT EXISTS class text NOT NULL DEFAULT '';
ALTER TABLE peripheral_event ADD COLUMN IF NOT EXISTS transport text NOT NULL DEFAULT '';
ALTER TABLE peripheral_event ADD COLUMN IF NOT EXISTS context jsonb NOT NULL DEFAULT '{}';
ALTER TABLE peripheral_event ADD COLUMN IF NOT EXISTS resolved_at timestamptz;
ALTER TABLE peripheral_event ADD COLUMN IF NOT EXISTS acknowledgement_note text NOT NULL DEFAULT '' CHECK(char_length(acknowledgement_note)<=1000);
UPDATE peripheral_event SET severity='warning' WHERE kind='disconnected';
UPDATE peripheral_event e SET resolved_at=(SELECT min(n.observed_at) FROM peripheral_event n
 WHERE n.agent_id=e.agent_id AND n.device_key=e.device_key AND n.id>e.id AND n.kind<>e.kind AND n.kind<>'discovered')
 WHERE e.kind<>'discovered';
CREATE INDEX IF NOT EXISTS peripheral_event_endpoint_recent_idx ON peripheral_event(agent_id,received_at DESC,id DESC);
CREATE INDEX IF NOT EXISTS peripheral_event_endpoint_cursor_idx ON peripheral_event(agent_id,id DESC);
CREATE INDEX IF NOT EXISTS peripheral_open_alert_idx ON peripheral_event(agent_id,id DESC)
    WHERE kind<>'discovered' AND acknowledged_at IS NULL AND resolved_at IS NULL;

CREATE TABLE IF NOT EXISTS classification_category (
 code text PRIMARY KEY CHECK(code='' OR code ~ '^[a-z][a-z0-9._-]{0,23}$'),
 label text NOT NULL CHECK(char_length(label) BETWEEN 1 AND 64), sort_order integer NOT NULL DEFAULT 100,
 created_by uuid, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS classification_option (
 category_code text NOT NULL,
 value text NOT NULL CHECK(char_length(value) BETWEEN 1 AND 48), label text NOT NULL CHECK(char_length(label) BETWEEN 1 AND 100),
 created_by uuid, created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(category_code,value)
);
INSERT INTO classification_category(code,label,sort_order) VALUES
 ('type','Type',1),('department','Department',2),('location','Location',3),('environment','Environment',4),('priority','Priority',5),('','General labels',6) ON CONFLICT DO NOTHING;
INSERT INTO classification_option(category_code,value,label) VALUES
 ('type','laptop','Laptop'),('type','desktop','Desktop'),('type','workstation','Workstation'),('type','server','Server'),('type','tablet','Tablet'),('type','phone','Phone'),
 ('type','keyboard','Keyboard'),('type','mouse','Mouse'),('type','monitor','Monitor'),('type','printer','Printer'),('type','camera','Camera'),('type','external-storage','External storage'),
 ('department','it','IT'),('department','finance','Finance'),('department','hr','Human resources'),('department','operations','Operations'),('department','sales','Sales'),('department','support','Support'),
 ('location','head-office','Head office'),('location','remote','Remote'),('location','warehouse','Warehouse'),
 ('environment','production','Production'),('environment','staging','Staging'),('environment','development','Development'),
 ('priority','critical','Critical'),('priority','high','High'),('priority','normal','Normal'),('priority','low','Low'),('','critical','Critical'),('','required','Required') ON CONFLICT DO NOTHING;
UPDATE peripheral_event e SET class=p.class,transport=p.transport FROM peripheral_device p WHERE e.agent_id=p.agent_id AND e.device_key=p.device_key AND e.class='';

-- +goose StatementBegin
DO $$ DECLARE t text; BEGIN
 FOREACH t IN ARRAY ARRAY['peripheral_report','peripheral_device','peripheral_event','classification_category','classification_option'] LOOP
  EXECUTE format('ALTER TABLE %I ADD COLUMN organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization(id)',t);
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);
  EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
  EXECUTE format('CREATE POLICY organization_boundary ON %I USING(organization_id=cryol_organization_id()) WITH CHECK(organization_id=cryol_organization_id())',t);
 END LOOP;
 IF EXISTS(SELECT 1 FROM information_schema.columns WHERE table_name='asset' AND column_name='legacy_tags') THEN
  UPDATE asset SET tags=legacy_tags;
 END IF;
 IF to_regclass('legacy_asset_assignment') IS NOT NULL THEN
  INSERT INTO asset_assignment(id,organization_id,asset_id,assignee,department,location,due_date,condition_out,notes,assigned_at,checked_out_at,checked_out_by,returned_at,returned_by,condition_in,return_notes)
  SELECT id,cryol_organization_id(),asset_id,assignee,department,location,due_date,condition_out,notes,checked_out_at,checked_out_at,checked_out_by,returned_at,returned_by,condition_in,return_notes FROM legacy_asset_assignment;
  ALTER TABLE legacy_asset_assignment ADD COLUMN organization_id uuid NOT NULL DEFAULT cryol_organization_id();
  ALTER TABLE legacy_asset_assignment ENABLE ROW LEVEL SECURITY;
  ALTER TABLE legacy_asset_assignment FORCE ROW LEVEL SECURITY;
  CREATE POLICY organization_boundary ON legacy_asset_assignment USING(organization_id=cryol_organization_id()) WITH CHECK(organization_id=cryol_organization_id());
 END IF;
 IF to_regclass('legacy_oidc_identity') IS NOT NULL THEN
  INSERT INTO sso_identity(user_id,issuer,subject) SELECT user_id,issuer,subject FROM legacy_oidc_identity ON CONFLICT DO NOTHING;
  ALTER TABLE legacy_oidc_identity ADD COLUMN organization_id uuid NOT NULL DEFAULT cryol_organization_id();
  ALTER TABLE legacy_oidc_identity ENABLE ROW LEVEL SECURITY;
  ALTER TABLE legacy_oidc_identity FORCE ROW LEVEL SECURITY;
  CREATE POLICY organization_boundary ON legacy_oidc_identity USING(organization_id=cryol_organization_id()) WITH CHECK(organization_id=cryol_organization_id());
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE peripheral_report DROP CONSTRAINT peripheral_report_pkey;
ALTER TABLE peripheral_report ADD PRIMARY KEY(organization_id,agent_id,run_id);
ALTER TABLE peripheral_device DROP CONSTRAINT peripheral_device_pkey;
ALTER TABLE peripheral_device ADD PRIMARY KEY(organization_id,agent_id,device_key);
ALTER TABLE classification_category DROP CONSTRAINT classification_category_pkey;
ALTER TABLE classification_category ADD PRIMARY KEY(organization_id,code);
ALTER TABLE classification_option DROP CONSTRAINT classification_option_pkey;
ALTER TABLE classification_option ADD PRIMARY KEY(organization_id,category_code,value);
ALTER TABLE classification_option ADD FOREIGN KEY(organization_id,category_code) REFERENCES classification_category(organization_id,code);
ALTER TABLE classification_category ADD FOREIGN KEY(organization_id,created_by) REFERENCES app_user(organization_id,id);
ALTER TABLE classification_option ADD FOREIGN KEY(organization_id,created_by) REFERENCES app_user(organization_id,id);
ALTER TABLE peripheral_report ADD FOREIGN KEY(organization_id,agent_id) REFERENCES endpoint_agent(organization_id,id);
ALTER TABLE peripheral_device ADD FOREIGN KEY(organization_id,agent_id) REFERENCES endpoint_agent(organization_id,id);
ALTER TABLE peripheral_event ADD FOREIGN KEY(organization_id,agent_id) REFERENCES endpoint_agent(organization_id,id);
ALTER TABLE peripheral_event ADD FOREIGN KEY(organization_id,acknowledged_by) REFERENCES app_user(organization_id,id);
ALTER TABLE asset_assignment ADD FOREIGN KEY(organization_id,checked_out_by) REFERENCES app_user(organization_id,id);
ALTER TABLE asset_assignment ADD FOREIGN KEY(organization_id,returned_by) REFERENCES app_user(organization_id,id);
UPDATE asset SET lifecycle_state='in_use' WHERE id IN (SELECT asset_id FROM asset_assignment WHERE returned_at IS NULL);
ALTER TABLE oidc_auth_request ADD COLUMN return_to text NOT NULL DEFAULT '/console/dashboard';
