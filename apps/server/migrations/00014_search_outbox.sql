-- +goose Up
ALTER TABLE domain_outbox ADD COLUMN available_at timestamptz NOT NULL DEFAULT now();
CREATE TABLE search_outbox (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 sequence bigint GENERATED ALWAYS AS IDENTITY,
 kind text NOT NULL CHECK(kind IN ('asset','endpoint','peripheral')),
 entity_key text NOT NULL,
 document jsonb NOT NULL,
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','queued','completed','failed')),
 attempts integer NOT NULL DEFAULT 0,
 available_at timestamptz NOT NULL DEFAULT now(),
 dispatched_at timestamptz,
 completed_at timestamptz,
 last_error text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(organization_id,sequence)
);
CREATE INDEX search_dispatch ON search_outbox(organization_id,available_at,sequence) WHERE state IN ('pending','queued');
ALTER TABLE search_outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE search_outbox FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_boundary ON search_outbox USING(organization_id=cryol_organization_id()) WITH CHECK(organization_id=cryol_organization_id());
-- +goose StatementBegin
CREATE FUNCTION cryol_enqueue_search() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE row_data jsonb; old_data jsonb; record_key text; category text; title text; labels text[];
BEGIN
 row_data:=to_jsonb(NEW);
 IF TG_OP='UPDATE' THEN
  old_data:=to_jsonb(OLD);
  IF (row_data->'name') IS NOT DISTINCT FROM (old_data->'name') AND (row_data->'hostname') IS NOT DISTINCT FROM (old_data->'hostname') AND (row_data->'tags') IS NOT DISTINCT FROM (old_data->'tags') AND (row_data->'archived_at') IS NOT DISTINCT FROM (old_data->'archived_at') AND (row_data->'serial_number') IS NOT DISTINCT FROM (old_data->'serial_number') AND (row_data->'serial') IS NOT DISTINCT FROM (old_data->'serial') AND (row_data->'connected') IS NOT DISTINCT FROM (old_data->'connected') THEN RETURN NEW; END IF;
 END IF;
 IF TG_TABLE_NAME='asset' THEN
  category:='asset'; record_key:=NEW.id::text; title:=NEW.asset_number||' '||NEW.name; labels:=NEW.tags;
 ELSIF TG_TABLE_NAME='inventory_device' THEN
  category:='endpoint'; record_key:=NEW.id::text; title:=NEW.hostname; labels:=NEW.tags;
 ELSE
  category:='peripheral';record_key:=NEW.agent_id::text||':'||NEW.device_key;title:=NEW.name;labels:=NEW.tags;
 END IF;
 INSERT INTO search_outbox(organization_id,kind,entity_key,document)
 VALUES(NEW.organization_id,category,record_key,jsonb_build_object('kind',category,'key',record_key,'name',title,'tags',labels,'serial',coalesce(row_data->>'serial_number',row_data->>'serial','')));
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER asset_search AFTER INSERT OR UPDATE OF name,tags,archived_at,serial_number ON asset FOR EACH ROW EXECUTE FUNCTION cryol_enqueue_search();
CREATE TRIGGER endpoint_search AFTER INSERT OR UPDATE OF hostname,tags ON inventory_device FOR EACH ROW EXECUTE FUNCTION cryol_enqueue_search();
CREATE TRIGGER peripheral_search AFTER INSERT OR UPDATE OF name,tags,connected ON peripheral_device FOR EACH ROW EXECUTE FUNCTION cryol_enqueue_search();
INSERT INTO search_outbox(organization_id,kind,entity_key,document)
 SELECT organization_id,'asset',id::text,jsonb_build_object('kind','asset','key',id::text,'name',asset_number||' '||name,'tags',tags,'serial',serial_number) FROM asset;
INSERT INTO search_outbox(organization_id,kind,entity_key,document)
 SELECT organization_id,'endpoint',id::text,jsonb_build_object('kind','endpoint','key',id::text,'name',hostname,'tags',tags,'serial','') FROM inventory_device;
