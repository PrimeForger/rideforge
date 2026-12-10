# Location Application Services

## Purpose

Coordinates driver location updates, H3 indexing, and location recovery or reconciliation workflows.

## Public Interface

`DriverLocationService`, `H3RecoveryService`, `H3ReconciliationWorker`, and location validation errors.

## Dependencies

`internal/config`, `internal/domain`, `internal/infrastructure/geo`, `internal/infrastructure/redis`, `internal/ports`, OpenTelemetry, and UUID.

## Invariants & Gotchas

`ProcessLocation` is shared by authenticated HTTP and WebSocket location requests. It validates coordinates, accuracy, motion metadata, and the positive session sequence before one Redis mutation checks the current location session, accepted sequence, and ONLINE/BUSY projection while updating accepted metadata and heartbeat; only ONLINE updates GEO, H3 and live-online supply. Duplicate, stale, obsolete-session, and ineligible results are explicit. Recovery pages PostgreSQL driver statuses, then repairs H3 and GEO atomically only for an exact fresh Redis accepted session, sequence, revision, and coordinate snapshot. PostgreSQL-only coordinates are never restored after Redis loss. Each run also sweeps a bounded page of H3 and GEO orphans. The realtime adapter owns offer-routing session freshness.

Stage 8.5B.3 readiness contract:

Stage B.3 readiness distinguishes tracking from supply: ONLINE packets update eligible GEO/H3/online membership; BUSY packets retain accepted metadata/session/sequence/heartbeat but remove matching membership. OFFLINE still rejects. Completion status projection removes heartbeat/membership; a subsequent authenticated packet is required for availability. No per-GPS PostgreSQL read or second tracking index.

## Human-Approval Required

YES — location and H3 index behavior requires review.

## Related ADRs

ADR-0008, ADR-0009, ADR-0010, ADR-0019, ADR-0021.

## Known Issues / Tech Debt

Recovery runs on startup and on a timer. Multiple instances may overlap because Redis scripts fence each repair; no geographic owner or distributed lock is required. A PostgreSQL status commit can precede its Redis projection, but authoritative matching checks still reject ineligible drivers.
