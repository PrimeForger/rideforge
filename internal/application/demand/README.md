# Demand Application Services

## Purpose

Coordinates ride demand projection, recovery, reconciliation, and demand event processing.

## Public Interface

`DemandService`, `DemandRecoveryService`, `DemandReconciliationWorker`, and `ProcessProjection`.

## Dependencies

`internal/domain`, `internal/application/events`, `internal/ports`, Zap, and UUID. H3 cell calculation is supplied through a port.

## Invariants & Gotchas
`ride.matching_failed` invokes current-state, version-fenced demand projection, removing terminal matching demand. Scheduled redispatch remains MATCHING and retains active demand.

Projection treats a Kafka event as a ride identifier and reads current PostgreSQL status, pickup, and version. Redis atomically fences each ride version with its H3 membership; a delayed event or older recovery page cannot overwrite a newer applied version. Recovery processes one bounded active-ride page and one bounded Redis active-member page per invocation, retrying failed work on the next pass. Terminal or missing rides are removed. Demand is membership-based, so duplicate workers cannot increment an independent counter. Redis loss can temporarily empty demand until PostgreSQL recovery repopulates it.

Stage 8.5B.3 readiness contract:

ride.completed also invokes the existing version-fenced current-state projection. A stale requested/completion event reads current PostgreSQL state and cannot reactivate terminal demand. No new demand key or projection framework.

## Human-Approval Required

YES — demand projection, recovery, and reconciliation changes require review.

## Related ADRs

ADR-0019, ADR-0020, ADR-0021, ADR-0022.

## Known Issues / Tech Debt

Redis and PostgreSQL are not an atomic transaction; a committed transition may precede its projection. The worker runs at startup and on a timer. An active ride arriving behind the current UUID cursor is picked up on the next complete scan or through its event.
