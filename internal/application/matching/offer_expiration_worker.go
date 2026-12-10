package matching

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type offerTxManager interface {
	WithinTx(context.Context, func(*sql.Tx) error) error
}

// OfferExpirationWorker recovers due offers from PostgreSQL. Every worker may
// scan the same row; the ride lock and conditional update select one winner.
type OfferExpirationWorker struct {
	repo         ports.OfferExpirationRepository
	tx           offerTxManager
	outbox       ports.OutboxRepository
	locker       ports.DriverLocker
	pollInterval time.Duration
	batchSize    int
	logger       *zap.Logger
}

func NewOfferExpirationWorker(repo ports.OfferExpirationRepository, tx offerTxManager, outbox ports.OutboxRepository, locker ports.DriverLocker, pollInterval time.Duration, batchSize int, logger *zap.Logger) *OfferExpirationWorker {
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	if pollInterval < 100*time.Millisecond {
		pollInterval = 100 * time.Millisecond
	}
	if pollInterval > time.Minute {
		pollInterval = time.Minute
	}
	if batchSize <= 0 {
		batchSize = 50
	}
	if batchSize > 500 {
		batchSize = 500
	}
	return &OfferExpirationWorker{repo: repo, tx: tx, outbox: outbox, locker: locker, pollInterval: pollInterval, batchSize: batchSize, logger: logger}
}

func (w *OfferExpirationWorker) Start(ctx context.Context) {
	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()
	for {
		if err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
			w.logger.Error("offer expiration scan failed", zap.Error(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *OfferExpirationWorker) RunOnce(ctx context.Context) error {
	if err := w.expireMatchingDeadlines(ctx); err != nil {
		return err
	}
	scanCtx, cancelScan := context.WithTimeout(ctx, 5*time.Second)
	defer cancelScan()
	backlog, err := w.repo.CountDue(scanCtx)
	if err != nil {
		observability.OfferExpirationResultsTotal.WithLabelValues("scan_error").Inc()
		return fmt.Errorf("count due offers: %w", err)
	}
	observability.OfferExpirationBacklog.Set(float64(backlog))
	offers, err := w.repo.FindDue(scanCtx, w.batchSize)
	if err != nil {
		observability.OfferExpirationResultsTotal.WithLabelValues("scan_error").Inc()
		return fmt.Errorf("find due offers: %w", err)
	}
	for _, offer := range offers {
		var result ports.OfferExpirationResult
		processCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := w.tx.WithinTx(processCtx, func(tx *sql.Tx) error {
			var err error
			result, err = w.repo.ExpireDueTx(processCtx, tx, offer.RideID, offer.DriverID)
			if err != nil || !result.Expired {
				return err
			}
			processed := events.DriverTimeoutProcessedEvent{RideID: offer.RideID, DriverID: offer.DriverID, TimeoutReason: "DEADLINE_EXPIRED"}
			if err := w.insertEvent(processCtx, tx, offer.RideID, processed, 0); err != nil {
				return err
			}
			if result.EmitRetry {
				return w.insertEvent(processCtx, tx, offer.RideID, events.MatchingRetryEvent{RideID: offer.RideID, MatchingGeneration: result.Generation}, result.RetryDelay)
			}
			return nil
		})
		cancel()
		if err != nil {
			observability.OfferExpirationResultsTotal.WithLabelValues("processing_error").Inc()
			return fmt.Errorf("expire offer %s/%s: %w", offer.RideID, offer.DriverID, err)
		}
		if !result.Expired {
			observability.OfferExpirationResultsTotal.WithLabelValues("stale_or_duplicate").Inc()
			continue
		}
		observability.OfferExpirationResultsTotal.WithLabelValues("expired").Inc()
		delay := time.Since(result.Deadline)
		if delay < 0 {
			delay = 0
		}
		observability.OfferExpirationDelaySeconds.Observe(delay.Seconds())
		// Redis is a disposable reservation/delivery projection. Failure here cannot
		// roll back the durable transition or its outbox events.
		if _, err := w.locker.Release(ctx, offer.DriverID, result.ReservationOwner); err != nil {
			w.logger.Warn("release expired offer reservation failed", zap.Error(err))
		}
	}
	return nil
}

func (w *OfferExpirationWorker) expireMatchingDeadlines(ctx context.Context) error {
	scanCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ids, err := w.repo.FindMatchingDeadlines(scanCtx, w.batchSize)
	if err != nil {
		return err
	}
	for _, id := range ids {
		processCtx, done := context.WithTimeout(ctx, 5*time.Second)
		err := w.tx.WithinTx(processCtx, func(tx *sql.Tx) error {
			changed, err := w.repo.ExpireMatchingDeadlineTx(processCtx, tx, id)
			if err != nil || !changed {
				return err
			}
			return w.insertEvent(processCtx, tx, id, events.RideMatchingFailedEvent{RideID: id, Reason: "matching_deadline"}, 0)
		})
		done()
		if err != nil {
			return fmt.Errorf("expire matching deadline: %w", err)
		}
	}
	return nil
}

func (w *OfferExpirationWorker) insertEvent(ctx context.Context, tx *sql.Tx, rideID uuid.UUID, event events.Event, delay time.Duration) error {
	envelope := appevents.Envelope{ID: uuid.NewString(), Type: event.Name(), Aggregate: rideID.String(), Data: event, Occurred: time.Now()}
	payload, err := json.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", event.Name(), err)
	}
	eventRow := outbox.NewEvent(rideID, envelope.Type, payload)
	eventRow.Delay = delay
	if err := w.outbox.Insert(ctx, tx, eventRow); err != nil {
		return fmt.Errorf("insert %s outbox: %w", event.Name(), err)
	}
	return nil
}
