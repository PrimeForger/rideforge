package outbox_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	relay "github.com/ashadashraf/ride-hail-app/internal/infrastructure/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type unavailableRepository struct {
	ports.OutboxRepository
	calls chan time.Time
}

func (r *unavailableRepository) Backlog(context.Context) (ports.OutboxBacklog, error) {
	r.calls <- time.Now()
	return ports.OutboxBacklog{}, errors.New("database unavailable")
}

func TestPollingFailureBacksOffAndShutdownInterruptsWait(t *testing.T) {
	repo := &unavailableRepository{calls: make(chan time.Time, 10)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); relay.NewWorker(repo, nil, 50*time.Millisecond).Start(ctx) }()
	var first time.Time
	select {
	case first = <-repo.calls:
	case <-time.After(time.Second):
		t.Fatal("no startup recovery scan")
	}
	select {
	case second := <-repo.calls:
		if second.Sub(first) < 1900*time.Millisecond {
			t.Fatal("dependency failure caused rapid polling")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("failed relay did not retry")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown failed to interrupt error backoff")
	}
}

type observedEmptyRepository struct {
	ports.OutboxRepository
	empty chan struct{}
	calls atomic.Int32
}

func (r *observedEmptyRepository) ClaimNext(ctx context.Context) (*ports.OutboxClaim, error) {
	r.calls.Add(1)
	claim, err := r.OutboxRepository.ClaimNext(ctx)
	if err == nil && claim == nil {
		select {
		case r.empty <- struct{}{}:
		default:
		}
	}
	return claim, err
}

func TestPollingDiscoversFutureWorkAndCancelsIdleWait(t *testing.T) {
	db := relayTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	repo := &observedEmptyRepository{OutboxRepository: postgres.NewOutboxRepository(db), empty: make(chan struct{}, 1)}
	var early bool
	aggregate := uuid.New()
	event := outbox.NewEvent(aggregate, "test.future", []byte(`{}`))
	event.Delay = 250 * time.Millisecond
	eventID := event.ID
	producer := &recordingPublisher{hook: func() error {
		var due bool
		if err := db.QueryRow(`SELECT next_attempt_at<=clock_timestamp() FROM outbox_events WHERE id=$1`, eventID).Scan(&due); err != nil {
			return err
		}
		if !due {
			early = true
		}
		return nil
	}}
	done := make(chan struct{})
	started := time.Now()
	go func() { defer close(done); relay.NewWorker(repo, producer, 50*time.Millisecond).Start(ctx) }()
	select {
	case <-repo.empty:
	case <-ctx.Done():
		t.Fatal("startup scan did not execute")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := postgres.NewOutboxRepository(db).Insert(ctx, tx, event); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var published bool
		if err := db.QueryRow(`SELECT published FROM outbox_events WHERE id=$1`, event.ID).Scan(&published); err != nil {
			t.Fatal(err)
		}
		if published {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("future row was not recovered by polling")
		case <-ticker.C:
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("idle shutdown blocked")
	}
	if early || len(producer.messages) != 1 {
		t.Fatalf("premature=%v publications=%d", early, len(producer.messages))
	}
	if int(repo.calls.Load()) > int(time.Since(started)/(50*time.Millisecond))*2+10 {
		t.Fatal("future work caused a busy claim loop")
	}
}
