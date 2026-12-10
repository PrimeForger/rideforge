package events

import "github.com/google/uuid"

// RideLifecycleEvent is emitted only by a committed assigned-ride transition.
type RideLifecycleEvent struct {
	RideID   uuid.UUID `json:"ride_id"`
	DriverID uuid.UUID `json:"driver_id"`
	Status   string    `json:"status"`
}

func (e RideLifecycleEvent) Name() string {
	switch e.Status {
	case "ARRIVED":
		return "ride.arrived"
	case "STARTED":
		return "ride.started"
	case "COMPLETED":
		return "ride.completed"
	default:
		return ""
	}
}
