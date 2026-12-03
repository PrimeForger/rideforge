package location

import "errors"

var (
	ErrInvalidCoordinates = errors.New("invalid coordinates")
	ErrBadAccuracy        = errors.New("bad accuracy")
	ErrInvalidSequence    = errors.New("invalid sequence")
	ErrStaleSequence      = errors.New("stale sequence")
	ErrDuplicateSequence  = errors.New("duplicate sequence")
	ErrObsoleteSession    = errors.New("obsolete location session")
	ErrIneligibleDriver   = errors.New("driver is not eligible for location indexing")
	ErrInvalidMotion      = errors.New("invalid location motion metadata")
)
