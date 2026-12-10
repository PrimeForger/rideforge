package strategy

import (
	"context"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type boundedGeoSource struct {
	ordered []ports.NearbyDriver
	limit   int
}

func (s *boundedGeoSource) NearbyDriverIDs(_ context.Context, _, _, _ float64, limit int) ([]string, error) {
	s.limit = limit
	if limit > len(s.ordered) {
		limit = len(s.ordered)
	}
	ids := make([]string, limit)
	for i, d := range s.ordered[:limit] {
		ids[i] = d.ID.String()
	}
	return ids, nil
}

// Regression for the previously hidden authorized driver at rank 51.
func TestGeoStrategySaturatedUnauthorizedPrefix(t *testing.T) {
	const limit = 50
	source := &boundedGeoSource{ordered: make([]ports.NearbyDriver, limit+1)}
	for i := range source.ordered {
		source.ordered[i].ID = uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(i)})
	}
	eligible := source.ordered[limit].ID
	result, err := NewGeoStrategy(source).FindCandidates(context.Background(), search.Request{
		PickupLat: 11.25, PickupLng: 21.25, RadiusKm: 5, CandidateLimit: limit,
		CandidateFilter: func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
			var allowed []uuid.UUID
			for _, id := range ids {
				if id == eligible {
					allowed = append(allowed, id)
				}
			}
			return allowed, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if source.limit != 100 || result.Candidates.Len() != 1 {
		t.Fatalf("expected bounded GEO to reach eligible driver at rank %d, limit=%d candidates=%d", limit+1, source.limit, result.Candidates.Len())
	}
}
