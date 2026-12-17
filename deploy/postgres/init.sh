(
set -eu
psql -X -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres \
    --set=shop_user="$SHOP_DB_USER" --set=shop_db="$SHOP_DB_NAME" --set=shop_password="$SHOP_DB_PASSWORD" \
    --set=provider_user="$PROVIDER_DB_USER" --set=provider_db="$PROVIDER_DB_NAME" --set=provider_password="$PROVIDER_DB_PASSWORD" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN PASSWORD %L', :'shop_user', :'shop_password') \gexec
SELECT format('CREATE ROLE %I LOGIN PASSWORD %L', :'provider_user', :'provider_password') \gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'shop_db', :'shop_user') \gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'provider_db', :'provider_user') \gexec
SELECT format('REVOKE CONNECT ON DATABASE %I FROM PUBLIC', :'shop_db') \gexec
SELECT format('REVOKE CONNECT ON DATABASE %I FROM PUBLIC', :'provider_db') \gexec
SQL

psql -X -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$SHOP_DB_NAME" --set=role="$SHOP_DB_USER" <<'SQL'
SET ROLE :"role";
BEGIN;
\i /migrations/shop/001_init.sql
COMMIT;
SQL

psql -X -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$PROVIDER_DB_NAME" --set=role="$PROVIDER_DB_USER" <<'SQL'
SET ROLE :"role";
BEGIN;
\i /migrations/provider/001_init.sql
COMMIT;
SQL
)