INSERT INTO search_outbox(organization_id,kind,entity_key,document)
 SELECT organization_id,'peripheral',agent_id::text||':'||device_key,jsonb_build_object('kind','peripheral','key',agent_id::text||':'||device_key,'name',name,'tags',tags,'serial',serial) FROM peripheral_device;
INSERT INTO role_permission(role_code,permission_code) VALUES('inventory-operator','peripherals.read'),('inventory-operator','peripherals.manage'),('inventory-auditor','peripherals.read') ON CONFLICT DO NOTHING;

-- Shared custody rules apply to both employee-linked and legacy free-text workflows.
-- +goose StatementBegin
CREATE FUNCTION cryol_assignment_details() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.employee_id IS NOT NULL AND NEW.assignee='' THEN
  SELECT e.name,coalesce(d.name,'') INTO NEW.assignee,NEW.department FROM employee e LEFT JOIN department d ON d.organization_id=e.organization_id AND d.id=e.department_id WHERE e.organization_id=NEW.organization_id AND e.id=NEW.employee_id;
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER assignment_details BEFORE INSERT ON asset_assignment FOR EACH ROW EXECUTE FUNCTION cryol_assignment_details();
-- +goose StatementBegin
CREATE FUNCTION cryol_assignment_lifecycle() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.returned_at IS NULL THEN
  UPDATE asset SET lifecycle_state='in_use' WHERE organization_id=NEW.organization_id AND id=NEW.asset_id AND archived_at IS NULL AND lifecycle_state IN ('available','in_use');
  IF NOT FOUND THEN RAISE EXCEPTION 'asset is unavailable for checkout' USING ERRCODE='23514'; END IF;
 ELSE
  UPDATE asset SET lifecycle_state=CASE WHEN NEW.condition_in='damaged' THEN 'maintenance' ELSE 'available' END WHERE organization_id=NEW.organization_id AND id=NEW.asset_id AND lifecycle_state='in_use';
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER assignment_lifecycle AFTER INSERT OR UPDATE OF returned_at ON asset_assignment FOR EACH ROW EXECUTE FUNCTION cryol_assignment_lifecycle();
UPDATE asset a SET lifecycle_state='in_use' WHERE lifecycle_state='available' AND archived_at IS NULL AND EXISTS(SELECT 1 FROM asset_assignment x WHERE x.organization_id=a.organization_id AND x.asset_id=a.id AND x.returned_at IS NULL);

-- Every organization starts with its own editable classification catalog.
-- +goose StatementBegin
CREATE FUNCTION cryol_seed_classifications() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO classification_category(organization_id,code,label,sort_order)
 SELECT NEW.id,code,label,position FROM (VALUES
 ('type','Type',1),('department','Department',2),('location','Location',3),('environment','Environment',4),('priority','Priority',5),('','General labels',6)
 ) AS defaults(code,label,position) ON CONFLICT DO NOTHING;
 INSERT INTO classification_option(organization_id,category_code,value,label)
 SELECT NEW.id,category,value,label FROM (VALUES
 ('type','laptop','Laptop'),('type','desktop','Desktop'),('type','workstation','Workstation'),('type','server','Server'),('type','tablet','Tablet'),('type','phone','Phone'),
 ('type','keyboard','Keyboard'),('type','mouse','Mouse'),('type','monitor','Monitor'),('type','printer','Printer'),('type','camera','Camera'),('type','external-storage','External storage'),
 ('department','it','IT'),('department','finance','Finance'),('department','hr','Human resources'),('department','operations','Operations'),('department','sales','Sales'),('department','support','Support'),
 ('location','head-office','Head office'),('location','remote','Remote'),('location','warehouse','Warehouse'),
 ('environment','production','Production'),('environment','staging','Staging'),('environment','development','Development'),
 ('priority','critical','Critical'),('priority','high','High'),('priority','normal','Normal'),('priority','low','Low'),('','critical','Critical'),('','required','Required')
 ) AS defaults(category,value,label) ON CONFLICT DO NOTHING;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER organization_classifications AFTER INSERT ON organization FOR EACH ROW EXECUTE FUNCTION cryol_seed_classifications();
