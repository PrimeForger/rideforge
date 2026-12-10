package ride

import (
	"errors"

	"github.com/google/uuid"
)

var (
	ErrAssignmentOwnership = errors.New("driver does not own ride assignment")
	ErrLifecycleTransition = errors.New("invalid ride lifecycle transition")
)

// AdvanceAssigned permits only ordered trip commands. Exact-state retries are
// no-ops; older commands after a later transition cannot reopen the ride.
func (r *Ride) AdvanceAssigned(driverID uuid.UUID, next Status) (bool, error) {
	if driverID == uuid.Nil || r.DriverID != driverID {
		return false, ErrAssignmentOwnership
	}
	if next != StatusArrived && next != StatusStarted && next != StatusCompleted {
		return false, ErrLifecycleTransition
	}
	if r.Status == next {
		return false, nil
	}
	if !r.Status.CanTransitionTo(next) {
		return false, ErrLifecycleTransition
	}
	return true, r.Transition(next)
}
