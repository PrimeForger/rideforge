package demand

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"go.uber.org/zap"
)

type DemandRecoveryRunner interface {
	RebuildDemand(ctx context.Context) (DemandRecoveryResult, error)
}

type ActiveCellMetricsRefresher interface {
	RefreshActiveCellMetrics(ctx context.Context) error
}

type DemandReconciliationWorker struct {
	recoveryRunner   DemandRecoveryRunner
	metricsRefresher ActiveCellMetricsRefresher
	enabled          bool
	interval         time.Duration
	deadline         time.Duration
	log              *zap.Logger
	running          int32
}

func NewDemandReconciliationWorker(
	recoveryRunner DemandRecoveryRunner,
	metricsRefresher ActiveCellMetricsRefresher,
	enabled bool,
	interval time.Duration,
	log *zap.Logger,
	deadline ...time.Duration,
) *DemandReconciliationWorker {
	w := &DemandReconciliationWorker{
		recoveryRunner:   recoveryRunner,
		metricsRefresher: metricsRefresher,
		enabled:          enabled,
		interval:         interval,
		log:              log,
	}
	if len(deadline) > 0 && deadline[0] > 0 {
		w.deadline = deadline[0]
	} else {
		w.deadline = 20 * time.Second
	}
	return w
}

func (w *DemandReconciliationWorker) Start(ctx context.Context) {
	if !w.enabled {
		if w.log != nil {
			w.log.Info("Demand reconciliation worker is disabled")
		}
		return
	}

	if w.log != nil {
		w.log.Info("Demand reconciliation worker starting",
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
				w.log.Info("Demand reconciliation worker stopping")
			}
			return
		}
	}
}

func (w *DemandReconciliationWorker) runReconciliation(ctx context.Context) {
	if !atomic.CompareAndSwapInt32(&w.running, 0, 1) {
		if w.log != nil {
			w.log.Warn("skipping Demand reconciliation: previous run is still in progress")
		}
		return
	}
	defer atomic.StoreInt32(&w.running, 0)

	start := time.Now()
	runCtx, cancel := context.WithTimeout(ctx, w.deadline)
	defer cancel()
	result := DemandRecoveryResult{}
	var err error
	for {
		var page DemandRecoveryResult
		page, err = w.recoveryRunner.RebuildDemand(runCtx)
		if err != nil {
			break
		}
		result.TotalActiveRides += page.TotalActiveRides
		result.TotalCells += page.TotalCells
		if !page.More {
			break
		}
		if err = runCtx.Err(); err != nil {
			break
		}
	}
	duration := time.Since(start)

	if err != nil {
		observability.ProjectionRecoveryRunsTotal.WithLabelValues("demand", "error").Inc()
		observability.ProjectionRecoveryDurationSeconds.WithLabelValues("demand").Observe(duration.Seconds())
		observability.DemandReconciliationDurationSeconds.Observe(duration.Seconds())
		if w.log != nil {
			w.log.Error("Demand reconciliation run failed", zap.Error(err))
		}
		return
	}

	observability.DemandReconciliationDurationSeconds.Observe(duration.Seconds())
	observability.ProjectionRecoveryRunsTotal.WithLabelValues("demand", "success").Inc()
	observability.ProjectionRecoveryDurationSeconds.WithLabelValues("demand").Observe(duration.Seconds())
	observability.ProjectionRecoveryRecordsTotal.WithLabelValues("demand", "examined").Add(float64(result.TotalActiveRides))
	if w.metricsRefresher != nil {
		if err := w.metricsRefresher.RefreshActiveCellMetrics(runCtx); err != nil && w.log != nil {
			w.log.Error("failed to refresh active hot-cell metrics", zap.Error(err))
		}
	}

	if w.log != nil {
		w.log.Info("Demand reconciliation run completed",
			zap.Int("total_active_rides", result.TotalActiveRides),
			zap.Int("cells_touched", result.TotalCells),
			zap.Duration("duration", result.Duration),
		)
	}
}
