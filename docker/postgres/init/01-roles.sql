-- Creates the two Kipu database roles. Runs once, when the Postgres data
-- volume is initialized.
--
-- kipu_migrator: owns the database and its schema objects; used only by goose.
-- kipu_app:      used by the API; owns nothing, so FORCE ROW LEVEL SECURITY
--                policies always apply to it.
--
-- Neither role is a superuser or has BYPASSRLS.

\getenv migrator_password KIPU_MIGRATOR_PASSWORD
\getenv app_password KIPU_APP_PASSWORD
\getenv db_name POSTGRES_DB

CREATE ROLE kipu_migrator WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD :'migrator_password';
CREATE ROLE kipu_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD :'app_password';

-- Database ownership makes kipu_migrator the pg_database_owner, which owns the
-- public schema in Postgres 15+ and can therefore create objects in it.
ALTER DATABASE :"db_name" OWNER TO kipu_migrator;

GRANT CONNECT ON DATABASE :"db_name" TO kipu_app;
GRANT USAGE ON SCHEMA public TO kipu_app;

-- Every table and sequence created by migrations is usable by the app role.
-- Migrations can still revoke privileges per table (e.g. append-only tables).
ALTER DEFAULT PRIVILEGES FOR ROLE kipu_migrator IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO kipu_app;
ALTER DEFAULT PRIVILEGES FOR ROLE kipu_migrator IN SCHEMA public
    GRANT USAGE, SELECT ON SEQUENCES TO kipu_app;
