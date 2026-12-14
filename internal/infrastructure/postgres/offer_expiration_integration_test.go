package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/application/matching"
	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/kafka"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	redisinfra "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

func insertExpiredDispatchOffer(t *testing.T, db *sql.DB, rideID, driverID uuid.UUID, generation int) {
	t.Helper()
	var exists bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM drivers WHERE id=$1)`, driverID).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		insertDispatchDriver(t, db, driverID, "ONLINE")
	}
	if _, err := db.Exec(`INSERT INTO ride_driver_offers (ride_id, driver_id, status, attempt, expires_at)
		VALUES ($1, $2, 'OFFERED', $3, clock_timestamp() - interval '1 second')`, rideID, driverID, generation); err != nil {
		t.Fatal(err)
	}
}

func TestOfferDeadlineIsRequiredForEveryOffer(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchDriver(t, db, driverID, "ONLINE")
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	_, err := db.Exec(`INSERT INTO ride_driver_offers (ride_id, driver_id, status, attempt)
		VALUES ($1, $2, 'OFFERED', 1)`, rideID, driverID)
	if err == nil {
		t.Fatal("offer without a deadline was accepted")
	}
}

func newExpirationWorker(db *sql.DB, outboxRepo ports.OutboxRepository, batchSize int) *matching.OfferExpirationWorker {
	return matching.NewOfferExpirationWorker(postgres.NewOfferExpirationRepository(db), postgres.NewTxManager(db), outboxRepo, dispatchTestLocker{}, time.Second, batchSize, zap.NewNop())
}

func offerOutboxCounts(t *testing.T, db *sql.DB, rideID uuid.UUID) (int, int) {
	t.Helper()
	var processed, retries int
	if err := db.QueryRow(`SELECT COUNT(*) FILTER (WHERE event_type = 'driver.timeout.processed'), COUNT(*) FILTER (WHERE event_type = 'matching.retry') FROM outbox_events WHERE aggregate_id = $1`, rideID).Scan(&processed, &retries); err != nil {
		t.Fatal(err)
	}
	return processed, retries
}

type rejectingOutbox struct{ ports.OutboxRepository }

func (rejectingOutbox) Insert(context.Context, *sql.Tx, *outbox.Event) error {
	return errors.New("injected outbox failure")
}

type failingLocker struct{}

func (failingLocker) Reserve(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, errors.New("Redis unavailable")
}
func (failingLocker) Release(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, errors.New("Redis unavailable")
}
func (failingLocker) ForceRelease(context.Context, uuid.UUID) error {
	return errors.New("Redis unavailable")
}

type notifyingOfferRepository struct {
	ports.OfferExpirationRepository
	rideID uuid.UUID
	found  chan struct{}
}

func (r notifyingOfferRepository) FindDue(ctx context.Context, limit int) ([]ports.DueOffer, error) {
	offers, err := r.OfferExpirationRepository.FindDue(ctx, limit)
	if err == nil {
		for _, offer := range offers {
			if offer.RideID == r.rideID {
				select {
				case r.found <- struct{}{}:
				default:
				}
				break
			}
		}
	}
	return offers, err
}

type blockingOutbox struct {
	ports.OutboxRepository
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingOutbox) Insert(ctx context.Context, tx *sql.Tx, e *outbox.Event) error {
	b.once.Do(func() { close(b.entered); <-b.release })
	return b.OutboxRepository.Insert(ctx, tx, e)
}

func TestOfferDeadlineRejectsLateAcceptance(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	insertDispatchDriver(t, db, driverID, "ONLINE")
	if _, err := db.ExecContext(ctx, "UPDATE rides SET dispatch_attempt = 1 WHERE id = $1", rideID); err != nil {
		t.Fatal(err)
	}
	if err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error {
		return drivers.InsertRideOfferTx(ctx, tx, rideID, driverID, 1, 1, time.Hour)
	}); err != nil {
		t.Fatal(err)
	}
	var deadline, overall time.Time
	if err := db.QueryRowContext(ctx, "SELECT o.expires_at,r.matching_deadline_at FROM ride_driver_offers o JOIN rides r ON r.id=o.ride_id WHERE o.ride_id = $1 AND o.driver_id = $2", rideID, driverID).Scan(&deadline, &overall); err != nil {
		t.Fatal(err)
	}
	if !deadline.Equal(overall) {
		t.Fatalf("offer deadline %s differs from overall cap %s", deadline, overall)
	}
	if _, err := db.ExecContext(ctx, "UPDATE ride_driver_offers SET expires_at = clock_timestamp() - interval '1 second' WHERE ride_id = $1 AND driver_id = $2", rideID, driverID); err != nil {
		t.Fatal(err)
	}
	response := newDispatchResponseService(db, rides, drivers)
	err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error {
		return response.HandleDriverAccepted(ctx, tx, rideID, driverID)
	})
	if !errors.Is(err, ports.ErrOfferUnavailable) {
		t.Fatalf("late acceptance = %v, want offer unavailable", err)
	}
	var status string
	if err := db.QueryRowContext(ctx, "SELECT status FROM ride_driver_offers WHERE ride_id = $1 AND driver_id = $2", rideID, driverID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "OFFERED" {
		t.Fatalf("status after rejected late acceptance = %s", status)
	}
}

func TestOfferExpirationTransitionIsConditional(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchDriver(t, db, driverID, "ONLINE")
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	if _, err := db.ExecContext(ctx, "UPDATE rides SET dispatch_attempt = 1 WHERE id = $1", rideID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ride_driver_offers (ride_id, driver_id, status, attempt, expires_at)
		VALUES ($1, $2, 'OFFERED', 1, clock_timestamp() - interval '1 second')`, rideID, driverID); err != nil {
		t.Fatal(err)
	}
	repository := postgres.NewOfferExpirationRepository(db)
	due, err := repository.FindDue(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, offer := range due {
		if offer.RideID == rideID && offer.DriverID == driverID {
			found = true
		}
	}
	if !found {
		t.Fatal("expired offer missing from indexed scan")
	}
	for attempt := 0; attempt < 2; attempt++ {
		err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error {
			result, err := repository.ExpireDueTx(ctx, tx, rideID, driverID)
			if err != nil {
				return err
			}
			if attempt == 0 && (!result.Expired || !result.EmitRetry || result.Generation != 1) {
				t.Fatalf("first expiration = %+v", result)
			}
			if attempt == 1 && result.Expired {
				t.Fatalf("duplicate expiration = %+v", result)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestOfferExpirationWorkersCommitOneTimeoutAndRetry(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	insertExpiredDispatchOffer(t, db, rideID, driverID, 1)
	w := newExpirationWorker(db, postgres.NewOutboxRepository(db), 10)
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; results <- w.RunOnce(context.Background()) }()
	}
	close(start)
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM ride_driver_offers WHERE ride_id = $1 AND driver_id = $2`, rideID, driverID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	processed, retries := offerOutboxCounts(t, db, rideID)
	if status != "TIMEOUT" || processed != 1 || retries != 1 {
		t.Fatalf("offer=%s processed=%d retries=%d", status, processed, retries)
	}
}

func TestOfferExpirationOutboxFailureRollsBackAndRestartRecovers(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	insertExpiredDispatchOffer(t, db, rideID, driverID, 1)
	if err := newExpirationWorker(db, rejectingOutbox{}, 10).RunOnce(context.Background()); err == nil {
		t.Fatal("expected injected outbox failure")
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM ride_driver_offers WHERE ride_id = $1`, rideID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	processed, retries := offerOutboxCounts(t, db, rideID)
	if status != "OFFERED" || processed != 0 || retries != 0 {
		t.Fatalf("rollback: offer=%s processed=%d retries=%d", status, processed, retries)
	}
	if err := newExpirationWorker(db, postgres.NewOutboxRepository(db), 10).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	processed, retries = offerOutboxCounts(t, db, rideID)
	if processed != 1 || retries != 1 {
		t.Fatalf("recovery: processed=%d retries=%d", processed, retries)
	}
}

func TestOfferExpirationStaleGenerationDoesNotRetry(t *testing.T) {
	db, _, drivers := dispatchTestDB(t)
	rideID, staleDriver, currentDriver := uuid.New(), uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 2 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	insertExpiredDispatchOffer(t, db, rideID, staleDriver, 1)
	insertDispatchOffer(t, db, rideID, currentDriver, ride.OfferStatusOffered, 2)
	if err := newExpirationWorker(db, postgres.NewOutboxRepository(db), 10).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var staleStatus, currentStatus string
	if err := db.QueryRow(`SELECT status FROM ride_driver_offers WHERE ride_id = $1 AND driver_id = $2`, rideID, staleDriver).Scan(&staleStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM ride_driver_offers WHERE ride_id = $1 AND driver_id = $2`, rideID, currentDriver).Scan(&currentStatus); err != nil {
		t.Fatal(err)
	}
	processed, retries := offerOutboxCounts(t, db, rideID)
	if staleStatus != "TIMEOUT" || currentStatus != "OFFERED" || processed != 1 || retries != 0 {
		t.Fatalf("stale=%s current=%s processed=%d retries=%d", staleStatus, currentStatus, processed, retries)
	}
	err := postgres.NewTxManager(db).WithinTx(context.Background(), func(tx *sql.Tx) error {
		_, err := drivers.ClaimMatchingAttemptTx(context.Background(), tx, rideID, 1)
		return err
	})
	if !errors.Is(err, ports.ErrMatchingAttemptUnavailable) {
		t.Fatalf("stale retry claim = %v", err)
	}
}

func TestOfferExpirationBoundedBatchAndRestart(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	for range 3 {
		rideID, driverID := uuid.New(), uuid.New()
		insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
		if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID); err != nil {
			t.Fatal(err)
		}
		insertExpiredDispatchOffer(t, db, rideID, driverID, 1)
	}
	repo := postgres.NewOfferExpirationRepository(db)
	before, err := repo.CountDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := newExpirationWorker(db, postgres.NewOutboxRepository(db), 2).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	afterFirst, err := repo.CountDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if afterFirst != before-2 {
		t.Fatalf("after bounded scan due=%d, want %d", afterFirst, before-2)
	}
	if err := newExpirationWorker(db, postgres.NewOutboxRepository(db), 2).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	afterRestart, err := repo.CountDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if afterRestart != before-3 {
		t.Fatalf("after restart due=%d, want %d", afterRestart, before-3)
	}
}

func TestMultipleExpiredOffersOnOneRideEmitOneRetry(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	rideID, firstDriver, secondDriver := uuid.New(), uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	insertExpiredDispatchOffer(t, db, rideID, firstDriver, 1)
	insertExpiredDispatchOffer(t, db, rideID, secondDriver, 1)
	w := newExpirationWorker(db, postgres.NewOutboxRepository(db), 1)
	for range 3 {
		if err := w.RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	processed, retries := offerOutboxCounts(t, db, rideID)
	if processed != 2 || retries != 1 {
		t.Fatalf("multiple offers: processed=%d retries=%d", processed, retries)
	}
}

func TestOfferAcceptanceWinsBeforeDeadline(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	insertDispatchDriver(t, db, driverID, "ONLINE")
	insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusOffered, 1)
	if err := postgres.NewTxManager(db).WithinTx(context.Background(), func(tx *sql.Tx) error {
		return newDispatchResponseService(db, rides, drivers).HandleDriverAccepted(context.Background(), tx, rideID, driverID)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE ride_driver_offers SET expires_at = clock_timestamp() - interval '1 second' WHERE ride_id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	if err := newExpirationWorker(db, postgres.NewOutboxRepository(db), 10).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var rideStatus, offerStatus, driverStatus string
	if err := db.QueryRow(`SELECT status FROM rides WHERE id = $1`, rideID).Scan(&rideStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM ride_driver_offers WHERE ride_id = $1`, rideID).Scan(&offerStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM drivers WHERE id = $1`, driverID).Scan(&driverStatus); err != nil {
		t.Fatal(err)
	}
	processed, retries := offerOutboxCounts(t, db, rideID)
	if rideStatus != "ACCEPTED" || offerStatus != "ACCEPTED" || driverStatus != "BUSY" || processed != 0 || retries != 0 {
		t.Fatalf("acceptance: ride=%s offer=%s driver=%s processed=%d retries=%d", rideStatus, offerStatus, driverStatus, processed, retries)
	}
}

func TestAcceptanceCommitWinsOverConcurrentExpiration(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	insertDispatchDriver(t, db, driverID, "ONLINE")
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	if err := postgres.NewTxManager(db).WithinTx(context.Background(), func(tx *sql.Tx) error {
		return drivers.InsertRideOfferTx(context.Background(), tx, rideID, driverID, 1, 1, 2*time.Second)
	}); err != nil {
		t.Fatal(err)
	}
	acceptTx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer acceptTx.Rollback()
	if err := newDispatchResponseService(db, rides, drivers).HandleDriverAccepted(context.Background(), acceptTx, rideID, driverID); err != nil {
		t.Fatal(err)
	}
	var deadline, overall time.Time
	if err := db.QueryRow(`SELECT expires_at, clock_timestamp() FROM ride_driver_offers WHERE ride_id = $1`, rideID).Scan(&deadline, &overall); err != nil {
		t.Fatal(err)
	}
	if wait := deadline.Sub(overall) + 100*time.Millisecond; wait > 0 {
		time.Sleep(wait)
	}
	repo := notifyingOfferRepository{OfferExpirationRepository: postgres.NewOfferExpirationRepository(db), rideID: rideID, found: make(chan struct{}, 1)}
	w := matching.NewOfferExpirationWorker(repo, postgres.NewTxManager(db), postgres.NewOutboxRepository(db), dispatchTestLocker{}, time.Second, 10, zap.NewNop())
	finished := make(chan error, 1)
	go func() { finished <- w.RunOnce(context.Background()) }()
	select {
	case <-repo.found:
	case <-time.After(5 * time.Second):
		t.Fatal("expiration scan did not observe overdue offer")
	}
	if err := acceptTx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("expiration worker did not finish")
	}
	var rideStatus, offerStatus string
	if err := db.QueryRow(`SELECT status FROM rides WHERE id = $1`, rideID).Scan(&rideStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM ride_driver_offers WHERE ride_id = $1`, rideID).Scan(&offerStatus); err != nil {
		t.Fatal(err)
	}
	processed, retries := offerOutboxCounts(t, db, rideID)
	if rideStatus != "ACCEPTED" || offerStatus != "ACCEPTED" || processed != 0 || retries != 0 {
		t.Fatalf("acceptance race: ride=%s offer=%s processed=%d retries=%d", rideStatus, offerStatus, processed, retries)
	}
}

func TestExpirationCommitWinsOverConcurrentAcceptance(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	insertDispatchDriver(t, db, driverID, "ONLINE")
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	insertExpiredDispatchOffer(t, db, rideID, driverID, 1)
	blocked := &blockingOutbox{OutboxRepository: postgres.NewOutboxRepository(db), entered: make(chan struct{}), release: make(chan struct{})}
	w := newExpirationWorker(db, blocked, 10)
	expired := make(chan error, 1)
	go func() { expired <- w.RunOnce(context.Background()) }()
	select {
	case <-blocked.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not reach transactional outbox")
	}
	accepted := make(chan error, 1)
	go func() {
		accepted <- postgres.NewTxManager(db).WithinTx(context.Background(), func(tx *sql.Tx) error {
			return newDispatchResponseService(db, rides, drivers).HandleDriverAccepted(context.Background(), tx, rideID, driverID)
		})
	}()
	select {
	case err := <-accepted:
		t.Fatalf("acceptance passed held ride lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(blocked.release)
	select {
	case err := <-expired:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("expiration transaction did not finish")
	}
	select {
	case err := <-accepted:
		if !errors.Is(err, ports.ErrOfferUnavailable) {
			t.Fatalf("acceptance after committed expiration = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("acceptance did not finish")
	}
	var rideStatus, offerStatus, driverStatus string
	if err := db.QueryRow(`SELECT status FROM rides WHERE id = $1`, rideID).Scan(&rideStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM ride_driver_offers WHERE ride_id = $1`, rideID).Scan(&offerStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM drivers WHERE id = $1`, driverID).Scan(&driverStatus); err != nil {
		t.Fatal(err)
	}
	processed, retries := offerOutboxCounts(t, db, rideID)
	if rideStatus != "MATCHING" || offerStatus != "TIMEOUT" || driverStatus != "ONLINE" || processed != 1 || retries != 1 {
		t.Fatalf("expiration race: ride=%s offer=%s driver=%s processed=%d retries=%d", rideStatus, offerStatus, driverStatus, processed, retries)
	}
}

func TestOfferExpirationWinsBeforeAcceptance(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	insertDispatchDriver(t, db, driverID, "ONLINE")
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	insertExpiredDispatchOffer(t, db, rideID, driverID, 1)
	if err := newExpirationWorker(db, postgres.NewOutboxRepository(db), 10).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	err := postgres.NewTxManager(db).WithinTx(context.Background(), func(tx *sql.Tx) error {
		return newDispatchResponseService(db, rides, drivers).HandleDriverAccepted(context.Background(), tx, rideID, driverID)
	})
	if !errors.Is(err, ports.ErrOfferUnavailable) {
		t.Fatalf("acceptance after expiration = %v", err)
	}
	var rideStatus, offerStatus, driverStatus string
	if err := db.QueryRow(`SELECT status FROM rides WHERE id = $1`, rideID).Scan(&rideStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM ride_driver_offers WHERE ride_id = $1`, rideID).Scan(&offerStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM drivers WHERE id = $1`, driverID).Scan(&driverStatus); err != nil {
		t.Fatal(err)
	}
	processed, retries := offerOutboxCounts(t, db, rideID)
	if rideStatus != "MATCHING" || offerStatus != "TIMEOUT" || driverStatus != "ONLINE" || processed != 1 || retries != 1 {
		t.Fatalf("expiration: ride=%s offer=%s driver=%s processed=%d retries=%d", rideStatus, offerStatus, driverStatus, processed, retries)
	}
}

func TestOfferExpirationSurvivesRedisReservationLossAndCleanupOutage(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_REDIS_ADDR is required")
		}
		t.Skip("RIDEFORGE_TEST_REDIS_ADDR is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client, err := redisinfra.NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	live := client.GetRaw()
	defer live.Close()
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	insertExpiredDispatchOffer(t, db, rideID, driverID, 1)
	locker := redisinfra.NewRedisDriverLocker(client, redisinfra.DriverLockerOptions{LockTTL: time.Minute})
	reserved, err := locker.Reserve(ctx, driverID, rideID)
	if err != nil || !reserved {
		t.Fatalf("reserve driver: %v, %v", reserved, err)
	}
	lockKey := "driver:lock:" + driverID.String()
	defer live.Del(context.Background(), lockKey)
	// A Redis restart can lose the reservation; PostgreSQL still exposes the overdue offer.
	if err := live.Del(ctx, lockKey).Err(); err != nil {
		t.Fatal(err)
	}
	worker := matching.NewOfferExpirationWorker(postgres.NewOfferExpirationRepository(db), postgres.NewTxManager(db), postgres.NewOutboxRepository(db), locker, time.Second, 10, zap.NewNop())
	if err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	processed, retries := offerOutboxCounts(t, db, rideID)
	if processed != 1 || retries != 1 {
		t.Fatalf("after Redis loss: processed=%d retries=%d", processed, retries)
	}

	// A failed Redis cleanup also cannot undo the database transition.
	rideID2, driverID2 := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID2, ride.StatusMatching, nil)
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID2); err != nil {
		t.Fatal(err)
	}
	insertExpiredDispatchOffer(t, db, rideID2, driverID2, 1)
	unavailable := matching.NewOfferExpirationWorker(postgres.NewOfferExpirationRepository(db), postgres.NewTxManager(db), postgres.NewOutboxRepository(db), failingLocker{}, time.Second, 10, zap.NewNop())
	if err := unavailable.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	processed, retries = offerOutboxCounts(t, db, rideID2)
	if processed != 1 || retries != 1 {
		t.Fatalf("after Redis cleanup outage: processed=%d retries=%d", processed, retries)
	}
}

func TestOfferExpirationDatabaseOutageLeavesWorkRecoverable(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	insertExpiredDispatchOffer(t, db, rideID, driverID, 1)
	dead, err := sql.Open("postgres", "postgres://rideforge:rideforge@127.0.0.1:1/rideforge?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer dead.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := newExpirationWorker(dead, postgres.NewOutboxRepository(dead), 10).RunOnce(ctx); err == nil {
		t.Fatal("expected database outage error")
	}
	if err := newExpirationWorker(db, postgres.NewOutboxRepository(db), 10).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	processed, retries := offerOutboxCounts(t, db, rideID)
	if processed != 1 || retries != 1 {
		t.Fatalf("database recovery: processed=%d retries=%d", processed, retries)
	}
}

func TestExpiredOfferOutboxSurvivesKafkaOutage(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	insertExpiredDispatchOffer(t, db, rideID, driverID, 1)
	if err := newExpirationWorker(db, postgres.NewOutboxRepository(db), 10).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var payload []byte
	if err := db.QueryRow(`SELECT payload FROM outbox_events WHERE aggregate_id = $1 AND event_type = 'driver.timeout.processed'`, rideID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	producer := kafka.NewProducer([]string{"127.0.0.1:1"}, "ride.events")
	defer producer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := producer.PublishRaw(ctx, "driver.timeout.processed", payload); err == nil {
		t.Fatal("unavailable Kafka broker unexpectedly acknowledged event")
	}
	var unpublished int
	if err := db.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE aggregate_id = $1 AND published = false`, rideID).Scan(&unpublished); err != nil {
		t.Fatal(err)
	}
	if unpublished != 2 {
		t.Fatalf("unpublished timeout and retry rows = %d, want 2", unpublished)
	}
}
