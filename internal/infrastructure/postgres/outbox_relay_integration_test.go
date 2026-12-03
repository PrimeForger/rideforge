package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	urlpkg "net/url"
	"os"
	"strings"
	"testing"
	"time"

	domainoutbox "github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/google/uuid"
)

func claimTestDB(t *testing.T) *sql.DB {
	t.Helper()
	databaseURL := os.Getenv("RIDEFORGE_TEST_DATABASE_URL")
	if databaseURL == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_POSTGRES_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_DATABASE_URL is required")
		}
		t.Skip("RIDEFORGE_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	admin, err := postgres.NewDB(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	schema := "stage82c_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.ExecContext(ctx, fmt.Sprintf("CREATE SCHEMA %s", schema)); err != nil {
		_ = admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), fmt.Sprintf("DROP SCHEMA %s CASCADE", schema))
		_ = admin.Close()
	})
	if _, err := admin.ExecContext(ctx, fmt.Sprintf("CREATE TABLE %s.outbox_events (LIKE public.outbox_events INCLUDING ALL)", schema)); err != nil {
		t.Fatal(err)
	}
	parsedURL, err := urlpkg.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsedURL.Query()
	query.Set("search_path", schema)
	parsedURL.RawQuery = query.Encode()
	db, err := postgres.NewDB(ctx, parsedURL.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func insertRelayEvent(t *testing.T, db *sql.DB, aggregate uuid.UUID, eventType string) uuid.UUID {
	t.Helper()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	event := domainoutbox.NewEvent(aggregate, eventType, []byte(`{"type":"`+eventType+`"}`))
	if err := postgres.NewOutboxRepository(db).Insert(context.Background(), tx, event); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return event.ID
}

func TestOutboxClaimsPreserveAggregateOrderAndIndependentProgress(t *testing.T) {
	db := claimTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := postgres.NewOutboxRepository(db)
	rideA, rideB := uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id IN ($1, $2)`, rideA, rideB)
	})
	first := insertRelayEvent(t, db, rideA, "ride.requested")
	second := insertRelayEvent(t, db, rideA, "matching.started")
	other := insertRelayEvent(t, db, rideB, "ride.requested")

	claimA, err := repo.ClaimNext(ctx)
	if err != nil || claimA == nil || claimA.Event.ID != first {
		t.Fatalf("first claim = %v, %v", claimA, err)
	}
	claimB, err := postgres.NewOutboxRepository(db).ClaimNext(ctx)
	if err != nil || claimB == nil || claimB.Event.ID != other {
		t.Fatalf("second publisher bypassed claimed head: %v, %v", claimB, err)
	}
	if ok, err := repo.MarkPublished(ctx, claimA.Event.ID, claimA.Token); err != nil || !ok {
		t.Fatalf("finalize first: %v, %v", ok, err)
	}
	claimNext, err := repo.ClaimNext(ctx)
	if err != nil || claimNext == nil || claimNext.Event.ID != second {
		t.Fatalf("next ride event = %v, %v", claimNext, err)
	}
	if ok, err := repo.MarkPublished(ctx, claimNext.Event.ID, claimNext.Token); err != nil || !ok {
		t.Fatalf("finalize second: %v, %v", ok, err)
	}
	if ok, err := repo.MarkPublished(ctx, claimB.Event.ID, claimB.Token); err != nil || !ok {
		t.Fatalf("finalize other: %v, %v", ok, err)
	}
}

func TestOutboxLeaseTakeoverRejectsStaleFinalization(t *testing.T) {
	db := claimTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := postgres.NewOutboxRepository(db)
	rideID := uuid.New()
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id = $1`, rideID) })
	eventID := insertRelayEvent(t, db, rideID, "ride.requested")
	oldClaim, err := repo.ClaimNext(ctx)
	if err != nil || oldClaim == nil || oldClaim.Event.ID != eventID {
		t.Fatalf("initial claim = %v, %v", oldClaim, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE outbox_events SET claimed_until = clock_timestamp() - interval '1 second' WHERE id = $1`, eventID); err != nil {
		t.Fatal(err)
	}
	newClaim, err := postgres.NewOutboxRepository(db).ClaimNext(ctx)
	if err != nil || newClaim == nil || newClaim.Event.ID != eventID || newClaim.Token == oldClaim.Token {
		t.Fatalf("takeover = %v, %v", newClaim, err)
	}
	if ok, err := repo.MarkPublished(ctx, eventID, oldClaim.Token); err != nil || ok {
		t.Fatalf("stale finalization = %v, %v", ok, err)
	}
	if ok, err := repo.MarkPublished(ctx, eventID, newClaim.Token); err != nil || !ok {
		t.Fatalf("new finalization = %v, %v", ok, err)
	}
}

func TestOutboxFailureBackoffBlocksOnlyItsAggregate(t *testing.T) {
	db := claimTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := postgres.NewOutboxRepository(db)
	rideA, rideB := uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id IN ($1, $2)`, rideA, rideB)
	})
	first := insertRelayEvent(t, db, rideA, "ride.requested")
	insertRelayEvent(t, db, rideA, "matching.started")
	other := insertRelayEvent(t, db, rideB, "ride.requested")
	claim, err := repo.ClaimNext(ctx)
	if err != nil || claim == nil || claim.Event.ID != first {
		t.Fatalf("first claim = %v, %v", claim, err)
	}
	if ok, err := repo.ReleaseFailed(ctx, claim.Event.ID, claim.Token, time.Minute); err != nil || !ok {
		t.Fatalf("release failed claim = %v, %v", ok, err)
	}
	claim, err = repo.ClaimNext(ctx)
	if err != nil || claim == nil || claim.Event.ID != other {
		t.Fatalf("healthy aggregate claim = %v, %v", claim, err)
	}
}

