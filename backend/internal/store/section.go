package store

import (
	"math"

	"lumbercalc/backend/internal/solver"
)

// SectionKey compares as numbers, so the tokens 1.5 and 1.50 are one key.
type SectionKey struct {
	thickness solver.Length
	width     solver.Length
}

func (k SectionKey) String() string {
	return k.thickness.String() + "x" + k.width.String()
}

func lineCents(unit int32, count int) (int32, bool) {
	if unit < 0 || count < 0 {
		return 0, false
	}
	if unit == 0 || count == 0 {
		return 0, true
	}
	if int64(count) > int64(math.MaxInt32)/int64(unit) {
		return 0, false
	}
	return int32(int64(unit) * int64(count)), true
}
