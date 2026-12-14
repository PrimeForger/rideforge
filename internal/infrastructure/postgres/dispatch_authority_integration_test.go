package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	driverapp "github.com/ashadashraf/ride-hail-app/internal/application/driver"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/ashadashraf/ride-hail-app/internal/testsupport/identityfixture"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"go.uber.org/zap"
)

func dispatchTestDB(t *testing.T) (*sql.DB, *postgres.RideRepository, *postgres.DriverRepository) {
	t.Helper()
	url := os.Getenv("RIDEFORGE_TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_POSTGRES_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_DATABASE_URL is required for PostgreSQL integration tests")
		}
		t.Skip("RIDEFORGE_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := postgres.NewDB(ctx, url)
	if err != nil {
		t.Fatalf("connect to migrated PostgreSQL test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	installDispatchSyntheticGeography(t, db)
	return db, postgres.NewRideRepository(db), postgres.NewDriverRepository(db)
}

type dispatchTestGeography struct{ country, region, area, route uuid.UUID }

var dispatchGeography sync.Map

func installDispatchSyntheticGeography(t *testing.T, db *sql.DB) {
	t.Helper()
	g := dispatchTestGeography{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	boundary := `MULTIPOLYGON(((19.9 9.9,20.1 9.9,20.1 10.1,19.9 10.1,19.9 9.9)))`
	for _, step := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO countries (id,code,name) VALUES ($1,$2,$2)`, []any{g.country, g.country.String()}},
		{`INSERT INTO administrative_regions (id,country_id,code,name,boundary) VALUES ($1,$2,$3,$3,ST_Multi(ST_GeomFromText($4,4326)))`, []any{g.region, g.country, g.region.String(), boundary}},
		{`INSERT INTO service_areas (id,name,boundary,status) VALUES ($1,$2,ST_Multi(ST_GeomFromText($3,4326)),'ACTIVE')`, []any{g.area, g.area.String(), boundary}},
		{`INSERT INTO service_area_routes (id,origin_area_id,destination_area_id,active) VALUES ($1,$2,$2,true)`, []any{g.route, g.area}},
	} {
		if _, err := db.Exec(step.query, step.args...); err != nil {
			t.Fatal(err)
		}
	}
	dispatchGeography.Store(db, g)
	t.Cleanup(func() {
		dispatchGeography.Delete(db)
		_, _ = db.Exec(`DELETE FROM service_area_routes WHERE id=$1`, g.route)
		_, _ = db.Exec(`DELETE FROM service_areas WHERE id=$1`, g.area)
		_, _ = db.Exec(`DELETE FROM administrative_regions WHERE id=$1`, g.region)
		_, _ = db.Exec(`DELETE FROM countries WHERE id=$1`, g.country)
	})
}

type dispatchTestLocker struct{}

func (dispatchTestLocker) Reserve(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}
func (dispatchTestLocker) Release(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}
func (dispatchTestLocker) ForceRelease(context.Context, uuid.UUID) error { return nil }

func newDispatchResponseService(db *sql.DB, rides *postgres.RideRepository, drivers *postgres.DriverRepository) *driverapp.DriverResponseService {
	geography := postgres.NewPostGISResolver(db)
	return driverapp.NewDriverResponseService(rides, drivers, dispatchTestLocker{}, postgres.NewOutboxRepository(db), geography,
		postgres.NewServiceAreaPolicyRepository(geography), postgres.NewDriverAuthorizationRepository(db), zap.NewNop())
}

func insertDispatchRide(t *testing.T, db *sql.DB, id uuid.UUID, status ride.Status, driverID *uuid.UUID) {
	t.Helper()
	var assigned any
	if driverID != nil {
		assigned = *driverID
	}
	gAny, ok := dispatchGeography.Load(db)
	if !ok {
		t.Fatal("synthetic geography missing")
	}
	g := gAny.(dispatchTestGeography)
	_, err := db.Exec(`INSERT INTO rides (id, rider_id, driver_id, pickup_latitude, pickup_longitude,
		destination_latitude, destination_longitude, pickup_administrative_region_id,
		destination_administrative_region_id, pickup_service_area_id, destination_service_area_id,
		status, version, created_at, updated_at)
		VALUES ($1,$2,$3,10,20,10,20,$4,$4,$5,$5,$6,0,NOW(),NOW())`, id, uuid.New(), assigned, g.region, g.area, string(status))
	if err != nil {
		t.Fatalf("insert test ride: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = db.ExecContext(ctx, `DELETE FROM outbox_events WHERE aggregate_id = $1`, id)
		_, _ = db.ExecContext(ctx, `DELETE FROM ride_driver_offers WHERE ride_id = $1`, id)
		_, _ = db.ExecContext(ctx, `DELETE FROM rides WHERE id = $1`, id)
	})
}

func insertDispatchDriver(t *testing.T, db *sql.DB, id uuid.UUID, status string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO drivers (id, status, lat, lng) VALUES ($1, $2, 0, 0)`, id, status); err != nil {
		t.Fatalf("insert test driver: %v", err)
	}
	identityfixture.ApproveDriver(t, db, id)
	gAny, ok := dispatchGeography.Load(db)
	if !ok {
		t.Fatal("synthetic geography missing")
	}
	g := gAny.(dispatchTestGeography)
	if _, err := db.Exec(`INSERT INTO driver_region_authorizations (driver_id,administrative_region_id,active) VALUES ($1,$2,true)`, id, g.region); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = db.ExecContext(ctx, `DELETE FROM driver_region_authorizations WHERE driver_id = $1`, id)
		_, _ = db.ExecContext(ctx, `DELETE FROM drivers WHERE id = $1`, id)
	})
}

