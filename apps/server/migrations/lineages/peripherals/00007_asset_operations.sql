-- +goose Up
ALTER TABLE asset ADD COLUMN tags text[] NOT NULL DEFAULT '{}';
ALTER TABLE asset ADD CONSTRAINT asset_tag_count CHECK (cardinality(tags) <= 32);
CREATE INDEX asset_tags_idx ON asset USING gin(tags);

CREATE TABLE asset_assignment (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    asset_id uuid NOT NULL REFERENCES asset ON DELETE RESTRICT,
    assignee text NOT NULL CHECK (char_length(assignee) BETWEEN 1 AND 200),
    department text NOT NULL DEFAULT '' CHECK (char_length(department) <= 200),
    location text NOT NULL DEFAULT '' CHECK (char_length(location) <= 200),
    due_date date,
    condition_out text NOT NULL CHECK (condition_out IN ('new','good','fair','damaged')),
    notes text NOT NULL DEFAULT '' CHECK (char_length(notes) <= 2000),
    checked_out_at timestamptz NOT NULL DEFAULT now(),
    checked_out_by uuid NOT NULL REFERENCES app_user,
    returned_at timestamptz,
    returned_by uuid REFERENCES app_user,
    condition_in text CHECK (condition_in IN ('new','good','fair','damaged')),
    return_notes text NOT NULL DEFAULT '' CHECK (char_length(return_notes) <= 2000),
    CHECK ((returned_at IS NULL AND returned_by IS NULL AND condition_in IS NULL) OR
           (returned_at IS NOT NULL AND returned_by IS NOT NULL AND condition_in IS NOT NULL))
);
CREATE UNIQUE INDEX asset_assignment_active_idx ON asset_assignment(asset_id) WHERE returned_at IS NULL;
CREATE INDEX asset_assignment_history_idx ON asset_assignment(asset_id,checked_out_at DESC,id);

ALTER TABLE endpoint_agent ADD COLUMN peripheral_observed_at timestamptz;
CREATE TABLE peripheral_report (
    agent_id uuid NOT NULL REFERENCES endpoint_agent,
    run_id uuid NOT NULL,
    scanned_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    status text NOT NULL CHECK (status IN ('complete','unavailable')),
    digest bytea NOT NULL,
    PRIMARY KEY(agent_id,run_id)
);
CREATE INDEX peripheral_report_latest_idx ON peripheral_report(agent_id,scanned_at DESC);
CREATE TABLE peripheral_device (
    agent_id uuid NOT NULL REFERENCES endpoint_agent,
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
CREATE TABLE peripheral_event (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    agent_id uuid NOT NULL REFERENCES endpoint_agent,
    device_key text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('discovered','connected','disconnected')),
    observed_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    acknowledged_at timestamptz,
    acknowledged_by uuid REFERENCES app_user
);
CREATE INDEX peripheral_event_recent_idx ON peripheral_event(received_at DESC,id DESC);
INSERT INTO app_permission VALUES ('assignments.read'),('assignments.manage'),('peripherals.read'),('peripherals.manage');
INSERT INTO role_permission SELECT 'system-administrator',code FROM app_permission WHERE code IN ('assignments.read','assignments.manage','peripherals.read','peripherals.manage');
