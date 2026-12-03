package location

import (
	"context"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

type RecoveryRunner interface {
	RebuildIndex(ctx context.Context) (RecoveryResult, error)
}

type H3ReconciliationWorker struct {
	recoveryRunner RecoveryRunner
	enabled        bool
	interval       time.Duration
	deadline       time.Duration
	log            *zap.Logger
	running        int32
}

func NewH3ReconciliationWorker(
	recoveryRunner RecoveryRunner,
	enabled bool,
	interval time.Duration,
	log *zap.Logger,
	deadline ...time.Duration,
) *H3ReconciliationWorker {
	w := &H3ReconciliationWorker{
		recoveryRunner: recoveryRunner,
		enabled:        enabled,
		interval:       interval,
		log:            log,
	}
	if len(deadline) > 0 && deadline[0] > 0 {
		w.deadline = deadline[0]
	} else {
		w.deadline = 20 * time.Second
	}
	return w
}

func (w *H3ReconciliationWorker) Start(ctx context.Context) {
	if !w.enabled {
		if w.log != nil {
			w.log.Info("H3 reconciliation worker is disabled")
		}
		return
	}

	if w.log != nil {
		w.log.Info("H3 reconciliation worker starting",
			zap.Duration("interval", w.interval),
		)
	}

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	w.runReconciliation(ctx)

	for {
		select {
		case <-ticker.C:
			w.runReconciliation(ctx)
		case <-ctx.Done():
			if w.log != nil {
				w.log.Info("H3 reconciliation worker stopping")
			}
			return
		}
	}
}

func (w *H3ReconciliationWorker) runReconciliation(ctx context.Context) {
	if !atomic.CompareAndSwapInt32(&w.running, 0, 1) {
		if w.log != nil {
			w.log.Warn("skipping H3 reconciliation: previous run is still in progress")
		}
		return
	}
	defer atomic.StoreInt32(&w.running, 0)

	runCtx, cancel := context.WithTimeout(ctx, w.deadline)
	defer cancel()
	start := time.Now()
	result := RecoveryResult{}
	var err error
	for {
		var page RecoveryResult
		page, err = w.recoveryRunner.RebuildIndex(runCtx)
		if err != nil {
			break
		}
		result.TotalDrivers += page.TotalDrivers
		result.RestoredDrivers += page.RestoredDrivers
		result.SkippedDrivers += page.SkippedDrivers
		result.CellUpdates += page.CellUpdates
		if !page.More {
			break
		}
		if err = runCtx.Err(); err != nil {
			break
		}
	}
	result.Duration = time.Since(start)
	observability.ProjectionRecoveryDurationSeconds.WithLabelValues("spatial").Observe(time.Since(start).Seconds())
	if err != nil {
		observability.ProjectionRecoveryRunsTotal.WithLabelValues("spatial", "error").Inc()
		if w.log != nil {
			w.log.Error("H3 reconciliation run failed", zap.Error(err))
		}
		return
	}
	observability.ProjectionRecoveryRunsTotal.WithLabelValues("spatial", "success").Inc()
	observability.ProjectionRecoveryRecordsTotal.WithLabelValues("spatial", "examined").Add(float64(result.TotalDrivers))
	observability.ProjectionRecoveryRecordsTotal.WithLabelValues("spatial", "repaired").Add(float64(result.RestoredDrivers))

	if w.log != nil {
		w.log.Info("H3 reconciliation run completed",
			zap.Int("total_drivers", result.TotalDrivers),
			zap.Int("restored_drivers", result.RestoredDrivers),
			zap.Int("skipped_drivers", result.SkippedDrivers),
			zap.Int("cell_updates", result.CellUpdates),
			zap.Duration("duration", result.Duration),
		)
	}
}
