package strategy

import (
	"context"
	"errors"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/google/uuid"
)

type prefixSource struct {
	rows  []string
	calls []int
	fail  error
}

func (s *prefixSource) NearbyDriverIDs(_ context.Context, _, _, _ float64, limit int) ([]string, error) {
	s.calls = append(s.calls, limit)
	if s.fail != nil {
		return nil, s.fail
	}
	return s.rows[:min(limit, len(s.rows))], nil
}
func TestProgressiveGeoFindsRank51WithoutRecheckingRejectedIDs(t *testing.T) {
	source := &prefixSource{}
	for i := 0; i < 51; i++ {
		source.rows = append(source.rows, uuid.NewString())
	}
	seen := map[uuid.UUID]int{}
	eligible := uuid.MustParse(source.rows[50])
	result, err := NewGeoStrategy(source).FindCandidates(context.Background(), search.Request{RadiusKm: 5, CandidateLimit: 50,
		CandidateFilter: func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
			var out []uuid.UUID
			for _, id := range ids {
				seen[id]++
				if id == eligible {
					out = append(out, id)
				}
			}
			return out, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Candidates.Len() != 1 || len(source.calls) != 2 {
		t.Fatalf("candidates=%d rounds=%v", result.Candidates.Len(), source.calls)
	}
	for _, n := range seen {
		if n != 1 {
			t.Fatal("rejected ID evaluated twice")
		}
	}
	if result.Work.Transferred != 101 || result.Work.Inspected != 51 {
		t.Fatalf("accounting %+v", result.Work)
	}
}
func TestGeoBoundsAndDependencyError(t *testing.T) {
	source := &prefixSource{}
	for i := 0; i < 500; i++ {
		source.rows = append(source.rows, uuid.NewString())
	}
	work := search.NewWork(search.Limits{MaxRaw: 60})
	result, err := NewGeoStrategy(source).FindCandidates(context.Background(), search.Request{RadiusKm: 5, CandidateLimit: 10, Work: work, CandidateFilter: func(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }})
	if err != nil {
		t.Fatal(err)
	}
	if result.Work.Inspected != 60 || result.Work.GeoRounds > 4 {
		t.Fatalf("unbounded %+v", result.Work)
	}
	source.fail = errors.New("redis down")
	if _, err := NewGeoStrategy(source).FindCandidates(context.Background(), search.Request{CandidateLimit: 10, RadiusKm: 5}); err == nil {
		t.Fatal("dependency failure suppressed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewGeoStrategy(source).FindCandidates(ctx, search.Request{CandidateLimit: 10, RadiusKm: 5}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel=%v", err)
	}
}
