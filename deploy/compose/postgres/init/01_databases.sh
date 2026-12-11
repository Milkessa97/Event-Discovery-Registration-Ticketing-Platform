#!/bin/sh
# Dev-only bootstrap, run once by the postgres container on first start (empty data volume).
# Creates one database and one login role per service, and blocks cross-database access.
set -eu

create_svc_db() {
  svc="$1"
  pw="$2"
  psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<SQL
CREATE ROLE ${svc}_svc LOGIN PASSWORD '${pw}';
CREATE DATABASE ${svc} OWNER ${svc}_svc;
REVOKE ALL ON DATABASE ${svc} FROM PUBLIC;
GRANT CONNECT ON DATABASE ${svc} TO ${svc}_svc;
SQL
}

create_svc_db core "${DB_PASSWORD_CORE:-core_dev_password}"
create_svc_db ticketing "${DB_PASSWORD_TICKETING:-ticketing_dev_password}"
create_svc_db payment "${DB_PASSWORD_PAYMENT:-payment_dev_password}"
create_svc_db notification "${DB_PASSWORD_NOTIFICATION:-notification_dev_password}"
create_svc_db discovery "${DB_PASSWORD_DISCOVERY:-discovery_dev_password}"
