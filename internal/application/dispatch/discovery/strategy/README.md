# Candidate Search Strategy (`internal/application/dispatch/discovery/strategy`)

## Purpose
Implements candidate search strategies, primarily the H3 hexagonal spatial search strategy.

## Public Interface
`CandidateSearcher` interface, `H3Strategy`, `NewH3Strategy(...)`, `GeoStrategy`, and `NewGeoStrategy(...)`.

## Dependencies
`internal/ports`, `internal/application/dispatch/candidate`, and `internal/application/dispatch/discovery/*`.

## Invariants & Gotchas
Checks density classification and evaluates search budget before expanding each concentric H3 ring.
`search.Request.CandidateFilter` is an optional post-lookup callback supplied by matching orchestration. H3 and GEO strategies remain geographically generic; they do not own service-area or driver policy. GEO fallback progressively filters bounded nearest prefixes and may miss supply beyond the shared inspection/transfer/round limits.

`CandidateSearcher`, `H3Strategy`, `GeoStrategy` and `FallbackStrategy` share per-attempt `search.Work`. The composed strategy validates accepted locations/distance before the batched business filter and eligible target. H3 uses at most half the raw budget and half the between-operation execution window, reserving fallback capacity; a one-member budget goes directly to GEO. GEO uses at most four increasing nearest prefixes. Examined identities include rejected/malformed members; overlapping transfers are counted separately. Ranking remains over the bounded discovered pool. GEO-only and H3-plus-GEO use the same refiner and authorization callback. Redis/SQL errors and I/O deadline errors propagate; normal finite exhaustion yields an explicit bounded outcome.

## Human-Approval Required
Yes. Core candidate discovery algorithm.

## Related ADRs
ADR-0008 (PostGIS), ADR-0010 (Driver Location Storage), `docs/02-architecture/3.DISCOVERY_ENGINE.md`.

## Known Issues / Tech Debt
Early-exit wiring is currently being completed in Milestone 2.
The former rank-51 miss is now a regression test for successful progressive retrieval. The historical mixed-grant ring-coverage miss motivates insufficient-H3 GEO fallback. Finite budgets and moving supply still prevent an exhaustive-radius guarantee.
