-- Verifies the roles created by init/01-roles.sql. Fails with an error if any
-- expectation is not met. Run it against a fresh `docker compose up`:
--
--   docker compose exec -T postgres sh -c 'psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < docker/postgres/verify-roles.sql

DO $$
DECLARE
    role_name text;
BEGIN
    FOREACH role_name IN ARRAY ARRAY['kipu_migrator', 'kipu_app'] LOOP
        IF NOT EXISTS (
            SELECT 1
            FROM pg_roles
            WHERE rolname = role_name
              AND rolcanlogin
              AND NOT rolsuper
              AND NOT rolbypassrls
              AND NOT rolcreatedb
              AND NOT rolcreaterole
        ) THEN
            RAISE EXCEPTION 'role % is missing, cannot log in, or has SUPERUSER/BYPASSRLS/CREATEDB/CREATEROLE', role_name;
        END IF;
    END LOOP;

    IF (SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database()) <> 'kipu_migrator' THEN
        RAISE EXCEPTION 'database owner must be kipu_migrator';
    END IF;

    IF has_schema_privilege('kipu_app', 'public', 'CREATE') THEN
        RAISE EXCEPTION 'kipu_app must not be able to create objects in schema public';
    END IF;
END
$$;

-- A table and sequence created by the migrator must be usable by the app role.
BEGIN;

SET LOCAL ROLE kipu_migrator;
CREATE TABLE public.verify_roles_probe (id bigint GENERATED ALWAYS AS IDENTITY);
RESET ROLE;

DO $$
DECLARE
    privilege text;
    probe_sequence text := pg_get_serial_sequence('public.verify_roles_probe', 'id');
BEGIN
    FOREACH privilege IN ARRAY ARRAY['USAGE', 'SELECT'] LOOP
        IF NOT has_sequence_privilege('kipu_app', probe_sequence, privilege) THEN
            RAISE EXCEPTION 'kipu_app lacks % on sequences created by kipu_migrator', privilege;
        END IF;
    END LOOP;

    IF has_sequence_privilege('kipu_app', probe_sequence, 'UPDATE') THEN
        RAISE EXCEPTION 'kipu_app must not be able to UPDATE (setval) sequences';
    END IF;

    FOREACH privilege IN ARRAY ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE'] LOOP
        IF NOT has_table_privilege('kipu_app', 'public.verify_roles_probe', privilege) THEN
            RAISE EXCEPTION 'kipu_app lacks % on tables created by kipu_migrator', privilege;
        END IF;
    END LOOP;

    IF has_table_privilege('kipu_app', 'public.verify_roles_probe', 'TRUNCATE') THEN
        RAISE EXCEPTION 'kipu_app must not be able to TRUNCATE tables';
    END IF;
END
$$;

ROLLBACK;

SELECT 'database roles OK' AS result;
