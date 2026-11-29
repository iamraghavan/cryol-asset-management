-- +goose Up
ALTER TABLE asset ADD COLUMN tags text[] NOT NULL DEFAULT '{}'::text[];
ALTER TABLE asset ADD CONSTRAINT asset_tags_count CHECK (cardinality(tags) <= 12);
CREATE INDEX asset_tags_idx ON asset USING gin (tags);
CREATE TABLE agent_policy (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    enrollment_token_hours integer NOT NULL DEFAULT 5 CHECK (enrollment_token_hours BETWEEN 1 AND 168),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO agent_policy DEFAULT VALUES;

-- +goose Down
DROP TABLE agent_policy;
ALTER TABLE asset DROP COLUMN tags;
