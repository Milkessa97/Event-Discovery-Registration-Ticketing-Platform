# ADR-0017: Presigned upload port and minimal Next.js + Tailwind `web/` stack

**Date:** 2026-12-16
**Status:** Accepted

## Context

Event pages and organization profiles accept images (`POST /v1/uploads/presign`) and need SSR Open Graph previews for shared links on Telegram (`G1` / `DSC-6`). At the same time, local development runs inside a memory-constrained Docker Desktop VM on Windows, and `AGENTS.md` forbids over-designing the minimal 4-screen `web/` PWA before the first real event pilot.

## Decision

1. **Uploads behind a `PresignStorage` port:** `POST /v1/uploads/presign` keeps the browser-direct presigned `PUT` contract (enforcing MIME type and max size). In P1 local development, it uses an **HMAC-SHA256 signed dev upload handler** in `core` + Compose volume served by NGINX—saving ~250 MB RAM and avoiding premature AWS/MinIO dependencies. In deployment, it swaps to Cloudflare R2 / S3 (`aws-sdk-go-v2/service/s3`) without changing OpenAPI contracts or frontend code.
2. **Frontend stack:** Next.js (App Router), React, TypeScript, **`openapi-typescript`** for contract-generated types, and **Tailwind CSS** with semantic HTML (no heavy UI component library such as MUI or Chakra).
3. Public `/events/[slug]` and `/orgs/[slug]` pages render via Next.js SSR with Open Graph metadata slots, and UI sections follow the "hide what is empty" convention.

## Consequences

**Positive:**
- Zero extra Compose container RAM for object storage in P1 while keeping real presigned `PUT` semantics in contracts and frontend code.
- Minimal JS/CSS payload for slow mobile networks and low-end Android scanners, plus clean SSR previews for Telegram links.

**Negative / Trade-offs:**
- Automatic image resizing (`thumb`, `card`, `full` variants) is deferred past P1; dev uploads store one bounded image size referenced across variant URLs until an object-storage/CDN transform pipeline is wired.
