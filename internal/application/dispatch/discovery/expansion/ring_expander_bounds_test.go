package expansion

import (
	"context"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
)

type largeRing struct{}

func (largeRing) CellsInRing(_ string, _ int) ([]string, error) {
	return []string{"a", "b", "c", "d", "e", "f", "g"}, nil
}

type countedCells struct {
	calls int
	rows  []string
}

func (c *countedCells) CellMembers(_ context.Context, _ string, limit int) ([]string, error) {
	c.calls++
	return c.rows[:min(limit, len(c.rows))], nil
}
func TestCellBudgetIsAppliedBeforeRedisLookup(t *testing.T) {
	state := search.NewSearchState("a", search.NewSearchBudget(50, 2))
	state.Budget.ConfigureLimits(2, 3, 50)
	source := &countedCells{}
	if err := NewRingExpander(largeRing{}, source, NewDefaultRingExpansionPolicy(2)).Search(context.Background(), state, nil); err != nil {
		t.Fatal(err)
	}
	if source.calls != 3 || state.CellsVisited != 3 {
		t.Fatalf("overshoot: calls=%d cells=%d", source.calls, state.CellsVisited)
	}
}
func TestMalformedRawMembersConsumeFiniteBudget(t *testing.T) {
	state := search.NewSearchState("a", search.NewSearchBudget(50, 2))
	state.Work = search.NewWork(search.Limits{MaxRaw: 4})
	state.RawLimit = 2
	source := &countedCells{rows: []string{"invalid-a", "invalid-b", "invalid-c"}}
	if err := NewRingExpander(largeRing{}, source, NewDefaultRingExpansionPolicy(2)).Search(context.Background(), state, nil); err != nil {
		t.Fatal(err)
	}
	if source.calls != 1 || state.Work.Stats.Inspected != 2 || len(state.DriverIDs) != 0 {
		t.Fatalf("unbounded stale/raw %+v calls=%d", state.Work.Stats, source.calls)
	}
}
