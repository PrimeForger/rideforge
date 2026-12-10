package search

import (
	"testing"

	"github.com/google/uuid"
)

func TestWorkAccountsRejectedMalformedAndRepeatedTransfers(t *testing.T) {
	w := NewWork(Limits{MaxRaw: 2})
	id := uuid.NewString()
	if ids := w.Inspect([]string{id, "bad"}); len(ids) != 1 {
		t.Fatal(ids)
	}
	if ids := w.Inspect([]string{id, "bad", uuid.NewString()}); len(ids) != 0 {
		t.Fatal(ids)
	}
	if w.Stats.Inspected != 2 || w.Stats.Transferred != 5 || w.Stats.Duplicates != 2 || len(w.Seen) != 2 {
		t.Fatalf("work %+v", w.Stats)
	}
}
