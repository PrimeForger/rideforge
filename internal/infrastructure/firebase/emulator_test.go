package firebase

import (
	"bytes"
	"context"
	"encoding/json"
	"firebase.google.com/go/v4/auth"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

func getEmulatorHost() string { return os.Getenv("FIREBASE_AUTH_EMULATOR_HOST") }

func TestFirebasePhoneEmulatorContract(t *testing.T) {
	host := getEmulatorHost()
	if host == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_FIREBASE_TESTS") == "1" {
			t.Fatal("Firebase Auth Emulator required")
		}
		t.Skip("Firebase Auth Emulator not configured")
	}
	project := os.Getenv("FIREBASE_PROJECT_ID")
	if project != "demo-rideforge-stage9" {
		t.Fatal("requires isolated demo-rideforge-stage9 project")
	}
	client := &http.Client{Timeout: 3 * time.Second}
	request := func(method, path string, data any, out any) {
		t.Helper()
		var body []byte
		if data != nil {
			body, _ = json.Marshal(data)
		}
		r, err := http.NewRequest(method, "http://"+host+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer owner")
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("emulator %s returned %d", path, resp.StatusCode)
		}
		if out != nil {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var session struct {
		SessionInfo string `json:"sessionInfo"`
	}
	// A fictional emulator-only number; no real SMS request reaches Firebase.
	request("POST", "/identitytoolkit.googleapis.com/v1/accounts:sendVerificationCode?key=emulator", map[string]string{"phoneNumber": fmt.Sprintf("+999%012d", time.Now().UnixNano()%1000000000000)}, &session)
	var codes struct {
		VerificationCodes []struct{ PhoneNumber, Code, SessionInfo string }
	}
	request("GET", "/emulator/v1/projects/"+project+"/verificationCodes", nil, &codes)
	code := ""
	for _, c := range codes.VerificationCodes {
		if c.SessionInfo == session.SessionInfo {
			code = c.Code
		}
	}
	if code == "" {
		t.Fatal("emulator verification code unavailable")
	}
	var login struct {
		IDToken string `json:"idToken"`
		LocalID string `json:"localId"`
	}
	request("POST", "/identitytoolkit.googleapis.com/v1/accounts:signInWithPhoneNumber?key=emulator", map[string]string{"sessionInfo": session.SessionInfo, "code": code}, &login)
	verifier, _, err := New(context.Background(), project)
	if err != nil {
		t.Fatal(err)
	}
	// The emulator runs on the host and verification in a container. Advance
	// past their second boundary before verification and the revocation cutoff.
	time.Sleep(1100 * time.Millisecond)
	id, err := verifier.VerifyCurrent(context.Background(), login.IDToken)
	if err != nil || id.Subject != login.LocalID {
		t.Fatal("emulator verification failed", err)
	}
	if err := verifier.client.RevokeRefreshTokens(context.Background(), login.LocalID); err != nil {
		t.Fatal("emulator revoke failed", err)
	}
	if _, err := verifier.client.VerifyIDTokenAndCheckRevoked(context.Background(), login.IDToken); !auth.IsIDTokenRevoked(err) {
		t.Fatal("revoked emulator token not rejected", err)
	}
	request("POST", "/identitytoolkit.googleapis.com/v1/accounts:update?key=emulator", map[string]any{"localId": login.LocalID, "disableUser": true}, &map[string]any{})
	if _, err := verifier.client.VerifyIDTokenAndCheckRevoked(context.Background(), login.IDToken); !auth.IsUserDisabled(err) {
		t.Fatal("disabled provider identity accepted", err)
	}
}
