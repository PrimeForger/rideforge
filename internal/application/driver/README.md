# Driver Application Services

## Purpose

Coordinates driver lifecycle, device, response, metrics, and driver-facing ride workflows.

## Public Interface

`DriverService.SetAuthorizer` and `DriverResponseCommandService.SetAuthorizer` install current account/profile and owned-offer checks.

`DriverService`, `DriverResponseService`, `DriverResponseCommandService`, `DriverDeviceService`, and `DriverMetricsService`.

## Dependencies

`internal/application/events`, `internal/application/location`, `internal/domain`, `internal/infrastructure`, `internal/ports`, Zap, and UUID.

## Invariants & Gotchas

`DriverService.SetAuthorizer` and `DriverResponseCommandService.SetAuthorizer` inject account and operational checks. Durable offer-response enqueue requires the trusted driver principal and an owned current offer. Workers independently recheck account/approval, offer/generation/deadline and regional grants; Firebase is never called by a worker. Driver suspension blocks new work but permits an existing assigned trip with an active overall account.

Response cleanup reads the persisted offer acquisition owner before compare/delete; ride identity alone does not authorize releasing a Redis reservation.
`DriverService.GoOfflineIfOnline` is used by concurrent heartbeat recovery workers. Only the worker that changes an ONLINE row emits the offline event and revision; BUSY and already-OFFLINE rows remain unchanged.


State changes use repository transactions and outbox events. Driver location orchestration is provided by the location application package. `DriverResponseService` handles acceptance and rejection; `matching.OfferExpirationWorker` owns deadline expiration and its timeout outbox event.
The driver services use `ports.TransactionManager`; the metrics cache is injected through its required method contract. Location sessions still use a Redis-owned type through `DriverLocationService`.
`DriverService.UpdateLocation` requires a server-issued location session and positive sequence. Completion applies the committed PostgreSQL status revision to Redis before a fresh GPS packet can populate spatial supply.

Stage 8.5B.3 readiness contract:

DriverService no longer exposes driver-only completion. GoOnline locks the driver and rejects any active assignment; GoOffline and completion serialize at the same driver row. GoOffline rejects an active passenger assignment with ErrDriverUnavailable before changing state or emitting an event; missing assignment evidence fails closed. This preserves BUSY GPS until lifecycle completion. The assigned ride is completed only through RideService. Existing driver/location concrete-adapter contract exceptions remain; this task adds no new application SQL or infrastructure dependency.

## Human-Approval Required

YES — driver state, response, and offer processing changes require review.

## Related ADRs

ADR-0012, ADR-0015, ADR-0019, ADR-0020, ADR-0021.

## Known Issues / Tech Debt

Driver and dispatch orchestration remain in the same deployable application by design.
