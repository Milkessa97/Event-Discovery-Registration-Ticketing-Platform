# P0 build guide and progress tracker

**Status:** Draft v0.1
**Date:** 9 December 2026
**Goal of P0:** a working skeleton: repo, tooling, CI, Docker Compose, database foundation, a RabbitMQ spike, and one traced request through the gateway and two services.
**Follows:** `AGENTS.md` (P0 section), `docs/schema-p0.md`, `docs/task-template.md`, `docs/dependencies.md`.

**How to use this file:** work top to bottom, one step at a time. Give each step to the assistant as a task using `docs/task-template.md` (plan first, then "approved"). Tick the boxes yourself after you have checked the real command output. Nothing in P0 has been built yet, so every box starts empty.

**Status legend:** Not started, In progress, Done, Blocked. **Effort:** S small, M medium, L large (relative sizes, not time estimates).

---

## 1. Progress tracker

| # | Step | Effort | Status | Notes |
|---|---|---|---|---|
| P0.1 | Repository and documentation setup | S | Done | Initial scaffold & docs (`3faa8e4`) |
| P0.2 | Tooling skeleton and `make check` | M | Done | `.golangci.yml` (`depguard`), `Makefile`, `.env.example` (`00b7698`) |
| P0.3 | Docker Compose base (Postgres, RabbitMQ, Redis) | M | Done | Local `.env` uses `POSTGRES_PORT=5433` due to host Postgres on `5432` |
| P0.4 | CI | S | Done | `.github/workflows/ci.yml`; green run confirmed on `00b7698` |
| P0.5 | Database foundation (init script, migrations, tests) | M | Done | `01_databases.sh`, `0001_infrastructure`, 7/7 `tests/db/` groups pass |
| P0.6 | RabbitMQ spike (retry and dead-letter) | M | Done | `tools/rabbit-spike`: 3×2s TTL retries → `spike.dlq`, redelivery, restart (`d00ccea`) |
| P0.7 | Shared libraries, two skeleton services, gRPC ping | L | Done | `libs/{config,logging,httpx}`, `buf` + `oapi-codegen`, `core` → `ticketing` gRPC (`3884dea`) |
| P0.8 | NGINX gateway and the traced request | M | Done | `nginx:1.30.9-alpine` (`5r/s` TODO(P1) for shared IPs), `ff0f6728...` & `trace-p08-gw` traced across all 3 (`f85cff1`) |
| P0.9 | Stretch: outbox to RabbitMQ to inbox demo | M | Done | `libs/{events,outbox,inbox}`, `core-worker` → `ticketing-worker`, duplicate redelivery skipped (`f85cff1`) |
| P0.10 | Exit review and ADRs | S | Done | ADRs `0001`–`0012` written; `AGENTS.md` updated to P1 |

**P0 exit criteria** (from `AGENTS.md`, plus the database work):
- [x] `make up` starts everything. *(Verified: 8 Compose containers running — `postgres`, `rabbitmq`, `redis`, `core`, `core-worker`, `ticketing`, `ticketing-worker`, `nginx`.)*
- [ ] CI is green. *(Confirmed green on `00b7698`; verify latest push `f85cff1` / P0.10 on GitHub Actions and tick once checked.)*
- [x] One request passes through the NGINX gateway and two services, and the same `correlation_id` appears in both services' logs. *(Verified: `ff0f6728d8be5a8afb69048b3cad474a` and `trace-p08-gw` observed in `nginx-1`, `core-1`, and `ticketing-1` JSON logs.)*
- [x] The RabbitMQ spike shows a failed message retried and then landing in a dead-letter queue. *(Verified: `check2-poison` retried 3× at 2s TTL via `spike.retry` and landed in `spike.dlq` with `x-failure-reason`.)*
- [x] The database foundation tests in section 4 pass. *(Verified: `ok event-platform/tests/db` — all 7 test groups pass against `postgres:17.12-alpine` via `testcontainers-go`.)*
- [x] ADRs for the P0 decisions are written (step P0.10). *(Written in `docs/adr/0001`–`0012`.)*

**Progress log** (add a line when you finish or get blocked):

