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
	pollInterval   = 2 * time.Second
	publishTimeout = 10 * time.Second
	maxPollEvents  = 50
)

type Worker struct {
	repo     ports.OutboxRepository
	producer publisher
}

func NewWorker(repo ports.OutboxRepository, producer publisher) *Worker {
	return &Worker{repo: repo, producer: producer}
}

func (w *Worker) Start(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
			log.Printf("outbox poll failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce publishes at most maxPollEvents claims. Each claim and finalization is
// a short database statement; no PostgreSQL transaction spans Kafka I/O.
func (w *Worker) RunOnce(ctx context.Context) error {
	stats, err := w.repo.Backlog(ctx)
	if err != nil {
		observability.OutboxResultsTotal.WithLabelValues("backlog_error").Inc()
		return fmt.Errorf("read outbox backlog: %w", err)
	}
	observability.OutboxPending.Set(float64(stats.Pending))
	observability.OutboxOldestAgeSeconds.Set(stats.OldestAgeSeconds)

	var failures []error
	for i := 0; i < maxPollEvents; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		claim, err := w.repo.ClaimNext(ctx)
		if err != nil {
			observability.OutboxResultsTotal.WithLabelValues("claim_error").Inc()
			return fmt.Errorf("claim outbox event: %w", err)
		}
		if claim == nil {
			break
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
		finalized, err := w.repo.MarkPublished(ctx, claim.Event.ID, claim.Token)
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
