# Spatial Candidate Lookup (`internal/application/dispatch/discovery/lookup`)

## Purpose
Defines the bounded raw cell-membership lookup contract used by ring expansion.

## Public Interface
`CellDriverLookup.CellMembers(ctx, cell, limit)`.

## Dependencies
`context` only; no infrastructure imports.

## Invariants & Gotchas
The caller budgets each cell lookup separately. The Redis adapter performs one positive-count sample per cell; network work therefore depends on the bounded number of visited cells.

`CellDriverLookup.CellMembers(ctx, cell, limit)` returns a bounded raw sample including stale and malformed members. Eligibility is applied later by the shared bounded refinement callback. Positive-count sampling is not nearest or exhaustive H3 membership retrieval.

## Human-Approval Required
No.

## Related ADRs
ADR-0009 (Redis for Real-Time State), ADR-0010 (Driver Location Storage).

## Known Issues / Tech Debt
None.
