# Domain Events (`internal/domain/events`)

## Purpose
Defines the schema and payload contracts for all domain events published across the system.

## Public Interface
`Event`, `RideRequestedEvent`, `RideAcceptedEvent`, `MatchingStartedEvent`, `MatchingRetryEvent`, `DriverOfferedEvent`, `DriverAcceptedEvent`, `DriverRejectedEvent`, `DriverTimeoutProcessedEvent`, and driver status/device events.

`RideLifecycleEvent`; DriverOnlineEvent optional Lat/Lng pointers preserve explicit zero coordinates and omit absent positions.

## Dependencies
`github.com/google/uuid`, `time`.

## Invariants & Gotchas

RideMatchingFailedEvent notifies the existing terminal demand projection after deadline enforcement.
Ride, matching, and driver response event payloads use snake_case JSON fields. `MatchingRetryEvent` contains `ride_id` and a positive `matching_generation`; timeout recovery sets the generation so delayed retries can be fenced. Invalid retry generations are permanent event errors. In-repository producers and consumers change together.

Stage 8.5B.3 readiness contract:

DriverOnlineEvent uses optional coordinate pointers: completion emits availability intent without lat/lng; an explicit online command retains even valid zero-valued coordinates. Coordinates in this event never establish GPS freshness.

`RideLifecycleEvent` carries committed ride_id, driver_id and ARRIVED/STARTED/COMPLETED status, mapped to ride.arrived/ride.started/ride.completed. Consumers support every new name; completed rides use the current-state demand projection.

## Human-Approval Required
No (unless changing existing field schemas).

## Related ADRs
ADR-0005 (Event-Driven Architecture), ADR-0006 (Kafka / Redpanda for Event Streaming).

## Known Issues / Tech Debt
JSON serialization is used; schema evolution tools (Protobuf/Avro) will be introduced for high-throughput topics.
