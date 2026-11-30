-- +goose Up
ALTER TABLE organization ADD COLUMN work_order_counter bigint NOT NULL DEFAULT 0;
ALTER TABLE employee ADD COLUMN employment_type text NOT NULL DEFAULT 'employee' CHECK(employment_type IN ('employee','contractor'));

CREATE TABLE maintenance_location (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 code text NOT NULL CHECK(length(code) BETWEEN 1 AND 32),
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 160),
 parent_id uuid,
 storeroom boolean NOT NULL DEFAULT false,
 PRIMARY KEY(organization_id,id),UNIQUE(organization_id,code),
 FOREIGN KEY(organization_id,parent_id) REFERENCES maintenance_location(organization_id,id),
 CHECK(parent_id IS DISTINCT FROM id)
);
CREATE TABLE labor_qualification (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 employee_id uuid NOT NULL,
 skill text NOT NULL CHECK(length(skill) BETWEEN 1 AND 64),
 certificate text NOT NULL DEFAULT '' CHECK(length(certificate)<=200),
 expires_on date,
 PRIMARY KEY(organization_id,id),UNIQUE(organization_id,employee_id,skill),
 FOREIGN KEY(organization_id,employee_id) REFERENCES employee(organization_id,id)
);
CREATE TABLE asset_maintenance (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 asset_id uuid NOT NULL,
 parent_asset_id uuid,
 location_id uuid,
 technician_id uuid,
 acquisition_cost numeric(16,2) NOT NULL DEFAULT 0 CHECK(acquisition_cost>=0),
 currency text NOT NULL DEFAULT 'USD' CHECK(currency ~ '^[A-Z]{3}$'),
 warranty_until date,
 specifications jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(specifications)='object'),
 PRIMARY KEY(organization_id,asset_id),
 FOREIGN KEY(organization_id,asset_id) REFERENCES asset(organization_id,id),
 FOREIGN KEY(organization_id,parent_asset_id) REFERENCES asset(organization_id,id),
 FOREIGN KEY(organization_id,location_id) REFERENCES maintenance_location(organization_id,id),
 FOREIGN KEY(organization_id,technician_id) REFERENCES employee(organization_id,id),
 CHECK(parent_asset_id IS DISTINCT FROM asset_id)
);
CREATE TABLE maintenance_plan (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 asset_id uuid NOT NULL,
 title text NOT NULL CHECK(length(title) BETWEEN 1 AND 200),
 interval_hours integer NOT NULL CHECK(interval_hours BETWEEN 1 AND 87600),
 next_due_at timestamptz NOT NULL,
 required_skill text NOT NULL DEFAULT '' CHECK(length(required_skill)<=64),
 metric text NOT NULL DEFAULT '' CHECK(length(metric)<=64),
 threshold double precision,
 threshold_direction text NOT NULL DEFAULT 'above' CHECK(threshold_direction IN ('above','below')),
 unit text NOT NULL DEFAULT '' CHECK(length(unit)<=32),
 last_triggered_at timestamptz,
 enabled boolean NOT NULL DEFAULT true,
 PRIMARY KEY(organization_id,id),
 FOREIGN KEY(organization_id,asset_id) REFERENCES asset(organization_id,id),
 CHECK((metric='' AND threshold IS NULL) OR (metric<>'' AND threshold IS NOT NULL AND threshold NOT IN ('NaN'::float8,'Infinity'::float8,'-Infinity'::float8)))
);
CREATE TABLE condition_reading (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 plan_id uuid NOT NULL,
 value double precision NOT NULL CHECK(value NOT IN ('NaN'::float8,'Infinity'::float8,'-Infinity'::float8)),
 unit text NOT NULL CHECK(length(unit)<=32),
 observed_at timestamptz NOT NULL,
 received_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(organization_id,id),
 FOREIGN KEY(organization_id,plan_id) REFERENCES maintenance_plan(organization_id,id)
);
CREATE TABLE domain_outbox (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 kind text NOT NULL CHECK(kind IN ('stock.low','maintenance.due','maintenance.condition')),
 target_id uuid NOT NULL,
 source_key text NOT NULL CHECK(length(source_key)<=200),
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','queued','completed','failed')),
 created_at timestamptz NOT NULL DEFAULT now(),
 dispatched_at timestamptz,
 completed_at timestamptz,
 attempts integer NOT NULL DEFAULT 0,
 last_error text NOT NULL DEFAULT '',
 PRIMARY KEY(organization_id,id),UNIQUE(organization_id,source_key)
);
CREATE INDEX domain_outbox_pending ON domain_outbox(organization_id,created_at) WHERE state IN ('pending','queued');
CREATE TABLE work_order (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 number bigint NOT NULL,
 asset_id uuid NOT NULL,
 title text NOT NULL CHECK(length(title) BETWEEN 1 AND 200),
 kind text NOT NULL CHECK(kind IN ('planned','unplanned','reactive','corrective')),
 priority text NOT NULL DEFAULT 'normal' CHECK(priority IN ('low','normal','high','critical')),
 status text NOT NULL DEFAULT 'open' CHECK(status IN ('open','assigned','in_progress','on_hold','completed','cancelled')),
 technician_id uuid,
 required_skill text NOT NULL DEFAULT '' CHECK(length(required_skill)<=64),
 due_at timestamptz,
 started_at timestamptz,
 completed_at timestamptz,
 completion_notes text NOT NULL DEFAULT '' CHECK(length(completion_notes)<=4000),
 labor_hours numeric(12,2) NOT NULL DEFAULT 0 CHECK(labor_hours>=0),
 actual_cost numeric(16,2) NOT NULL DEFAULT 0 CHECK(actual_cost>=0),
 currency text NOT NULL DEFAULT 'USD' CHECK(currency ~ '^[A-Z]{3}$'),
 revision integer NOT NULL DEFAULT 1 CHECK(revision>0),
 source_event_id uuid,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(organization_id,id),UNIQUE(organization_id,number),UNIQUE(organization_id,source_event_id),
 FOREIGN KEY(organization_id,asset_id) REFERENCES asset(organization_id,id),
 FOREIGN KEY(organization_id,technician_id) REFERENCES employee(organization_id,id),
 FOREIGN KEY(organization_id,source_event_id) REFERENCES domain_outbox(organization_id,id),
 CHECK(status NOT IN ('assigned','in_progress','completed') OR technician_id IS NOT NULL),
 CHECK(status<>'completed' OR (completed_at IS NOT NULL AND length(trim(completion_notes))>0))
);
CREATE INDEX work_order_status ON work_order(organization_id,status,due_at);
CREATE TABLE spare_part (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 sku text NOT NULL CHECK(length(sku) BETWEEN 1 AND 64),
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 200),
 critical boolean NOT NULL DEFAULT false,
 unit_cost numeric(16,2) NOT NULL DEFAULT 0 CHECK(unit_cost>=0),
 currency text NOT NULL DEFAULT 'USD' CHECK(currency ~ '^[A-Z]{3}$'),
 PRIMARY KEY(organization_id,id),UNIQUE(organization_id,sku)
);
CREATE TABLE spare_stock (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 part_id uuid NOT NULL,
 location_id uuid NOT NULL,
 quantity integer NOT NULL DEFAULT 0 CHECK(quantity>=0),
 reorder_level integer NOT NULL DEFAULT 0 CHECK(reorder_level>=0),
 low_episode uuid,
 PRIMARY KEY(organization_id,id),UNIQUE(organization_id,part_id,location_id),
 FOREIGN KEY(organization_id,part_id) REFERENCES spare_part(organization_id,id),
 FOREIGN KEY(organization_id,location_id) REFERENCES maintenance_location(organization_id,id)
);
CREATE TABLE stock_movement (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id uuid NOT NULL,
 stock_id uuid NOT NULL,
 destination_stock_id uuid,
 work_order_id uuid,
 delta integer NOT NULL CHECK(delta<>0),
 reason text NOT NULL CHECK(length(trim(reason)) BETWEEN 1 AND 1000),
 unit_cost numeric(16,2) NOT NULL CHECK(unit_cost>=0),
 currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),
 request_digest bytea NOT NULL CHECK(octet_length(request_digest)=32),
 actor_id uuid NOT NULL,
 occurred_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(organization_id,id),
 FOREIGN KEY(organization_id,stock_id) REFERENCES spare_stock(organization_id,id),
 FOREIGN KEY(organization_id,destination_stock_id) REFERENCES spare_stock(organization_id,id),
 FOREIGN KEY(organization_id,work_order_id) REFERENCES work_order(organization_id,id),
 FOREIGN KEY(organization_id,actor_id) REFERENCES app_user(organization_id,id),
 CHECK(destination_stock_id IS NULL OR (destination_stock_id<>stock_id AND delta<0 AND work_order_id IS NULL))
);
CREATE TABLE maintenance_notification (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 event_id uuid NOT NULL,
 title text NOT NULL,
 read_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(organization_id,id),UNIQUE(organization_id,event_id),
 FOREIGN KEY(organization_id,event_id) REFERENCES domain_outbox(organization_id,id)
);
-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['maintenance_location','labor_qualification','asset_maintenance','maintenance_plan',
 'condition_reading','domain_outbox','work_order','spare_part','spare_stock','stock_movement','maintenance_notification']
 LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);
 EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
 EXECUTE format('CREATE POLICY organization_boundary ON %I USING(organization_id=cryol_organization_id()) WITH CHECK(organization_id=cryol_organization_id())',t);
 END LOOP;
