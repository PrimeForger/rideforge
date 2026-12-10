//go:build integration

package main

import (
	"context"
	"math"
	"testing"
	"time"
)

func TestCapacityGPSSlotBackpressure(t *testing.T) {
	slots := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ok, _ := capacityAcquireGPSSlot(ctx, slots, time.Now().Add(time.Second), time.Second); ok || len(slots) != 0 {
		t.Fatal("cancelled caller acquired a slot")
	}
	slots <- struct{}{}
	if ok, _ := capacityAcquireGPSSlot(context.Background(), slots, time.Now().Add(-time.Second), time.Second); ok || len(slots) != 1 {
		t.Fatal("expired caller changed another request's slot")
	}
	if ok, _ := capacityAcquireGPSSlot(context.Background(), slots, time.Now().Add(time.Second), 0); ok {
		t.Fatal("reference nonblocking limit changed")
	}
	if ok, waited := capacityAcquireGPSSlot(context.Background(), slots, time.Now().Add(time.Second), time.Millisecond); ok || !waited || len(slots) != 1 {
		t.Fatal("bounded wait did not expire safely")
	}
	ready := make(chan struct{})
	result := make(chan bool, 1)
	go func() {
		close(ready)
		ok, _ := capacityAcquireGPSSlot(context.Background(), slots, time.Now().Add(time.Second), time.Second)
		result <- ok
	}()
	<-ready
	<-slots
	select {
	case ok := <-result:
		if !ok || len(slots) != 1 {
			t.Fatal("released slot not reacquired")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiting request did not finish")
	}
	<-slots
}

func TestCapacityReplicaEndpoints(t *testing.T) {
	got := capacityAPIEndpoints("one", "two", "three", "four")
	if len(got) != 4 {
		t.Fatal("four API endpoints missing")
	}
	one := capacityAPIEndpoints("one", "one", "", "")
	if len(one) != 1 || one[0] != "one" {
		t.Fatal("duplicate physical API counted twice")
	}
	for i, want := range []string{"one", "two", "three", "four", "one"} {
		if got := capacityEndpoint(got, i, true); got != want {
			t.Fatalf("API %d = %s", i, got)
		}
	}
}

func TestCapacityFixtureCoordinatesAndRouting(t *testing.T) {
	lat, lng := capacityFixturePoint(12, 22, 9, false)
	if lat != 12 || lng != 22 {
		t.Fatal("reference fixture changed")
	}
	seen := make(map[[2]float64]bool)
	for i := 0; i < 500; i++ {
		lat, lng = capacityFixturePoint(12, 22, i, true)
		if math.Abs(lat-12) > .04 || math.Abs(lng-22) > .04 {
			t.Fatal("fixture escaped synthetic interior")
		}
		point := [2]float64{lat, lng}
		if seen[point] {
			t.Fatalf("duplicate point %d", i)
		}
		seen[point] = true
	}
	if capacityEndpoint([]string{"one", "two"}, 1, false) != "one" || capacityEndpoint([]string{"one", "two"}, 1, true) != "two" || capacityEndpoint([]string{"one", "two"}, 2, true) != "one" {
		t.Fatal("ingress routing")
	}
	if capacityEndpoint([]string{"one", "one"}, 1, true) != "one" {
		t.Fatal("single API routing")
	}
	lat, lng = capacityMotionPoint(12, 22, 5*time.Second, 3, false)
	if lat != 12 || lng != 22 {
		t.Fatal("stationary GPS changed")
	}
	a, b := capacityMotionPoint(12, 22, 5*time.Second, 3, true)
	c, d := capacityMotionPoint(12, 22, 10*time.Second, 3, true)
	if a == c && b == d {
		t.Fatal("motion did not advance")
	}
	if math.Abs(a-12) > .0011 || math.Abs(b-22) > .0011 {
		t.Fatal("motion escaped declared radius")
	}
}