func insertDispatchOffer(t *testing.T, db *sql.DB, rideID, driverID uuid.UUID, status ride.OfferStatus, attempt int) {
	t.Helper()
	var exists bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM drivers WHERE id=$1)`, driverID).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		insertDispatchDriver(t, db, driverID, "ONLINE")
	}
	if _, err := db.Exec(`UPDATE rides SET dispatch_attempt = GREATEST(dispatch_attempt, $2) WHERE id = $1`, rideID, attempt); err != nil {
		t.Fatalf("set test generation: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO ride_driver_offers (ride_id, driver_id, status, attempt, expires_at) VALUES ($1, $2, $3, $4, clock_timestamp() + interval '1 hour')`, rideID, driverID, string(status), attempt); err != nil {
		t.Fatalf("insert test offer: %v", err)
	}
}

func TestMatchingAttemptClaimSerializesRetryEventsAndFencesStaleWorker(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rideID := uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)

	firstTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer firstTx.Rollback()
	generation, err := drivers.ClaimMatchingAttemptTx(ctx, firstTx, rideID)
	if err != nil || generation != 1 {
		t.Fatalf("first claim = (%d, %v), want (1, nil)", generation, err)
	}
	firstDriver := uuid.New()
	insertDispatchDriver(t, db, firstDriver, "ONLINE")
	if err := drivers.InsertRideOfferTx(ctx, firstTx, rideID, firstDriver, generation, generation, time.Minute); err != nil {
		t.Fatalf("persist first-generation offer: %v", err)
	}
	claimStarted := make(chan int)
	claimResult := make(chan error, 1)
	go func() {
		secondTx, beginErr := db.BeginTx(ctx, nil)
		if beginErr != nil {
			claimResult <- beginErr
			return
		}
		var backendPID int
		if err := secondTx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&backendPID); err != nil {
			_ = secondTx.Rollback()
			claimResult <- err
			return
		}
		claimStarted <- backendPID
		_, claimErr := drivers.ClaimMatchingAttemptTx(ctx, secondTx, rideID)
		_ = secondTx.Rollback()
		claimResult <- claimErr
	}()
	waitForBlockedBackend(t, db, receiveBackendPID(t, claimStarted, claimResult), claimResult)
	if err := firstTx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-claimResult; !errors.Is(err, ports.ErrMatchingAttemptUnavailable) {
		t.Fatalf("concurrent retry claim error = %v, want unavailable", err)
	}
	staleTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	staleRide := &ride.Ride{ID: rideID, Version: 0, Status: ride.StatusMatching}
	if err := rides.SaveTx(ctx, staleTx, staleRide); !errors.Is(err, postgres.ErrOptimisticLockConflict) {
		t.Fatalf("save with pre-claim version error = %v, want optimistic conflict", err)
	}
	_ = staleTx.Rollback()

	updateTx := mustBegin(t, db)
	if err := drivers.UpdateOfferStatusTx(ctx, updateTx, rideID, firstDriver, ride.OfferStatusTimeout); err != nil {
		t.Fatal(err)
	}
	if err := updateTx.Commit(); err != nil {
		t.Fatal(err)
	}

	retryTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	secondGeneration, err := drivers.ClaimMatchingAttemptTx(ctx, retryTx, rideID)
	if err != nil || secondGeneration != 2 {
		t.Fatalf("retry claim = (%d, %v), want (2, nil)", secondGeneration, err)
	}
	if err := drivers.InsertRideOfferTx(ctx, retryTx, rideID, uuid.New(), generation, generation, time.Minute); !errors.Is(err, ports.ErrMatchingAttemptUnavailable) {
		t.Fatalf("stale generation insert error = %v, want unavailable", err)
	}
	_ = retryTx.Rollback()

	rollbackTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	rolledBackGeneration, err := drivers.ClaimMatchingAttemptTx(ctx, rollbackTx, rideID)
	if err != nil || rolledBackGeneration != 2 {
		t.Fatalf("claim after rollback = (%d, %v), want (2, nil)", rolledBackGeneration, err)
	}
	_ = rollbackTx.Rollback()

	recoveryTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	recoveredGeneration, err := drivers.ClaimMatchingAttemptTx(ctx, recoveryTx, rideID)
	if err != nil || recoveredGeneration != 2 {
		t.Fatalf("recovered claim = (%d, %v), want (2, nil)", recoveredGeneration, err)
	}
	recoveredDriver := uuid.New()
	insertDispatchDriver(t, db, recoveredDriver, "ONLINE")
	if err := drivers.InsertRideOfferTx(ctx, recoveryTx, rideID, recoveredDriver, recoveredGeneration, recoveredGeneration, time.Minute); err != nil {
		t.Fatalf("persist recovered offer: %v", err)
	}
	if err := recoveryTx.Commit(); err != nil {
		t.Fatal(err)
	}
	var finalGeneration, activeOffers int
	if err := db.QueryRowContext(ctx, `SELECT dispatch_attempt FROM rides WHERE id = $1`, rideID).Scan(&finalGeneration); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ride_driver_offers WHERE ride_id = $1 AND status = 'OFFERED'`, rideID).Scan(&activeOffers); err != nil {
		t.Fatal(err)
	}
	if finalGeneration != 2 || activeOffers != 1 {
		t.Fatalf("after recovery: generation=%d active offers=%d, want (2, 1)", finalGeneration, activeOffers)
	}
}

func waitForBlockedBackend(t *testing.T, db *sql.DB, pid int, result <-chan error) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waitType sql.NullString
		if err := db.QueryRow(`SELECT wait_event_type FROM pg_stat_activity WHERE pid = $1`, pid).Scan(&waitType); err != nil {
			t.Fatal(err)
		}
		if waitType.String == "Lock" {
			return
		}
		select {
		case err := <-result:
			t.Fatalf("concurrent operation completed before lock conflict: %v", err)
		case <-deadline.C:
			t.Fatal("concurrent operation never waited for ride row lock")
		case <-ticker.C:
		}
	}
}

func receiveBackendPID(t *testing.T, pid <-chan int, result <-chan error) int {
	t.Helper()
	select {
	case value := <-pid:
		return value
	case err := <-result:
		t.Fatalf("concurrent transaction could not start: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("concurrent transaction did not report its backend PID")
	}
	return 0
}

func TestStaleOfferInsertWaitsForClaimAndRejectsOldGeneration(t *testing.T) {
	db, _, drivers := dispatchTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rideID := uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	initialTx := mustBegin(t, db)
	initialGeneration, err := drivers.ClaimMatchingAttemptTx(ctx, initialTx, rideID)
	if err != nil || initialGeneration != 1 {
		t.Fatalf("initial claim = (%d, %v), want (1, nil)", initialGeneration, err)
	}
	if err := initialTx.Commit(); err != nil {
		t.Fatal(err)
	}
	claimTx := mustBegin(t, db)
	defer claimTx.Rollback()
	nextGeneration, err := drivers.ClaimMatchingAttemptTx(ctx, claimTx, rideID)
	if err != nil || nextGeneration != 2 {
		t.Fatalf("second claim = (%d, %v), want (2, nil)", nextGeneration, err)
	}
	stalePID := make(chan int)
	staleResult := make(chan error, 1)
	go func() {
		staleTx, err := db.BeginTx(ctx, nil)
		if err != nil {
			staleResult <- err
			return
		}
		var pid int
		if err := staleTx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			_ = staleTx.Rollback()
			staleResult <- err
			return
		}
		stalePID <- pid
		err = drivers.InsertRideOfferTx(ctx, staleTx, rideID, uuid.New(), initialGeneration, initialGeneration, time.Minute)
		if err == nil {
			err = staleTx.Commit()
		} else {
			_ = staleTx.Rollback()
		}
		staleResult <- err
	}()
	waitForBlockedBackend(t, db, receiveBackendPID(t, stalePID, staleResult), staleResult)
	if err := claimTx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-staleResult; !errors.Is(err, ports.ErrMatchingAttemptUnavailable) {
		t.Fatalf("stale offer error = %v, want generation fence", err)
	}
	var offers int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ride_driver_offers WHERE ride_id = $1`, rideID).Scan(&offers); err != nil {
		t.Fatal(err)
	}
	if offers != 0 {
		t.Fatalf("stale offers committed = %d, want 0", offers)
	}
}

