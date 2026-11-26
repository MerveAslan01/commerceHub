#!/bin/sh
set -eu
for role in identity catalog inventory orders payments notifications; do
  upper=$(printf '%s' "$role" | tr '[:lower:]' '[:upper:]')
  ROLE_DB_PASSWORD=$(printenv "${upper}_DB_PASSWORD") psql --set=ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" --set="role=$role" <<'SQL'
\getenv password ROLE_DB_PASSWORD
CREATE ROLE :"role" LOGIN PASSWORD :'password';
SQL
done
