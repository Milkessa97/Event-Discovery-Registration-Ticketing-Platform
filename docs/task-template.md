# Task template for the AI assistant

Copy the block below into the assistant for every task. Fill in every field. If a field does not apply, write "none" rather than deleting it. Start the message with: **"Read AGENTS.md first."**

## How to use it

1. One task at a time. If it needs more than about five files, split it.
2. Keep **Mode: plan only** for the first message. Read the plan before replying "approved".
3. Reject any plan that touches files you did not list, adds a dependency, or changes `contracts/`.
4. When the work is done, check the pasted `make check` output yourself. If it is missing, ask for it.

## Template

```
Read AGENTS.md first.

# Task: <short title>

Phase: P_            (must match the "Current phase" in AGENTS.md)
Requirement IDs: <e.g. REG-3, TKT-7>
Mode: PLAN ONLY. Do not write code until I reply "approved".

## Goal
<One or two sentences: what should exist when this is done?>

## Contracts involved
- <path in contracts/>  (read only, or: you may change it because ...)

## Files you may change
- <path>
- <path>

## Files you must not change
- contracts/ and gen/ (unless listed above)
- any migration that has already been applied
- <anything else risky>

## Rules that apply here
- <e.g. R1 overselling guard, outbox for events, Idempotency-Key, money as integer minor units>

## Acceptance tests (must exist and pass)
- <TestName>: <what it proves>
- <TestName>: <what it proves>

## Out of scope
- <things the assistant must NOT do in this task>

## Report back with
- files changed
- commands run, with real output (`make check`)
- what is left
- anything you were unsure about
```

## Filled example

```
Read AGENTS.md first.

# Task: Free registration with capacity (open mode)

Phase: P1
Requirement IDs: REG-2, REG-6, TKT-1, TKT-7
Mode: PLAN ONLY. Do not write code until I reply "approved".

## Goal
Let a logged-in user register for an event with a free ticket type in open mode.
The registration is confirmed immediately and a ticket with a unique ID is created.
Capacity must never be exceeded, even under concurrent requests.

## Contracts involved
- contracts/openapi/ticketing/v1.yaml: POST /v1/events/{eventId}/registrations (read only)

## Files you may change
- services/ticketing/internal/domain/registration.go (new)
- services/ticketing/internal/app/register.go (new)
- services/ticketing/internal/adapters/http/v1/registrations.go (new)
- services/ticketing/internal/adapters/postgres/registrations.go (new)
- services/ticketing/migrations/0003_registrations.sql (new)
- matching *_test.go files

## Files you must not change
- contracts/ and gen/
- migrations 0001 and 0002
- anything under libs/ (ask first if you think a change is needed)

## Rules that apply here
- R1: reserve capacity with one atomic conditional UPDATE plus a CHECK constraint
- R2: Idempotency-Key with a unique constraint on (user_id, key)
- Write the registration.confirmed and ticket.issued events to the outbox in the same transaction
- One active registration per user per event (unique constraint, not only an application check)

## Acceptance tests (must exist and pass)
- TestConcurrentRegistrations_NeverExceedCapacity: 200 parallel requests for 50 seats give exactly 50 confirmed and 150 rejected with 409
- TestSameIdempotencyKey_ReturnsSameResponse: repeating the request returns the original response and creates one registration
- TestSecondRegistrationSameUser_Returns409
- Tests run against a real Postgres (testcontainers), not mocks

## Out of scope
- approval or application modes, waitlist, paid tickets, notifications, QR signing

## Report back with
- files changed
- commands run, with real output (`make check`)
- what is left
- anything you were unsure about
```

## Your review checklist for each diff

- Does it only touch files you listed?
- Are there new dependencies, new services, or changes under `contracts/` that you did not approve?
- Are tests added, and do they test behavior (not just that the code runs)?
- Did any existing test, contract, or constraint get edited? If yes, why?
- For anything near money, inventory, tickets, or check-in: read it line by line, or bring the diff to a stronger model or a second review before merging.
- Is the `make check` output real and complete?
