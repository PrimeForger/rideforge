package strategy

import (
	"context"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/candidate"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type GeoStrategy struct {
	geo geoCandidateSource
}

type geoCandidateSource interface {
	FindNearbyDriversWithDistance(context.Context, float64, float64, float64, int) ([]ports.NearbyDriver, error)
}

func NewGeoStrategy(
	geo geoCandidateSource,
) *GeoStrategy {
	return &GeoStrategy{
		geo: geo,
	}
}

func (s *GeoStrategy) FindCandidates(
	ctx context.Context,
	req search.Request,
) (search.Result, error) {

	nearby, err := s.geo.FindNearbyDriversWithDistance(
		ctx,
		req.PickupLat,
		req.PickupLng,
		req.RadiusKm,
		req.CandidateLimit,
	)

	if err != nil {
		return search.Result{}, err
	}

	ids := make([]uuid.UUID, 0, len(nearby))

	for _, d := range nearby {
		ids = append(ids, d.ID)
	}
	if req.CandidateFilter != nil && len(ids) > 0 {
		ids, err = req.CandidateFilter(ctx, ids)
		if err != nil {
			return search.Result{}, err
		}
	}

	collection := candidate.NewCollectionFromIDs(ids)

	return search.Result{
		Candidates: collection,

		Backend: "geo",

		RadiusKm: req.RadiusKm,
	}, nil
}
