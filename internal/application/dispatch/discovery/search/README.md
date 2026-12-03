# Discovery Search Budget & State (`internal/application/dispatch/discovery/search`)

## Purpose
Tracks search execution state, budget limits, and candidate collection during spatial search runs.

## Public Interface
`SearchBudget`, `NewSearchBudget`, `BudgetFactory`, `DefaultBudgetFactory`, `Request`, `CandidateFilter`, `Result`, `SearchState`, and `NewSearchState`.

## Dependencies
`internal/application/dispatch/discovery/contract`, `internal/application/dispatch/discovery/density`, and `github.com/google/uuid`.

## Invariants & Gotchas
Budgets enforce hard caps on both the maximum number of H3 cells checked and total candidate IDs accumulated.
Reconfiguring a density profile preserves rings and cells already consumed. Repeated policy selection must never replenish the remaining search budget.
Lowering the candidate limit subtracts candidates already consumed, so a profile switch cannot restore spent candidate capacity.
An optional `CandidateFilter` returns a subset of spatially discovered IDs before those IDs count against the candidate limit. Geographic discovery does not interpret that policy.

## Human-Approval Required
No.

## Related ADRs
`docs/02-architecture/3.DISCOVERY_ENGINE.md`.

## Known Issues / Tech Debt
None.
