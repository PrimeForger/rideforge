package outbox

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
)

type publisher interface {
	PublishRaw(context.Context, string, []byte) error
}

const (
	errorPollInterval = 2 * time.Second
	publishTimeout    = 10 * time.Second
	maxPollEvents     = 50
)

type Worker struct {
	repo     ports.OutboxRepository
	producer publisher
	interval time.Duration
}

func NewWorker(repo ports.OutboxRepository, producer publisher, interval time.Duration) *Worker {
	if interval <= 0 {
		interval = 100 * time.Millisecond
	}
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	if interval > 2*time.Second {
		interval = 2 * time.Second
	}
	return &Worker{repo: repo, producer: producer, interval: interval}
}

func (w *Worker) Start(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		delay := w.interval
		if err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
			log.Printf("outbox poll failed: %v", err)
			delay = errorPollInterval
		}
		timer.Reset(delay)
	}
}

// RunOnce publishes at most maxPollEvents claims. Each claim and finalization is
// a short database statement; no PostgreSQL transaction spans Kafka I/O.
func (w *Worker) RunOnce(ctx context.Context) error {
	observability.OutboxPollsTotal.Inc()
	stats, err := w.repo.Backlog(ctx)
	if err != nil {
		observability.OutboxResultsTotal.WithLabelValues("backlog_error").Inc()
		return fmt.Errorf("read outbox backlog: %w", err)
	}
	observability.OutboxPending.Set(float64(stats.Pending))
	observability.OutboxOldestAgeSeconds.Set(stats.OldestAgeSeconds)
	observability.OutboxEligiblePending.Set(float64(stats.EligiblePending))
	observability.OutboxOldestEligibleAge.Set(stats.OldestEligibleAgeSeconds)

	var failures []error
	for i := 0; i < maxPollEvents; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		claimStarted := time.Now()
		claim, err := w.repo.ClaimNext(ctx)
		observability.OutboxClaimDurationSeconds.Observe(time.Since(claimStarted).Seconds())
		if err != nil {
			observability.OutboxResultsTotal.WithLabelValues("claim_error").Inc()
			return fmt.Errorf("claim outbox event: %w", err)
		}
		if claim == nil {
			observability.OutboxEmptyClaimsTotal.Inc()
			break
		}
		observability.OutboxClaimedTotal.Inc()
		observability.OutboxDueAgeSeconds.Observe(claim.DueAgeSeconds)
		if age := time.Since(claim.Event.CreatedAt).Seconds(); age >= 0 {
			observability.OutboxClaimAgeSeconds.Observe(age)
		}
		if claim.Recovered {
			observability.OutboxResultsTotal.WithLabelValues("claim_recovered").Inc()
		}
		if claim.Attempts > 1 {
			observability.OutboxRetryAttemptsTotal.Inc()
		}
		publishCtx, cancel := context.WithTimeout(ctx, publishTimeout)
		started := time.Now()
		err = w.producer.PublishRaw(publishCtx, claim.Event.AggregateID.String(), claim.Event.Payload)
		observability.OutboxPublicationDurationSeconds.Observe(time.Since(started).Seconds())
		cancel()
		if err != nil {
			observability.OutboxResultsTotal.WithLabelValues("publish_failed").Inc()
			failures = append(failures, fmt.Errorf("publish outbox event %s: %w", claim.Event.ID, err))
			if ctx.Err() != nil {
				return ctx.Err() // the lease remains recoverable after shutdown
			}
			released, releaseErr := w.repo.ReleaseFailed(ctx, claim.Event.ID, claim.Token, retryBackoff(claim.Attempts))
			if releaseErr != nil {
				observability.OutboxResultsTotal.WithLabelValues("release_error").Inc()
				failures = append(failures, fmt.Errorf("release failed outbox claim %s: %w", claim.Event.ID, releaseErr))
			} else if !released {
				observability.OutboxResultsTotal.WithLabelValues("stale_claim").Inc()
			}
			continue
		}
		finalizeStarted := time.Now()
		finalized, err := w.repo.MarkPublished(ctx, claim.Event.ID, claim.Token)
		observability.OutboxFinalizeDurationSeconds.Observe(time.Since(finalizeStarted).Seconds())
		if err != nil {
			observability.OutboxResultsTotal.WithLabelValues("finalize_error").Inc()
			failures = append(failures, fmt.Errorf("finalize outbox event %s: %w", claim.Event.ID, err))
			continue // the lease expires and permits an at-least-once replay
		}
		if !finalized {
			observability.OutboxResultsTotal.WithLabelValues("stale_claim").Inc()
			failures = append(failures, fmt.Errorf("outbox claim %s expired before finalization", claim.Event.ID))
			continue
		}
		observability.OutboxResultsTotal.WithLabelValues("published").Inc()
	}
	return errors.Join(failures...)
}

func retryBackoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	if attempts > 7 {
		attempts = 7
	}
	delay := time.Second << (attempts - 1)
	if delay > time.Minute {
		return time.Minute
	}
	return delay
}