func mustBegin(t *testing.T, db *sql.DB) *sql.Tx {
	t.Helper()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

func assertNoAcceptanceEffects(t *testing.T, db *sql.DB, rideID, driverID uuid.UUID, wantRide, wantDriver string) {
	t.Helper()
	var rideStatus, driverStatus string
	var assigned sql.NullString
	if err := db.QueryRow(`SELECT status, driver_id FROM rides WHERE id = $1`, rideID).Scan(&rideStatus, &assigned); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM drivers WHERE id = $1`, driverID).Scan(&driverStatus); err != nil {
		t.Fatal(err)
	}
	var acceptedOffers, acceptedEvents int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ride_driver_offers WHERE ride_id = $1 AND status = 'ACCEPTED'`, rideID).Scan(&acceptedOffers); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE aggregate_id = $1 AND event_type = 'ride.accepted'`, rideID).Scan(&acceptedEvents); err != nil {
		t.Fatal(err)
	}
	if rideStatus != wantRide || driverStatus != wantDriver || assigned.Valid || acceptedOffers != 0 || acceptedEvents != 0 {
		t.Fatalf("rejected acceptance changed rows: ride=%s assigned=%v driver=%s accepted offers=%d events=%d", rideStatus, assigned, driverStatus, acceptedOffers, acceptedEvents)
	}
}

func runConcurrentAccepts(t *testing.T, db *sql.DB, service *driverapp.DriverResponseService, pairs [][2]uuid.UUID) []error {
	t.Helper()
	start := make(chan struct{})
	results := make(chan error, len(pairs))
	var ready sync.WaitGroup
	ready.Add(len(pairs))
	for _, pair := range pairs {
		pair := pair
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				ready.Done()
				results <- err
				return
			}
			ready.Done()
			<-start
			err = service.HandleDriverAccepted(ctx, tx, pair[0], pair[1])
			if err == nil {
				err = tx.Commit()
			} else {
				_ = tx.Rollback()
			}
			results <- err
		}()
	}
	ready.Wait()
	close(start)
	out := make([]error, 0, len(pairs))
	for range pairs {
		out = append(out, <-results)
	}
	return out
}

func TestConcurrentAcceptsOneRideHaveOneWinner(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	service := newDispatchResponseService(db, rides, drivers)
	rideID := uuid.New()
	driverIDs := []uuid.UUID{uuid.New(), uuid.New()}
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	for _, id := range driverIDs {
		insertDispatchDriver(t, db, id, "ONLINE")
		insertDispatchOffer(t, db, rideID, id, ride.OfferStatusOffered, 1)
	}

	results := runConcurrentAccepts(t, db, service, [][2]uuid.UUID{{rideID, driverIDs[0]}, {rideID, driverIDs[1]}})
	winners := 0
	for _, err := range results {
		if err == nil {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("successful assignments = %d, want exactly one; results: %v", winners, results)
	}
	var assigned uuid.UUID
	if err := db.QueryRow(`SELECT driver_id FROM rides WHERE id = $1`, rideID).Scan(&assigned); err != nil {
		t.Fatal(err)
	}
	var busyCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM drivers WHERE id = ANY($1) AND status = 'BUSY'`, pq.Array(driverIDs)).Scan(&busyCount); err != nil {
		t.Fatal(err)
	}
	if busyCount != 1 || assigned != driverIDs[0] && assigned != driverIDs[1] {
		t.Fatalf("assigned driver %s, busy count %d; want one matching winner", assigned, busyCount)
	}
	var accepted, offered, acceptedEvents int
	if err := db.QueryRow(`SELECT COUNT(*) FILTER (WHERE status = 'ACCEPTED'), COUNT(*) FILTER (WHERE status = 'OFFERED') FROM ride_driver_offers WHERE ride_id = $1`, rideID).Scan(&accepted, &offered); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE aggregate_id = $1 AND event_type = 'ride.accepted'`, rideID).Scan(&acceptedEvents); err != nil {
		t.Fatal(err)
	}
	if accepted != 1 || offered != 0 || acceptedEvents != 1 {
		t.Fatalf("after concurrent acceptance: accepted offers=%d pending offers=%d ride.accepted events=%d", accepted, offered, acceptedEvents)
	}
}

func TestConcurrentAcceptsOneDriverAcrossRidesHaveOneWinner(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	service := newDispatchResponseService(db, rides, drivers)
	driverID := uuid.New()
	rideIDs := []uuid.UUID{uuid.New(), uuid.New()}
	insertDispatchDriver(t, db, driverID, "ONLINE")
	for _, rideID := range rideIDs {
		insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
		insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusOffered, 1)
	}
	results := runConcurrentAccepts(t, db, service, [][2]uuid.UUID{{rideIDs[0], driverID}, {rideIDs[1], driverID}})
	winners := 0
	for _, err := range results {
		if err == nil {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("successful assignments = %d, want exactly one; results: %v", winners, results)
	}
	var assignedCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM rides WHERE driver_id = $1 AND status IN ('ACCEPTED', 'ARRIVED', 'STARTED')`, driverID).Scan(&assignedCount); err != nil {
		t.Fatal(err)
	}
	if assignedCount != 1 {
		t.Fatalf("active assignment count = %d, want 1", assignedCount)
	}
	var busy, acceptedEvents, matchingRides int
	if err := db.QueryRow(`SELECT COUNT(*) FROM drivers WHERE id = $1 AND status = 'BUSY'`, driverID).Scan(&busy); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE aggregate_id = ANY($1) AND event_type = 'ride.accepted'`, pq.Array(rideIDs)).Scan(&acceptedEvents); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM rides WHERE id = ANY($1) AND status = 'MATCHING' AND driver_id IS NULL`, pq.Array(rideIDs)).Scan(&matchingRides); err != nil {
		t.Fatal(err)
	}
	if busy != 1 || acceptedEvents != 1 || matchingRides != 1 {
		t.Fatalf("after same-driver race: busy=%d accepted events=%d unassigned matching rides=%d", busy, acceptedEvents, matchingRides)
	}
}

