package policy

import (
	"context"

	candidatedensity "github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/density"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/profile"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
)

type DensityRule struct {
	densityProvider candidatedensity.DriverDensityProvider
	classifier      *candidatedensity.DensityClassifier

	expansionProvider profile.ExpansionProfileProvider
}

func NewDensityRule(
	densityProvider candidatedensity.DriverDensityProvider,
	classifier *candidatedensity.DensityClassifier,
	expansionProvider profile.ExpansionProfileProvider,
) *DensityRule {

	return &DensityRule{
		densityProvider:   densityProvider,
		classifier:        classifier,
		expansionProvider: expansionProvider,
	}
}

func (r *DensityRule) Apply(
	ctx context.Context,
	state *search.SearchState,
	builder *profile.Builder,
) error {

	limit := 150 - state.CellsVisited
	if state.Budget.MaxCells > 0 {
		limit = min(limit, state.Budget.RemainingCells)
	}
	driverCount, cells, err := r.densityProvider.DriverCountInRing(
		ctx,
		state.CenterCell,
		state.CurrentRing,
		max(0, limit),
	)

	if err != nil {
		return err
	}
	state.VisitCells(cells)
	if state.Work != nil {
		state.Work.Stats.Cells += cells
		state.Work.Stats.DensityCells += cells
		if cells > 0 {
			state.Work.Stats.DensityBatches++
		}
	}

	density := r.classifier.Classify(driverCount)
	observability.DispatchDensityClassificationsTotal.WithLabelValues(density.String()).Inc()

	state.LastDensity = density

	builder.SetName(
		density.String(),
	)

	expansionProfile := r.expansionProvider.Profile(
		density,
	)

	builder.SetExpansion(
		profile.NewDefaultExpansionPolicy(
			expansionProfile,
		),
	)

	return nil
}
