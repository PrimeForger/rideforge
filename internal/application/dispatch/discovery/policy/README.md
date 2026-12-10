# Discovery Policies & Budget Rules (`internal/application/dispatch/discovery/policy`)

## Purpose
Defines expansion policies and search budget constraints governing spatial search depth.

## Public Interface
`ExpansionPolicy` interface, `SearchBudgetPolicy`, `PolicyInput`, `BudgetRule`.

## Dependencies
`context`, `internal/config`.

## Invariants & Gotchas
`PolicyInput` is decoupled from runtime search state so that retry-aware or regional budget rules can be added without altering search algorithms.

DensityRule passes the remaining cell allowance to its provider, then preserves that consumed work when selecting the next profile. Density SCARD operations and membership operations each consume spatial capacity, even when they address the same cell. Tightening a profile below work already consumed stops subsequent work rather than erasing that history.

## Human-Approval Required
Yes. Search budget parameters control system fan-out and resource consumption.

## Related ADRs
`docs/02-architecture/3.DISCOVERY_ENGINE.md`.

## Known Issues / Tech Debt
None.
