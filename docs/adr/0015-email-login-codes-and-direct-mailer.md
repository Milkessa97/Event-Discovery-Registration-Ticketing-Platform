# ADR-0015: Email login codes and direct `net/smtp` mailer in `core`

**Date:** 2026-12-16
**Status:** Accepted

## Context

`API-CONTRACT-DRAFT.md` v0.2 replaced phone SMS OTP with emailed 6-digit login codes (`/v1/auth/login-codes`) and replaced direct team-member addition with email invitations (`/v1/organizations/{id}/invitations`). Sending login codes or raw invite tokens through RabbitMQ would expose secrets in the broker and couple synchronous login UX to the asynchronous `notification` service (which is deferred until P4).

## Decision

1. **`core` sends secret-bearing emails directly** (6-digit login codes and team invitation links) through a narrow **`Mailer` port** (`Send(ctx, EmailMessage)`), **always after committing the database transaction** and with bounded outbound timeouts.
2. Templates are rendered inside Go via `html/template` so switching delivery providers requires zero template changes.
3. The production/pilot adapter uses Go's standard library **`net/smtp`** (compatible with Mailpit in Docker Compose dev and Brevo/Resend/SES SMTP relays via `.env`); unit tests use an in-memory fake mailer.
4. Contact details (`email`, `phone`) and secrets are never placed inside RabbitMQ events.

## Consequences

**Positive:**
- Zero external Go email SDK dependencies and instant end-to-end verification in Docker Compose via Mailpit (`:8025` inbox UI) without external accounts or daily script quotas.
- Login and invitations work in P1 long before the `notification` service is built in P4.

**Negative / Trade-offs:**
- `core` handles synchronous SMTP call latency/errors for login codes and invitations (mitigated by strict timeouts and Redis rate limiting on `/v1/auth/login-codes`).
- Switching from SMTP to an HTTP email API later requires adding one adapter implementing `Mailer`.
