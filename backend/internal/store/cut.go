package store

import (
	"strconv"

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

// Length is the length the solver cuts. A spliced segment fits the longest stock.
// A continuous cut can be longer than every stock length.
func (c Cut) Length() solver.Length {
	length, ok := c.Span.Add(c.Joint)
	if !ok {
		panic("store: a cut is longer than a Length can hold")
	}
	return length
}

// UncoveredSpanError is a spliceable lengthIn that no splice plan covers with the stock.
// This occurs when there is no stock, when the splice waste is not shorter than the longest stock,
// when the span needs more than maxSegments segments, or when the spliced length overflows a Length.
type UncoveredSpanError struct {
	Pointer string
}

func (e *UncoveredSpanError) Error() string {
	return e.Pointer + " cannot be covered by spliced stock"
}

// run is the length axis of one piece. lengthIn measures local x, before rotationDeg.
type run struct {
	index int
	piece string
	span  solver.Length
	// splice is nil when continuity.x is true.
	splice *splice
}

// splice is how a spliceable run may be joined. A spliceable piece with no splice joint has zero waste.
type splice struct {
	waste solver.Length
}

const maxSegments = 64

// cuts returns the cuts for pieces, in pieces order and then span order, against the lengths in stock.
// The same document, pieces, and stock lengths give the same cuts. Stock prices do not change the result.
func (d Document) cuts(pieces []int, stock []solver.Stock) ([]Cut, error) {
	joints := d.spliceJoints()
	var longest solver.Length
	for _, s := range stock {
		if s.Length.Cmp(longest) > 0 {
			longest = s.Length
		}
	}
	out := make([]Cut, 0, len(pieces))
	for _, index := range pieces {
		r, err := d.run(index, joints)
		if err != nil {
			return nil, err
		}
		cuts, err := r.cut(longest)
		if err != nil {
			return nil, err
		}
		out = append(out, cuts...)
	}
	return out, nil
}

// spliceJoints maps a piece id to the index of its splice joint.
func (d Document) spliceJoints() map[string]int {
	joints := make(map[string]int)
	for i, c := range d.connections {
		if c.pieceA == c.pieceB {
			joints[c.pieceA] = i
		}
	}
	return joints
}

// run reads the length axis of piece index. A lengthIn or a splice joint wasteIn that is not a
// length in whole microinches is a *DocumentError with its pointer.
func (d Document) run(index int, joints map[string]int) (run, error) {
	p := d.pieces[index]
	span, err := solver.ParseLength(string(p.lengthIn))
	if err != nil {
		return run{}, &DocumentError{
			Pointer: "/pieces/" + strconv.Itoa(index) + "/lengthIn",
			Problem: "is not a length in whole microinches",
		}
	}
	r := run{index: index, piece: p.id, span: span}
	if p.continuity.x {
		return r, nil
	}
	r.splice = &splice{}
	if j, ok := joints[p.id]; ok {
		r.splice.waste, err = solver.ParseLength(string(d.connections[j].waste))
		if err != nil {
			return run{}, &DocumentError{
				Pointer: "/connections/" + strconv.Itoa(j) + "/wasteIn",
				Problem: "is not a length in whole microinches",
			}
		}
	}
	return r, nil
}

// cut splits the run into the fewest segments that each fit longest and balances their lengths.
// The segment after each splice carries the whole splice waste as Joint.
// The run stays one cut when it is continuous or fits longest.
func (r run) cut(longest solver.Length) ([]Cut, error) {
	if r.splice == nil || r.span.Cmp(longest) <= 0 {
		return []Cut{{Piece: r.piece, Segment: Segment{Index: 0, Of: 1}, Span: r.span}}, nil
	}
	uncovered := &UncoveredSpanError{Pointer: "/pieces/" + strconv.Itoa(r.index) + "/lengthIn"}
	waste := r.splice.waste
	reach, ok := longest.Sub(waste)
	if !ok || reach.IsZero() {
		return nil, uncovered
	}
	beyond, _ := r.span.Sub(longest)
	n := 1 + beyond.CeilDiv(reach)
	if n > maxSegments {
		return nil, uncovered
	}
	joints, ok := waste.Times(n - 1)
	if !ok {
		return nil, uncovered
	}
	total, ok := r.span.Add(joints)
	if !ok {
		return nil, uncovered
	}
	parts := total.Split(int(n))
	out := make([]Cut, len(parts))
	for i, length := range parts {
		var joint solver.Length
		if i > 0 {
			joint = waste
		}
		span, _ := length.Sub(joint)
		out[i] = Cut{Piece: r.piece, Segment: Segment{Index: i, Of: len(parts)}, Span: span, Joint: joint}
	}
	return out, nil
}
