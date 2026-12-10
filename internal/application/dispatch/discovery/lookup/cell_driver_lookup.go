package lookup

import "context"

// CellMembers returns at most limit raw members, including stale/invalid IDs.
// It performs one bounded sample, not a scan-until-eligible loop.
type CellDriverLookup interface {
	CellMembers(context.Context, string, int) ([]string, error)
}
