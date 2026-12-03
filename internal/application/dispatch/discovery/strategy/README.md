# Candidate Search Strategy (`internal/application/dispatch/discovery/strategy`)

## Purpose
Implements candidate search strategies, primarily the H3 hexagonal spatial search strategy.

## Public Interface
`SearchStrategy` interface, `H3Strategy`, `NewH3Strategy(...)`, `GeoStrategy`, and `NewGeoStrategy(...)`.

## Dependencies
`internal/ports`, `internal/application/dispatch/candidate`, and `internal/application/dispatch/discovery/*`.

## Invariants & Gotchas
Checks density classification and evaluates search budget before expanding each concentric H3 ring.
`search.Request.CandidateFilter` is an optional post-lookup callback supplied by matching orchestration. H3 and GEO strategies remain geographically generic; they do not own service-area or driver policy. GEO fallback filters its bounded return set and may miss an eligible driver beyond that set.

## Human-Approval Required
Yes. Core candidate discovery algorithm.

## Related ADRs
ADR-0008 (PostGIS), ADR-0010 (Driver Location Storage), `docs/02-architecture/3.DISCOVERY_ENGINE.md`.

## Known Issues / Tech Debt
Early-exit wiring is currently being completed in Milestone 2.
