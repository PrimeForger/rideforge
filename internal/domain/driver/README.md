# Driver Domain (`internal/domain/driver`)

## Purpose
Encapsulates the driver entity, lifecycle state machine, status transitions, offline reasons, and driver quality metrics.

## Public Interface
`Driver` entity, `Status` enum (`StatusOffline`, `StatusOnline`, `StatusBusy`), offline reason constants, and driver quality metrics.

## Dependencies
`time`, `github.com/google/uuid`. Pure domain logic.

## Invariants & Gotchas
Driver state transitions must be strictly enforced. A driver can be assigned only from StatusOnline. A paused or offline driver cannot receive offers.
`Driver.StatusRevision` is persisted by PostgreSQL and increments on status writes. Redis uses it to reject delayed availability projections; location sequence ordering remains separate.

Stage 8.5B.3 readiness contract:

Driver-only `CompleteRide` was removed: availability cannot complete an authoritative ride. `IsAvailable` checks StatusOnline; PostgreSQL active-assignment, regional-grant and fresh-location checks remain separate requirements. Completion preserves OFFLINE; BUSY can return to ONLINE intent only through RideService's atomic ride operation.

## Human-Approval Required
Yes. Driver lifecycle states directly affect dispatch eligibility, lock safety, and driver operations.

## Related ADRs
ADR-0004 (Domain-Driven Design), ADR-0010 (Driver Location Storage Strategy), ADR-0015 (Smart Dispatch & Stand Dispatch).

## Known Issues / Tech Debt
Driver ratings and acceptance rate calculations are static structs; streaming metric computation will be added in Phase 2.