func TestAcceptanceRejectsMissingOfferBusyDriverAndUnmatchableRide(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	service := newDispatchResponseService(db, rides, drivers)
	ctx := context.Background()

	t.Run("missing offer", func(t *testing.T) {
		rideID, driverID := uuid.New(), uuid.New()
		insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
		insertDispatchDriver(t, db, driverID, "ONLINE")
		tx := mustBegin(t, db)
		if err := service.HandleDriverAccepted(ctx, tx, rideID, driverID); !errors.Is(err, ports.ErrOfferUnavailable) {
			t.Fatalf("accept missing offer error = %v, want unavailable", err)
		}
		_ = tx.Rollback()
		assertNoAcceptanceEffects(t, db, rideID, driverID, "MATCHING", "ONLINE")
	})

	t.Run("expired offer", func(t *testing.T) {
		rideID, driverID := uuid.New(), uuid.New()
		insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
		insertDispatchDriver(t, db, driverID, "ONLINE")
		insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusExpired, 1)
		tx := mustBegin(t, db)
		if err := service.HandleDriverAccepted(ctx, tx, rideID, driverID); !errors.Is(err, ports.ErrOfferUnavailable) {
			t.Fatalf("accept expired offer error = %v, want unavailable", err)
		}
		_ = tx.Rollback()
		assertNoAcceptanceEffects(t, db, rideID, driverID, "MATCHING", "ONLINE")
	})

	t.Run("busy driver", func(t *testing.T) {
		rideID, driverID := uuid.New(), uuid.New()
		insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
		insertDispatchDriver(t, db, driverID, "BUSY")
		insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusOffered, 1)
		tx := mustBegin(t, db)
		if err := service.HandleDriverAccepted(ctx, tx, rideID, driverID); !errors.Is(err, ports.ErrDriverUnavailable) {
			t.Fatalf("accept busy driver error = %v, want unavailable", err)
		}
		_ = tx.Rollback()
		assertNoAcceptanceEffects(t, db, rideID, driverID, "MATCHING", "BUSY")
	})

	t.Run("unmatchable ride", func(t *testing.T) {
		rideID, driverID := uuid.New(), uuid.New()
		insertDispatchRide(t, db, rideID, ride.StatusRequested, nil)
		insertDispatchDriver(t, db, driverID, "ONLINE")
		insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusOffered, 1)
		tx := mustBegin(t, db)
		if err := service.HandleDriverAccepted(ctx, tx, rideID, driverID); err == nil {
			t.Fatal("accepted an offer for a ride outside matching")
		}
		_ = tx.Rollback()
		assertNoAcceptanceEffects(t, db, rideID, driverID, "REQUESTED", "ONLINE")
	})

	for _, status := range []ride.OfferStatus{ride.OfferStatusRejected, ride.OfferStatusTimeout} {
		t.Run("ineligible "+string(status), func(t *testing.T) {
			rideID, driverID := uuid.New(), uuid.New()
			insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
			insertDispatchDriver(t, db, driverID, "ONLINE")
			insertDispatchOffer(t, db, rideID, driverID, status, 1)
			tx := mustBegin(t, db)
			if err := service.HandleDriverAccepted(ctx, tx, rideID, driverID); !errors.Is(err, ports.ErrOfferUnavailable) {
				t.Fatalf("accept %s offer error = %v, want unavailable", status, err)
			}
			_ = tx.Rollback()
			assertNoAcceptanceEffects(t, db, rideID, driverID, "MATCHING", "ONLINE")
		})
	}

	t.Run("offline driver", func(t *testing.T) {
		rideID, driverID := uuid.New(), uuid.New()
		insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
		insertDispatchDriver(t, db, driverID, "OFFLINE")
		insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusOffered, 1)
		tx := mustBegin(t, db)
		if err := service.HandleDriverAccepted(ctx, tx, rideID, driverID); !errors.Is(err, ports.ErrDriverUnavailable) {
			t.Fatalf("accept offer for offline driver error = %v, want unavailable", err)
		}
		_ = tx.Rollback()
		assertNoAcceptanceEffects(t, db, rideID, driverID, "MATCHING", "OFFLINE")
	})
}