| Date | Step | What happened |
|---|---|---|
| 2026-12-09 | P0.1 | Initial monorepo scaffold and docs committed (`3faa8e4`); `discovery` switched to Go (`ADR-0012`). |
| 2026-12-11 | P0.2–P0.5 | Configured `golangci-lint` (`depguard`), Compose infra (`5433` for Postgres), GitHub Actions CI, `0001_infrastructure` migrations, and `tests/db/` (`00b7698`). |
| 2026-12-11 | P0.6 | Built `tools/rabbit-spike/` proving confirms, manual acks, 3×2s TTL retries, DLQ, crash redelivery, and restart durability (`d00ccea`). |
| 2026-12-15 | P0.7 | Added `contracts/` skeleton + `make gen` (`buf`, `oapi-codegen`), `libs/{config,logging,httpx}`, and `core` → `ticketing` gRPC ping (`ba331b9`, `3884dea`). |
| 2026-12-16 | P0.8–P0.9 | Added NGINX gateway (`127.0.0.1:8080`, rate limit, Docker DNS resolver), `libs/{events,outbox,inbox}`, `core-worker`, and `ticketing-worker` (`f85cff1`). |
| 2026-12-16 | P0.10 | Wrote ADRs `0001`–`0012`, approved `google/uuid` (`NewV7`) in `docs/dependencies.md`, bumped `AGENTS.md` to P1. |

---

## 2. Before you start

- [ ] Docker and Docker Compose installed (the database tests use testcontainers, which needs Docker).
- [ ] Go installed. Check `docs/dependencies.md` and the tools' own pages for the versions to use.
- [ ] `make`, `git`, and the `golang-migrate` command-line tool installed.
- [ ] A GitHub repository created (for CI).
- [ ] Antigravity pointed at the repo root, and `AGENTS.md` committed first so it is read on every task.

---

## 3. Step by step

### P0.1 Repository and documentation setup (S)

**Goal:** an empty repo with the right structure and all planning documents in place.

- [ ] Create the repo and these folders: `docs/`, `docs/adr/`, `docs/runbooks/`, `contracts/{openapi,proto,events}/`, `gen/`, `services/`, `libs/`, `web/`, `deploy/{compose,k8s}/`, `tests/{e2e,load,chaos,db}/`, `tools/` (empty folders need a `.gitkeep`).
- [ ] Copy in `AGENTS.md` (repo root) and, in `docs/`: `PRD.md`, `PRD-engineering.md`, `API-CONTRACT-DRAFT.md`, `schema-p0.md`, `task-template.md`, `dependencies.md`, and this file.
- [ ] Add an empty `README.md` and a `.gitignore` (Go, Node, `.env`, editor files).
- [ ] First commit.

**Done when:** the tree matches the scaffold in `AGENTS.md` section 5 and `git log` shows one commit containing the documents.

**Watch out for:** committing a real `.env`. Only `.env.example` belongs in git.

### P0.2 Tooling skeleton and `make check` (M)

**Goal:** one command that tells you whether the repo is healthy, even while it is nearly empty.

- [ ] `go mod init` once at the repo root (one Go module for all Go code).
- [ ] `Makefile` with targets: `up`, `down`, `logs`, `reset` (down with volumes), `migrate`, `migrate-down`, `gen`, `test`, `lint`, `check`.
- [ ] `.env.example` with every variable and development defaults (database passwords, RabbitMQ user and password, ports).
- [ ] Linter configuration (`golangci-lint`), including an import-restriction rule that forbids one service importing another and forbids `domain` and `app` importing frameworks. Verify the linter option for this in its current docs.
- [ ] `make check` runs: lint, tests, contract validation (a placeholder that passes while `contracts/` is empty), and a generated-code freshness check (`make gen` must leave no diff in `gen/`, also a placeholder for now).
- [ ] Pick the code generation tools for protobuf and OpenAPI, and write the ADR (see P0.10).

**Done when:** `make check` runs and passes on the empty repo, and deliberately breaking an import rule makes it fail.

**Watch out for:** a `check` that always passes. Prove it can fail.

### P0.3 Docker Compose base (M)

**Goal:** Postgres, RabbitMQ, and Redis start healthy with one command.

- [ ] `deploy/compose/docker-compose.yml` with the three services, health checks, named volumes, and ports bound to `127.0.0.1` only.
- [ ] Postgres mounts `deploy/compose/postgres/init/` (the script comes in P0.5) and receives the `DB_PASSWORD_<SERVICE>` variables.
- [ ] RabbitMQ with the management UI. Set a custom default user and password through environment variables: the built-in `guest` user normally accepts connections from localhost only, which breaks connections from other containers.
- [ ] Services wait for healthy dependencies (`depends_on` with a health condition).
- [ ] `make up`, `make down`, `make reset` work.

