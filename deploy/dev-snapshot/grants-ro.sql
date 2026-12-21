-- Configure the read-only Gate role on the local Sub2API snapshot database.
-- Expects env vars RO_ROLE and RO_PASSWORD (passed via container/process env, never on CLI).
-- Grants explicit SELECT-only privileges on the official tables read by Gate collectors
-- (matching official/schema/*.go) and enforces read-only transactions.

\set ON_ERROR_STOP on
\getenv ro_role RO_ROLE
\getenv ro_password RO_PASSWORD

SELECT CASE
    WHEN :'ro_role' = '' OR :'ro_password' = '' THEN 1 / 0
    ELSE 1
END AS require_ro_env \g /dev/null

BEGIN;

SELECT format(
    $fmt$DO $do$
    BEGIN
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = %L) THEN
            CREATE ROLE %I NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS LOGIN PASSWORD %L;
        ELSE
            ALTER ROLE %I NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS LOGIN PASSWORD %L;
        END IF;
    END
    $do$;$fmt$,
    :'ro_role',
    :'ro_role', :'ro_password',
    :'ro_role', :'ro_password'
) \gexec

SELECT format('ALTER ROLE %I SET default_transaction_read_only = on;', :'ro_role') \gexec

SELECT format('REVOKE ALL ON SCHEMA public FROM %I;', :'ro_role') \gexec
SELECT format('REVOKE ALL ON ALL TABLES IN SCHEMA public FROM %I;', :'ro_role') \gexec
SELECT format('REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM %I;', :'ro_role') \gexec
SELECT format('GRANT USAGE ON SCHEMA public TO %I;', :'ro_role') \gexec

-- Explicit read-only whitelist matching official/schema/*.go (Gate collector inputs).
SELECT format(
    'GRANT SELECT ON TABLE
        public.usage_logs,
        public.ops_error_logs,
        public.users,
        public.api_keys,
        public.accounts,
        public.groups,
        public.account_groups,
        public.schema_migrations,
        public.redeem_codes,
        public.promo_code_usages,
        public.payment_orders
     TO %I;',
    :'ro_role'
) \gexec

COMMIT;
