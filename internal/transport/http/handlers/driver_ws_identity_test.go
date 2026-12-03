package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const testDriverSecret = "test-driver-websocket-signing-secret-32-bytes"

func signedDriverToken(t *testing.T, subject, audience string, expiration int64, secret string) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claims, err := json.Marshal(map[string]any{"sub": subject, "aud": audience, "exp": expiration})
	if err != nil {
		t.Fatal(err)
	}
	unsigned := header + "." + base64.RawURLEncoding.EncodeToString(claims)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(unsigned))
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func TestVerifyDriverTokenBindsSubjectAndRejectsInvalidClaims(t *testing.T) {
	driverID := uuid.New()
	valid := signedDriverToken(t, driverID.String(), "rideforge-driver-ws", time.Now().Add(time.Minute).Unix(), testDriverSecret)
	if got, err := verifyDriverToken(valid, testDriverSecret); err != nil || got != driverID {
		t.Fatalf("valid identity = %s, %v", got, err)
	}
	for name, token := range map[string]string{
		"wrong secret":   signedDriverToken(t, driverID.String(), "rideforge-driver-ws", time.Now().Add(time.Minute).Unix(), "different-test-driver-websocket-signing-secret"),
		"expired":        signedDriverToken(t, driverID.String(), "rideforge-driver-ws", time.Now().Add(-time.Minute).Unix(), testDriverSecret),
		"wrong audience": signedDriverToken(t, driverID.String(), "rideforge-rider-ws", time.Now().Add(time.Minute).Unix(), testDriverSecret),
		"bad subject":    signedDriverToken(t, "not-a-uuid", "rideforge-driver-ws", time.Now().Add(time.Minute).Unix(), testDriverSecret),
		"malformed":      "abc.def.ghi",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := verifyDriverToken(token, testDriverSecret); err == nil {
				t.Fatal("invalid token accepted")
			}
		})
	}
}

func TestDriverSocketRejectsUnauthenticatedIdentity(t *testing.T) {
	handler := &WebSocketHandler{jwtSecret: testDriverSecret}
	for name, request := range map[string]*http.Request{
		"missing": httptest.NewRequest(http.MethodGet, "/ws?driver_id="+uuid.NewString(), nil),
		"forged": func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, "/ws", nil)
			r.Header.Set("Authorization", "Bearer forged")
			return r
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.DriverSocket(response, request)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status=%d", response.Code)
			}
		})
	}
}

func TestDriverSocketRejectsUnavailableRouteSubscriber(t *testing.T) {
	handler := &WebSocketHandler{jwtSecret: testDriverSecret}
	driverID := uuid.New()
	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set("Authorization", "Bearer "+signedDriverToken(t, driverID.String(), "rideforge-driver-ws", time.Now().Add(time.Minute).Unix(), testDriverSecret))
	response := httptest.NewRecorder()
	handler.DriverSocket(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d", response.Code)
	}
}

func TestDriverLocationHTTPRequiresAuthenticatedIdentityAndVersion(t *testing.T) {
	handler := &DriverHandler{jwtSecret: testDriverSecret}
	driverID := uuid.New()
	for _, tc := range []struct {
		name string
		body string
		auth string
		want int
	}{
		{"missing token", `{"lat":9.9,"lng":76.2}`, "", http.StatusUnauthorized},
		{"forged driver", `{"driver_id":"` + uuid.NewString() + `","lat":9.9,"lng":76.2}`, "Bearer " + signedDriverToken(t, driverID.String(), "rideforge-driver-ws", time.Now().Add(time.Minute).Unix(), testDriverSecret), http.StatusForbidden},
		{"missing version", `{"lat":9.9,"lng":76.2}`, "Bearer " + signedDriverToken(t, driverID.String(), "rideforge-driver-ws", time.Now().Add(time.Minute).Unix(), testDriverSecret), http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/driver/location", strings.NewReader(tc.body))
			req.Header.Set("Authorization", tc.auth)
			res := httptest.NewRecorder()
			handler.UpdateLocation(res, req)
			if res.Code != tc.want {
				t.Fatalf("status=%d want %d", res.Code, tc.want)
			}
		})
	}
}
