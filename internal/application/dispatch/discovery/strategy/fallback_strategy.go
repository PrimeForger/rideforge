package strategy

import (
	"context"
	"errors"
	"math"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/candidate"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/refinement"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/google/uuid"
)

type FallbackStrategy struct {
	primary CandidateSearcher
	geo     CandidateSearcher
	refiner refinement.Refiner
	limits  search.Limits
}

func NewFallbackStrategy(primary, geo CandidateSearcher, r refinement.Refiner, l search.Limits) *FallbackStrategy {
	return &FallbackStrategy{primary: primary, geo: geo, refiner: r, limits: l}
}

func (s *FallbackStrategy) FindCandidates(ctx context.Context, req search.Request) (search.Result, error) {
	if req.CandidateLimit <= 0 || req.CandidateLimit > 2000 || req.RadiusKm <= 0 || math.IsNaN(req.RadiusKm) || math.IsInf(req.RadiusKm, 0) {
		return search.Result{}, errors.New("invalid discovery request")
	}

	w := search.NewWork(s.limits)
	req.Work = w
	ctx, cancel := context.WithTimeout(ctx, w.Limits.Timeout)
	defer cancel()
	business := req.CandidateFilter

	req.CandidateFilter = func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		w.Stats.RedisCalls++
		refined, err := s.refiner.Refine(ctx, search.Result{Candidates: candidate.NewCollectionFromIDs(ids)}, req)
		if err != nil {
			return nil, err
		}
		valid := collectionIDs(refined.Candidates)
		if business != nil && len(valid) > 0 {
			w.Stats.AuthorizationBatches++
			return business(ctx, valid)
		}
		return valid, nil
	}

	result := search.Result{Candidates: candidate.NewCollection(req.CandidateLimit), Backend: "geo", RadiusKm: req.RadiusKm}
	target := req.CandidateLimit
	usedH3 := false
	if s.primary != nil && w.Limits.MaxRaw > 1 {
		usedH3 = true
		req.H3RawLimit = max(1, w.Limits.MaxRaw/2)
		var err error
		result, err = s.primary.FindCandidates(ctx, req)
		if err != nil {
			return search.Result{}, err
		}
		if result.Target > 0 {
			target = min(target, result.Target)
		}
	}
	if result.Candidates.Len() < target && w.Remaining() > 0 && w.TransferRemaining() > 0 && !w.Expired() {
		req.CandidateLimit = target - result.Candidates.Len()
		extra, err := s.geo.FindCandidates(ctx, req)
		if err != nil {
			return search.Result{}, err
		}
		for _, id := range collectionIDs(extra.Candidates) {
			result.Candidates.Add(candidate.Candidate{ID: id})
		}
		if usedH3 {
			result.Backend = "h3_geo"
		}
		result.Termination = extra.Termination
	}
	if err := ctx.Err(); err != nil {
		return search.Result{}, err
	}
	switch {
	case result.Candidates.Len() >= target:
		result.Termination = "eligible_target"
	case w.Expired():
		result.Termination = "execution_budget"
	case w.Remaining() == 0:
		result.Termination = "raw_budget"
	case w.TransferRemaining() == 0:
		result.Termination = "transfer_budget"
	case w.Stats.GeoRounds >= 4:
		result.Termination = "geo_round_budget"
	case result.Termination == "" || result.Termination == "continue":
		result.Termination = "spatial_budget"
	}
	result.Target = target
	result.Work = w.Stats
	return result, nil
}

func collectionIDs(c *candidate.Collection) []uuid.UUID {
	ids := make([]uuid.UUID, 0, c.Len())
	it := c.Iterator()
	for {
		item, ok := it.Next()
		if !ok {
			break
		}
		ids = append(ids, item.ID)
	}
	return ids
}
