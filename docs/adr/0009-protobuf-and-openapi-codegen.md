# ADR-0009: Code generation tools for Protobuf (`buf`) and OpenAPI (`oapi-codegen`)

**Date:** 2026-12-16
**Status:** Accepted

## Context

`AGENTS.md` requires a contract-first workflow where `contracts/` (OpenAPI YAML, Protobuf `.proto`, JSON event schemas) is the source of truth, `gen/` holds committed generated code, and `make check` fails if `make gen` produces a diff. We needed deterministic, CI-friendly Go code generation tools for Protobuf/gRPC and OpenAPI.

## Decision

- **Protobuf / gRPC:** Use **`buf` v2** (`buf.yaml`, `buf.gen.yaml`) invoking local `protoc-gen-go` and `protoc-gen-go-grpc` binaries (pinned in CI and local `GOPATH/bin`), outputting to `gen/proto/`. Use `buf lint` (`STANDARD`) for contract linting.
- **OpenAPI (Go):** Use **`oapi-codegen` v2** (`gin-server` + `models`), outputting to `gen/openapi/`. (`openapi-typescript` remains planned for `web/`.)

## Consequences

**Positive:**
- Using local `protoc-gen-go` / `protoc-gen-go-grpc` plugins lets `buf generate` run 100% offline in both local dev and CI without depending on remote plugin execution.
- Generated `ServerInterface` and `PingServiceServer`/`Client` interfaces make contract drift a Go compile error.

**Negative / Trade-offs:**
- Developers and CI must install `buf`, `protoc-gen-go`, `protoc-gen-go-grpc`, and `oapi-codegen` at pinned versions.
- Avoiding `format: uuid` in OpenAPI specs (or later approving `github.com/oapi-codegen/runtime`) is needed to control extra runtime imports in generated files.
