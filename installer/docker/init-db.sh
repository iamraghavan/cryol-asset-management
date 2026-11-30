#!/bin/sh
set -eu
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<'SQL'
\getenv cryol_password POSTGRES_PASSWORD
SELECT format('CREATE ROLE cryol LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD %L', :'cryol_password') \gexec
ALTER DATABASE cryol OWNER TO cryol;
GRANT ALL ON SCHEMA public TO cryol;
SQL
