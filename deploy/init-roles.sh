#!/bin/sh
set -eu
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<'SQL'
\getenv migration_password CRYOL_MIGRATION_PASSWORD
\getenv runtime_password CRYOL_RUNTIME_PASSWORD
\getenv keycloak_password CRYOL_KEYCLOAK_PASSWORD
SELECT format('CREATE ROLE cryol_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE BYPASSRLS PASSWORD %L', :'migration_password') \gexec
SELECT format('CREATE ROLE cryol LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD %L', :'runtime_password') \gexec
SELECT format('CREATE ROLE cryol_keycloak LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD %L', :'keycloak_password') \gexec
ALTER DATABASE cryol OWNER TO cryol_migrator;
GRANT ALL ON SCHEMA public TO cryol_migrator;
CREATE DATABASE keycloak OWNER cryol_keycloak;
SQL
