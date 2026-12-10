package strategy

import (
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
)

// Reproduces why a ring budget cannot promise the advertised physical radius.
// The corrected combined strategy must supply bounded GEO coverage instead.
func TestH3TwoRingsDoNotCoverNominalFiveKilometers(t *testing.T) {
	h := geo.NewH3Service(8, 1)
	missed := 0
	for _, lat := range []float64{17.25, -17.25, 60} {
		center, err := h.CenterCell(lat, 21.25)
		if err != nil {
			t.Fatal(err)
		}
		farther, err := h.CenterCell(lat+0.0117, 21.25) // about 1.3 km north
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for ring := 0; ring <= 1; ring++ {
			cells, err := h.CellsInRing(center, ring)
			if err != nil {
				t.Fatal(err)
			}
			for _, cell := range cells {
				if cell == farther {
					found = true
				}
			}
		}
		if !found {
			missed++
		}
	}
	if missed == 0 {
		t.Fatal("fixture no longer reproduces incomplete ring coverage")
	}
	t.Logf("inside-radius points outside the two examined rings: %d/3", missed)
}
