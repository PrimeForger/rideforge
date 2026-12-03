# Domain Events (`internal/domain/events`)

## Purpose
Defines the schema and payload contracts for all domain events published across the system.

## Public Interface
`Event`, `RideRequestedEvent`, `RideAcceptedEvent`, `MatchingStartedEvent`, `MatchingRetryEvent`, `DriverOfferedEvent`, `DriverAcceptedEvent`, `DriverRejectedEvent`, `DriverTimeoutProcessedEvent`, and driver status/device events.

## Dependencies
`github.com/google/uuid`, `time`.

## Invariants & Gotchas
Ride, matching, and driver response event payloads use snake_case JSON fields. `MatchingRetryEvent` contains `ride_id` and a positive `matching_generation`; timeout recovery sets the generation so delayed retries can be fenced. Invalid retry generations are permanent event errors. In-repository producers and consumers change together.

## Human-Approval Required
No (unless changing existing field schemas).

## Related ADRs
ADR-0005 (Event-Driven Architecture), ADR-0006 (Kafka / Redpanda for Event Streaming).

## Known Issues / Tech Debt
JSON serialization is used; schema evolution tools (Protobuf/Avro) will be introduced for high-throughput topics.
