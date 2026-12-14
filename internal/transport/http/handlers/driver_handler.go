package handlers

import (
	"errors"
	"net/http"
	"strings"

	applicationdriver "github.com/ashadashraf/ride-hail-app/internal/application/driver"
	applicationlocation "github.com/ashadashraf/ride-hail-app/internal/application/location"
	"github.com/ashadashraf/ride-hail-app/internal/domain/driver"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type DriverHandler struct {
	driverService   *applicationdriver.DriverService
	responseService *applicationdriver.DriverResponseCommandService
	deviceService   *applicationdriver.DriverDeviceService
	registry        *redis.DriverSessionRegistry
	instanceID      uuid.UUID
	jwtSecret       string
}

func NewDriverHandler(
	driverService *applicationdriver.DriverService,
	responseService *applicationdriver.DriverResponseCommandService,
	deviceService *applicationdriver.DriverDeviceService,
	registry *redis.DriverSessionRegistry,
	instanceID uuid.UUID,
	jwtSecret string,
) *DriverHandler {
	return &DriverHandler{
		driverService:   driverService,
		responseService: responseService,
		deviceService:   deviceService,
		registry:        registry,
		instanceID:      instanceID,
		jwtSecret:       jwtSecret,
	}
}

func (h *DriverHandler) GoOnline(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}

	var req struct {
		DriverID string  `json:"driver_id"`
		Lat      float64 `json:"lat"`
		Lng      float64 `json:"lng"`
	}

	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	driverID, ok := actingDriver(w, r, req.DriverID)
	if !ok {
		return
	}

	if !validCoordinates(req.Lat, req.Lng) {
		writeError(w, http.StatusBadRequest, "invalid coordinates")
		return
	}

	if err := h.driverService.GoOnline(r.Context(), driverID, req.Lat, req.Lng); err != nil {
		if errors.Is(err, ports.ErrDriverUnavailable) {
			writeError(w, http.StatusConflict, "driver has an active assignment")
			return
		}
		writeCommandError(w, err)
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"status":    "online",
		"driver_id": driverID.String(),
	})
}

func (h *DriverHandler) GoOffline(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}

	var req struct {
		DriverID string `json:"driver_id"`
	}

	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	driverID, ok := actingDriver(w, r, req.DriverID)
	if !ok {
		return
	}

	if err := h.driverService.GoOffline(r.Context(), driverID, driver.DriverOfflineReasonManual); err != nil {
		writeCommandError(w, err)
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"status":    "offline",
		"driver_id": driverID.String(),
	})
}

func (h *DriverHandler) UpdateLocation(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}

	var req struct {
		DriverID   string  `json:"driver_id"`
		Lat        float64 `json:"lat"`
		Lng        float64 `json:"lng"`
		Accuracy   float64 `json:"accuracy"`
		Speed      float64 `json:"speed"`
		Bearing    float64 `json:"bearing"`
		Seq        int64   `json:"seq"`
		SessionID  string  `json:"session_id"`
		InstanceID string  `json:"instance_id"`
	}

	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	driverID, ok := h.authenticatedLocationDriver(w, r)
	if !ok {
		return
	}
	if req.DriverID != "" && req.DriverID != driverID.String() {
		writeError(w, http.StatusForbidden, "driver identity mismatch")
		return
	}

	if !validCoordinates(req.Lat, req.Lng) {
		writeError(w, http.StatusBadRequest, "invalid coordinates")
		return
	}

	instanceID, instanceErr := uuid.Parse(req.InstanceID)
	sessionID, sessionErr := uuid.Parse(req.SessionID)
	if instanceErr != nil || sessionErr != nil || instanceID == uuid.Nil || sessionID == uuid.Nil || req.Seq <= 0 {
		writeError(w, http.StatusBadRequest, "valid session and sequence required")
		return
	}
	if err := h.driverService.UpdateLocation(r.Context(), driverID, redis.DriverSession{InstanceID: instanceID, SessionID: sessionID}, req.Lat, req.Lng, req.Accuracy, req.Speed, req.Bearing, req.Seq); err != nil {
		switch {
		case errors.Is(err, applicationlocation.ErrDuplicateSequence):
			writeJSON(w, http.StatusOK, map[string]string{"status": "duplicate"})
			return
		case errors.Is(err, applicationlocation.ErrStaleSequence), errors.Is(err, applicationlocation.ErrObsoleteSession), errors.Is(err, applicationlocation.ErrIneligibleDriver):
			writeError(w, http.StatusConflict, err.Error())
			return
		case errors.Is(err, applicationlocation.ErrInvalidCoordinates), errors.Is(err, applicationlocation.ErrBadAccuracy), errors.Is(err, applicationlocation.ErrInvalidSequence), errors.Is(err, applicationlocation.ErrInvalidMotion):
			writeError(w, http.StatusBadRequest, err.Error())
			return
		case errors.Is(err, redis.ErrLocationStorageUnavailable):
			writeError(w, http.StatusServiceUnavailable, "location storage unavailable")
			return
		}
		writeCommandError(w, err)
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"status":    "location_updated",
		"driver_id": driverID.String(),
	})
}

