package search

import (
	"time"

	"github.com/google/uuid"
)

// Limits cap application work, not the Redis server's geographical computation.
type Limits struct {
	MaxRaw  int
	Timeout time.Duration
}
type WorkStats struct {
	DensityCells         int
	DensityBatches       int
	Inspected            int
	Transferred          int
	Duplicates           int
	Cells                int
	GeoRounds            int
	RedisCalls           int
	AuthorizationBatches int
	Eligible             int
}
type Work struct {
	Limits  Limits
	Stats   WorkStats
	Seen    map[string]struct{}
	Cells   map[string]struct{}
	Started time.Time
}

func NewWork(l Limits) *Work {
	if l.MaxRaw <= 0 {
		l.MaxRaw = 200
	}
	l.MaxRaw = min(l.MaxRaw, 2000)
	if l.Timeout <= 0 {
		l.Timeout = 2 * time.Second
	}
	l.Timeout = min(l.Timeout, 10*time.Second)
	return &Work{Limits: l, Seen: map[string]struct{}{}, Cells: map[string]struct{}{}, Started: time.Now()}
}
func (w *Work) Remaining() int         { return max(0, w.Limits.MaxRaw-w.Stats.Inspected) }
func (w *Work) TransferRemaining() int { return max(0, 4*w.Limits.MaxRaw-w.Stats.Transferred) }
func (w *Work) Expired() bool          { return time.Since(w.Started) >= w.Limits.Timeout }

// Inspect remembers rejected and malformed identities as well as valid ones.
func (w *Work) Inspect(members []string) []uuid.UUID {
	w.Stats.Transferred += len(members)
	ids := make([]uuid.UUID, 0, len(members))
	for _, raw := range members {
		id, err := uuid.Parse(raw)
		key := raw
		if err == nil {
			key = id.String()
		}
		if _, ok := w.Seen[key]; ok {
			w.Stats.Duplicates++
			continue
		}
		if w.Remaining() == 0 {
			break
		}
		w.Seen[key] = struct{}{}
		w.Stats.Inspected++
		if err == nil && id != uuid.Nil {
			ids = append(ids, id)
		}
	}
	return ids
}
