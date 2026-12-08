-- +goose Up
CREATE TABLE oidc_auth_request (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 state_digest bytea NOT NULL CHECK(octet_length(state_digest)=32),
 nonce text NOT NULL,
 verifier text NOT NULL,
 expires_at timestamptz NOT NULL,
 PRIMARY KEY(organization_id,state_digest)
);
CREATE INDEX oidc_request_expiry ON oidc_auth_request(organization_id,expires_at);
CREATE TABLE sso_identity (
 organization_id uuid NOT NULL DEFAULT cryol_organization_id() REFERENCES organization,
 user_id uuid NOT NULL,
 issuer text NOT NULL,
 subject text NOT NULL CHECK(length(subject) BETWEEN 1 AND 255),
 PRIMARY KEY(organization_id,user_id),
 UNIQUE(organization_id,issuer,subject),
 FOREIGN KEY(organization_id,user_id) REFERENCES app_user(organization_id,id) ON DELETE CASCADE
);
ALTER TABLE oidc_auth_request ENABLE ROW LEVEL SECURITY;
ALTER TABLE oidc_auth_request FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_boundary ON oidc_auth_request USING(organization_id=cryol_organization_id()) WITH CHECK(organization_id=cryol_organization_id());
ALTER TABLE sso_identity ENABLE ROW LEVEL SECURITY;
ALTER TABLE sso_identity FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_boundary ON sso_identity USING(organization_id=cryol_organization_id()) WITH CHECK(organization_id=cryol_organization_id());