func TestAcceptanceRollbackKeepsRideDriverAndOfferConsistent(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	service := newDispatchResponseService(db, rides, drivers)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	insertDispatchDriver(t, db, driverID, "ONLINE")
	insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusOffered, 1)
	tx := mustBegin(t, db)
	if err := service.HandleDriverAccepted(context.Background(), tx, rideID, driverID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var rideStatus, driverStatus, offerStatus string
	if err := db.QueryRow(`SELECT status FROM rides WHERE id = $1`, rideID).Scan(&rideStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM drivers WHERE id = $1`, driverID).Scan(&driverStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM ride_driver_offers WHERE ride_id = $1 AND driver_id = $2`, rideID, driverID).Scan(&offerStatus); err != nil {
		t.Fatal(err)
	}
	if rideStatus != string(ride.StatusMatching) || driverStatus != "ONLINE" || offerStatus != string(ride.OfferStatusOffered) {
		t.Fatalf("after rollback: ride=%s driver=%s offer=%s", rideStatus, driverStatus, offerStatus)
	}
	var eventCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE aggregate_id = $1 AND event_type = 'ride.accepted'`, rideID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 0 {
		t.Fatalf("ride.accepted outbox rows after rollback = %d, want 0", eventCount)
	}
}

func TestRepeatedAcceptanceDoesNotDuplicateAssignmentOrOutbox(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	service := newDispatchResponseService(db, rides, drivers)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	insertDispatchDriver(t, db, driverID, "ONLINE")
	insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusOffered, 1)
	for range 2 {
		tx := mustBegin(t, db)
		if err := service.HandleDriverAccepted(context.Background(), tx, rideID, driverID); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	var status, offerStatus, driverStatus string
	var assigned uuid.UUID
	if err := db.QueryRow(`SELECT status, driver_id FROM rides WHERE id = $1`, rideID).Scan(&status, &assigned); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM ride_driver_offers WHERE ride_id = $1 AND driver_id = $2`, rideID, driverID).Scan(&offerStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM drivers WHERE id = $1`, driverID).Scan(&driverStatus); err != nil {
		t.Fatal(err)
	}
	var events int
	if err := db.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE aggregate_id = $1 AND event_type = 'ride.accepted'`, rideID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if status != "ACCEPTED" || assigned != driverID || offerStatus != "ACCEPTED" || driverStatus != "BUSY" || events != 1 {
		t.Fatalf("repeated acceptance: ride=%s assigned=%s offer=%s driver=%s events=%d", status, assigned, offerStatus, driverStatus, events)
	}
}

