# ADR-0005: Reverse-proxy gateway (NGINX in Compose, Gateway API in Kubernetes)

**Date:** 2026-12-08
**Status:** Accepted (from `PRD-engineering.md` sections 4.4 and 4.7)

## Context

External clients need a single entry point for routing, TLS termination, coarse rate limiting, request limits, and `X-Correlation-Id` propagation, without creating a custom gateway microservice or relying on the retired community Ingress NGINX controller.

## Decision

Use a standard **reverse-proxy gateway**: **NGINX** in Docker Compose (`deploy/compose/nginx/nginx.conf`) and Kubernetes **Gateway API** (`Gateway` and `HTTPRoute` resources) in Phase P6. Do not build a custom gateway/BFF service, and never use the retired Ingress NGINX controller. Every backend service validates JWTs and enforces organization-scoped permissions independently.

## Consequences

**Positive:**
- Zero custom gateway application code to maintain; clean separation between edge concerns (routing, coarse rate limits, correlation ID injection) and service authorization.
- Internal gRPC endpoints (`ticketing:9090`, `payment`, etc.) stay completely unexposed outside the cluster network.

**Negative / Trade-offs:**
- Screens that need data from multiple services (e.g., event page + ticket types + my registration) are composed by the Next.js frontend rather than a BFF.
- Per-IP gateway rate limits must stay permissive enough for shared campus Wi-Fi / CGNAT, paired with per-user Redis rate limits inside services (tracked for P1).