func (h *DriverHandler) authenticatedLocationDriver(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	if p, ok := ports.PrincipalFromContext(r.Context()); ok && p.DriverID != uuid.Nil {
		return p.DriverID, true
	}
	const prefix = "Bearer "
	authorization := r.Header.Get("Authorization")
	if !strings.HasPrefix(authorization, prefix) {
		writeError(w, http.StatusUnauthorized, "driver authentication required")
		return uuid.Nil, false
	}
	id, err := verifyDriverToken(strings.TrimPrefix(authorization, prefix), h.jwtSecret)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid driver authentication")
		return uuid.Nil, false
	}
	return id, true
}

func (h *DriverHandler) CreateLocationSession(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	driverID, ok := h.authenticatedLocationDriver(w, r)
	if !ok {
		return
	}
	session := redis.DriverSession{InstanceID: h.instanceID, SessionID: uuid.New()}
	if err := h.registry.RegisterLocation(r.Context(), driverID, session); err != nil {
		writeError(w, http.StatusServiceUnavailable, "location session unavailable")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"instance_id": session.InstanceID.String(), "session_id": session.SessionID.String()})
}

func (h *DriverHandler) AcceptRide(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}

	rideID, driverID, ok := h.parseRideResponseRequest(w, r)
	if !ok {
		return
	}

	if err := h.responseService.AcceptRide(r.Context(), rideID, driverID); err != nil {
		writeCommandError(w, err)
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"status":    "acceptance_requested",
		"ride_id":   rideID.String(),
		"driver_id": driverID.String(),
	})
}

func (h *DriverHandler) RejectRide(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}

	rideID, driverID, ok := h.parseRideResponseRequest(w, r)
	if !ok {
		return
	}

	if err := h.responseService.RejectRide(r.Context(), rideID, driverID); err != nil {
		writeCommandError(w, err)
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"status":    "rejected",
		"ride_id":   rideID.String(),
		"driver_id": driverID.String(),
	})
}

func (h *DriverHandler) parseRideResponseRequest(
	w http.ResponseWriter,
	r *http.Request,
) (uuid.UUID, uuid.UUID, bool) {
	identity, authenticated := authenticatedCommandDriver(w, r, h.jwtSecret)
	if !authenticated {
		return uuid.Nil, uuid.Nil, false
	}
	var req struct {
		RideID   string `json:"ride_id"`
		DriverID string `json:"driver_id"`
	}

	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return uuid.Nil, uuid.Nil, false
	}

	rideID, ok := parseUUID(w, req.RideID, "ride_id")
	if !ok {
		return uuid.Nil, uuid.Nil, false
	}

	if req.DriverID != "" && req.DriverID != identity.String() {
		writeError(w, http.StatusForbidden, "driver identity mismatch")
		return uuid.Nil, uuid.Nil, false
	}

	return rideID, identity, true
}

func (h *DriverHandler) RegisterPushToken(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}

	var req struct {
		DriverID string `json:"driver_id"`
		DeviceID string `json:"device_id"`
		Platform string `json:"platform"`
		Token    string `json:"token"`
	}

	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	driverID, ok := actingDriver(w, r, req.DriverID)
	if !ok {
		return
	}

	if err := h.deviceService.RegisterPushToken(
		r.Context(),
		driverID,
		req.DeviceID,
		req.Platform,
		req.Token,
	); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"status":    "push_token_registered",
		"driver_id": driverID.String(),
	})
}

func actingDriver(w http.ResponseWriter, r *http.Request, requested string) (uuid.UUID, bool) {
	p, ok := ports.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, 401, "authentication required")
		return uuid.Nil, false
	}
	if p.DriverID == uuid.Nil || (requested != "" && p.DriverID.String() != requested) {
		writeError(w, 403, "driver identity mismatch")
		return uuid.Nil, false
	}
	return p.DriverID, true
}

func writeCommandError(w http.ResponseWriter, err error) {
	if errors.Is(err, ports.ErrDriverUnavailable) {
		writeError(w, http.StatusConflict, "driver unavailable for command")
		return
	}
	if errors.Is(err, ports.ErrForbidden) || errors.Is(err, ports.ErrDriverUnauthorized) {
		writeError(w, 403, "access denied")
		return
	}
	writeError(w, 503, "command unavailable; retry safely")
}
