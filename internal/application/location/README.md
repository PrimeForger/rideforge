# Location Application Services

## Purpose

Coordinates driver location updates, H3 indexing, and location recovery or reconciliation workflows.

## Public Interface

`DriverLocationService`, `H3RecoveryService`, `H3ReconciliationWorker`, and location validation errors.

## Dependencies

`internal/config`, `internal/domain`, `internal/infrastructure/geo`, `internal/infrastructure/redis`, `internal/ports`, OpenTelemetry, and UUID.

## Invariants & Gotchas

`ProcessLocation` is shared by authenticated HTTP and WebSocket location requests. It validates coordinates, accuracy, motion metadata, and the positive session sequence before one Redis mutation checks the current location session, accepted sequence, and ONLINE projection while updating GEO, H3, metadata, heartbeat, and the live-online set. Duplicate, stale, obsolete-session, and ineligible results are explicit. Recovery pages PostgreSQL driver statuses, then repairs H3 and GEO atomically only for an exact fresh Redis accepted session, sequence, revision, and coordinate snapshot. PostgreSQL-only coordinates are never restored after Redis loss. Each run also sweeps a bounded page of H3 and GEO orphans. The realtime adapter owns offer-routing session freshness.

## Human-Approval Required

YES — location and H3 index behavior requires review.

## Related ADRs

ADR-0008, ADR-0009, ADR-0010, ADR-0019, ADR-0021.

## Known Issues / Tech Debt

Recovery runs on startup and on a timer. Multiple instances may overlap because Redis scripts fence each repair; no geographic owner or distributed lock is required. A PostgreSQL status commit can precede its Redis projection, but authoritative matching checks still reject ineligible drivers.
