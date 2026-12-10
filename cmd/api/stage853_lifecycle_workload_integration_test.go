//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

type lifecycleRideResult struct {
	EligibilityObserved     bool    `json:"eligibility_observed"`
	EligibilityCensored     bool    `json:"eligibility_censored_by_reassignment"`
	Index                   int     `json:"index"`
	RideID                  string  `json:"ride_id"`
	DriverID                string  `json:"driver_id"`
	ScheduleSlipMS          float64 `json:"schedule_slip_ms"`
	OfferMS                 float64 `json:"request_to_offer_ms"`
	ACKMS                   float64 `json:"offer_to_ack_ms"`
	AssignmentObservationMS float64 `json:"acceptance_to_assignment_observation_ms"`
	RequestToAssignmentMS   float64 `json:"request_to_assignment_observation_ms"`
	EligibleMS              float64 `json:"completion_to_eligible_ms"`
	Assigned                bool    `json:"assigned"`
	Arrived                 bool    `json:"arrived"`
	Started                 bool    `json:"started"`
	Completed               bool    `json:"completed"`
	Outcome                 string  `json:"outcome,omitempty"`
	Error                   string  `json:"error,omitempty"`
}

func lifecycleDuration(t *testing.T, name string, fallback time.Duration) time.Duration {
	t.Helper()
	raw := os.Getenv(name)
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 || d > 10*time.Minute {
		t.Fatalf("%s must be a duration from 0 to 10m", name)
	}
	return d
}

