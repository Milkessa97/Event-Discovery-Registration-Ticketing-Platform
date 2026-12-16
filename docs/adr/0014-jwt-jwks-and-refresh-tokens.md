# ADR-0014: JWT (`golang-jwt/jwt/v5` + `EdDSA`), internal JWKS, and rotating refresh cookies

**Date:** 2026-12-16
**Status:** Accepted

## Context

`core` authenticates users and issues tokens, while `ticketing`, `payment`, `notification`, and `discovery` validate caller identity on every HTTP request without calling `core` synchronously on the hot path. We need a simple, verifiable JWT library from `docs/dependencies.md`, a compact public-key representation for JWKS, and safe browser session rotation.

## Decision

1. Use **`github.com/golang-jwt/jwt/v5` (`v5.3.1`)** signed with **Ed25519 (`EdDSA`)** via Go's standard library `crypto/ed25519`.
2. `core` exposes public verification keys at **`GET /.well-known/jwks.json`** (OKP/Ed25519 JWK set, internal-only and blocked at the NGINX gateway). `libs/authn` fetches, caches, and validates JWTs across all services.
3. Short-lived access tokens stay in memory on `web/`; refresh tokens are stored hashed in `core.refresh_tokens` with a `family_id`, issued via `HttpOnly`, `SameSite` cookies, rotated on `/v1/auth/refresh`, and entire families are revoked if reuse is detected.
4. Organization permissions are **not** cached long-term inside JWTs for downstream services: `ticketing` checks its local `organization_members_rm` populated from `core` `organization.member_changed` events so revoked staff lose access promptly.

## Consequences

**Positive:**
- Tiny 32-byte Ed25519 keys, trivial 6-field JWK JSON (`kty`, `crv`, `x`, `kid`, `use`, `alg`), fast signature verification, and zero heavy JWK framework overhead.
- Refresh token reuse detection limits session hijacking blast radius.

**Negative / Trade-offs:**
- `core` and `libs/authn` implement the small JWK JSON serialization and TTL/unknown-`kid` refresh cache directly rather than delegating to `lestrrat-go/jwx`.
- Between `organization.member_changed` emission and `ticketing` inbox commit, there is brief eventual consistency (~milliseconds in normal operation).
