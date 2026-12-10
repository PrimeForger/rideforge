# Search Profiles (`internal/application/dispatch/discovery/profile`)

## Purpose
Provides density-selected expansion limits and profile builders.

## Public Interface
`SearchProfile`, `ExpansionProfile`, `ExpansionConfig`, `ExpansionProfileProvider`, `DefaultExpansionProfileProvider`, `Builder`, `NewBuilder`, and `DefaultExpansionPolicy`.

## Dependencies
Discovery `density` and `search` packages.

## Invariants & Gotchas
Profiles limit spatial work and candidate collection; they do not authorize markets or drivers and do not implement stand queues.

Expansion profile MaxCandidates limits the eligible H3 target, separate from shared raw inspection. RingStep no longer skips intermediate spatial rings in RingExpander. Ring/cell ceilings remain work limits, not a promise of physical radius coverage; insufficient eligible supply can use bounded GEO fallback. Consumed density and membership cell operations survive profile changes.

## Human-Approval Required
Yes. Search profiles dictate operational and geographic matching rules.

## Related ADRs
ADR-0015 (Smart Dispatch & Stand Dispatch).

## Known Issues / Tech Debt
Profiles are statically configured; dynamic database-driven profiles planned.
