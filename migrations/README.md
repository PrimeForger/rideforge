# PostgreSQL schema migrations

The numbered `*.up.sql` files are the authoritative schema history. Apply them in order with `golang-migrate` v4.20.1. Matching `*.down.sql` files support verification on disposable databases. Once a migration is deployed to a live environment, make schema corrections with a new forward migration.

`000001` creates the core tables. `000002` adds required ride pickup coordinates. `000003` adds locality and H3 mapping tables. `000004` adds surge policy tables. `000005` rejects overlapping active policy periods. The consolidated `000006` migration contains dispatch authority, durable offers, ordered outbox claims, driver status revisions and geographic policy schema. The new Stage 8.5B.2A migration `000007_offer_reservation_owner` adds an acquisition token to each offer for ownership-safe Redis cleanup. It is distinct from the superseded pre-consolidation 000007 offer-deadline migration. No production geographic or grant data is seeded.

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

## Policy version 000008

000008 adds persisted five-attempt/ten-second/120-second ride policy and a bounded deadline-scan index. Both up and down reject active REQUESTED/MATCHING rides; drain or recreate the disposable prelaunch database first. Defaults apply once at ride insertion, never at replay or worker restart. Stage 8.5A originally used 000012 before the December 3 consolidation into committed 000006. New 000007 stores acquisition owners, and 000008 adds this policy. The old 000012 sequence is incompatible with the consolidated chain: rebuild prelaunch data; never force a migration version to hide the mismatch.


## Identity version 000009

000009 expands the consolidated 000001–000008 history with accounts, issuer/opaque-subject identity mappings, rider profiles, nullable unique driver ownership, pending/approved/rejected/suspended driver approval and minimal security records. Existing driver IDs/rider references are untouched. No implicit identity backfill occurs; unmapped/PENDING supply cannot receive or accept new work. Reviewed explicit mappings must preserve business IDs and never match by phone/email. PostgreSQL final offer triggers serialize new work with account/approval changes, and status/approval audits advance authorization revisions. Down removes identity/audit data and is disposable-only; production rollback uses a compatible secure binary or forward corrective migration.
