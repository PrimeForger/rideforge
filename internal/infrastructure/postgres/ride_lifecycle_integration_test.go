package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/application"
	driverapp "github.com/ashadashraf/ride-hail-app/internal/application/driver"
	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type lifecycleFailedOutbox struct{ ports.OutboxRepository }

func (lifecycleFailedOutbox) Insert(context.Context, *sql.Tx, *outbox.Event) error {
	return errors.New("injected outbox failure")
}

type lifecycleLostCommit struct{ ports.TransactionManager }

func (m lifecycleLostCommit) WithinTx(ctx context.Context, fn func(*sql.Tx) error) error {
	if err := m.TransactionManager.WithinTx(ctx, fn); err != nil {
		return err
	}
	return ports.ErrTransactionOutcomeUnknown
}

func TestLifecycleAtomicityConcurrentReplayAndNewAssignment(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	ctx := context.Background()
	owner, id := uuid.New(), uuid.New()
	if _, err := db.Exec(`INSERT INTO drivers(id,status) VALUES($1,'BUSY')`, owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec(`DELETE FROM outbox_events WHERE aggregate_id IN (SELECT id FROM rides WHERE driver_id=$1) OR aggregate_id=$1`, owner)
		db.Exec(`DELETE FROM rides WHERE driver_id=$1`, owner)
		db.Exec(`DELETE FROM drivers WHERE id=$1`, owner)
	})
	insertDispatchRide(t, db, id, ride.StatusAccepted, &owner)
	// The matching deadline must never truncate an accepted trip.
	if _, err := db.Exec(`UPDATE rides SET created_at=clock_timestamp()-interval '1 hour',matching_deadline_at=clock_timestamp()-interval '1 second' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	txm := postgres.NewTxManager(db)
	out := postgres.NewOutboxRepository(db)
	service := func(m ports.TransactionManager, o ports.OutboxRepository) *application.RideService {
		return application.NewRideService(rides, m, o, nil, nil, drivers)
	}
	s := service(txm, out)
	if _, err := s.AdvanceRide(ctx, id, uuid.New(), ride.StatusArrived); !errors.Is(err, ride.ErrAssignmentOwnership) {
		t.Fatalf("foreign command %v", err)
	}
	for _, next := range []ride.Status{ride.StatusArrived, ride.StatusStarted} {
		if _, err := s.AdvanceRide(ctx, id, owner, next); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service(txm, lifecycleFailedOutbox{out}).AdvanceRide(ctx, id, owner, ride.StatusCompleted); err == nil {
		t.Fatal("outbox failure ignored")
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM rides WHERE id=$1`, id).Scan(&status); err != nil || status != "STARTED" {
		t.Fatalf("rollback ride %s %v", status, err)
	}
	if err := db.QueryRow(`SELECT status FROM drivers WHERE id=$1`, owner).Scan(&status); err != nil || status != "BUSY" {
		t.Fatalf("rollback driver %s %v", status, err)
	}
	// Commit is real; only the returned acknowledgement is made uncertain.
	if _, err := service(lifecycleLostCommit{txm}, out).AdvanceRide(ctx, id, owner, ride.StatusCompleted); !errors.Is(err, ports.ErrTransactionOutcomeUnknown) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := s.AdvanceRide(ctx, id, owner, ride.StatusCompleted); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='ride.completed'`, id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("effective completion count %d %v", count, err)
	}
	second := uuid.New()
	insertDispatchRide(t, db, second, ride.StatusAccepted, &owner)
	if _, err := db.Exec(`UPDATE drivers SET status='BUSY',status_revision=status_revision+1 WHERE id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	before, err := drivers.GetByID(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdvanceRide(ctx, id, owner, ride.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	after, err := drivers.GetByID(ctx, owner)
	if err != nil || after.Status != "BUSY" || after.StatusRevision != before.StatusRevision {
		t.Fatalf("old completion changed new assignment: %+v %v", after, err)
	}
}

func TestConcurrentFirstCompletionAndOfflineRetryPreservesIntent(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	ctx := context.Background()
	owner, id := uuid.New(), uuid.New()
	insertDispatchDriver(t, db, owner, "BUSY")
	insertDispatchRide(t, db, id, ride.StatusAccepted, &owner)
	t.Cleanup(func() { db.Exec(`DELETE FROM outbox_events WHERE aggregate_id=$1`, owner) })
	txm, out := postgres.NewTxManager(db), postgres.NewOutboxRepository(db)
	s := application.NewRideService(rides, txm, out, nil, nil, drivers)
	for _, next := range []ride.Status{ride.StatusArrived, ride.StatusStarted} {
		if _, err := s.AdvanceRide(ctx, id, owner, next); err != nil {
			t.Fatal(err)
		}
	}
	start := make(chan struct{})
	type availabilityResult struct {
		offline bool
		err     error
	}
	errs := make(chan availabilityResult, 9)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := s.AdvanceRide(ctx, id, owner, ride.StatusCompleted)
			errs <- availabilityResult{err: err}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		errs <- availabilityResult{offline: true, err: driverapp.NewDriverService(drivers, txm, out, nil).GoOffline(ctx, owner, "manual")}
	}()
	close(start)
	wg.Wait()
	close(errs)
	retryOffline := false
	for result := range errs {
		if result.offline && errors.Is(result.err, ports.ErrDriverUnavailable) {
			// An explicit 409 during the active assignment does not promise an
			// offline intent. The client retries after completion has committed.
			retryOffline = true
			continue
		}
		if result.err != nil {
			t.Fatal(result.err)
		}
	}
	if retryOffline {
		before, err := drivers.GetByID(ctx, owner)
		if err != nil || before.Status != "ONLINE" {
			t.Fatalf("rejected offline changed active availability: %+v %v", before, err)
		}
		var premature int
		if err := db.QueryRow(`SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='driver.offline'`, owner).Scan(&premature); err != nil || premature != 0 {
			t.Fatalf("rejected offline emitted event: %d %v", premature, err)
		}
		if err := driverapp.NewDriverService(drivers, txm, out, nil).GoOffline(ctx, owner, "manual retry after completion"); err != nil {
			t.Fatal(err)
		}
	}
	d, err := drivers.GetByID(ctx, owner)
	if err != nil || d.Status != "OFFLINE" {
		t.Fatalf("offline intent lost: %+v %v", d, err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='ride.completed'`, id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("effective completion count %d %v", count, err)
	}
}

func TestCompletionRacingNewAcceptancePreservesOneActiveAssignment(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	ctx := context.Background()
	owner, old, next := uuid.New(), uuid.New(), uuid.New()
	insertDispatchDriver(t, db, owner, "BUSY")
	insertDispatchRide(t, db, old, ride.StatusAccepted, &owner)
	insertDispatchRide(t, db, next, ride.StatusMatching, nil)
	insertDispatchOffer(t, db, next, owner, ride.OfferStatusOffered, 1)
	t.Cleanup(func() { db.Exec(`DELETE FROM outbox_events WHERE aggregate_id=$1`, owner) })
	txm := postgres.NewTxManager(db)
	s := application.NewRideService(rides, txm, postgres.NewOutboxRepository(db), nil, nil, drivers)
	for _, status := range []ride.Status{ride.StatusArrived, ride.StatusStarted} {
		if _, err := s.AdvanceRide(ctx, old, owner, status); err != nil {
			t.Fatal(err)
		}
	}
	response := newDispatchResponseService(db, rides, drivers)
	accept := func() error {
		return txm.WithinTx(ctx, func(tx *sql.Tx) error { return response.HandleDriverAccepted(ctx, tx, next, owner) })
	}
	start := make(chan struct{})
	a, b := make(chan error, 1), make(chan error, 1)
	go func() { <-start; _, err := s.AdvanceRide(ctx, old, owner, ride.StatusCompleted); a <- err }()
	go func() { <-start; b <- accept() }()
	close(start)
	if err := <-a; err != nil {
		t.Fatal(err)
	}
	if err := <-b; err != nil {
		if !errors.Is(err, ports.ErrDriverUnavailable) {
			t.Fatal(err)
		}
		if err := accept(); err != nil {
			t.Fatal(err)
		}
	}
	d, err := drivers.GetByID(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	revision := d.StatusRevision
	if err := driverapp.NewDriverService(drivers, txm, postgres.NewOutboxRepository(db), nil).GoOnline(ctx, owner, 10, 20); !errors.Is(err, ports.ErrDriverUnavailable) {
		t.Fatalf("availability bypass accepted active ride: %v", err)
	}
	if _, err := s.AdvanceRide(ctx, old, owner, ride.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	d, err = drivers.GetByID(ctx, owner)
	if err != nil || d.Status != "BUSY" || d.StatusRevision != revision {
		t.Fatalf("old completion changed new assignment: %+v %v", d, err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM rides WHERE driver_id=$1 AND status IN ('ACCEPTED','ARRIVED','STARTED')`, owner).Scan(&n); err != nil || n != 1 {
		t.Fatalf("active assignment count %d %v", n, err)
	}
}

func TestCompletionPreservesOfflineAndSerializesAvailability(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	ctx := context.Background()
	owner, id := uuid.New(), uuid.New()
	if _, err := db.Exec(`INSERT INTO drivers(id,status) VALUES($1,'OFFLINE')`, owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec(`DELETE FROM outbox_events WHERE aggregate_id=$1`, id)
		db.Exec(`DELETE FROM rides WHERE id=$1`, id)
		db.Exec(`DELETE FROM drivers WHERE id=$1`, owner)
	})
	insertDispatchRide(t, db, id, ride.StatusAccepted, &owner)
	s := application.NewRideService(rides, postgres.NewTxManager(db), postgres.NewOutboxRepository(db), nil, nil, drivers)
	for _, next := range []ride.Status{ride.StatusArrived, ride.StatusStarted, ride.StatusCompleted} {
		if _, err := s.AdvanceRide(ctx, id, owner, next); err != nil {
			t.Fatal(err)
		}
	}
	d, err := drivers.GetByID(ctx, owner)
	if err != nil || d.Status != "OFFLINE" {
		t.Fatalf("offline intent overwritten: %+v %v", d, err)
	}
}