Reference sketch (not run; confirm image versions, use the current stable ones, and keep Postgres at 15 or newer):
```yaml
services:
  postgres:
    image: postgres:16
    environment:
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: ${POSTGRES_SUPERUSER_PASSWORD}
      DB_PASSWORD_CORE: ${DB_PASSWORD_CORE:-core_dev_password}
      DB_PASSWORD_TICKETING: ${DB_PASSWORD_TICKETING:-ticketing_dev_password}
      DB_PASSWORD_PAYMENT: ${DB_PASSWORD_PAYMENT:-payment_dev_password}
      DB_PASSWORD_NOTIFICATION: ${DB_PASSWORD_NOTIFICATION:-notification_dev_password}
      DB_PASSWORD_DISCOVERY: ${DB_PASSWORD_DISCOVERY:-discovery_dev_password}
    ports: ["127.0.0.1:5432:5432"]
    volumes:
      - pgdata:/var/lib/postgresql/data
      - ./postgres/init:/docker-entrypoint-initdb.d:ro
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres"]
      interval: 5s
      timeout: 3s
      retries: 10
  rabbitmq:
    image: rabbitmq:<current-stable>-management
    environment:
      RABBITMQ_DEFAULT_USER: ${RABBITMQ_USER:-platform}
      RABBITMQ_DEFAULT_PASS: ${RABBITMQ_PASSWORD:-platform_dev_password}
    ports: ["127.0.0.1:5672:5672", "127.0.0.1:15672:15672"]
    healthcheck:
      test: ["CMD", "rabbitmq-diagnostics", "-q", "ping"]
      interval: 10s
      timeout: 5s
      retries: 10
  redis:
    image: redis:<current-stable>
    ports: ["127.0.0.1:6379:6379"]
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
volumes:
  pgdata: {}
```

**Done when:** `make up` shows all three healthy, and the RabbitMQ management page opens on port 15672.

**Watch out for:** the Postgres init script only runs when the data volume is empty. If you change it later, run `make reset`.

### P0.4 CI (S)

**Goal:** every push runs `make check` automatically.

- [ ] A GitHub Actions workflow that checks out the repo, sets up Go, starts what the tests need (Docker is available on the runner), and runs `make check`.
- [ ] Cache Go modules and build output.
- [ ] Mark the check as required for merging into the main branch.

**Done when:** a push shows a green run, and a pushed commit that breaks a lint rule shows a red one.

### P0.5 Database foundation (M)

**Goal:** one database and one role per service, plus the infrastructure tables. Full design: `docs/schema-p0.md`. The SQL is in section 4 of this guide.

- [ ] `deploy/compose/postgres/init/01_databases.sh` (section 4.1).
- [ ] `0001_infrastructure.up.sql` and `.down.sql` in each of `core`, `ticketing`, `payment`, `notification` (section 4.2). None for `discovery`.
- [ ] `tools/migrate.sh` and the `make migrate` and `make migrate-down` targets (section 4.4).
- [ ] The integration tests in `tests/db/` (section 4.5), included in `make check`.

**Done when:** `make reset && make up && make migrate` succeeds, and all seven test groups in section 4.5 pass.

**Watch out for:** running migrations as the Postgres superuser. They must run as each service's own role.

### P0.6 RabbitMQ spike (M)

**Goal:** learn the broker by building a throwaway publisher and consumer before writing the shared events library.

- [ ] A small program in `tools/rabbit-spike/` (a throwaway; keep it as a reference or delete it afterwards).
- [ ] Topology: a durable topic exchange `events`; a main queue bound to `spike.#`; one or more retry queues with a message time-to-live that dead-letter back to `events`; a dead-letter exchange and a `spike.dlq` queue.
- [ ] Publisher uses publisher confirms and persistent messages.
- [ ] Consumer uses manual acknowledgements and a bounded prefetch. On failure it counts attempts from the `x-death` header: below the limit, reject without requeue so the message goes through a retry queue; at the limit, send it to the dead-letter queue.
- [ ] Watch each step in the management UI.

Checks to run and observe:
1. A good message is consumed and acknowledged.
2. A message that always fails is retried the configured number of times with delays, then appears in `spike.dlq` with its failure reason.
3. Killing the consumer before it acknowledges makes the message come back (redelivery).
4. Publisher confirms arrive for each message.
5. After restarting RabbitMQ, durable queues and persistent messages are still there.

**Done when:** you can explain, in your own words, exchange versus queue, acknowledgement, redelivery, and why consumers must be idempotent. Dead-letter details vary by version, so follow the current RabbitMQ documentation for the exact arguments.

