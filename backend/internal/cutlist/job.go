// Package cutlist is the fixture and store entry for one cut list.
//
// Call sites, in order.
//
//	stdout, stderr, code := cutlist.Execute(ctx, body)
//	os.Stderr.Write(stderr)
//	os.Stdout.Write(stdout)
//	os.Exit(code)
//
//	job, err := cutlistJob(in)
//	result, err := cutlist.Run(ctx, job)
//	return solutionFrom(result)
//
//	err := cutlist.Check(filepath.Join("..", "..", "testdata", "optimize"))
//
// Basis and continuity are applied in Run, before solver.Solve.
// solver.Request stays demands, stock, kerf, minimum remnant, and budget.
package cutlist

import (
	"errors"

	"lumbercalc/backend/internal/solver"
)

// ErrInfeasible means a piece cannot be covered by its group's stock.
// The zero Result accompanies this error. There is no partial buy list.
// A demand longer than every stock length and a spliceable span that
// stock cannot cover are both ErrInfeasible.
var ErrInfeasible = errors.New("infeasible")

// Error is a job the validator rejected.
type Error struct {
	Field   string
	Problem string
}

func (e *Error) Error() string {
	return e.Field + " " + e.Problem
}

// Basis is nominal or actual. The zero value is invalid.
// ParseBasis is the only constructor, and the only list of the two words.
type Basis struct{ name string }

// ParseBasis accepts "nominal" or "actual".
func ParseBasis(raw string) (Basis, error) {
	switch raw {
	case "nominal", "actual":
		return Basis{name: raw}, nil
	default:
		return Basis{}, &Error{Field: "basis", Problem: "is not nominal or actual"}
	}
}

func (b Basis) String() string { return b.name }

// Size is one cross-section. Equal lengths are one size, so 1.5 and 1.50 match.
type Size struct {
	Thickness solver.Length
	Width     solver.Length
}

// Material is one catalog entry. An offer names Material.ID and carries no section.
// Nominal, dressed, and rough sizes stay on the material.
// A dressed 2x4 is 1.5 by 3.5. A rough 2x4 is 1.75 by 3.5.
type Material struct {
	ID      string
	Nominal Size
	Dressed Size
	Rough   Size
}

// Section is the cross-section Run assigns to a piece of this material.
// Store uses it to find an unpriced group before the search.
// Nominal sizes ignore RoughCut. Actual sizes use the rough pair when RoughCut is set.
func (m Material) Section(basis Basis, roughCut bool) (Section, error) {
	switch basis.name {
	case "nominal":
		return Section{thickness: m.Nominal.Thickness, width: m.Nominal.Width}, nil
	case "actual":
		size := m.Dressed
		if roughCut {
			size = m.Rough
		}
		return Section{thickness: size.Thickness, width: size.Width}, nil
	default:
		return Section{}, &Error{Field: "basis", Problem: "is not nominal or actual"}
	}
}

// Piece is one fixture demand. It is not a solver.Demand.
// Continuous true stays one cut of Length, even when Length exceeds every stock length.
// Continuous false may become several cuts. SpliceWaste is then the joint on every
// segment after the first.
type Piece struct {
	ID          string
	Material    string
	Length      solver.Length
	RoughCut    bool
	Continuous  bool
	SpliceWaste solver.Length
}

// Offer is one priced stock length for one material.
// Slice order is purchase order for a length that appears once.
// Two materials in one group can offer the same length. The cheaper price wins.
// An earlier Material in Job.Materials breaks a tie.
type Offer struct {
	Material   string
	Length     solver.Length
	PriceCents solver.Cents
}

// Job is one pure cut-list problem. Run validates it.
// Materials is tie-break order. Demands is piece order inside a section.
// Kerf is the saw gap. Minimum remnant and budget are not fields.
type Job struct {
	Basis     Basis
	Kerf      solver.Length
	Materials []Material
	Demands   []Piece
	Stock     []Offer
}

// Section is the group key Run derived.
// Callers read Thickness and Width. They do not parse String to rebuild a key.
type Section struct {
	thickness solver.Length
	width     solver.Length
}

// String is the stdout token, thickness then "x" then width, each through Length.String.
func (s Section) String() string { return s.thickness.String() + "x" + s.width.String() }

// Thickness is the section thickness in inches.
func (s Section) Thickness() solver.Length { return s.thickness }

// Width is the section width in inches.
func (s Section) Width() solver.Length { return s.width }

// Result is the buy list and the cuts. Groups are in section order.
// Cost is the sum of the group costs. ErrInfeasible does not return a Result.
type Result struct {
	Groups []Group
	Cost   solver.Cents
}

// Group is one Solve call. Purchases follow offer order.
// Status is unexported so the words "exact" and "feasible" have one writer.
type Group struct {
	Section   Section
	status    solver.Status
	Cost      solver.Cents
	Waste     solver.Length
	Purchases []Purchase
	Boards    []Board
}

// Status returns "exact" when the group search finished.
// It returns "feasible" when the one-second budget stopped the search first.
// Any other status, including the zero Group, returns an empty string.
func (g Group) Status() string {
	switch g.status {
	case solver.Exact:
		return "exact"
	case solver.Feasible:
		return "feasible"
	default:
		return ""
	}
}

// Purchase is count boards of one material and length.
type Purchase struct {
	Material  string
	Length    solver.Length
	Count     int
	UnitCents solver.Cents
	LineCents solver.Cents
}

// Board is count identical boards. Cuts are in saw order.
type Board struct {
	Material string
	Length   solver.Length
	Count    int
	Cuts     []Cut
	Leftover solver.Leftover
}

// Cut is one part on a board. Demand is the piece id.
// Index and Of place the segment. A piece with no splice is 0 of 1.
// Span plus Joint is the solver demand length. Span alone is not, when Joint is set.
type Cut struct {
	Demand string
	Index  int
	Of     int
	Span   solver.Length
	Joint  solver.Length
}
