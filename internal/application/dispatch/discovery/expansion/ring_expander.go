package expansion

import (
	"context"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/contract"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/lookup"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
)

type RingExpander struct {
	h3     ringCellSource
	lookup lookup.CellDriverLookup
	policy RingExpansionPolicy
}

type ringCellSource interface {
	CellsInRing(string, int) ([]string, error)
}

func NewRingExpander(
	h3 ringCellSource,
	lookup lookup.CellDriverLookup,
	policy RingExpansionPolicy,
) *RingExpander {

	return &RingExpander{
		h3:     h3,
		lookup: lookup,
		policy: policy,
	}
}

func (e *RingExpander) Search(
	ctx context.Context,
	state *search.SearchState,
	filter search.CandidateFilter,
) error {

	for {
		decision, reason, err := e.policy.Next(ctx, state)
		if err != nil {
			return err
		}

		if reason != contract.SearchContinue {
			state.TerminationReason = reason
			return nil
		}

		cells, err := e.h3.CellsInRing(
			state.CenterCell,
			decision.Ring,
		)
		if err != nil {
			return err
		}

		state.CurrentRing = decision.NextRing

		state.VisitCells(len(cells))
		state.VisitRing()

		state.LastDensity = decision.Density

		driverIDs, err := e.lookup.GetDriversInCells(
			ctx,
			cells,
			state.Budget.RemainingCandidates,
		)
		if err != nil {
			return err
		}
		if filter != nil && len(driverIDs) > 0 {
			driverIDs, err = filter(ctx, driverIDs)
			if err != nil {
				return err
			}
		}

		state.AddDrivers(driverIDs)
	}
}
