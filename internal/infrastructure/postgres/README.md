# PostgreSQL Repositories & Transaction Manager (`internal/infrastructure/postgres`)

## Purpose
Provides PostgreSQL database access, connection management, repository implementations, generated SQL queries, and transaction orchestration.

## Public Interface
`OfferDeliveryRepository` implements bounded eligible-offer lookup for dispatch routing and driver reconnect.
`PostGISResolver`, `ServiceAreaPolicyRepository`, and `DriverAuthorizationRepository` implement separate geographic boundary, operational route, and durable driver grant contracts. PostGIS resolves every configured covering polygon regardless of operational status; the policy checks active pickup coverage and explicit routes. Multiple covering areas fail closed. Migration 000006 adds reviewed polygons, explicit routes, destination coordinates, and grants without seeding a market.

`NewDB`, `TxManager`, `RideRepository`, `LocalityRepository`, `SurgePolicyRepository`, `DriverRepository`, `OfferExpirationRepository`, `NewOfferExpirationRepository`, `OutboxRepository`, `ProcessedEventRepository`, `DriverMetricsRepository`, `DriverPushTokenRepository`, `DBDriverLocker`. The generated `Queries`, `DBTX`, and `New` are local SQL adapter helpers.
`TxManager` implements `ports.TransactionManager`. Driver repository row scans return `rows.Err()` so a failed stream is never returned as a successful partial result.

## Dependencies
`database/sql`, `github.com/lib/pq`, `github.com/google/uuid`, `internal/ports`, `internal/domain/*`, `internal/infrastructure/geo`. `sqlc` v1.30.0 generates Go query code from `queries/*.sql` and root `migrations/` using `sqlc.yaml`; it is a development tool, not an application runtime dependency.

Install the pinned [sqlc v1.30.0 release](https://github.com/sqlc-dev/sqlc/releases/tag/v1.30.0) for your platform and run `sqlc generate` from the repository root after editing SQL or migrations. The generated Go files are committed with the source SQL.

## Invariants & Gotchas
`RideRepository` persists `uuid.Nil` as SQL `NULL` for an unassigned ride; PostgreSQL offer eligibility relies on `driver_id IS NULL`. `NewDB` accepts bounded pool options from the composition root. Conditional `MarkOfflineIfOnlineTx` prevents two heartbeat recovery workers from both applying one offline transition.

`ListDriverStatusPage` and `ListActiveRidePage` use UUID keyset pagination for bounded reconciliation reads. They do not hold a transaction open during Redis repair. Driver status revisions and ride versions remain the authoritative fences for derived projections; no Stage 8.3C migration is needed.
Migration 000006 adds `drivers.status_revision`. Status writes through `DriverSave`, `DriverMarkDriverBusyTx`, and reservation transitions increment it; `DriverRepository.GetByID` and available-driver reads expose it for Redis projection fencing. PostgreSQL remains authoritative and Redis projection may lag a committed transition.
`OfferDeliveryRepository` checks the pending offer deadline, ride matching state, absent assignment, and matching generation for every route and WebSocket write. Reconnect lists at most 32 offers using migration 000006's partial driver/deadline index. The repository returns eligibility only; it does not mark a message delivered.

PostgreSQL is authoritative for surge policies, tiers, ride assignment, offer expiration, and driver availability at acceptance. Ride creation uses `InsertTx`; `Save` and `SaveTx` perform version-checked updates, including for version zero, and `GetByID` loads the persisted version. Matching attempt generations are claimed while holding the ride row lock and are committed with their offers and outbox events. Every offer has a required database-clock deadline. Offer insertion locks the ride row and rechecks its generation. Acceptance locks the ride row, requires a pending unexpired OFFERED row from the current generation and an ONLINE driver, then commits ride, driver, offer, and outbox changes together. `OfferExpirationRepository` finds due rows and conditionally marks one TIMEOUT under the ride lock. A partial unique index permits each driver at most one ride in ACCEPTED, ARRIVED, or STARTED state. A partial GiST exclusion constraint with half-open effective ranges rejects overlapping ACTIVE policy schedules for one locality; the `btree_gist` extension supports locality UUID equality in that constraint.
Repository SQL lives in `queries/*.sql`; generated `*.sql.go`, `db.go`, and `models.go` are checked in and must be regenerated with `sqlc generate` after query or schema changes. Repository adapters retain domain mapping and transaction ownership. `OutboxRepository.Insert` serializes inserts by aggregate before the database allocates publication order. `ClaimNext` selects only an aggregate's earliest unpublished row, using a short statement and a fenced lease. Finalization and failure release require the current token. `NewDB` uses a caller-bounded context for its startup ping and closes the handle on failure. Queries must pass context. Connection pool parameters must remain aligned with PgBouncer transaction-pooling limits. Locality boundary and derived H3 mapping replacements run in one PostgreSQL transaction; PostGIS boundaries remain authoritative. Active locality resolution requires the operational H3 resolution and rejects ambiguity. Surge policies and ratio tiers load from PostgreSQL.
`queries/geography.sql` owns the PostGIS resolution, service-area route/status, and driver grant statements. Geographic repository methods use generated SQL constants while retaining transaction choice, row mapping, and fail-closed ambiguity checks. The driver recovery, ride creation/paging, and outbox aggregate-lock statements also live in their existing query source files; repository code contains no inline production SQL.

## Human-Approval Required
Yes. Governs relational persistence, schema integrity, and database transaction boundaries.

## Related ADRs
ADR-0007 (PostgreSQL as Primary Database), ADR-0011 (PgBouncer), ADR-0019 (Data Consistency).

## Known Issues / Tech Debt
Root `migrations/` is the authoritative versioned schema history. The external `golang-migrate` CLI applies pending versions as a deployment step; the application does not migrate on startup. `migrations.sql` is a reference snapshot of version 000006. Migration 000006 requires a drained pending outbox before assigning publication order. The current baseline migrations assume an empty database. The live repository tests require `RIDEFORGE_TEST_DATABASE_URL` pointing to a disposable database migrated through version 000006; CI sets `RIDEFORGE_REQUIRE_POSTGRES_TESTS=1` so missing configuration fails instead of skipping. See `migrations/README.md` for application, rollback, and recovery procedures.
