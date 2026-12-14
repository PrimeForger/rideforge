# Domain & Application Ports (`internal/ports`)

## Purpose
Defines the abstract interface contracts (inbound and outbound ports) that decouple business logic from databases, message queues, caches, and external networks.

## Public Interface

Stage 9 adds `VerifiedIdentity`, `IdentityVerifier`, `AppVerifier`, `Principal`, `IdentityRepository`, `BusinessAuthorizer`, `AbuseLimiter`, `IdentityTelemetry`, `SessionSecurityObserver`, identity error sentinels, and `WithPrincipal` / `PrincipalFromContext`.

`TransactionManager` coordinates repository transactions;
`ErrTransactionOutcomeUnknown` identifies failed commit acknowledgement without
asserting rollback.
`DriverOfflineCommander.GoOfflineIfOnline` and `DriverRepository.MarkOfflineIfOnlineTx` provide conditional recovery so duplicate worker scans cannot create duplicate authoritative transitions.

`OfferDeliveryReader` returns PostgreSQL-eligible pending offers for routed delivery and bounded reconnect recovery. `OfferDeliveryTelemetry` records routing attempts, socket writes, provider acceptance, failures, and generation-bound client ACKs without granting offer validity.
`OfferDeliveryReader.ListEligiblePage` adds bounded keyset paging by ride/driver UUID for connected-session recovery. The PostgreSQL adapter accepts page sizes 1 through 128 and applies the same current-generation, unassigned MATCHING, offer and overall-deadline predicates as individual delivery reads.

Interfaces include `RideRepository`, `DriverRepository`, `OfferExpirationRepository`, `OutboxRepository`, `DriverLocker`, `H3DriverIndex`, `RealtimeDriverCache`, `CellDemandStore`, `CellOccupancyStore`, `LocalityRepository`, `LocalityResolver`, `LocalityBoundaryIndexer`, `H3CellResolver`, `SurgePolicyRepository`, `SurgePolicyProvider`, `SurgeObserver`, and event ports. `OutboxClaim` and `OutboxBacklog` carry claimed work and relay backlog state. `DueOffer` and `OfferExpirationResult` carry scanned offer identity and conditional transition outcomes. `RideRepository.InsertTx` separates creation from version-checked `Save` and `SaveTx` updates; `GetByIDForUpdateTx` locks a ride during acceptance. `DriverRepository.ClaimMatchingAttemptTx` provides a ride-scoped generation, optionally requiring an expected generation, and offer persistence receives that generation plus a server-selected timeout. Acceptance operations report `ErrOfferUnavailable`, `ErrDriverUnavailable`, and ride-state conflicts when their conditional writes affect no row. Demand-store cell listing supports recovery of Redis-only stale state.
`GeographicResolver`, `ServiceAreaPolicy`, and `DriverOperatingAuthorization` are separate contracts. `RideRepository.InsertWithGeographyTx` persists endpoint coordinates and resolved IDs with creation; the route policy and driver grants are rechecked by offer and acceptance orchestration.
`TransactionManager.WithinTx` coordinates one transaction through the existing SQL transaction callback contract. `NearbyDriver` carries only an ID and distance for Redis geographic discovery; it conveys no serviceability or driver authorization.

`ErrRideNotFound` normalizes missing locked rides at the repository boundary; `DriverRepository.HasActiveAssignmentTx` guards availability.

## Dependencies
`context`, standard domain packages (including locality and surge policy), and `github.com/google/uuid`. No infrastructure imports.

## Invariants & Gotchas

`SessionSecurityObserver` records trusted-account session expiry/revocation outcomes without passing credentials or provider-specific types across boundaries.


`VerifiedIdentity`, `IdentityVerifier`, `AppVerifier`, `Principal`, `IdentityRepository`, `BusinessAuthorizer`, `AbuseLimiter` and `IdentityTelemetry` define Stage 9 contracts. `WithPrincipal` / `PrincipalFromContext` carry trusted internal IDs. SQL transaction types retain the existing transaction-port convention; provider types never enter domain/application code.


`TransactionManager` returns an error matching `ErrTransactionOutcomeUnknown`
when commit acknowledgement fails. Callers must retry idempotently and retain
advisory reservations rather than infer rollback. The underlying cause remains
available through Go error unwrapping.

MatchingPolicy carries persisted attempt/interval decisions; ClaimMatchingAttemptTx reports ErrMatchingBudgetExhausted without consuming a sixth generation. OfferExpirationRepository includes independent due-ride deadline operations.
`DriverLocker.Reserve` distinguishes normal contention (`false, nil`) from dependency errors. Redis-specific reply errors must be normalized inside its adapter.
Reservation owner arguments carry unique acquisition UUIDs. DriverRepository persists/loads an offer's owner and conditionally records generation-fenced matching failure; OfferExpirationResult returns the owner for cleanup.
`SpatialRecoveryStore` combines status projection with accepted-location reads, exact-snapshot H3/GEO repair, and bounded orphan sweeps. `CellDemandStore.ProjectRideDemand` atomically fences PostgreSQL ride versions with Redis membership; `ScanDemandRides` and `RemoveMissingRide` support incremental cleanup. H3/GEO recovery writes require the current status revision and fresh accepted session, sequence, and coordinates; a stale snapshot returns a skipped result without changing spatial state.
All I/O operations accept `context.Context` first. Interfaces model domain capabilities, not storage technologies. Outbox claims return a token that must match for publication finalization or failure release; stale tokens return false without changing state. Offer expiration is conditional and returns whether a retry is eligible for the current ride generation; every offer has a required deadline and callers must commit the resulting outbox writes with the transition. Locality resolution reports unresolved and ambiguous cells explicitly so callers never select an arbitrary match.

`OutboxClaim.DueAgeSeconds` is a database-clock due-to-claim age proxy. `OutboxBacklog.EligiblePending` and `OldestEligibleAgeSeconds` describe due aggregate heads whose leases permit claiming. Intentional future scheduling remains excluded from eligibility.

Stage 8.5B.3 readiness contract:

`DriverRepository.HasActiveAssignmentTx` checks accepted/arrived/started assignments under the caller's driver lock. `GetByIDTx` now locks the driver row. Ride lifecycle orchestration reuses RideRepository, DriverRepository, TransactionManager and OutboxRepository; no Redis dependency is introduced into that command.

## Human-Approval Required
Yes. Modifying port contracts impacts all infrastructure adapters and use-case orchestrators across the platform.

## Related ADRs
ADR-0002 (Architecture Style), ADR-0004 (Domain-Driven Design), ADR-0019 (Data Consistency and Transaction Boundaries).

## Known Issues / Tech Debt
Bulk batch operations on repositories currently lack streaming iterator contracts.
Several repository and transaction contracts expose `*sql.Tx`; this ties the port surface to SQL and requires a coordinated adapter-neutral transaction redesign.
