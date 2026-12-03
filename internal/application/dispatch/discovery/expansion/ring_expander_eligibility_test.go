package expansion

import (
	"context"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
	"github.com/google/uuid"
)

type ringLookup struct {
	calls  int
	first  uuid.UUID
	second uuid.UUID
}

func (l *ringLookup) GetDriversInCells(_ context.Context, _ []string, _ int) ([]uuid.UUID, error) {
	l.calls++
	if l.calls == 1 {
		return []uuid.UUID{l.first}, nil
	}
	return []uuid.UUID{l.second}, nil
}

func TestRingExpansionReachesEligibleDriverAfterIneligibleNearDriver(t *testing.T) {
	ctx := context.Background()
	h3 := geo.NewH3Service(8, 1)
	center, err := h3.CenterCell(12.5, 75.1)
	if err != nil {
		t.Fatal(err)
	}
	lookup := &ringLookup{first: uuid.New(), second: uuid.New()}
	state := search.NewSearchState(center, search.NewSearchBudget(1, 1))
	expander := NewRingExpander(h3, lookup, NewDefaultRingExpansionPolicy(1))
	filter := func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		if len(ids) == 1 && ids[0] == lookup.second {
			return ids, nil
		}
		return nil, nil
	}
	if err := expander.Search(ctx, state, filter); err != nil {
		t.Fatal(err)
	}
	if lookup.calls != 2 || len(state.DriverIDs) != 1 || state.DriverIDs[0] != lookup.second {
		t.Fatalf("eligible farther driver not reached: calls=%d ids=%v", lookup.calls, state.DriverIDs)
	}
}
