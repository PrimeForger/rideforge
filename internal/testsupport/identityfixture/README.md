# Identity authorization fixtures

## Purpose

Explicitly authorize synthetic drivers in PostgreSQL component tests after Stage 9 denies unmapped legacy supply.

## Public Interface

`ApproveDriver(testing.TB, *sql.DB, uuid.UUID)`.

## Dependencies

Standard SQL/testing packages and `github.com/google/uuid`.

## Invariants & Gotchas

Test code only; no credential verification or production import. Caller seeds/removes its driver. Fixture account IDs are separate from driver IDs. Cleanup removes audit/account rows after driver cleanup where possible.

## Human-Approval Required

NO: isolated fixtures only.

## Related ADRs

ADR-0025, ADR-0023.

## Known Issues / Tech Debt

Fixtures must only target disposable databases.
