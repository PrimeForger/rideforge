package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var errInvalidDriverToken = errors.New("invalid driver token")

// verifyDriverToken accepts a short-lived HS256 JWT issued by the trusted
// identity service. WebSocket routing identity comes exclusively from sub.
func verifyDriverToken(raw, secret string) (uuid.UUID, error) {
	return verifyDriverTokenForAudience(raw, secret, "rideforge-driver-ws")
}

func verifyDriverTokenForAudience(raw, secret, audience string) (uuid.UUID, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || len(secret) < 32 || len(raw) > 8192 {
		return uuid.Nil, errInvalidDriverToken
	}
	var header struct {
		Algorithm string `json:"alg"`
		Type      string `json:"typ"`
	}
	var claims struct {
		Subject   string `json:"sub"`
		Audience  string `json:"aud"`
		ExpiresAt int64  `json:"exp"`
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || json.Unmarshal(headerBytes, &header) != nil || header.Algorithm != "HS256" || header.Type != "JWT" {
		return uuid.Nil, errInvalidDriverToken
	}
	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || json.Unmarshal(claimsBytes, &claims) != nil || claims.Audience != audience || claims.ExpiresAt <= time.Now().Unix() {
		return uuid.Nil, errInvalidDriverToken
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return uuid.Nil, errInvalidDriverToken
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(signature, mac.Sum(nil)) {
		return uuid.Nil, errInvalidDriverToken
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, errInvalidDriverToken
	}
	return id, nil
}
