# Transactional Outbox Domain (`internal/domain/outbox`)

## Purpose
Defines the outbox event entity ensuring at-least-once asynchronous event publishing across database transaction boundaries.

## Public Interface
`Event` struct (`ID`, `AggregateID`, `EventType`, `Payload`, `CreatedAt`, `Published`, `ProcessedAt`) and `NewEvent`.

## Dependencies
`github.com/google/uuid`, `time`. Pure domain.

## Invariants & Gotchas
Event.Delay carries an initial publication delay; the PostgreSQL adapter computes eligibility from its database clock. Delayed rows retain aggregate order.
Outbox records must be inserted inside the same database transaction as the state change they announce (e.g. creating a ride or accepting an offer). `NewEvent` assigns a stable outbox row ID and an application timestamp; the PostgreSQL adapter assigns publication order when inserting the event. The JSON envelope inside `Payload` has its own stable event ID for consumer deduplication.

## Human-Approval Required
Yes. Modifying outbox behavior directly impacts event publishing consistency and data integrity.

## Related ADRs
ADR-0012 (Outbox Pattern), ADR-0019 (Data Consistency & Transaction Boundaries).

## Known Issues / Tech Debt
Payloads are raw JSON bytes; schema versioning headers need standardization.
