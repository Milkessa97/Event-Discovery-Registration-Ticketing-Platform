#!/bin/bash
# Usage: tools/migrate.sh up | tools/migrate.sh down 1 | tools/migrate.sh version
# Runs golang-migrate for every Go service that has a migrations folder,
# connecting as that service's own role (never the Postgres superuser).
set -euo pipefail

if [ -f .env ]; then
  while IFS= read -r line || [ -n "$line" ]; do
    line="${line%$'\r'}"
    case "$line" in
      ""|\#*) continue ;;
    esac
    if [[ "$line" == *=* ]]; then
      key="${line%%=*}"
      val="${line#*=}"
      if [ -z "${!key+x}" ]; then
        export "${key}=${val}"
      fi
    fi
  done < .env
fi

cmd="${1:-up}"
shift || true
host="${DB_HOST:-localhost}"
port="${DB_PORT:-5432}"

for svc in core ticketing payment notification; do
  dir="services/${svc}/migrations"
  if [ ! -d "$dir" ] || ! ls "$dir"/*.sql >/dev/null 2>&1; then
    echo "== ${svc}: no migration files, skipping"
    continue
  fi
  pw_var="DB_PASSWORD_$(echo "$svc" | tr '[:lower:]' '[:upper:]')"
  pw="${!pw_var:-${svc}_dev_password}"
  echo "== ${svc}: migrate ${cmd} $*"
  migrate -path "$dir" -database "postgres://${svc}_svc:${pw}@${host}:${port}/${svc}?sslmode=disable" "$cmd" "$@"
done