### P0.7 Shared libraries, skeleton services, gRPC ping (L)

**Goal:** two services that start, report health, and talk to each other.

- [ ] `libs/config` (environment loading), `libs/logging` (structured JSON with `service` and `correlation_id`), and `libs/httpx` (correlation ID middleware that reads or creates `X-Correlation-Id`, a standard error response, health endpoints). Keep them small.
- [ ] `services/core` and `services/ticketing` with the clean-architecture folders from `AGENTS.md` section 5 and a `cmd/api` entry point each. Only what P0 needs.
- [ ] Each service exposes `/healthz` (is the process alive) and `/readyz` (checks its database connection), and shuts down gracefully on SIGTERM.
- [ ] Temporary contracts (this changes `contracts/`, so the plan needs your explicit approval): `contracts/proto/skeleton/v1/ping.proto` and a one-endpoint OpenAPI file for `GET /v1/skeleton/ping`. They are deleted in P1.
- [ ] `make gen` generates the gRPC code into `gen/`; the freshness check now does real work.
- [ ] `GET /v1/skeleton/ping` on `core` calls `ticketing` over gRPC, passing the correlation ID in gRPC metadata, and returns a small JSON body naming both services and the ID.

**Done when:** both services start under Compose, `/readyz` fails if the database is down and recovers when it is back, and a direct call to `core` produces the same `correlation_id` in both services' logs.

**Watch out for:** putting logic in `libs/`, and letting the services share anything except libs and generated code.

### P0.8 NGINX gateway and the traced request (M)

**Goal:** the request enters through the gateway, as it will in production.

- [ ] An NGINX container in Compose with `deploy/compose/nginx/nginx.conf`, routing `/v1/skeleton/` to `core`.
- [ ] The gateway creates a correlation ID when the client did not send one, forwards it, and returns it in the response.
- [ ] One simple rate-limit rule, so you see how it works.

Reference sketch (not run):
```nginx
map $http_x_correlation_id $correlation_id {
    default $http_x_correlation_id;
    ""      $request_id;
}

server {
    listen 80;

    location /v1/skeleton/ {
        proxy_pass http://core:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Correlation-Id $correlation_id;
        add_header X-Correlation-Id $correlation_id always;
    }
}
```

**Done when:** one `curl` to the gateway returns a response containing the correlation ID, and the same ID appears in the gateway's, `core`'s, and `ticketing`'s logs. This is the main P0 exit criterion.

### P0.9 Stretch: outbox to RabbitMQ to inbox demo (M, optional)

**Goal:** exercise the P0 tables end to end. Skip it if time is short; it is repeated properly in P1.

- [ ] `core` writes a `skeleton.ping` event to `outbox_events` in the same transaction as a trivial change.
- [ ] A relay claims it with the lease query from `schema-p0.md` section 4.1, publishes it with a confirm, and marks it published.
- [ ] `ticketing` consumes it, inserts into `inbox_messages` in one transaction, and acknowledges after commit.
- [ ] Redelivering the same message changes nothing.

**Done when:** sending the same message twice results in exactly one inbox row and one processing.

### P0.10 Exit review and ADRs (S)

- [ ] Walk through the exit criteria in section 1 and tick each one with evidence (command output or log lines).
- [ ] Write the ADRs in `docs/adr/`. Copy the five existing decisions from `PRD-engineering.md` section 4 (small set of services, identity and catalog together, no separate orders service, RabbitMQ, gateway) as `0001` to `0005`, then add:
  - 0006 Monorepo with one Go module
  - 0007 Clean architecture per service and the dependency rules
  - 0008 Database per service, and the outbox with a lease
  - 0009 Code generation tools for protobuf and OpenAPI (choose in P0.2)
  - 0010 UUIDv7 library (and add it to `dependencies.md`)
  - 0011 Logging library
- [ ] Update the "Current phase" line in `AGENTS.md` to P1.

**Done when:** all boxes in section 1 are ticked and the progress log is up to date.

---

## 4. Database foundation: SQL and migrations

These files were run against PostgreSQL 16.2 and passed 24 checks (migrations applied as each service role, constraints, concurrent outbox claiming, duplicate inbox and idempotency inserts, cross-database isolation, down and re-up). That is a first validation only; your repository's own tests in section 4.5 are the real gate. The design reasoning is in `docs/schema-p0.md`; if the two ever differ, `schema-p0.md` wins.

### 4.1 Bootstrap script

File: `deploy/compose/postgres/init/01_databases.sh` (development only; real environments use secrets). It runs once on first start with an empty data volume. Make it executable.

