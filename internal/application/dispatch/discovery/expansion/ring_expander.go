package expansion

import (
	"context"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/contract"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/lookup"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/google/uuid"
)

type RingExpander struct {
	h3     ringCellSource
	lookup lookup.CellDriverLookup
	policy RingExpansionPolicy
}
type ringCellSource interface {
	CellsInRing(string, int) ([]string, error)
}

func NewRingExpander(h3 ringCellSource, l lookup.CellDriverLookup, p RingExpansionPolicy) *RingExpander {
	return &RingExpander{h3: h3, lookup: l, policy: p}
}
func (e *RingExpander) Search(ctx context.Context, state *search.SearchState, filter search.CandidateFilter) error {
	w := state.Work
	if w == nil {
		w = search.NewWork(search.Limits{})
		state.Work = w
	}
	rawLimit := state.RawLimit
	if rawLimit <= 0 {
		rawLimit = w.Limits.MaxRaw
	}
	startRaw := w.Stats.Inspected
	startTransfers := w.Stats.Transferred
	for {
		if state.CurrentRing > 20 {
			return nil
		}
		if state.RawLimit > 0 && time.Since(w.Started) >= w.Limits.Timeout/2 {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if w.Expired() || w.Stats.Inspected-startRaw >= rawLimit || w.TransferRemaining() == 0 || w.Stats.Transferred-startTransfers >= 2*rawLimit || w.Stats.Cells >= 150 {
			return nil
		}
		decision, reason, err := e.policy.Next(ctx, state)
		if err != nil {
			return err
		}
		if reason != contract.SearchContinue {
			state.TerminationReason = reason
			return nil
		}
		if decision.Ring > 20 {
			return nil
		}
		cells, err := e.h3.CellsInRing(state.CenterCell, decision.Ring)
		if err != nil {
			return err
		}
		state.CurrentRing = decision.Ring + 1
		state.VisitRing()
		state.LastDensity = decision.Density
		var ids []uuid.UUID
		for _, cell := range cells {
			if err := ctx.Err(); err != nil {
				return err
			}
			if w.Expired() {
				break
			}
			if _, seen := w.Cells[cell]; seen {
				continue
			}
			if (state.Budget.MaxCells > 0 && state.Budget.RemainingCells == 0) || w.Stats.Cells >= 150 {
				break
			}
			limit := min(w.Remaining(), rawLimit-(w.Stats.Inspected-startRaw), w.TransferRemaining(), 2*rawLimit-(w.Stats.Transferred-startTransfers))
			if limit <= 0 {
				break
			}
			w.Cells[cell] = struct{}{}
			state.VisitCells(1)
			w.Stats.Cells++
			w.Stats.RedisCalls++
			members, err := e.lookup.CellMembers(ctx, cell, limit)
			if err != nil {
				return err
			}
			ids = append(ids, w.Inspect(members)...)
		}
		if filter != nil && len(ids) > 0 {
			ids, err = filter(ctx, ids)
			if err != nil {
				return err
			}
		}
		state.AddDrivers(ids[:min(len(ids), state.Budget.RemainingCandidates)])
	}
}