END $$;
-- +goose StatementEnd
INSERT INTO app_permission VALUES('maintenance.read'),('maintenance.manage'),('stock.manage');
INSERT INTO role_permission SELECT 'system-administrator',code FROM app_permission WHERE code IN ('maintenance.read','maintenance.manage','stock.manage');
INSERT INTO role_permission VALUES('inventory-operator','maintenance.read'),('inventory-auditor','maintenance.read');

-- All background jobs call this SECURITY INVOKER function through an organization-pinned pool.
-- Replayed jobs cannot create duplicate work orders or notifications.
-- +goose StatementBegin
CREATE FUNCTION cryol_process_event(event_id uuid) RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE entry domain_outbox; plan maintenance_plan; next_number bigint; title_text text;
BEGIN
 PERFORM id FROM organization WHERE id=cryol_organization_id() FOR UPDATE;
 SELECT * INTO entry FROM domain_outbox WHERE id=event_id FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 IF entry.state='completed' THEN RETURN true; END IF;
 IF entry.kind='stock.low' THEN
  SELECT 'Low stock: '||p.sku||' at '||l.name INTO title_text
  FROM spare_stock s JOIN spare_part p ON p.id=s.part_id JOIN maintenance_location l ON l.id=s.location_id
  WHERE s.id=entry.target_id AND s.low_episode=entry.id AND s.quantity<=s.reorder_level;
  IF FOUND THEN
   INSERT INTO maintenance_notification(event_id,title) VALUES(entry.id,title_text) ON CONFLICT DO NOTHING;
  END IF;
 ELSE
  SELECT * INTO plan FROM maintenance_plan WHERE id=entry.target_id AND enabled;
  IF FOUND AND EXISTS(SELECT 1 FROM asset WHERE id=plan.asset_id AND archived_at IS NULL AND lifecycle_state NOT IN ('retired','disposed')) THEN
   IF NOT EXISTS(SELECT 1 FROM work_order WHERE source_event_id=entry.id) THEN
    UPDATE organization SET work_order_counter=work_order_counter+1 WHERE id=cryol_organization_id() RETURNING work_order_counter INTO next_number;
    INSERT INTO work_order(number,asset_id,title,kind,required_skill,due_at,source_event_id)
    VALUES(next_number,plan.asset_id,plan.title,CASE WHEN entry.kind='maintenance.condition' THEN 'corrective' ELSE 'planned' END,plan.required_skill,now(),entry.id);
   END IF;
  END IF;
 END IF;
 UPDATE domain_outbox SET state='completed',completed_at=now(),last_error='' WHERE id=entry.id;
 INSERT INTO audit_log(event) VALUES('maintenance.event.processed:'||entry.id::text);
 RETURN true;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION cryol_schedule_maintenance() RETURNS integer LANGUAGE plpgsql AS $$