func TestOutboxInsertSerializesOneAggregateBeforeAssigningOrder(t *testing.T) {
	db := claimTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := postgres.NewOutboxRepository(db)
	rideID := uuid.New()
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id = $1`, rideID) })
	firstTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer firstTx.Rollback()
	first := domainoutbox.NewEvent(rideID, "ride.requested", []byte(`{"type":"ride.requested"}`))
	if err := repo.Insert(ctx, firstTx, first); err != nil {
		t.Fatal(err)
	}

	secondTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := secondTx.ExecContext(ctx, `SET LOCAL lock_timeout = '150ms'`); err != nil {
		t.Fatal(err)
	}
	second := domainoutbox.NewEvent(rideID, "matching.started", []byte(`{"type":"matching.started"}`))
	if err := repo.Insert(ctx, secondTx, second); err == nil {
		t.Fatal("second insert bypassed uncommitted first aggregate insert")
	}
	_ = secondTx.Rollback()
	if err := firstTx.Commit(); err != nil {
		t.Fatal(err)
	}
	insertRelayEvent(t, db, rideID, "matching.started")
	var firstOrder, secondOrder int64
	if err := db.QueryRowContext(ctx, `SELECT publication_order FROM outbox_events WHERE id = $1`, first.ID).Scan(&firstOrder); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT publication_order FROM outbox_events WHERE aggregate_id = $1 AND event_type = 'matching.started'`, rideID).Scan(&secondOrder); err != nil {
		t.Fatal(err)
	}
	if firstOrder >= secondOrder {
		t.Fatalf("publication order %d >= %d", firstOrder, secondOrder)
	}
}

func TestOutboxClaimCannotBypassLockedHead(t *testing.T) {
	db := claimTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := postgres.NewOutboxRepository(db)
	rideA, rideB := uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id IN ($1, $2)`, rideA, rideB)
	})
	first := insertRelayEvent(t, db, rideA, "ride.requested")
	insertRelayEvent(t, db, rideA, "matching.started")
	other := insertRelayEvent(t, db, rideB, "ride.requested")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var locked uuid.UUID
	if err := tx.QueryRowContext(ctx, `SELECT id FROM outbox_events WHERE id = $1 FOR UPDATE`, first).Scan(&locked); err != nil {
		t.Fatal(err)
	}
	claim, err := repo.ClaimNext(ctx)
	if err != nil || claim == nil || claim.Event.ID != other {
		t.Fatalf("claim after locked head = %v, %v", claim, err)
	}
}
