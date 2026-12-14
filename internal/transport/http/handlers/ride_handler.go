package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/ashadashraf/ride-hail-app/internal/application"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type RideHandler struct {
	rideService *application.RideService
}

func NewRideHandler(
	rideService *application.RideService,
) *RideHandler {
	return &RideHandler{
		rideService: rideService,
	}
}

func (h *RideHandler) CreateRide(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		RiderID              string   `json:"rider_id"`
		PickupLatitude       *float64 `json:"pickup_latitude"`
		PickupLongitude      *float64 `json:"pickup_longitude"`
		DestinationLatitude  *float64 `json:"destination_latitude"`
		DestinationLongitude *float64 `json:"destination_longitude"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}

	p, ok := ports.PrincipalFromContext(r.Context())
	if !ok || p.RiderID == uuid.Nil {
		writeError(w, 401, "rider authentication required")
		return
	}
	if req.RiderID != "" && req.RiderID != p.RiderID.String() {
		writeError(w, 403, "rider identity mismatch")
		return
	}
	riderUUID := p.RiderID

	request := application.CreateRideRequest{
		RiderID: riderUUID, PickupLatitude: req.PickupLatitude, PickupLongitude: req.PickupLongitude,
		DestinationLatitude: req.DestinationLatitude, DestinationLongitude: req.DestinationLongitude,
	}
	if err := request.ValidateCoordinates(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rideID, err := h.rideService.CreateRide(
		r.Context(),
		request,
	)

	if err != nil {
		if errors.Is(err, ports.ErrAreaUnsupported) || errors.Is(err, ports.ErrGeographyUnresolved) || errors.Is(err, ports.ErrGeographyAmbiguous) {
			http.Error(w, "unsupported ride geography", http.StatusUnprocessableEntity)
			return
		}
		http.Error(w, "geographic service unavailable", http.StatusServiceUnavailable)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{
		"ride_id": rideID.String(),
	})
}
