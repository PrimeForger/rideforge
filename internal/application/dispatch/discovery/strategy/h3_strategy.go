package strategy

import (
	"context"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/candidate"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/expansion"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
)

type H3Strategy struct {
	h3            h3CenterLocator
	expander      *expansion.RingExpander
	budgetFactory search.BudgetFactory
}
type h3CenterLocator interface {
	CenterCell(float64, float64) (string, error)
}

func NewH3Strategy(h3 h3CenterLocator, e *expansion.RingExpander, b search.BudgetFactory) *H3Strategy {
	return &H3Strategy{h3: h3, expander: e, budgetFactory: b}
}
func (s *H3Strategy) FindCandidates(ctx context.Context, req search.Request) (search.Result, error) {
	center, err := s.h3.CenterCell(req.PickupLat, req.PickupLng)
	if err != nil {
		return search.Result{}, err
	}
	state := search.NewSearchState(center, s.budgetFactory.NewBudget(search.PolicyInput{MatchingAttempt: req.MatchingAttempt, CandidateLimit: req.CandidateLimit}))
	state.Work = req.Work
	state.RawLimit = req.H3RawLimit
	if err := s.expander.Search(ctx, state, req.CandidateFilter); err != nil {
		return search.Result{}, err
	}
	state.Work.Stats.Eligible += len(state.DriverIDs)
	return search.Result{Candidates: candidate.NewCollectionFromIDs(state.DriverIDs), Backend: "h3", RadiusKm: req.RadiusKm, CellsVisited: state.CellsVisited, RingsVisited: state.RingsVisited, Work: state.Work.Stats, Target: state.Budget.CandidateLimit, Termination: state.TerminationReason.String()}, nil
}
