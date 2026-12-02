-- +goose Up
ALTER TABLE inventory_device ADD COLUMN tags text[] NOT NULL DEFAULT '{}';
ALTER TABLE inventory_device ADD COLUMN revision integer NOT NULL DEFAULT 1;
ALTER TABLE inventory_device ADD CONSTRAINT endpoint_tags_limit CHECK(cardinality(tags)<=32);
CREATE INDEX inventory_device_tags_idx ON inventory_device USING gin(tags);
ALTER TABLE peripheral_device ADD COLUMN tags text[] NOT NULL DEFAULT '{}';
ALTER TABLE peripheral_device ADD COLUMN revision integer NOT NULL DEFAULT 1;
ALTER TABLE peripheral_device ADD CONSTRAINT peripheral_tags_limit CHECK(cardinality(tags)<=32);
CREATE INDEX peripheral_device_tags_idx ON peripheral_device USING gin(tags);
ALTER TABLE peripheral_event ADD COLUMN is_new boolean NOT NULL DEFAULT false;
ALTER TABLE peripheral_event ADD COLUMN severity text NOT NULL DEFAULT 'info' CHECK(severity IN ('info','warning','critical'));
ALTER TABLE peripheral_event ADD COLUMN class text NOT NULL DEFAULT '';
ALTER TABLE peripheral_event ADD COLUMN transport text NOT NULL DEFAULT '';
ALTER TABLE peripheral_event ADD COLUMN context jsonb NOT NULL DEFAULT '{}';
ALTER TABLE peripheral_event ADD COLUMN resolved_at timestamptz;
ALTER TABLE peripheral_event ADD COLUMN acknowledgement_note text NOT NULL DEFAULT '' CHECK(char_length(acknowledgement_note)<=1000);
UPDATE peripheral_event SET severity='warning' WHERE kind='disconnected';
UPDATE peripheral_event e SET resolved_at=(SELECT min(n.observed_at) FROM peripheral_event n
 WHERE n.agent_id=e.agent_id AND n.device_key=e.device_key AND n.id>e.id AND n.kind<>e.kind AND n.kind<>'discovered')
 WHERE e.kind<>'discovered';
CREATE INDEX peripheral_event_endpoint_recent_idx ON peripheral_event(agent_id,received_at DESC,id DESC);
CREATE INDEX peripheral_event_endpoint_cursor_idx ON peripheral_event(agent_id,id DESC);
CREATE INDEX peripheral_open_alert_idx ON peripheral_event(agent_id,id DESC)
    WHERE kind<>'discovered' AND acknowledged_at IS NULL AND resolved_at IS NULL;
