package search

import (
	"context"

	"github.com/google/uuid"
)

// CandidateFilter applies business eligibility after spatial lookup. It does
// not influence which cells are queried and must return a subset of the IDs.
type CandidateFilter func(context.Context, []uuid.UUID) ([]uuid.UUID, error)

type Request struct {
	Work *Work
	// H3RawLimit reserves remaining inspection capacity for GEO fallback.
	H3RawLimit int
	PickupLat  float64
	PickupLng  float64

	RadiusKm float64

	CandidateLimit int

	MatchingAttempt int
	CandidateFilter CandidateFilter
}
