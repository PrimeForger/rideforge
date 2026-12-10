package search

import "testing"

func TestInitialDensityProbeIsPreservedWhenFirstProfileIsSelected(t *testing.T) {
	b := NewSearchBudget(50, 1)
	b.ConsumeCells(1)
	b.ConfigureLimits(1, 3, 50)
	if b.RemainingCells != 2 {
		t.Fatalf("initial density probe was replenished: %+v", b)
	}
}

func TestConfigureLimitsPreservesConsumedCellsAndRings(t *testing.T) {
	budget := NewSearchBudget(10, 3)
	budget.ConfigureLimits(3, 5, 10)
	budget.ConsumeRing()
	budget.ConsumeCells(3)
	budget.ConfigureLimits(3, 5, 10)
	if budget.RemainingRings != 3 || budget.RemainingCells != 2 {
		t.Fatalf("repeated configuration replenished budget: %+v", budget)
	}
	budget.ConfigureLimits(2, 4, 10)
	if budget.RemainingRings != 2 || budget.RemainingCells != 1 {
		t.Fatalf("changed profile lost consumed work: %+v", budget)
	}
}

func TestConfigureLimitsPreservesConsumedCandidates(t *testing.T) {
	budget := NewSearchBudget(100, 3)
	budget.ConsumeCandidates(50)
	budget.ConfigureLimits(3, 10, 30)
	if budget.CandidateLimit != 30 || budget.RemainingCandidates != 0 {
		t.Fatalf("tighter profile replenished consumed candidates: %+v", budget)
	}
	budget.ConfigureLimits(3, 10, 80)
	if budget.RemainingCandidates != 0 {
		t.Fatalf("later profile replenished candidates: %+v", budget)
	}
}