func TestActiveRideAssignmentUniqueIndexRejectsSecondRide(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	driverID := uuid.New()
	insertDispatchDriver(t, db, driverID, "BUSY")
	firstRide := uuid.New()
	insertDispatchRide(t, db, firstRide, ride.StatusAccepted, &driverID)
	for _, status := range []ride.Status{ride.StatusAccepted, ride.StatusArrived, ride.StatusStarted} {
		t.Run(string(status), func(t *testing.T) {
			_, err := db.Exec(`INSERT INTO rides (id, rider_id, driver_id, pickup_latitude, pickup_longitude, status, version, created_at, updated_at)
				VALUES ($1, $2, $3, 10, 20, $4, 0, NOW(), NOW())`, uuid.New(), uuid.New(), driverID, string(status))
			var pqErr *pq.Error
			if !errors.As(err, &pqErr) || pqErr.Code != "23505" || pqErr.Constraint != "idx_rides_one_active_assignment_per_driver" {
				t.Fatalf("second active assignment error = %v, want named unique-index violation", err)
			}
		})
	}
	if _, err := db.Exec(`UPDATE rides SET status = 'COMPLETED' WHERE id = $1`, firstRide); err != nil {
		t.Fatal(err)
	}
	secondRide := uuid.New()
	insertDispatchRide(t, db, secondRide, ride.StatusStarted, &driverID)
	var active int
	if err := db.QueryRow(`SELECT COUNT(*) FROM rides WHERE driver_id = $1 AND status IN ('ACCEPTED', 'ARRIVED', 'STARTED')`, driverID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 1 {
		t.Fatalf("active rides after terminal transition = %d, want 1", active)
	}
}
