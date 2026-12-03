package expansion_test

import (
	"context"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/contract"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/expansion"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/profile"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
)

type fixedSelector struct{ selected profile.SearchProfile }

func (s fixedSelector) Select(context.Context, *search.SearchState) (profile.SearchProfile, error) {
	return s.selected, nil
}

func TestAdaptiveSearchBudgetIsNotResetOnEachRing(t *testing.T) {
	builder := profile.NewBuilder()
	builder.SetExpansion(profile.NewDefaultExpansionPolicy(profile.ExpansionProfile{
		RingStep: 1, MaxRing: 2, MaxCells: 100, MaxCandidates: 10,
	}))
	policy := expansion.NewAdaptiveRingExpansionPolicy(fixedSelector{selected: builder.Build()})
	state := search.NewSearchState("center", search.NewSearchBudget(10, 2))

	for ring := 0; ring <= 2; ring++ {
		decision, reason, err := policy.Next(context.Background(), state)
		if err != nil || reason != contract.SearchContinue || decision.Ring != ring {
			t.Fatalf("ring %d: decision=%+v reason=%v err=%v", ring, decision, reason, err)
		}
		state.CurrentRing = decision.NextRing
		state.VisitRing()
		state.VisitCells(1)
	}
	_, reason, err := policy.Next(context.Background(), state)
	if err != nil || reason != contract.SearchRingBudgetExhausted {
		t.Fatalf("search did not stop after three rings: reason=%v err=%v budget=%+v", reason, err, state.Budget)
	}
}

func TestAdaptiveSearchDoesNotRevisitMaximumRing(t *testing.T) {
	builder := profile.NewBuilder()
	builder.SetExpansion(profile.NewDefaultExpansionPolicy(profile.ExpansionProfile{
		RingStep: 2, MaxRing: 3, MaxCells: 100, MaxCandidates: 10,
	}))
	policy := expansion.NewAdaptiveRingExpansionPolicy(fixedSelector{selected: builder.Build()})
	state := search.NewSearchState("center", search.NewSearchBudget(10, 3))
	for _, ring := range []int{0, 2, 3} {
		decision, reason, err := policy.Next(context.Background(), state)
		if err != nil || reason != contract.SearchContinue || decision.Ring != ring {
			t.Fatalf("ring %d: decision=%+v reason=%v err=%v", ring, decision, reason, err)
		}
		state.CurrentRing = decision.NextRing
		state.VisitRing()
	}
	_, reason, err := policy.Next(context.Background(), state)
	if err != nil || reason != contract.SearchRingBudgetExhausted {
		t.Fatalf("maximum ring was revisited: reason=%v err=%v budget=%+v", reason, err, state.Budget)
	}
}
