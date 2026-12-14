package firebase

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	firebase "firebase.google.com/go/v4"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func signedToken(t testing.TB, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "fixture-key"})
	payload, _ := json.Marshal(claims)
	data := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(data))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return data + "." + base64.RawURLEncoding.EncodeToString(signature)
}
func sdkFixture(t testing.TB, unavailable ...*atomic.Bool) (*Verifier, *rsa.PrivateKey, map[string]any) {
	t.Helper()
	t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "")
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certJSON, _ := json.Marshal(map[string]string{"fixture-key": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))})
	// The SDK intentionally creates a separate no-auth certificate HTTP client.
	// Route its standard transport to a local TLS fixture; production has no override.
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(unavailable) > 1 && unavailable[1].Load() {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Cache-Control", "max-age=3600")
		if len(unavailable) > 1 {
			w.Header().Set("Cache-Control", "max-age=0")
		}
		_, _ = w.Write(certJSON)
	}))
	original := http.DefaultTransport
	fixtureTransport := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
	http.DefaultTransport = fixtureTransport
	t.Cleanup(func() { http.DefaultTransport = original; fixtureTransport.CloseIdleConnections(); server.Close() })
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		body := string(certJSON)
		if strings.Contains(r.URL.Path, "accounts:lookup") {
			if len(unavailable) > 0 && unavailable[0].Load() {
				return &http.Response{StatusCode: 503, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"message":"fixture unavailable"}}`)), Request: r}, nil
			}
			body = `{"users":[{"localId":"opaque-subject","disabled":false,"validSince":"1"}]}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Cache-Control": []string{"max-age=3600"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	app, err := firebase.NewApp(context.Background(), &firebase.Config{ProjectID: "signed-contract"}, option.WithHTTPClient(client), option.WithTokenSource(oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test-only"})))
	if err != nil {
		t.Fatal(err)
	}
	auth, err := app.Auth(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	claims := map[string]any{"iss": "https://securetoken.google.com/signed-contract", "aud": "signed-contract", "sub": "opaque-subject", "iat": now.Unix(), "auth_time": now.Unix(), "exp": now.Add(time.Hour).Unix(), "firebase": map[string]any{"sign_in_provider": "phone"}}
	return &Verifier{client: auth, issuer: "https://securetoken.google.com/signed-contract"}, key, claims
}

func TestProductionLocalVerificationDoesNotLookupProviderUser(t *testing.T) {
	var unavailable atomic.Bool
	unavailable.Store(true)
	v, key, claims := sdkFixture(t, &unavailable)
	raw := signedToken(t, key, claims)
	if _, err := v.Verify(context.Background(), raw); err != nil {
		t.Fatal("local signed token verification depended on user lookup", err)
	}
	if _, err := v.VerifyCurrent(context.Background(), raw); err != ports.ErrIdentityUnavailable {
		t.Fatal("unavailable fresh status did not fail closed", err)
	}
}

func TestOfficialSDKExpiredVerificationKeysFailClosed(t *testing.T) {
	var provider, keys atomic.Bool
	v, key, claims := sdkFixture(t, &provider, &keys)
	raw := signedToken(t, key, claims)
	if _, err := v.Verify(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	keys.Store(true)
	// Cross Windows' wall-clock resolution before testing max-age=0 expiry.
	time.Sleep(50 * time.Millisecond)
	if _, err := v.Verify(context.Background(), raw); err != ports.ErrIdentityUnavailable {
		t.Fatal("expired key evidence accepted after refresh failure", err)
	}
}
func TestOfficialSDKCryptographicContract(t *testing.T) {
	v, key, claims := sdkFixture(t)
	if id, err := v.Verify(context.Background(), signedToken(t, key, claims)); err != nil || id.Subject != "opaque-subject" {
		_, sdkErr := v.client.VerifyIDToken(context.Background(), signedToken(t, key, claims))
		t.Fatal("SDK signature contract fixture failed", sdkErr, err)
	}
	for _, tc := range []struct {
		name, field string
		value       any
	}{
		{"wrong project", "aud", "other-project"}, {"wrong issuer", "iss", "https://attacker.example"}, {"expired", "exp", time.Now().Add(-10 * time.Minute).Unix()},
		{"empty subject", "sub", ""}, {"refresh token", "aud", "https://securetoken.googleapis.com/google.identity.securetoken.v1.SecureToken"},
		{"future authentication time", "auth_time", time.Now().Add(time.Hour).Unix()},
		{"custom token", "aud", "https://identitytoolkit.googleapis.com/google.identity.identitytoolkit.v1.IdentityToolkit"},
		{"nonphone provider", "firebase", map[string]any{"sign_in_provider": "password"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyClaims := map[string]any{}
			for k, val := range claims {
				copyClaims[k] = val
			}
			copyClaims[tc.field] = tc.value
			if _, err := v.Verify(context.Background(), signedToken(t, key, copyClaims)); err == nil {
				t.Fatal("invalid credential accepted")
			}
		})
	}
	wrongKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := v.Verify(context.Background(), signedToken(t, wrongKey, claims)); err == nil {
		t.Fatal("invalid signature accepted")
	}
	if _, err := v.Verify(context.Background(), "a.b."); err != ports.ErrUnauthenticated {
		t.Fatal(err)
	}
}
func BenchmarkOfficialSDKLocalSignatureVerification(b *testing.B) {
	v, key, claims := sdkFixture(b)
	raw := signedToken(b, key, claims)
	if _, err := v.Verify(context.Background(), raw); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := v.Verify(context.Background(), raw); err != nil {
			b.Fatal(err)
		}
	}
}