func runLifecycleWorkload(t *testing.T, ctx context.Context, db *sql.DB, rdb *goredis.Client, clients []*baselineDriver, offers <-chan baselineOffer, obs *baselineObservations, cfg baselineConfig, locations [2][2]float64, setupStarted time.Time) {
	t.Helper()
	api1, api2, secret := os.Getenv("STAGE84_API1_URL"), os.Getenv("STAGE84_API2_URL"), os.Getenv("DRIVER_WS_JWT_SECRET")
	apis := capacityAPIEndpoints(api1, api2, os.Getenv("STAGE853_API3_URL"), os.Getenv("STAGE853_API4_URL"))
	duration, _ := time.ParseDuration(cfg.Duration)
	warmup, _ := time.ParseDuration(cfg.Warmup)
	gpsInterval, _ := time.ParseDuration(cfg.GPSInterval)
	slotWait := lifecycleDuration(t, "STAGE853_GPS_SLOT_WAIT", 0)
	if slotWait > time.Second || slotWait > gpsInterval {
		t.Fatal("GPS slot wait exceeds one second or cadence")
	}
	acceptDelay := lifecycleDuration(t, "STAGE853_ACCEPT_DELAY", 100*time.Millisecond)
	pickup := lifecycleDuration(t, "STAGE853_PICKUP_TIME", time.Second)
	trip := lifecycleDuration(t, "STAGE853_TRIP_TIME", 6*time.Second)
	post := lifecycleDuration(t, "STAGE853_POST_TIME", time.Millisecond)
	balanced := os.Getenv("STAGE853_BALANCED") == "1"
	distributed := os.Getenv("STAGE853_DISTRIBUTED") == "1"
	moving := os.Getenv("STAGE853_MOVING") == "1"
	marketClients := make([][]*baselineDriver, cfg.Markets)
	for _, c := range clients {
		marketClients[c.market] = append(marketClients[c.market], c)
	}
	workers := baselineEnvInt(t, "STAGE853_COMMAND_WORKERS", 8, 1, 32)
	gpsWorkers := baselineEnvInt(t, "STAGE853_GPS_WORKERS", 16, 1, 64)
	kind := os.Getenv("STAGE853_KIND")
	if kind == "" {
		kind = "accelerated"
	}
	switch kind {
	case "accelerated", "realistic", "exhaustion", "gps_only", "mixed":
	default:
		t.Fatal("unsupported lifecycle workload kind")
	}
	if kind == "realistic" && (os.Getenv("STAGE853_TRIP_TIME") == "" || os.Getenv("STAGE853_PICKUP_TIME") == "") {
		t.Fatal("realistic workloads require explicit pickup/trip timing")
	}
	if duration+warmup+acceptDelay+pickup+trip+post+gpsInterval > 65*time.Minute {
		t.Fatal("workload exceeds bounded 85-minute test budget including setup/drain")
	}
	occupied := float64(cfg.RideRateMin) / 60 * (acceptDelay + pickup + trip + post + gpsInterval).Seconds()
	if cfg.Rides == 0 {
		occupied = 0
	}
	eligibleByMarket := make([]int, cfg.Markets)
	for _, c := range clients {
		if c.authorized {
			eligibleByMarket[c.market]++
		}
	}
	if kind != "exhaustion" && kind != "gps_only" {
		if err := validateLifecycleSupply(occupied, eligibleByMarket); err != nil {
			t.Fatal(err)
		}
	}
	if kind == "gps_only" && cfg.Rides != 0 {
		t.Fatal("GPS-only mode requires zero rides")
	}
	byID := make(map[uuid.UUID]*baselineDriver, len(clients))
	for _, c := range clients {
		byID[c.id] = c
	}
	correlation := newLifecycleCorrelator(max(32, cfg.Rides*2))
	correlationCtx, stopCorrelation := context.WithCancel(ctx)
	defer stopCorrelation()
	var correlationWG sync.WaitGroup
	correlationWG.Add(1)
	go func() {
		defer correlationWG.Done()
		for {
			select {
			case o := <-offers:
				if _, ok := byID[o.driverID]; ok {
					correlation.offer(o)
				}
			case <-correlationCtx.Done():
				return
			}
		}
	}()
	defer correlationWG.Wait() // stop before waiting below, including error paths.
	defer stopCorrelation()
	gpsCtx, stopGPS := context.WithCancel(ctx)
	var gpsWG sync.WaitGroup
	slots := make(chan struct{}, gpsWorkers)
	var gpsMissed, gpsSuppressed, gpsSlotMissed, gpsOverdueMissed, gpsSlotWaits atomic.Int64
	gpsStart := time.Now()
	burst := os.Getenv("STAGE853_GPS_BURST") == "1"
	for i, c := range clients {
		gpsWG.Add(1)
		go func(i int, c *baselineDriver) {
			defer gpsWG.Done()
			phase := phaseForDriver((i+int(cfg.Seed))%len(clients), len(clients), gpsInterval)
			if burst {
				phase = 0
			}
			for at := gpsStart.Add(phase); waitScheduled(gpsCtx, at); at = at.Add(gpsInterval) {
				if lag := time.Since(at); lag >= gpsInterval {
					skipped := int64(lag / gpsInterval)
					gpsMissed.Add(skipped)
					gpsOverdueMissed.Add(skipped)
					at = at.Add(time.Duration(skipped) * gpsInterval)
				}
				c.gpsMu.Lock()
				if simulatedGPSPaused(c, time.Now()) {
					gpsSuppressed.Add(1)
					c.gpsMu.Unlock()
					continue
				}
				acquired, waited := capacityAcquireGPSSlot(gpsCtx, slots, at.Add(gpsInterval), slotWait)
				if waited {
					gpsSlotWaits.Add(1)
				}
				if !acquired {
					c.gpsMu.Unlock()
					if gpsCtx.Err() != nil {
						return
					}
					gpsMissed.Add(1)
					gpsSlotMissed.Add(1)
					continue
				}
				kind := "gps_available"
				if c.busy.Load() {
					kind = "gps_busy"
				}
				lat, lng := capacityMotionPoint(c.lat, c.lng, time.Since(gpsStart), i, moving)
				speed := 0.0
				if moving {
					speed = 1.2
				}
				baselineMeasuredPost(ctx, obs, kind, capacityEndpoint(apis, i, balanced)+"/driver/location", map[string]any{"lat": lat, "lng": lng, "accuracy": 5, "speed": speed, "bearing": 0, "seq": c.seq.Add(1), "instance_id": c.instance, "session_id": c.session}, c.token, at)
				<-slots
				c.gpsMu.Unlock()
			}
		}(i, c)
	}
	defer func() { stopGPS(); gpsWG.Wait() }()
	setupMS := float64(time.Since(setupStarted)) / float64(time.Millisecond)
	if !waitScheduled(ctx, time.Now().Add(warmup)) {
		t.Fatal(ctx.Err())
	}
	endpoints := map[string]string{"api1": api1, "api2": api2, "worker1": os.Getenv("STAGE85B_WORKER1_URL"), "worker2": os.Getenv("STAGE85B_WORKER2_URL")}
	if api1 == api2 {
		delete(endpoints, "api2")
	}
	if endpoints["worker2"] == "" {
		delete(endpoints, "worker2")
	}
	for _, role := range []string{"api3", "api4", "worker3", "worker4"} {
		key := "STAGE853_" + strings.ToUpper(role) + "_URL"
		if endpoint := os.Getenv(key); endpoint != "" {
			endpoints[role] = endpoint
		}
	}
	before := baselineScrape(ctx, endpoints)
	scheduleCtx, stopScheduling := lifecycleStopContext(ctx, os.Getenv("STAGE853_STOP_FILE"))
	defer stopScheduling()
	commandRoot, cancelCommands := context.WithCancel(ctx)
	defer cancelCommands()
	start := time.Now()
	end := start.Add(duration)
	_ = baselinePhase("measuring")
	results := make([]lifecycleRideResult, cfg.Rides)
	for i := range results {
		results[i].Index = i
		results[i].Error = "not scheduled"
	}
	jobs := make(chan int, workers*2)
	var commandWG sync.WaitGroup
	var outstanding, completed atomic.Int64
	var snapshotsMu sync.Mutex
	var snapshots []map[string]any
	observeCtx, stopObserve := context.WithCancel(ctx)
	var observeWG sync.WaitGroup
	observeWG.Add(1)
	go func() {
		defer observeWG.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case at := <-ticker.C:
				stages := [4]int{}
				connected := 0
				for _, c := range clients {
					stages[c.stage.Load()]++
					if c.active.Load() {
						connected++
					}
				}
				snapshotsMu.Lock()
				snapshots = append(snapshots, map[string]any{"utc": at.UTC(), "available_intent": stages[0], "assigned": stages[1], "arrived": stages[2], "started": stages[3], "busy": stages[1] + stages[2] + stages[3], "websockets": connected, "completed": completed.Load(), "outstanding": outstanding.Load(), "queue": len(jobs)})
				snapshotsMu.Unlock()
			case <-observeCtx.Done():
				return
			}
		}
	}()
	defer func() { stopObserve(); observeWG.Wait() }()
	runOne := func(i int) (r lifecycleRideResult) {
		r.Index = i
		outstanding.Add(1)
		defer outstanding.Add(-1)
		commandCtx, done := context.WithTimeout(commandRoot, 150*time.Second+acceptDelay+pickup+trip+post+gpsInterval)
		defer done()
		began := time.Now()
		scheduled := start.Add(time.Duration(i) * time.Minute / time.Duration(cfg.RideRateMin))
		r.ScheduleSlipMS = float64(began.Sub(scheduled)) / float64(time.Millisecond)
		commandAPI := api2
		if balanced {
			commandAPI = capacityEndpoint(apis, i+1, true)
		}
		market := i % cfg.Markets
		lat, lng := locations[market][0], locations[market][1]
		if distributed {
			target := marketClients[market][(i/cfg.Markets)%len(marketClients[market])]
			lat, lng = target.lat, target.lng
		}
		status, body := baselineMeasuredPost(commandCtx, obs, "ride_creation", capacityEndpoint(apis, i, balanced)+"/rides", map[string]any{"rider_id": baselineID(cfg.Seed, "rider", i), "pickup_latitude": lat, "pickup_longitude": lng, "destination_latitude": lat + .01, "destination_longitude": lng + .01}, "", scheduled)
		var created struct {
			RideID string `json:"ride_id"`
		}
		if status != http.StatusCreated || json.Unmarshal(body, &created) != nil || created.RideID == "" {
			r.Error = fmt.Sprintf("creation status %d", status)
			return
		}
		r.RideID = created.RideID
		ch, err := correlation.register(r.RideID)
		if err != nil {
			r.Error = err.Error()
			return
		}
		var offer baselineOffer
		select {
		case offer = <-ch:
		case <-commandCtx.Done():
			readCtx, done := context.WithTimeout(ctx, 2*time.Second)
			var state string
			err := db.QueryRowContext(readCtx, `SELECT status FROM rides WHERE id=$1`, r.RideID).Scan(&state)
			done()
			if err == nil && state == "MATCHING_FAILED" {
				r.Outcome = "matching_failed"
				if kind != "exhaustion" {
					r.Error = "unexpected_matching_failed_business_outcome"
				}
			} else {
				r.Outcome = "unverified_or_censored"
				r.Error = "no offer before command deadline"
			}
			return
		}
		if !offer.ackSent {
			r.Error = "socket ACK write failed"
			return
		}
		r.OfferMS = float64(offer.receivedAt.Sub(began)) / float64(time.Millisecond)
		r.ACKMS = float64(offer.ackAt.Sub(offer.receivedAt)) / float64(time.Millisecond)
		r.DriverID = offer.driverID.String()
		c := byID[offer.driverID]
		if !waitScheduled(commandCtx, time.Now().Add(acceptDelay)) {
			r.Error = "acceptance delay cancelled"
			return
		}
		token := stage84ScopedToken(c.id, secret, "rideforge-driver-lifecycle")
		acceptedAt := time.Now()
		status, _ = baselineMeasuredPost(commandCtx, obs, "acceptance", api1+"/driver/rides/accept", map[string]any{"ride_id": r.RideID}, token, time.Time{})
		if status != 202 {
			r.Error = fmt.Sprintf("acceptance status %d", status)
			return
		}
		err = stage84Eventually(commandCtx, func() (bool, error) {
			var driverID, state string
			err := db.QueryRowContext(commandCtx, `SELECT COALESCE(driver_id::text,''),status FROM rides WHERE id=$1`, r.RideID).Scan(&driverID, &state)
			return driverID == r.DriverID && state == "ACCEPTED", err
		})
		if err != nil {
			r.Error = "assignment not observed"
			return
		}
		r.Assigned = true
		r.AssignmentObservationMS = float64(time.Since(acceptedAt)) / float64(time.Millisecond)
		r.RequestToAssignmentMS = float64(time.Since(began)) / float64(time.Millisecond)
		c.gpsMu.Lock()
		c.currentRide = r.RideID
		c.busy.Store(true)
		c.stage.Store(1)
		c.gpsMu.Unlock()
		if !waitScheduled(commandCtx, time.Now().Add(pickup)) {
			r.Error = "pickup simulation cancelled"
			return
		}
		advance := func(operation string) bool {
			status, _ := baselineMeasuredPost(commandCtx, obs, operation, commandAPI+"/driver/rides/"+operation, map[string]any{"ride_id": r.RideID}, stage84ScopedToken(c.id, secret, "rideforge-driver-lifecycle"), time.Time{})
			if status != 200 {
				r.Error = fmt.Sprintf("%s status %d", operation, status)
				return false
			}
			return true
		}
		if !advance("arrive") {
			return
		}
		r.Arrived = true
		c.stage.Store(2)
		if !advance("start") {
			return
		}
		r.Started = true
		c.stage.Store(3)
		if !waitScheduled(commandCtx, time.Now().Add(trip)) {
			r.Error = "trip simulation cancelled"
			return
		}
		// Drain this driver's current packet before committing completion. No
		// ONLINE packet can cross the configured post-completion pause.
		c.gpsMu.Lock()
		if !advance("complete") {
			c.gpsMu.Unlock()
			return
		}
		completedAt := time.Now()
		if c.currentRide == r.RideID {
			c.currentRide = ""
			c.availableAfter.Store(completedAt.Add(post).UnixNano())
			c.busy.Store(false)
			c.stage.Store(0)
		}
		c.gpsMu.Unlock()
		// Readback verifies durable completion, uniqueness and regional eligibility,
		// not merely an HTTP200 or a Redis-derived transition.
		var terminal string
		var active, unauthorized int
		if err := db.QueryRowContext(commandCtx, `SELECT status FROM rides WHERE id=$1`, r.RideID).Scan(&terminal); err != nil || terminal != "COMPLETED" {
			r.Error = "completion not authoritative"
			return
		}
		r.Completed = true
		completed.Add(1)
		if err := db.QueryRowContext(commandCtx, `SELECT count(*) FROM rides WHERE driver_id=$1 AND status IN ('ACCEPTED','ARRIVED','STARTED')`, c.id).Scan(&active); err != nil || active > 1 {
			r.Error = "active assignment remained after completion"
			return
		}
		if err := db.QueryRowContext(commandCtx, `SELECT count(*) FROM ride_driver_offers o JOIN rides r ON r.id=o.ride_id WHERE r.id=$1 AND NOT EXISTS (SELECT 1 FROM driver_region_authorizations a WHERE a.driver_id=o.driver_id AND a.administrative_region_id=r.pickup_administrative_region_id AND a.active)`, r.RideID).Scan(&unauthorized); err != nil || unauthorized != 0 {
			r.Error = "unauthorized offer"
			return
		}
		if err := stage84Eventually(commandCtx, func() (bool, error) {
			member, err := rdb.SIsMember(commandCtx, "drivers:online", c.id.String()).Result()
			if c.busy.Load() {
				r.EligibilityCensored = true
				return true, err
			}
			if member {
				r.EligibilityObserved = true
			}
			return member, err
		}); err != nil {
			r.Error = "eligibility not restored by fresh GPS"
			return
		}
		r.EligibleMS = float64(time.Since(completedAt)) / float64(time.Millisecond)

		return
	}
	for i := 0; i < workers; i++ {
		commandWG.Add(1)
		go func() {
			defer commandWG.Done()
			for i := range jobs {
				if scheduleCtx.Err() != nil {
					results[i].Error = "generator stopped before request"
					continue
				}
				results[i] = runOne(i)
			}
		}()
	}
	missed, scheduledCount := 0, 0
	for i := 0; i < cfg.Rides; i++ {
		if !waitScheduled(scheduleCtx, start.Add(time.Duration(i)*time.Minute/time.Duration(cfg.RideRateMin))) {
			break
		}
		select {
		case jobs <- i:
			scheduledCount++
		default:
			missed++
			results[i].Error = "generator command queue full"
		}
	}
	interrupted := !waitScheduled(scheduleCtx, end)
	if interrupted {
		end = time.Now()
	}
	_ = baselinePhase("draining")
	drainStart := time.Now()
	close(jobs)
	drained := make(chan struct{})
	go func() { commandWG.Wait(); close(drained) }()
	if interrupted {
		select {
		case <-drained:
		case <-time.After(30 * time.Second):
			cancelCommands()
			<-drained
		}
	} else {
		<-drained
	}
	stopGPS()
	gpsWG.Wait()
	stopObserve()
	observeWG.Wait()
	stopCorrelation()
	correlationWG.Wait()
	observations, drops := obs.snapshot()
	cohort := make([]baselineObservation, 0, len(observations))
	for _, o := range observations {
		if !o.StartedAt.Before(start) && o.StartedAt.Before(end) {
			cohort = append(cohort, o)
		}
	}
	created, requestAttempts := 0, 0
	for _, r := range results {
		if r.RideID != "" {
			created++
		}
	}
	for _, o := range observations {
		if o.Kind == "ride_creation" {
			requestAttempts++
		}
	}
	used := map[string]int{}
	assigned, arrivals, starts, doneCount := 0, 0, 0, 0
	var failures []string
	for _, r := range results {
		if r.Assigned {
			assigned++
			if r.RequestToAssignmentMS <= r.OfferMS {
				failures = append(failures, "invalid correlated request-to-assignment observation")
			}
		}
		if r.Arrived {
			arrivals++
		}
		if r.Started {
			starts++
		}
		if r.Completed {
			doneCount++
			used[r.DriverID]++
		}
		if r.Error != "" {
			failures = append(failures, r.Error)
		}
	}
	reused, maxRides := 0, 0
	for _, n := range used {
		if n > 1 {
			reused++
		}
		maxRides = max(maxRides, n)
	}
	result := map[string]any{"measurement_version": 4, "balanced_ingress": balanced, "distributed_fixture": distributed, "moving_gps": moving, "interrupted": interrupted, "planned_measured_seconds": duration.Seconds(), "source_revision": os.Getenv("STAGE85B_SOURCE_REVISION"), "kind": kind, "config": cfg, "accept_delay": acceptDelay.String(), "pickup_time": pickup.String(), "trip_time": trip.String(), "post_time": post.String(), "expected_occupied_drivers": occupied, "eligible_by_market": eligibleByMarket, "assumed_acceptance_rate": 1.0, "simulated_gps_suppressions_total": gpsSuppressed.Load(), "setup_ms": setupMS, "setup_workers": baselineEnvInt(t, "STAGE853_SETUP_WORKERS", 8, 1, 32), "setup_failures": 0, "command_workers": workers, "gps_workers": gpsWorkers, "gps_burst": burst, "measured_start_utc": start.UTC(), "measured_end_utc": end.UTC(), "drain_ms": float64(time.Since(drainStart)) / float64(time.Millisecond), "planned_requests": cfg.Rides, "scheduled_requests": scheduledCount, "requested": requestAttempts, "created": created, "uncorrelated_offer_drops": correlation.dropped, "pending_uncorrelated_offers": len(correlation.pending), "assigned": assigned, "arrivals": arrivals, "starts": starts, "completed": doneCount, "unique_drivers_used": len(used), "reused_drivers": reused, "max_rides_per_driver": maxRides, "completions_by_driver": used, "missed_ride_schedules": missed, "missed_gps_schedules": gpsMissed.Load(), "gps_slot_wait": slotWait.String(), "gps_slot_waits": gpsSlotWaits.Load(), "gps_slot_misses": gpsSlotMissed.Load(), "gps_overdue_misses": gpsOverdueMissed.Load(), "request_observations": cohort, "all_request_observations": observations, "observation_drops": drops, "driver_snapshots": snapshots, "rides": results, "failures": failures, "metrics_before": before, "metrics_after": baselineScrape(ctx, endpoints), "generator_after": baselineRuntime()}
	b, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("STAGE85B_RESULT_FILE"); path != "" {
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	} else {
		t.Fatal("result path required")
	}
	if interrupted || len(failures) > 0 || missed > 0 || gpsMissed.Load() > 0 || drops > 0 {
		t.Fatalf("readiness generation/outcomes incomplete: failures=%d missed rides=%d GPS=%d drops=%d", len(failures), missed, gpsMissed.Load(), drops)
	}
}
