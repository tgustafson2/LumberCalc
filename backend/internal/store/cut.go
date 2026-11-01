package store

import (
	"lumbercalc/backend/internal/solver"
)

// Cut is one part cut from one board. It is a whole piece, or one segment of a spliced piece.
// For one piece, Segment.Index runs 0 to Segment.Of-1 in span order and the Span values sum to lengthIn.
type Cut struct {
	Piece   string
	Segment Segment
	// Span is the part of lengthIn this cut covers.
	Span solver.Length
	// Joint is the splice waste at the leading end of this cut. It is zero when Segment.Index is 0.
	Joint solver.Length
}

// Segment places a cut in its piece. A piece with no splice is Segment{Index: 0, Of: 1}.
type Segment struct {
	Index int
	Of    int
}
