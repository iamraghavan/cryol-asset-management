-- +goose Up
CREATE TABLE work_order_event (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 id bigint GENERATED ALWAYS AS IDENTITY,
 work_order_id uuid NOT NULL,
 actor_id uuid,
 previous_status text NOT NULL DEFAULT '',
 status text NOT NULL,
 notes text NOT NULL DEFAULT '',
 occurred_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(organization_id,id),
 FOREIGN KEY(organization_id,work_order_id) REFERENCES work_order(organization_id,id),
 FOREIGN KEY(organization_id,actor_id) REFERENCES app_user(organization_id,id)
);
ALTER TABLE work_order_event ENABLE ROW LEVEL SECURITY;
ALTER TABLE work_order_event FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_boundary ON work_order_event USING(organization_id=cryol_organization_id()) WITH CHECK(organization_id=cryol_organization_id());
-- +goose StatementBegin
CREATE FUNCTION cryol_work_order_progress() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='INSERT' THEN
 INSERT INTO work_order_event(work_order_id,actor_id,status,notes)
 VALUES(NEW.id,nullif(current_setting('cryol.actor_id',true),'')::uuid,NEW.status,NEW.completion_notes);
 ELSIF OLD.status IS DISTINCT FROM NEW.status THEN
 INSERT INTO work_order_event(work_order_id,actor_id,previous_status,status,notes)
 VALUES(NEW.id,nullif(current_setting('cryol.actor_id',true),'')::uuid,OLD.status,NEW.status,NEW.completion_notes);
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER work_order_progress AFTER INSERT OR UPDATE OF status ON work_order FOR EACH ROW EXECUTE FUNCTION cryol_work_order_progress();
