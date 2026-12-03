package location

import (
	"context"
	"math"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/google/uuid"
)

func TestDriverLocationService_RejectsInvalidCoordinates(t *testing.T) {
	service := &DriverLocationService{}
	tests := []struct {
		name string
		lat  float64
		lng  float64
	}{
		{name: "null island", lat: 0, lng: 0},
		{name: "NaN latitude", lat: math.NaN(), lng: 1},
		{name: "infinite longitude", lat: 1, lng: math.Inf(1)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := service.ProcessLocation(context.Background(), "test", uuid.Nil, redis.DriverSession{}, tt.lat, tt.lng, 1, 0, 0, 1); err != ErrInvalidCoordinates {
				t.Errorf("ProcessLocation() error = %v, want %v", err, ErrInvalidCoordinates)
			}
		})
	}
}
