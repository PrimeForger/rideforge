# Driver Application Services

## Purpose

Coordinates driver lifecycle, device, response, metrics, and driver-facing ride workflows.

## Public Interface

`DriverService`, `DriverResponseService`, `DriverResponseCommandService`, `DriverDeviceService`, and `DriverMetricsService`.

## Dependencies

`internal/application/events`, `internal/application/location`, `internal/domain`, `internal/infrastructure`, `internal/ports`, Zap, and UUID.

## Invariants & Gotchas
`DriverService.GoOfflineIfOnline` is used by concurrent heartbeat recovery workers. Only the worker that changes an ONLINE row emits the offline event and revision; BUSY and already-OFFLINE rows remain unchanged.


State changes use repository transactions and outbox events. Driver location orchestration is provided by the location application package. `DriverResponseService` handles acceptance and rejection; `matching.OfferExpirationWorker` owns deadline expiration and its timeout outbox event.
The driver services use `ports.TransactionManager`; the metrics cache is injected through its required method contract. Location sessions still use a Redis-owned type through `DriverLocationService`.
`DriverService.UpdateLocation` requires a server-issued location session and positive sequence. Completion applies the committed PostgreSQL status revision to Redis before a fresh GPS packet can populate spatial supply.

## Human-Approval Required

YES — driver state, response, and offer processing changes require review.

## Related ADRs

ADR-0012, ADR-0015, ADR-0019, ADR-0020, ADR-0021.

## Known Issues / Tech Debt

Driver and dispatch orchestration remain in the same deployable application by design.
