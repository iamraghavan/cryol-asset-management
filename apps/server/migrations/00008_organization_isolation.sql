-- +goose Up
-- Existing data retains its installation identity as the default organization.
CREATE FUNCTION cryol_organization_id() RETURNS uuid LANGUAGE sql STABLE
AS $$ SELECT nullif(current_setting('cryol.organization_id', true), '')::uuid $$;

SELECT set_config('cryol.organization_id', (SELECT id::text FROM installation_info WHERE singleton), false);

CREATE TABLE organization (
 id uuid PRIMARY KEY DEFAULT cryol_organization_id(),
 slug text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,47}$'),
 name text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
 asset_counter bigint NOT NULL DEFAULT 0 CHECK (asset_counter >= 0),
 created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO organization(id,slug,name,asset_counter)
SELECT i.id,'default',coalesce(p.name,'Default organization'),
 (SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM asset_number_seq)
FROM installation_info i LEFT JOIN organization_profile p ON p.singleton WHERE i.singleton;

-- Preserve referential actions while replacing private foreign keys with composite
-- foreign keys. RLS does not protect FK checks: organization must be part of every edge.
CREATE TEMP TABLE cryol_tenant_edges ON COMMIT DROP AS
SELECT c.conrelid::regclass::text AS child,c.conname,c.confrelid::regclass::text AS parent,
 (SELECT string_agg(quote_ident(a.attname),',' ORDER BY k.ord)
  FROM unnest(c.conkey) WITH ORDINALITY k(n,ord)
  JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.n) AS child_columns,
 (SELECT string_agg(quote_ident(a.attname),',' ORDER BY k.ord)
  FROM unnest(c.confkey) WITH ORDINALITY k(n,ord)
  JOIN pg_attribute a ON a.attrelid=c.confrelid AND a.attnum=k.n) AS parent_columns,
 c.confdeltype,c.confupdtype
FROM pg_constraint c
WHERE c.contype='f' AND c.connamespace='public'::regnamespace
 AND c.confrelid NOT IN ('app_role'::regclass,'app_permission'::regclass);
-- +goose StatementBegin
DO $$
DECLARE t text; edge record;
BEGIN
 FOREACH t IN ARRAY ARRAY['app_user','user_role','user_session','organization_profile','audit_log',
 'asset','agent_enrollment','inventory_device','endpoint_agent','inventory_snapshot','agent_policy',
 'department','employee','asset_assignment','asset_lifecycle_event','software_license','license_allocation']
 LOOP
  EXECUTE format('ALTER TABLE %I ADD COLUMN organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization(id)',t);
  EXECUTE format('CREATE INDEX %I ON %I(organization_id)',t||'_organization_idx',t);
 END LOOP;
 FOR edge IN SELECT * FROM cryol_tenant_edges LOOP
  EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I',edge.child,edge.conname);
 END LOOP;
 FOREACH t IN ARRAY ARRAY['app_user','asset','agent_enrollment','inventory_device','department','employee','software_license']
 LOOP
  EXECUTE format('ALTER TABLE %I ADD UNIQUE(organization_id,id)',t);
 END LOOP;
 ALTER TABLE endpoint_agent DROP CONSTRAINT endpoint_agent_pkey;
 ALTER TABLE endpoint_agent ADD PRIMARY KEY(organization_id,id);
 ALTER TABLE inventory_snapshot DROP CONSTRAINT inventory_snapshot_pkey;
 ALTER TABLE inventory_snapshot ADD PRIMARY KEY(organization_id,agent_id,run_id);
 FOR edge IN SELECT * FROM cryol_tenant_edges LOOP
  EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I FOREIGN KEY(organization_id,%s) REFERENCES %s(organization_id,%s) ON DELETE %s ON UPDATE %s',
   edge.child,edge.conname,edge.child_columns,edge.parent,edge.parent_columns,
   CASE edge.confdeltype WHEN 'c' THEN 'CASCADE' WHEN 'r' THEN 'RESTRICT' ELSE 'NO ACTION' END,
   CASE edge.confupdtype WHEN 'c' THEN 'CASCADE' WHEN 'r' THEN 'RESTRICT' ELSE 'NO ACTION' END);
 END LOOP;
 FOREACH t IN ARRAY ARRAY['app_user','user_role','user_session','organization_profile','audit_log',
 'asset','agent_enrollment','inventory_device','endpoint_agent','inventory_snapshot','agent_policy',
 'department','employee','asset_assignment','asset_lifecycle_event','software_license','license_allocation','organization']
 LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);
  EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
  IF t='organization' THEN
   EXECUTE 'CREATE POLICY organization_boundary ON organization USING(id=cryol_organization_id()) WITH CHECK(id=cryol_organization_id())';
  ELSE
   EXECUTE format('CREATE POLICY organization_boundary ON %I USING(organization_id=cryol_organization_id()) WITH CHECK(organization_id=cryol_organization_id())',t);
  END IF;
 END LOOP;
END $$;
-- +goose StatementEnd

ALTER TABLE organization_profile DROP CONSTRAINT organization_profile_pkey;
ALTER TABLE organization_profile ADD PRIMARY KEY(organization_id,singleton);
ALTER TABLE agent_policy DROP CONSTRAINT agent_policy_pkey;
ALTER TABLE agent_policy ADD PRIMARY KEY(organization_id,singleton);
ALTER TABLE app_user DROP CONSTRAINT app_user_username_key;
ALTER TABLE app_user ADD UNIQUE(organization_id,username);
ALTER TABLE asset DROP CONSTRAINT asset_asset_number_key;
ALTER TABLE asset ADD UNIQUE(organization_id,asset_number);
ALTER TABLE department DROP CONSTRAINT department_code_key;
ALTER TABLE department ADD UNIQUE(organization_id,code);
ALTER TABLE employee DROP CONSTRAINT employee_employee_number_key;
ALTER TABLE employee ADD UNIQUE(organization_id,employee_number);
