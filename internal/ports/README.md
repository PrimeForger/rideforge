# Domain & Application Ports (`internal/ports`)

## Purpose
Defines the abstract interface contracts (inbound and outbound ports) that decouple business logic from databases, message queues, caches, and external networks.

## Public Interface
`DriverOfflineCommander.GoOfflineIfOnline` and `DriverRepository.MarkOfflineIfOnlineTx` provide conditional recovery so duplicate worker scans cannot create duplicate authoritative transitions.

`OfferDeliveryReader` returns PostgreSQL-eligible pending offers for routed delivery and bounded reconnect recovery. `OfferDeliveryTelemetry` records routing attempts, socket writes, provider acceptance, failures, and generation-bound client ACKs without granting offer validity.

Interfaces include `RideRepository`, `DriverRepository`, `OfferExpirationRepository`, `OutboxRepository`, `DriverLocker`, `H3DriverIndex`, `RealtimeDriverCache`, `CellDemandStore`, `CellOccupancyStore`, `LocalityRepository`, `LocalityResolver`, `LocalityBoundaryIndexer`, `H3CellResolver`, `SurgePolicyRepository`, `SurgePolicyProvider`, `SurgeObserver`, and event ports. `OutboxClaim` and `OutboxBacklog` carry claimed work and relay backlog state. `DueOffer` and `OfferExpirationResult` carry scanned offer identity and conditional transition outcomes. `RideRepository.InsertTx` separates creation from version-checked `Save` and `SaveTx` updates; `GetByIDForUpdateTx` locks a ride during acceptance. `DriverRepository.ClaimMatchingAttemptTx` provides a ride-scoped generation, optionally requiring an expected generation, and offer persistence receives that generation plus a server-selected timeout. Acceptance operations report `ErrOfferUnavailable`, `ErrDriverUnavailable`, and ride-state conflicts when their conditional writes affect no row. Demand-store cell listing supports recovery of Redis-only stale state.
`GeographicResolver`, `ServiceAreaPolicy`, and `DriverOperatingAuthorization` are separate contracts. `RideRepository.InsertWithGeographyTx` persists endpoint coordinates and resolved IDs with creation; the route policy and driver grants are rechecked by offer and acceptance orchestration.
`TransactionManager.WithinTx` coordinates one transaction through the existing SQL transaction callback contract. `NearbyDriver` carries only an ID and distance for Redis geographic discovery; it conveys no serviceability or driver authorization.

## Dependencies
`context`, standard domain packages (including locality and surge policy), and `github.com/google/uuid`. No infrastructure imports.

## Invariants & Gotchas
`SpatialRecoveryStore` combines status projection with accepted-location reads, exact-snapshot H3/GEO repair, and bounded orphan sweeps. `CellDemandStore.ProjectRideDemand` atomically fences PostgreSQL ride versions with Redis membership; `ScanDemandRides` and `RemoveMissingRide` support incremental cleanup. H3/GEO recovery writes require the current status revision and fresh accepted session, sequence, and coordinates; a stale snapshot returns a skipped result without changing spatial state.
All I/O operations accept `context.Context` first. Interfaces model domain capabilities, not storage technologies. Outbox claims return a token that must match for publication finalization or failure release; stale tokens return false without changing state. Offer expiration is conditional and returns whether a retry is eligible for the current ride generation; every offer has a required deadline and callers must commit the resulting outbox writes with the transition. Locality resolution reports unresolved and ambiguous cells explicitly so callers never select an arbitrary match.

## Human-Approval Required
Yes. Modifying port contracts impacts all infrastructure adapters and use-case orchestrators across the platform.

## Related ADRs
ADR-0002 (Architecture Style), ADR-0004 (Domain-Driven Design), ADR-0019 (Data Consistency and Transaction Boundaries).

## Known Issues / Tech Debt
Bulk batch operations on repositories currently lack streaming iterator contracts.
Several repository and transaction contracts expose `*sql.Tx`; this ties the port surface to SQL and requires a coordinated adapter-neutral transaction redesign.
