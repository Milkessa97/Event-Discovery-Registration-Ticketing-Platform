# ADR-0016: Ed25519 QR signatures and offline check-in conflict policy

**Date:** 2026-12-16
**Status:** Accepted

## Context

Campus and hub venues in Ethiopia frequently have unstable cellular or Wi-Fi connectivity at event entrances. Check-in staff need to scan tickets on low-end Android phones offline, detect forged or cancelled tickets locally, prevent double check-ins online (`R6`), and resolve simultaneous scans across multiple offline scanners (`R7`).

## Decision

1. **Separate Ed25519 signing keys for QR codes:** `ticketing` signs each ticket's compact QR payload (`ticket_id`, `event_id`, `user_id`, `key_id`, Ed25519 signature) with an Ed25519 keypair separate from `core`'s JWT keys, publishing public keys at `GET /v1/checkin/keys`.
2. **Signed offline manifest:** before an event starts, scanners download `GET /v1/events/{eventId}/checkin/manifest` and verify signatures locally using Web Crypto / Ed25519 in the browser.
3. **Online race guard (`R6`):** single-scan check-in executes `UPDATE tickets SET status = 'used', checked_in_at = $3, ... WHERE id = $1 AND event_id = $2 AND status = 'valid' AND checked_in_at IS NULL RETURNING ...`.
4. **Offline sync policy (`R7`):** `POST /v1/events/{eventId}/checkins/batch` locks the `tickets` row (`SELECT ... FOR UPDATE`), validates signatures and timestamps, applies the **earliest valid `scanned_at`** as the winner, rejects exact `(device_id, scanned_at)` retries as idempotent duplicates, and logs multi-device conflicts into append-only `checkin_conflicts`.

## Consequences

**Positive:**
- Authenticity and ticket-to-event binding are cryptographically verified without network access.
- Rotating JWT keys never invalidates printed or cached attendee QR tickets, and compromising check-in key metadata does not touch auth.
- `R6` and `R7` invariants are enforced atomically in Postgres.

**Negative / Trade-offs:**
- Two offline scanners without connectivity cannot stop a shared screenshot from passing at both doors until sync; both scans are recorded in `checkin_conflicts` for staff audit.
- Revocations made after a scanner downloads its manifest aren't visible until the scanner refreshes its manifest.
