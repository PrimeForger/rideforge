package application

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	redisadapter "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type committedAcknowledgementLoss struct {
	inner   ports.TransactionManager
	release func(context.Context)
}

type rollbackAfterCallback struct {
	inner   ports.TransactionManager
	release func(context.Context)
}

func (m rollbackAfterCallback) WithinTx(ctx context.Context, fn func(*sql.Tx) error) error {
	cleanup := ctx.Value(reservationCleanupKey{}).(*[]func(context.Context))
	*cleanup = append(*cleanup, m.release)
	return m.inner.WithinTx(ctx, func(tx *sql.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		return errors.New("injected failure before commit")
	})
}

func (m committedAcknowledgementLoss) WithinTx(ctx context.Context, fn func(*sql.Tx) error) error {
	cleanup := ctx.Value(reservationCleanupKey{}).(*[]func(context.Context))
	*cleanup = append(*cleanup, m.release)
	if err := m.inner.WithinTx(ctx, fn); err != nil {
		return err
	}
	// The server commit above is real. Only the acknowledgement loss is injected.
	return ports.ErrTransactionOutcomeUnknown
}

func TestCommittedAcknowledgementLossRetainsOwnerAndReplaysMarker(t *testing.T) {
	testAcknowledgementLoss(t, false)
}

func testAcknowledgementLoss(t *testing.T, physical bool) {
	dsn, addr := os.Getenv("RIDEFORGE_TEST_DATABASE_URL"), os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if dsn == "" || addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_POSTGRES_TESTS") == "1" || os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("PostgreSQL and Redis required")
		}
		t.Skip("integration dependencies not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := postgres.NewDB(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	client, err := redisadapter.NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer client.GetRaw().Close()
	locker := redisadapter.NewRedisDriverLocker(client, redisadapter.DriverLockerOptions{LockTTL: 20 * time.Second})
	driver, owner := uuid.New(), uuid.New()
	if ok, err := locker.Reserve(ctx, driver, owner); !ok || err != nil {
		t.Fatalf("reserve %v/%v", ok, err)
	}
	releaseOwner := func(token uuid.UUID) {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = locker.Release(cleanup, driver, token)
	}
	defer releaseOwner(owner)
	txm := postgres.NewTxManager(db)
	rides := postgres.NewRideRepository(db)
	geo := postgres.NewPostGISResolver(db)
	service := NewRideService(rides, txm, postgres.NewOutboxRepository(db), geo, postgres.NewServiceAreaPolicyRepository(geo), postgres.NewDriverRepository(db))
	lat, lng := 12.5, 75.1
	setupSyntheticRideArea(t, db, lat, lng)
	id, err := service.CreateRide(ctx, CreateRideRequest{RiderID: uuid.New(), PickupLatitude: &lat, PickupLongitude: &lng, DestinationLatitude: &lat, DestinationLongitude: &lng})
	if err != nil {
		t.Fatal(err)
	}
	eventID := uuid.New()
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = db.ExecContext(cleanup, `DELETE FROM processed_events WHERE event_id=$1`, eventID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM outbox_events WHERE aggregate_id=$1`, id)
		_, _ = db.ExecContext(cleanup, `DELETE FROM rides WHERE id=$1`, id)
	})
	released := false
	router := &EventRouter{txManager: committedAcknowledgementLoss{txm, func(c context.Context) { released = true; _, _ = locker.Release(c, driver, owner) }}, processedEventRepo: postgres.NewProcessedEventRepository(db), rideService: service, logger: zap.NewNop()}
	var dropped <-chan struct{}
	if physical {
		var lossManager ports.TransactionManager
		lossManager, dropped = commitReplyLossManager(t, ctx)
		router.txManager = physicalCommitLoss{lossManager, func(c context.Context) { released = true; _, _ = locker.Release(c, driver, owner) }}
	}
	envelope := appevents.Envelope{ID: eventID.String(), Type: "ride.requested", Data: map[string]any{"ride_id": id.String()}}
	if err := router.handleTransactional(ctx, envelope); !errors.Is(err, ports.ErrTransactionOutcomeUnknown) {
		t.Fatalf("ack loss error=%v", err)
	}
	if physical {
		select {
		case <-dropped:
		case <-ctx.Done():
			t.Fatal("COMMIT reply drop was not observed")
		}
	}
	var events, markers, version int
	assertCommitted := func() {
		t.Helper()
		if err := db.QueryRowContext(ctx, `SELECT version,(SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='matching.started'),(SELECT count(*) FROM processed_events WHERE event_id=$2) FROM rides WHERE id=$1`, id, eventID).Scan(&version, &events, &markers); err != nil {
			t.Fatal(err)
		}
		if version != 1 || events != 1 || markers != 1 {
			t.Fatalf("committed state version=%d events=%d markers=%d", version, events, markers)
		}
	}
	assertCommitted() // Independent direct connection, before any replay can repair it.
	if released {
		t.Fatal("committed owner released after unknown acknowledgement")
	}
	if acquired, err := locker.Reserve(ctx, driver, uuid.New()); acquired || err != nil {
		t.Fatalf("committed owner's reservation missing: %v/%v", acquired, err)
	}
	router.txManager = txm
	if err := router.handleTransactional(ctx, envelope); err != nil {
		t.Fatal(err)
	}
	assertCommitted()
	// A known rollback must still remove exactly its acquired owner and roll
	// back its processed marker; unknown-commit protection must not disable it.
	if ok, err := locker.Release(ctx, driver, owner); !ok || err != nil {
		t.Fatalf("release committed fixture owner: %v/%v", ok, err)
	}
	rollbackOwner := uuid.New()
	if ok, err := locker.Reserve(ctx, driver, rollbackOwner); !ok || err != nil {
		t.Fatalf("rollback fixture reserve: %v/%v", ok, err)
	}
	defer releaseOwner(rollbackOwner)
	rollbackID := uuid.New()
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = db.ExecContext(cleanup, `DELETE FROM processed_events WHERE event_id=$1`, rollbackID)
	})
	router.txManager = rollbackAfterCallback{txm, func(c context.Context) { _, _ = locker.Release(c, driver, rollbackOwner) }}
	envelope.ID = rollbackID.String()
	if err := router.handleTransactional(ctx, envelope); err == nil || errors.Is(err, ports.ErrTransactionOutcomeUnknown) {
		t.Fatalf("callback failure classification: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM processed_events WHERE event_id=$1`, rollbackID).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if markers != 0 {
		t.Fatal("rolled back processed marker survived")
	}
	newOwner := uuid.New()
	if ok, err := locker.Reserve(ctx, driver, newOwner); !ok || err != nil {
		t.Fatalf("known rollback stranded reservation: %v/%v", ok, err)
	}
	defer releaseOwner(newOwner)
}
