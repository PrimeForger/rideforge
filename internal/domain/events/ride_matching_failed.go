package events

import "github.com/google/uuid"

type RideMatchingFailedEvent struct {
	RideID uuid.UUID `json:"ride_id"`
	Reason string    `json:"reason"`
}

func (RideMatchingFailedEvent) Name() string { return "ride.matching_failed" }
