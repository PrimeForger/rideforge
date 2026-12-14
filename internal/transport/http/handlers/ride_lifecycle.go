package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type rideLifecycleCommands interface {
	AdvanceRide(context.Context, uuid.UUID, uuid.UUID, ride.Status) (*ride.Ride, error)
}

type RideLifecycleHandler struct {
	service rideLifecycleCommands
	secret  string
}

func NewRideLifecycleHandler(service rideLifecycleCommands, secret string) *RideLifecycleHandler {
	return &RideLifecycleHandler{service, secret}
}
func (h *RideLifecycleHandler) Arrive(w http.ResponseWriter, r *http.Request) {
	h.advance(w, r, ride.StatusArrived)
}
func (h *RideLifecycleHandler) Start(w http.ResponseWriter, r *http.Request) {
	h.advance(w, r, ride.StatusStarted)
}
func (h *RideLifecycleHandler) Complete(w http.ResponseWriter, r *http.Request) {
	h.advance(w, r, ride.StatusCompleted)
}

func authenticatedCommandDriver(w http.ResponseWriter, r *http.Request, secret string) (uuid.UUID, bool) {
	if p, ok := ports.PrincipalFromContext(r.Context()); ok && p.DriverID != uuid.Nil {
		return p.DriverID, true
	}
	const prefix = "Bearer "
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, prefix) {
		writeError(w, 401, "driver command authentication required")
		return uuid.Nil, false
	}
	id, err := verifyDriverTokenForAudience(strings.TrimPrefix(auth, prefix), secret, "rideforge-driver-lifecycle")
	if err != nil {
		writeError(w, 401, "invalid driver command authentication")
		return uuid.Nil, false
	}
	return id, true
}

func (h *RideLifecycleHandler) advance(w http.ResponseWriter, r *http.Request, next ride.Status) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	owner, ok := authenticatedCommandDriver(w, r, h.secret)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	defer r.Body.Close()
	var req struct {
		RideID   string `json:"ride_id"`
		DriverID string `json:"driver_id"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil {
		writeError(w, 400, "invalid request body")
		return
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		writeError(w, http.StatusBadRequest, "one JSON object required")
		return
	}
	if req.DriverID != "" && req.DriverID != owner.String() {
		writeError(w, 403, "driver identity mismatch")
		return
	}
	id, ok := parseUUID(w, req.RideID, "ride_id")
	if !ok {
		return
	}
	if id == uuid.Nil {
		writeError(w, http.StatusBadRequest, "invalid ride_id")
		return
	}
	current, err := h.service.AdvanceRide(r.Context(), id, owner, next)
	if err != nil {
		switch {
		case errors.Is(err, ports.ErrForbidden):
			writeError(w, 403, "access denied")
		case errors.Is(err, ride.ErrAssignmentOwnership):
			writeError(w, 403, "driver does not own ride assignment")
		case errors.Is(err, ride.ErrLifecycleTransition):
			writeError(w, 409, "invalid lifecycle transition")
		case errors.Is(err, ports.ErrRideNotFound):
			writeError(w, 404, "ride not found")
		default:
			writeError(w, 503, "lifecycle command unavailable; retry safely")
		}
		return
	}
	writeJSON(w, 200, map[string]any{"ride_id": id.String(), "status": current.Status, "version": current.Version})
}
