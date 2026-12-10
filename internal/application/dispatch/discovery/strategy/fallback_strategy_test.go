package strategy

import (
	"context"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/candidate"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/expansion"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/refinement"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
	"github.com/google/uuid"
)

type fixtureCells struct {
	rows   []string
	calls  int
	limits []int
}

func (s *fixtureCells) CellMembers(_ context.Context, _ string, limit int) ([]string, error) {
	s.calls++
	s.limits = append(s.limits, limit)
	return s.rows[:min(limit, len(s.rows))], nil
}

type fixtureRefiner struct {
	reject uuid.UUID
	seen   map[uuid.UUID]int
}

func (r *fixtureRefiner) Refine(_ context.Context, result search.Result, _ search.Request) (search.Result, error) {
	for _, id := range collectionIDs(result.Candidates) {
		r.seen[id]++
	}
	result.Candidates.RemoveIf(func(c *candidate.Candidate) bool { return c.ID == r.reject })
	return result, nil
}

var _ refinement.Refiner = (*fixtureRefiner)(nil)

func TestH3InsufficientSupplyFallsBackAndRejectedIDsAreNotRefinedTwice(t *testing.T) {
	a, b, outside := uuid.New(), uuid.New(), uuid.New()
	cells := &fixtureCells{rows: []string{outside.String(), a.String()}}
	h := geo.NewH3Service(8, 1)
	primary := NewH3Strategy(h, expansion.NewRingExpander(h, cells, expansion.NewDefaultRingExpansionPolicy(1)), search.NewDefaultBudgetFactory(1))
	prefix := &prefixSource{rows: []string{outside.String(), a.String(), b.String()}}
	refiner := &fixtureRefiner{reject: outside, seen: map[uuid.UUID]int{}}
	business := map[uuid.UUID]int{}
	result, err := NewFallbackStrategy(primary, NewGeoStrategy(prefix), refiner, search.Limits{MaxRaw: 10}).FindCandidates(context.Background(), search.Request{PickupLat: 11.25, PickupLng: 21.25, RadiusKm: 5, CandidateLimit: 2, CandidateFilter: func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		for _, id := range ids {
			business[id]++
		}
		return ids, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Candidates.Len() != 2 || result.Backend != "h3_geo" || len(prefix.calls) != 1 {
		t.Fatalf("result %+v GEO=%v", result, prefix.calls)
	}
	if business[outside] != 0 || refiner.seen[outside] != 1 || refiner.seen[a] != 1 || business[a] != 1 || business[b] != 1 {
		t.Fatalf("refinement=%v policy=%v", refiner.seen, business)
	}
	if result.Work.Inspected != 3 || result.Work.GeoRounds != 1 {
		t.Fatalf("work %+v", result.Work)
	}
}
func TestH3SufficientPoolDoesNotQueryGeo(t *testing.T) {
	id := uuid.New()
	h := geo.NewH3Service(8, 1)
	cells := &fixtureCells{rows: []string{id.String()}}
	primary := NewH3Strategy(h, expansion.NewRingExpander(h, cells, expansion.NewDefaultRingExpansionPolicy(1)), search.NewDefaultBudgetFactory(1))
	prefix := &prefixSource{}
	refiner := &fixtureRefiner{seen: map[uuid.UUID]int{}}
	result, err := NewFallbackStrategy(primary, NewGeoStrategy(prefix), refiner, search.Limits{}).FindCandidates(context.Background(), search.Request{RadiusKm: 5, CandidateLimit: 1})
	if err != nil || result.Candidates.Len() != 1 || len(prefix.calls) != 0 {
		t.Fatalf("result=%+v err=%v queries=%v", result, err, prefix.calls)
	}
}