```bash
#!/bin/bash
# Dev-only bootstrap, run once by the postgres container on first start (empty data volume).
# Creates one database and one login role per service, and blocks cross-database access.
set -euo pipefail

for svc in core ticketing payment notification discovery; do
  pw_var="DB_PASSWORD_$(echo "$svc" | tr '[:lower:]' '[:upper:]')"
  pw="${!pw_var:-${svc}_dev_password}"
  psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<SQL
CREATE ROLE ${svc}_svc LOGIN PASSWORD '${pw}';
CREATE DATABASE ${svc} OWNER ${svc}_svc;
REVOKE ALL ON DATABASE ${svc} FROM PUBLIC;
GRANT CONNECT ON DATABASE ${svc} TO ${svc}_svc;
SQL
done
```

### 4.2 Migration files

Each service has `services/<service>/migrations/0001_infrastructure.up.sql` and `.down.sql`. The up file is the listed table blocks in this order: outbox, inbox, idempotency.

| Service | Tables in `0001_infrastructure` |
|---|---|
| `core` | `outbox_events` |
| `ticketing` | `outbox_events`, `inbox_messages`, `idempotency_keys` |
| `payment` | `outbox_events`, `inbox_messages`, `idempotency_keys` |
| `notification` | `inbox_messages` |
| `discovery` | none (database and role exist, empty) |

**Table block: `outbox_events`**
```sql
CREATE TABLE outbox_events (
    id              UUID        NOT NULL,
    event_type      TEXT        NOT NULL,
    schema_version  INTEGER     NOT NULL DEFAULT 1,
    subject         TEXT        NOT NULL,
    correlation_id  TEXT        NOT NULL,
    payload         JSONB       NOT NULL,
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at    TIMESTAMPTZ,
    attempts        INTEGER     NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_until    TIMESTAMPTZ,
    last_error      TEXT,
    CONSTRAINT pk_outbox_events PRIMARY KEY (id),
    CONSTRAINT ck_outbox_events_event_type CHECK (length(event_type) > 0),
    CONSTRAINT ck_outbox_events_schema_version CHECK (schema_version > 0),
    CONSTRAINT ck_outbox_events_attempts CHECK (attempts >= 0)
);

CREATE INDEX ix_outbox_events_pending
    ON outbox_events (next_attempt_at, occurred_at)
    WHERE published_at IS NULL;

CREATE INDEX ix_outbox_events_published_at
    ON outbox_events (published_at)
    WHERE published_at IS NOT NULL;
```

**Table block: `inbox_messages`**
```sql
CREATE TABLE inbox_messages (
    consumer    TEXT        NOT NULL,
    message_id  UUID        NOT NULL,
    event_type  TEXT        NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT pk_inbox_messages PRIMARY KEY (consumer, message_id),
    CONSTRAINT ck_inbox_messages_consumer CHECK (length(consumer) > 0)
);

CREATE INDEX ix_inbox_messages_received_at
    ON inbox_messages (received_at);
```

**Table block: `idempotency_keys`**
```sql
CREATE TABLE idempotency_keys (
    scope            TEXT        NOT NULL,
    idempotency_key  TEXT        NOT NULL,
    operation        TEXT        NOT NULL,
    request_hash     TEXT        NOT NULL,
    status           TEXT        NOT NULL DEFAULT 'in_progress',
    response_status  INTEGER,
    response_body    JSONB,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at     TIMESTAMPTZ,
    expires_at       TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_idempotency_keys PRIMARY KEY (scope, idempotency_key),
    CONSTRAINT ck_idempotency_keys_status CHECK (status IN ('in_progress', 'completed')),
    CONSTRAINT ck_idempotency_keys_key_length CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    CONSTRAINT ck_idempotency_keys_completed CHECK ((status = 'completed') = (response_status IS NOT NULL))
);

CREATE INDEX ix_idempotency_keys_expires_at
    ON idempotency_keys (expires_at);
```

**Down files** (drop in reverse order, only the tables that service has):

| Service | `0001_infrastructure.down.sql` |
|---|---|
| `core` | `DROP TABLE IF EXISTS outbox_events;` |
| `ticketing`, `payment` | `DROP TABLE IF EXISTS idempotency_keys;` then `DROP TABLE IF EXISTS inbox_messages;` then `DROP TABLE IF EXISTS outbox_events;` |
| `notification` | `DROP TABLE IF EXISTS inbox_messages;` |

