package firebase

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	firebase "firebase.google.com/go/v4"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOfficialSDKAppCheckProjectNumberContract(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := json.Marshal(map[string]any{"keys": []any{map[string]string{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "fixture-key", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB"}}})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(keys) }))
	defer server.Close()
	original := http.DefaultTransport
	fixture := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
	http.DefaultTransport = fixture
	defer func() { http.DefaultTransport = original; fixture.CloseIdleConnections() }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: "1234567890"}, option.WithTokenSource(oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test-only"})))
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := newAppCheckFromSDK(ctx, app, "1234567890")
	if err != nil {
		t.Fatal(err)
	}
	claims := map[string]any{"iss": "https://firebaseappcheck.googleapis.com/1234567890", "aud": []string{"projects/1234567890"}, "sub": "fixture-mobile-app", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
	if err := verifier.VerifyApp(ctx, signedToken(t, key, claims)); err != nil {
		t.Fatal("valid App Check fixture denied", err)
	}
	for _, tc := range []struct {
		name, field string
		value       any
	}{
		{"wrong numeric audience", "aud", []string{"projects/9999999999"}},
		{"wrong issuer project", "iss", "https://firebaseappcheck.googleapis.com/9999999999"},
		{"expired", "exp", time.Now().Add(-time.Hour).Unix()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyClaims := map[string]any{}
			for k, v := range claims {
				copyClaims[k] = v
			}
			copyClaims[tc.field] = tc.value
			if verifier.VerifyApp(ctx, signedToken(t, key, copyClaims)) == nil {
				t.Fatal("invalid App Check credential accepted")
			}
		})
	}
	if verifier.VerifyApp(ctx, "") == nil {
		t.Fatal("missing App Check accepted")
	}
}
