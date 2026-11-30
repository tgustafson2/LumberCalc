package cutlist

import (
	"math"

	"lumbercalc/backend/internal/solver"
)

// BoardsInSection counts stock boards that fill part.
// splitThickness false requires one board through the thickness.
// splitWidth false requires one board across the width.
// The stock cross-section may be turned 90 degrees.
// Zero means the part cannot be made from that stock.
func BoardsInSection(part, stock Size, splitThickness, splitWidth bool) int {
	if n, ok := tile(part.Thickness, part.Width, stock.Thickness, stock.Width, splitThickness, splitWidth); ok {
		return n
	}
	if n, ok := tile(part.Thickness, part.Width, stock.Width, stock.Thickness, splitThickness, splitWidth); ok {
		return n
	}
	return 0
}

func tile(partT, partW, stockT, stockW solver.Length, splitThickness, splitWidth bool) (int, bool) {
	through, okT := copies(partT, stockT, splitThickness)
	across, okW := copies(partW, stockW, splitWidth)
	if !okT || !okW {
		return 0, false
	}
	if across > 0 && through > math.MaxInt/across {
		return 0, false
	}
	return through * across, true
}

func copies(part, stock solver.Length, canSplit bool) (int, bool) {
	if stock.IsZero() || part.IsZero() {
		return 0, false
	}
	n := part.CeilDiv(stock)
	product, ok := stock.Times(n)
	if !ok || product.Cmp(part) != 0 {
		return 0, false
	}
	if !canSplit && n != 1 {
		return 0, false
	}
	if n > int64(math.MaxInt) {
		return 0, false
	}
	return int(n), true
}
