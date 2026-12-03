# PostgreSQL schema migrations

The numbered `*.up.sql` files are the authoritative schema history. Apply them in order with `golang-migrate` v4.20.1. Matching `*.down.sql` files support verification on disposable databases. Once a migration is deployed to a live environment, make schema corrections with a new forward migration.

`000001` creates the core tables. `000002` adds required ride pickup coordinates. `000003` adds locality and H3 mapping tables. `000004` adds surge policy tables. `000005` rejects overlapping active policy periods. The single `000006` migration contains the prelaunch Stage 8 schema: dispatch attempt generation and unique active assignment, required offer deadlines and due/reconnect indexes, ordered and fenced outbox claims, driver status revisions, and PostGIS service areas, routes, boundaries, authorizations, and ride endpoint columns. It seeds no geographic or driver authorization data. Earlier uncommitted `000007` through `000012` files were consolidated into `000006`; no later migration numbers are part of this prelaunch baseline.

`000006` expects an empty prelaunch database. It will reject duplicate active ride assignments and pending outbox rows, preserving those integrity checks if a populated development database is migrated. The pending-outbox guard prevents assigning a fabricated publication order to older events. The required offer deadline also prevents upgrading existing offer rows without an explicit data plan. Recreate disposable development databases when adopting this consolidated history. Do not point the consolidated file at a database that already applied any of the former `000006` through `000012` files; rebuild that prelaunch database from empty instead.

The due-offer index uses ordinary `CREATE INDEX` inside the combined migration. `CREATE INDEX CONCURRENTLY` cannot share a multi-statement transaction with the other schema changes; the prelaunch empty database does not need a concurrent index build.

Install the pinned [golang-migrate CLI](https://github.com/golang-migrate/migrate/tree/master/cmd/migrate), including its PostgreSQL driver. Supply a direct PostgreSQL connection URL through `RIDEFORGE_MIGRATION_DATABASE_URL`. The application reads `DATABASE_URL`; both URLs must target the same logical database and may use different roles. The migration role needs schema and extension creation privileges, and the PostgreSQL server must have PostGIS and `btree_gist` available. Run migrations in a dedicated deployment job; application startup does not run them.

From the repository root in PowerShell:

```powershell
migrate -path migrations -database $env:RIDEFORGE_MIGRATION_DATABASE_URL version
migrate -path migrations -database $env:RIDEFORGE_MIGRATION_DATABASE_URL up
```

Use a direct database connection when the application uses PgBouncer transaction pooling. A migration failure leaves the database version dirty; inspect the actual schema before any manual version repair. Never automate `force` against an unknown schema. On a disposable database, verify `down 1` followed by `up 1` at version `000006` and a full up/down/up cycle.

The complete schema snapshot at `internal/infrastructure/postgres/migrations.sql` is a review reference, not an installation script. For local Docker Compose, set `POSTGRES_PASSWORD` before starting PostGIS, then set the application and migration URLs for that database. Keep credentials out of committed files.
