package ride

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestAssignedLifecycleOrderOwnershipAndReplay(t *testing.T) {
	owner := uuid.New()
	r := &Ride{ID: uuid.New(), DriverID: owner, Status: StatusAccepted}
	if _, err := r.AdvanceAssigned(uuid.New(), StatusArrived); !errors.Is(err, ErrAssignmentOwnership) {
		t.Fatalf("foreign driver: %v", err)
	}
	if _, err := r.AdvanceAssigned(owner, StatusCompleted); !errors.Is(err, ErrLifecycleTransition) {
		t.Fatalf("skipped start: %v", err)
	}
	for _, next := range []Status{StatusArrived, StatusStarted, StatusCompleted} {
		if changed, err := r.AdvanceAssigned(owner, next); err != nil || !changed || r.Status != next {
			t.Fatalf("advance %s: %v %v", next, changed, err)
		}
		before := r.UpdatedAt
		if changed, err := r.AdvanceAssigned(owner, next); err != nil || changed || !r.UpdatedAt.Equal(before) {
			t.Fatalf("duplicate %s changed state: %v %v", next, changed, err)
		}
	}
	if _, err := r.AdvanceAssigned(owner, StatusArrived); !errors.Is(err, ErrLifecycleTransition) {
		t.Fatalf("reopened completed ride: %v", err)
	}
	for _, state := range []Status{StatusRequested, StatusMatching, StatusCancelled, StatusMatchingFailed} {
		for _, next := range []Status{StatusArrived, StatusStarted, StatusCompleted} {
			r.Status = state
			if _, err := r.AdvanceAssigned(owner, next); !errors.Is(err, ErrLifecycleTransition) {
				t.Fatalf("invalid %s -> %s: %v", state, next, err)
			}
		}
	}
}
