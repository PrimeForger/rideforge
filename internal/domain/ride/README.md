# Ride Domain (`internal/domain/ride`)

## Purpose
Encapsulates the ride lifecycle state machine, offer tracking, pricing models, and ride entity invariants. Pickup coordinates are part of persisted ride state so demand recovery can derive the correct cell.

## Public Interface
`Ride` entity, `Status` enum (`RideRequested`, `RideMatching`, `RideOffered`, `RideAccepted`, `RideDriverArrived`, `RideInProgress`, `RideCompleted`, `RideCancelled`, `RideExpired`), and `OfferStatus`.

`Ride.AdvanceAssigned`, `ErrAssignmentOwnership`, `ErrLifecycleTransition`.

## Dependencies
`github.com/google/uuid`, `time`. Pure domain.

## Invariants & Gotchas

REQUESTED may transition to MATCHING_FAILED when its persisted overall matching deadline expires before dispatch begins.
MATCHING can transition to terminal MATCHING_FAILED after unsuccessful bounded matching. This does not imply cancellation, payment or refund behavior; ADR-0031 records the provisional prelaunch policy.
Terminal states (`RideCompleted`, `RideCancelled`, `RideExpired`) are final and cannot transition back to active states. A ride can only be accepted if currently in `RideOffered` state.

Stage 8.5B.3 readiness contract:

`Ride.AdvanceAssigned(driverID, next)` accepts only ARRIVED/STARTED/COMPLETED, verifies assignment ownership and preserves transition order. Exact-state duplicates are no-ops; older transitions cannot reopen later/terminal states. `ErrAssignmentOwnership` and `ErrLifecycleTransition` are domain errors. Matching deadlines do not govern accepted trips.

## Human-Approval Required
Yes. Governs the core business entity, payment triggers, and lifecycle state transitions.

## Related ADRs
ADR-0004 (Domain-Driven Design), ADR-0015 (Smart Dispatch & Stand Dispatch), ADR-0019 (Data Consistency).

## Known Issues / Tech Debt
Multi-stop trips and route waypoint updates during transit are not yet implemented.
