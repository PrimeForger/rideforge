# Adaptive Ring Expansion (`internal/application/dispatch/discovery/expansion`)

## Purpose
Calculates progressive H3 ring expansion steps based on density classification and search budgets.

## Public Interface
`RingExpander`, `NewRingExpander`, `RingExpansionPolicy`, `AdaptiveRingExpansionPolicy`, `DefaultRingExpansionPolicy`, and `RingDecision`.

## Dependencies
Discovery `contract`, `lookup`, `search`, `selector`, `density`, and `context`. The H3 cell resolver is supplied through a consumer-owned interface.

## Invariants & Gotchas
Ring expansion terminates immediately once candidate target counts or maximum budget limits are reached.
When matching supplies an eligibility callback, each ring's spatial IDs are filtered before they consume the candidate budget. The callback is external to H3 and does not change which cells are queried. Ring and cell budgets remain binding even when every nearby driver is ineligible.
Adaptive policy selection may change limits between rings, but cannot reset consumed budget or continue beyond the selected maximum ring.
A clamped next-ring result at the maximum advances past that ring so it is not searched twice.

`RingExpander` charges each distinct cell before calling Redis and truncates work at the remaining profile/global cell budget. It visits intervening rings instead of skipping them with RingStep, deduplicates examined raw IDs before refinement, and caps H3 generation at ring 20. Raw transfer/inspection and between-operation time limits reserve capacity for GEO. Per-ring policy/refinement batches do not consume business matching attempts. No SSCAN-until-eligible loop exists in the production path.

## Human-Approval Required
Yes. Governs spatial search radius and candidate discovery breadth.

## Related ADRs
`docs/02-architecture/3.DISCOVERY_ENGINE.md`.

## Known Issues / Tech Debt
None.
