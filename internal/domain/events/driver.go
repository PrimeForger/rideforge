package events

import "github.com/google/uuid"

// DriverOnlineEvent publishes availability intent. Optional coordinates never
// establish accepted GPS freshness or matching membership.
type DriverOnlineEvent struct {
	DriverID uuid.UUID `json:"driver_id"`
	Lat      *float64  `json:"lat,omitempty"`
	Lng      *float64  `json:"lng,omitempty"`
}

func (e DriverOnlineEvent) Name() string {
	return "driver.online"
}

// Driver Offline
type DriverOfflineEvent struct {
	DriverID uuid.UUID `json:"driver_id"`
	Reason   string    `json:"reason"`
}

func (e DriverOfflineEvent) Name() string {
	return "driver.offline"
}
