-- Run as the migration/schema owner after taking a verified backup.
-- Review database/role names for this installation. The password prompt is interactive.
-- Do not run migrations, bootstrap, recovery or organization creation as this runtime login.
CREATE ROLE cryol_runtime LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
\password cryol_runtime
GRANT CONNECT ON DATABASE cryol TO cryol_runtime;
GRANT USAGE ON SCHEMA public TO cryol_runtime;
GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO cryol_runtime;
GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO cryol_runtime;
REVOKE INSERT,UPDATE,DELETE ON installation_info,goose_db_version,app_role,app_permission,role_permission FROM cryol_runtime;
REVOKE INSERT,DELETE ON organization FROM cryol_runtime;
REVOKE UPDATE,DELETE ON audit_log,stock_movement,work_order_event FROM cryol_runtime;
GRANT EXECUTE ON FUNCTION cryol_organization_id(),cryol_process_event(uuid),cryol_schedule_maintenance() TO cryol_runtime;
-- Apply the reviewed table grants again after future migrations add tables.
-- Verify the runtime role owns neither this database nor the public schema/tables.
-- Set CRYOL_DATABASE_URL for server and worker to this login.
-- Keep migration credentials separately for cryol-cli migrate/organization-create/recovery.