DECLARE plan maintenance_plan; scheduled integer:=0;
BEGIN
 PERFORM id FROM organization WHERE id=cryol_organization_id() FOR UPDATE;
 FOR plan IN SELECT * FROM maintenance_plan WHERE enabled AND next_due_at<=now() ORDER BY next_due_at LIMIT 100 FOR UPDATE
 LOOP
  INSERT INTO domain_outbox(kind,target_id,source_key) VALUES('maintenance.due',plan.id,'due:'||plan.id::text||':'||extract(epoch FROM plan.next_due_at)::text) ON CONFLICT DO NOTHING;
  UPDATE maintenance_plan SET next_due_at=now()+make_interval(hours=>plan.interval_hours) WHERE id=plan.id;
  scheduled:=scheduled+1;
 END LOOP;
 RETURN scheduled;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION cryol_stock_alert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.quantity<=NEW.reorder_level THEN
  IF TG_OP='INSERT' OR OLD.low_episode IS NULL THEN
   NEW.low_episode:=gen_random_uuid();
   INSERT INTO domain_outbox(id,kind,target_id,source_key) VALUES(NEW.low_episode,'stock.low',NEW.id,'stock:'||NEW.low_episode::text);
  END IF;
 ELSE NEW.low_episode:=NULL;
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER stock_alert BEFORE INSERT OR UPDATE OF quantity,reorder_level ON spare_stock FOR EACH ROW EXECUTE FUNCTION cryol_stock_alert();
