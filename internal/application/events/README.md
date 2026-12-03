# Application Event Routing (`internal/application/events`)

## Purpose
Defines the application event envelope and a typed permanent-failure marker used by event handlers.

## Public Interface
`Envelope`, `PermanentError`, `Permanent(err)`, and `IsPermanent(err)`.

## Dependencies
`time` and `errors` from the standard library.

## Invariants & Gotchas
The envelope carries an event ID, type, aggregate, data, and occurrence time. Mark only deterministic payload failures permanent; infrastructure failures remain retryable.

## Human-Approval Required
No.

## Related ADRs
ADR-0005 (Event-Driven Architecture), ADR-0022 (Observability Strategy).

## Known Issues / Tech Debt
None.
