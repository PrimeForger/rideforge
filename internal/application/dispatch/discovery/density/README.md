# Spatial Density Classification (`internal/application/dispatch/discovery/density`)

## Purpose
Classifies spatial cells into density tiers (Sparse, Normal, Dense) based on active driver counts.

## Public Interface
`DensityClassifier`, `NewDensityClassifier`, `DriverDensityProvider`, and `DensityClass`.

## Dependencies
`context`; classification is independent of infrastructure.

## Invariants & Gotchas
Density classification selects bounded expansion profiles. Ring traversal remains contiguous; a profile does not guarantee physical coverage or driver eligibility.

`DriverDensityProvider.DriverCountInRing(ctx, center, ring, limit)` returns driver count and the number of cells actually probed. Density reads are truncated before Redis execution and charged to the same spatial operation budget as membership reads; the profile selection cannot hide unaccounted cell probes.

## Human-Approval Required
No.

## Related ADRs
ADR-0015 (Smart Dispatch), `docs/02-architecture/3.DISCOVERY_ENGINE.md`.

## Known Issues / Tech Debt
Density thresholds are globally configured; dynamic per-city thresholds will be introduced in Phase 2.
