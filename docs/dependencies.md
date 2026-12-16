# Approved dependencies

The AI assistant may use only the packages below. To use anything else it must verify the package exists and is maintained, propose it with a reason, and wait for approval (see AGENTS.md).

Names only: **check each project's repository for the current import path and maintenance status before first use**, and pin exact versions in `go.mod` or the lockfile. Items marked *(choose in P0)* need a short ADR in `docs/adr/` when the choice is made.

## Go services (`core`, `ticketing`, `payment`, `notification`, `discovery`)

| Purpose | Package or tool |
|---|---|
| HTTP framework | `gin-gonic/gin` |
| Postgres driver | `jackc/pgx` |
| Type-safe SQL | `sqlc` (tool) |
| Migrations | `golang-migrate/migrate` |
| RabbitMQ client | `rabbitmq/amqp091-go` |
| Redis client | `redis/go-redis` |
| gRPC and protobuf | `google.golang.org/grpc`, `google.golang.org/protobuf` |
| Protobuf and OpenAPI code generation | `buf` (protobuf), `oapi-codegen` v2 (Go OpenAPI) |
| JWT and JWKS | *(choose in P0)* `golang-jwt/jwt` and/or `lestrrat-go/jwx` |
| Logging | Go standard library `log/slog` |
| UUIDv7 | `google/uuid` (`uuid.NewV7()`) |
| Testing | `stretchr/testify`, `testcontainers/testcontainers-go` |
| Metrics and tracing | `prometheus/client_golang`, OpenTelemetry Go SDK |
| Email sending | *(choose with the email provider)* |

## Frontend (`web`)

Next.js, React, TypeScript, `openapi-typescript` (generated API types). UI component library and styling approach: *(choose before the first screen)*.

## Tooling

Docker, Docker Compose, Kustomize, k6, `golangci-lint`, GitHub Actions.

## Not approved (ask first)

Any ORM for the Go services, any second HTTP framework, any message broker other than RabbitMQ, any service mesh, and any package that is not on this list.
