//go:build integration

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gorilla/websocket"
	"net"
	"net/http"
	"strings"
	"time"
)

// Only the isolated emulator accepts these unsigned lifetime fixtures.
func stage9ExpiryReconnect(ctx context.Context, apis []string, drivers []*stage9LoadDriver) (int, float64, error) {
	cohort := 20
	if len(drivers) < cohort {
		cohort = len(drivers)
	}
	type result struct {
		elapsed float64
		err     error
	}
	results := make(chan result, cohort)
	expires := time.Now().Add(4 * time.Second).Unix()
	for i := 0; i < cohort; i++ {
		go func(i int) {
			started := time.Now()
			d := drivers[i]
			parts := strings.Split(d.token, ".")
			payload, err := base64.RawURLEncoding.DecodeString(parts[1])
			if err != nil {
				results <- result{err: err}
				return
			}
			var claims map[string]any
			_ = json.Unmarshal(payload, &claims)
			claims["exp"] = expires
			payload, _ = json.Marshal(claims)
			short := parts[0] + "." + base64.RawURLEncoding.EncodeToString(payload) + "."
			connect := func(api, token string) (*websocket.Conn, error) {
				c, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(api, "http")+"/ws/driver", http.Header{"Authorization": []string{"Bearer " + token}})
				if err != nil {
					return nil, err
				}
				_ = c.SetReadDeadline(time.Now().Add(8 * time.Second))
				var welcome any
				if err := c.ReadJSON(&welcome); err != nil {
					c.Close()
					return nil, err
				}
				return c, nil
			}
			c, err := connect(apis[i%2], short)
			if err != nil {
				results <- result{err: err}
				return
			}
			var message any
			err = c.ReadJSON(&message)
			_ = c.Close()
			var timeout net.Error
			if err == nil || (errors.As(err, &timeout) && timeout.Timeout()) {
				results <- result{err: fmt.Errorf("expired socket did not close")}
				return
			}
			renewed, err := connect(apis[(i+1)%2], d.token)
			if err == nil {
				_ = renewed.Close()
			}
			results <- result{elapsed: time.Since(started).Seconds() * 1000, err: err}
		}(i)
	}
	var durations []float64
	var failure error
	for i := 0; i < cohort; i++ {
		r := <-results
		if r.err != nil {
			failure = r.err
		} else {
			durations = append(durations, r.elapsed)
		}
	}
	return len(durations), stage9Percentile(durations), failure
}
