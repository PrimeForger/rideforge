package strategy

import (
	"context"
	"errors"
	"math"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/candidate"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
)

type GeoStrategy struct{ geo geoCandidateSource }
type geoCandidateSource interface {
	NearbyDriverIDs(context.Context, float64, float64, float64, int) ([]string, error)
}

func NewGeoStrategy(geo geoCandidateSource) *GeoStrategy { return &GeoStrategy{geo: geo} }
func (s *GeoStrategy) FindCandidates(ctx context.Context, req search.Request) (search.Result, error) {
	if err := ctx.Err(); err != nil {
		return search.Result{}, err
	}
	if req.CandidateLimit <= 0 || req.RadiusKm <= 0 || math.IsNaN(req.RadiusKm) || math.IsInf(req.RadiusKm, 0) {
		return search.Result{}, errors.New("invalid discovery radius or candidate target")
	}
	w := req.Work
	if w == nil {
		w = search.NewWork(search.Limits{})
	}
	ids := candidate.NewCollection(req.CandidateLimit)
	result := search.Result{Candidates: ids, Backend: "geo", RadiusKm: req.RadiusKm, Termination: "raw_budget"}
	limit := min(max(50, req.CandidateLimit), w.Limits.MaxRaw)
	for w.Stats.GeoRounds < 4 && w.Remaining() > 0 && w.TransferRemaining() > 0 {
		if err := ctx.Err(); err != nil {
			return search.Result{}, err
		}
		if w.Expired() {
			result.Termination = "execution_budget"
			break
		}
		count := min(limit, w.TransferRemaining())
		w.Stats.GeoRounds++
		w.Stats.RedisCalls++
		raw, err := s.geo.NearbyDriverIDs(ctx, req.PickupLat, req.PickupLng, req.RadiusKm, count)
		if err != nil {
			return search.Result{}, err
		}
		fresh := w.Inspect(raw)
		if req.CandidateFilter != nil && len(fresh) > 0 {
			fresh, err = req.CandidateFilter(ctx, fresh)
			if err != nil {
				return search.Result{}, err
			}
		}
		for _, id := range fresh {
			if ids.Len() >= req.CandidateLimit {
				break
			}
			ids.Add(candidate.Candidate{ID: id})
		}
		if ids.Len() >= req.CandidateLimit {
			result.Termination = "eligible_target"
			break
		}
		if len(raw) < count {
			result.Termination = "geo_prefix_exhausted"
			break
		}
		if count >= w.Limits.MaxRaw {
			break
		}
		limit = min(w.Limits.MaxRaw, limit*2)
	}
	w.Stats.Eligible += ids.Len()
	result.Work = w.Stats
	return result, nil
}
