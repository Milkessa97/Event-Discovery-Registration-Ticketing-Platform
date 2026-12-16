# ADR-0003: Keep orders, holds, and inventory together in `ticketing`

**Date:** 2026-12-08
**Status:** Accepted (from `PRD-engineering.md` section 4.2)

## Context

Preventing overselling (`sold + held <= capacity`) requires reserving inventory, creating a hold, and creating an order or confirmed registration atomically.

## Decision

Do **not** create a separate `orders` or `inventory` service. Keep `ticket_types`, `holds`, `orders`, `order_items`, `tickets`, `check_ins`, `refunds` (business side), `waitlist`, and `certificates` together inside `ticketing`.

## Consequences

**Positive:**
- Capacity checks and order creation happen in a single local PostgreSQL ACID transaction (`UPDATE ... WHERE sold + held + n <= capacity` + `CHECK` constraint), avoiding distributed locks or two-phase commit on the hottest path.
- Simplifies the checkout saga: `ticketing` orchestrates `payment` without coordinating a third inventory service.

**Negative / Trade-offs:**
- `ticketing` carries the broadest domain surface and the highest concurrency sensitivity, requiring strict internal modularization and concurrency tests (`R1`, `R5`, `R6`–`R9`).