### 4.3 Rules for migrations (now and later)

- Tool: `golang-migrate`. Files are named `NNNN_description.up.sql` and `.down.sql`, in each service's own `migrations/` folder.
- Run migrations as the service's own role, never as the superuser.
- Never edit a migration that has already been applied; add a new one.
- Keep changes backward compatible (expand, migrate, contract), and make every migration reversible unless there is a stated reason.
- `golang-migrate` manages its own `schema_migrations` table. Do not edit it by hand, except to clear a "dirty" state with `migrate ... force <version>` after you have fixed the cause.
- P1 migrations continue the numbering: `0002_...` for `core`, `0002_...` for `ticketing`, and so on, each with the same naming rule.

### 4.4 Running migrations

File: `tools/migrate.sh` (checked for shell syntax only, not run against a live database). Passwords come from the same `DB_PASSWORD_<SERVICE>` variables as the init script.

```bash
#!/bin/bash
# Usage: tools/migrate.sh up | tools/migrate.sh down 1 | tools/migrate.sh version
# Runs golang-migrate for every Go service that has a migrations folder,
# connecting as that service's own role (never the Postgres superuser).
set -euo pipefail

cmd="${1:-up}"
shift || true
host="${DB_HOST:-localhost}"
port="${DB_PORT:-5432}"

for svc in core ticketing payment notification; do
  dir="services/${svc}/migrations"
  if [ ! -d "$dir" ]; then
    echo "== ${svc}: no migrations folder, skipping"
    continue
  fi
  pw_var="DB_PASSWORD_$(echo "$svc" | tr '[:lower:]' '[:upper:]')"
  pw="${!pw_var:-${svc}_dev_password}"
  echo "== ${svc}: migrate ${cmd} $*"
  migrate -path "$dir" -database "postgres://${svc}_svc:${pw}@${host}:${port}/${svc}?sslmode=disable" "$cmd" "$@"
done
```

Make targets:
- `make migrate` runs `tools/migrate.sh up`.
- `make migrate-down` runs `tools/migrate.sh down 1`.
- For one-off commands: `tools/migrate.sh version`.

### 4.5 Tests for the database foundation

Put them in `tests/db/`. They use a real Postgres through testcontainers, not mocks, and run as part of `make check`.

1. **Apply, reverse, reapply:** for each of the four services, up, tables exist, down, tables gone, up again.
2. **Exact tables:** each service has only the tables in the table above (plus `schema_migrations`).
3. **Constraints reject bad rows:** empty `event_type`; negative `attempts`; a `completed` idempotency key without a response status; an `in_progress` key with one; an empty key.
4. **Outbox claim:** 200 pending rows and 4 concurrent workers: no row claimed twice, all 200 claimed; leased rows are not claimed again until the lease expires.
5. **Inbox:** 20 concurrent inserts of the same `(consumer, message_id)` give exactly one success; the same message ID for a different consumer is accepted.
6. **Idempotency:** 20 concurrent inserts of the same `(scope, idempotency_key)` give exactly one success, and that row can then be completed with a stored response.
7. **Isolation:** `ticketing_svc` cannot connect to the `core` database, and `notification_svc` cannot connect to the `ticketing` database.

---

## 5. What `make check` runs by the end of P0

| Part | What it does |
|---|---|
| Lint | `golangci-lint` including the import-boundary rule |
| Tests | Unit tests and the integration tests in `tests/db/` |
| Contract validation | Checks `contracts/` files (the skeleton contracts only, in P0) |
| Generated-code check | `make gen`, then fails if `gen/` changed |

CI runs the same command.

---

## 6. Common problems

- **Init script did not run, or role or database missing:** the Postgres data volume already existed. Run `make reset` (this deletes local data).
- **Another service cannot connect to RabbitMQ:** the default `guest` user is localhost-only; use the custom user from `.env`.
- **A migration says "dirty":** a migration failed halfway. Fix the cause, then `migrate ... force <version>` to the last good version and rerun.
- **Port already in use:** another Postgres or RabbitMQ is running locally; stop it or change the port in `.env`.
- **Tests fail with a Docker error:** testcontainers needs the Docker socket available to your user.
- **The assistant wants to add a package:** it must be on `docs/dependencies.md`. If not, it should ask; decide, write the ADR, and add it to the list.

---

## 7. After P0

When every box in section 1 is ticked, set `Current phase` in `AGENTS.md` to P1 and start with the auth slice in `core` (users, auth identities, login codes, refresh tokens). Its schema and migrations are the next document to write.
