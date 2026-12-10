package events

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAvailabilityIntentDoesNotInventCoordinates(t *testing.T) {
	e := DriverOnlineEvent{DriverID: uuid.New()}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"lat"`) || strings.Contains(string(b), `"lng"`) {
		t.Fatal("completion availability invented coordinates")
	}
	zero := 0.0
	e.Lat = &zero
	e.Lng = &zero
	b, err = json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"lat":0`) || !strings.Contains(string(b), `"lng":0`) {
		t.Fatal("explicit zero coordinates were lost")
	}
}
