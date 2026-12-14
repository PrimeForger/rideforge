// Package firebasefixture exercises phone sign-in only against an isolated local emulator.
package firebasefixture

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

type Identity struct {
	Token string `json:"idToken"`
	UID   string `json:"localId"`
}

func SetDisabled(ctx context.Context, host, project, uid string) error {
	name, _, err := net.SplitHostPort(host)
	if err != nil || !strings.HasPrefix(project, "demo-") || (name != "127.0.0.1" && name != "localhost" && name != "host.docker.internal") {
		return fmt.Errorf("explicit local emulator required")
	}
	data, _ := json.Marshal(map[string]any{"localId": uid, "disableUser": true})
	r, err := http.NewRequestWithContext(ctx, "POST", "http://"+host+"/identitytoolkit.googleapis.com/v1/projects/"+project+"/accounts:update", bytes.NewReader(data))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer owner")
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(r)
	if err != nil {
		return fmt.Errorf("emulator unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("emulator disable returned %d", resp.StatusCode)
	}
	return nil
}
func PhoneIdentity(ctx context.Context, host, project string, nonce int64) (Identity, error) {
	if !strings.HasPrefix(project, "demo-") {
		return Identity{}, fmt.Errorf("fixture requires demo- project")
	}
	name, _, err := net.SplitHostPort(host)
	if err != nil || (name != "127.0.0.1" && name != "localhost" && name != "host.docker.internal") {
		return Identity{}, fmt.Errorf("fixture requires explicit local emulator")
	}
	client := &http.Client{Timeout: 5 * time.Second}
	call := func(method, path string, payload, out any) error {
		var body []byte
		if payload != nil {
			body, _ = json.Marshal(payload)
		}
		r, err := http.NewRequestWithContext(ctx, method, "http://"+host+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(r)
		if err != nil {
			return fmt.Errorf("emulator unavailable")
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("emulator returned %d", resp.StatusCode)
		}
		return json.NewDecoder(resp.Body).Decode(out)
	}
	var session struct {
		Info string `json:"sessionInfo"`
	}
	// +999 is an unassigned country code; never use real consumer phone data.
	if err := call("POST", "/identitytoolkit.googleapis.com/v1/accounts:sendVerificationCode?key=emulator", map[string]string{"phoneNumber": fmt.Sprintf("+999%012d", nonce%1000000000000)}, &session); err != nil {
		return Identity{}, err
	}
	var codes struct {
		Codes []struct {
			Info string `json:"sessionInfo"`
			Code string `json:"code"`
		} `json:"verificationCodes"`
	}
	if err := call("GET", "/emulator/v1/projects/"+project+"/verificationCodes", nil, &codes); err != nil {
		return Identity{}, err
	}
	code := ""
	for _, item := range codes.Codes {
		if item.Info == session.Info {
			code = item.Code
		}
	}
	if code == "" {
		return Identity{}, fmt.Errorf("emulator challenge unavailable")
	}
	var identity Identity
	err = call("POST", "/identitytoolkit.googleapis.com/v1/accounts:signInWithPhoneNumber?key=emulator", map[string]string{"sessionInfo": session.Info, "code": code}, &identity)
	if err == nil {
		// Host-emulator and Docker clocks can straddle a second. These decoded
		// fields only delay a test fixture; they never establish a trusted identity.
		parts := strings.Split(identity.Token, ".")
		if len(parts) == 3 {
			data, _ := base64.RawURLEncoding.DecodeString(parts[1])
			var timing struct {
				Issued int64 `json:"iat"`
			}
			if json.Unmarshal(data, &timing) == nil {
				delay := time.Until(time.Unix(timing.Issued, 0).Add(100 * time.Millisecond))
				if delay > 0 && delay < 2*time.Second {
					timer := time.NewTimer(delay)
					defer timer.Stop()
					select {
					case <-timer.C:
					case <-ctx.Done():
						return Identity{}, ctx.Err()
					}
				}
			}
		}
	}
	return identity, err
}
