# ADR-0002: Merge identity and event catalog into `core`

**Date:** 2026-12-08
**Status:** Accepted (from `PRD-engineering.md` section 4.2)

## Context

Event creation, publishing, organization management, memberships, and public profile pages almost always require looking up user identities, organization roles, and authorization scopes on every request.

## Decision

Keep **identity/auth, organizations, memberships, follows, and events** together inside a single `core` service rather than splitting `auth`/`users` from `events`.

## Consequences

**Positive:**
- Eliminates synchronous service-to-service calls on nearly every organizer and public page request.
- Organization-scoped authorization checks can join `organization_members` and `events` locally in one database.

**Negative / Trade-offs:**
- `core` owns both auth/JWKS issuance and event CRUD; if auth later needed independent scaling or dedicated security isolation, it would have to be extracted explicitly.
