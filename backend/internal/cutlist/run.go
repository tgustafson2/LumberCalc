package cutlist

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"lumbercalc/backend/internal/solver"
)

// groupBudget is one second. A zero budget returns the first feasible plan.
const groupBudget = time.Second

// More than this many splice segments cannot be covered.
const maxSegments = 64

// Run groups demands by basis, splits spliceable pieces, then calls solver.Solve
// once per group. Basis and continuity are applied here, before Solve.
//
// Each solver demand has quantity 1. Its length is the cut span plus joint.
// MinRemnant is zero. Budget is one second. A zero budget is not used.
// One uncovered group returns ErrInfeasible and the zero Result.
// Cancellation returns ctx.Err() and the zero Result.
func Run(ctx context.Context, job Job) (Result, error) {
	if err := validate(job); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	groups, err := groupDemands(job)
	if err != nil {
		return Result{}, err
	}
	out := Result{Groups: make([]Group, 0, len(groups))}
	for _, g := range groups {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		group, err := solveGroup(ctx, job, g)
		if err != nil {
			return Result{}, err
		}
		sum, ok := addCents(out.Cost, group.Cost)
		if !ok {
			return Result{}, &Error{Field: "costCents", Problem: "overflows"}
		}
		out.Cost = sum
		out.Groups = append(out.Groups, group)
	}
	return out, nil
}

func validate(job Job) error {
	if job.Basis.name != "nominal" && job.Basis.name != "actual" {
		return &Error{Field: "basis", Problem: "is not nominal or actual"}
	}
	ids := make(map[string]struct{}, len(job.Materials))
	for i, m := range job.Materials {
		if m.ID == "" {
			return &Error{Field: fmt.Sprintf("materials[%d].id", i), Problem: "is empty"}
		}
		if _, ok := ids[m.ID]; ok {
			return &Error{Field: fmt.Sprintf("materials[%d].id", i), Problem: "is a duplicate"}
		}
		ids[m.ID] = struct{}{}
	}
	for i, piece := range job.Demands {
		if piece.ID == "" {
			return &Error{Field: fmt.Sprintf("demands[%d].id", i), Problem: "is empty"}
		}
		if _, ok := ids[piece.Material]; !ok {
			return &Error{Field: fmt.Sprintf("demands[%d].material", i), Problem: "is not in materials"}
		}
	}
	for i, offer := range job.Stock {
		if _, ok := ids[offer.Material]; !ok {
			return &Error{Field: fmt.Sprintf("stock[%d].material", i), Problem: "is not in materials"}
		}
	}
	return nil
}

type demandGroup struct {
	section   Section
	pieces    []Piece
	materials []string
}

func groupDemands(job Job) ([]demandGroup, error) {
	byID := make(map[string]Material, len(job.Materials))
	for _, m := range job.Materials {
		byID[m.ID] = m
	}
	index := make(map[Section]int)
	var groups []demandGroup
	for _, piece := range job.Demands {
		m := byID[piece.Material]
		section, err := m.Section(job.Basis, piece.RoughCut)
		if err != nil {
			return nil, err
		}
		n, ok := index[section]
		if !ok {
			n = len(groups)
			index[section] = n
			groups = append(groups, demandGroup{section: section})
		}
		groups[n].pieces = append(groups[n].pieces, piece)
		if !hasID(groups[n].materials, piece.Material) {
			groups[n].materials = append(groups[n].materials, piece.Material)
		}
	}
	slices.SortFunc(groups, func(a, b demandGroup) int {
		if c := a.section.thickness.Cmp(b.section.thickness); c != 0 {
			return c
		}
		return a.section.width.Cmp(b.section.width)
	})
	return groups, nil
}

func hasID(ids []string, id string) bool {
	for _, existing := range ids {
		if existing == id {
			return true
		}
	}
	return false
}

func solveGroup(ctx context.Context, job Job, g demandGroup) (Group, error) {
	lines := chooseOffers(job, g.materials)
	cuts, err := cutsFor(g.pieces, lines)
	if err != nil {
		return Group{}, err
	}
	stock := make([]solver.Stock, len(lines))
	for i, line := range lines {
		stock[i] = solver.Stock{Length: line.Length, Price: line.PriceCents}
	}
	demands := make([]solver.Demand, len(cuts))
	for i, cut := range cuts {
		length, ok := cut.Span.Add(cut.Joint)
		if !ok {
			return Group{}, ErrInfeasible
		}
		demands[i] = solver.Demand{Length: length, Quantity: 1}
	}
	plan, err := solver.Solve(ctx, solver.Request{
		Demands:    demands,
		Stock:      stock,
		Kerf:       job.Kerf,
		MinRemnant: solver.Length{},
		Budget:     groupBudget,
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Group{}, ctxErr
		}
		var infeasible *solver.InfeasibleError
		if errors.As(err, &infeasible) {
			return Group{}, ErrInfeasible
		}
		return Group{}, err
	}
	return groupFromPlan(g.section, lines, cuts, plan)
}

// chooseOffers keeps one offer per length. The cheapest price wins.
// An earlier material in the job breaks a tie. Length order is first sight in Job.Stock.
func chooseOffers(job Job, materials []string) []Offer {
	order := make(map[string]int, len(job.Materials))
	for i, m := range job.Materials {
		if _, seen := order[m.ID]; !seen {
			order[m.ID] = i
		}
	}
	inGroup := make(map[string]struct{}, len(materials))
	for _, id := range materials {
		inGroup[id] = struct{}{}
	}
	type pick struct {
		material string
		price    solver.Cents
		order    int
	}
	chosen := make(map[solver.Length]pick)
	var lengths []solver.Length
	for _, offer := range job.Stock {
		if _, ok := inGroup[offer.Material]; !ok {
			continue
		}
		next := pick{material: offer.Material, price: offer.PriceCents, order: order[offer.Material]}
		prev, seen := chosen[offer.Length]
		if seen {
			cheaper := next.price < prev.price
			earlier := next.price == prev.price && next.order < prev.order
			if !cheaper && !earlier {
				continue
			}
		} else {
			lengths = append(lengths, offer.Length)
		}
		chosen[offer.Length] = next
	}
	out := make([]Offer, len(lengths))
	for i, length := range lengths {
		p := chosen[length]
		out[i] = Offer{Material: p.material, Length: length, PriceCents: p.price}
	}
	return out
}

func cutsFor(pieces []Piece, lines []Offer) ([]Cut, error) {
	var longest solver.Length
	for _, line := range lines {
		if line.Length.Cmp(longest) > 0 {
			longest = line.Length
		}
	}
	out := make([]Cut, 0, len(pieces))
	for _, piece := range pieces {
		cuts, err := splitPiece(piece, longest)
		if err != nil {
			return nil, err
		}
		out = append(out, cuts...)
	}
	return out, nil
}

// splitPiece keeps a continuous piece as one cut, including when SpliceWaste is set.
// A spliceable piece that fits longest stays one cut. A longer one becomes the fewest
// segments that fit. The segment after each splice carries the whole waste as Joint.
func splitPiece(piece Piece, longest solver.Length) ([]Cut, error) {
	if piece.Continuous || piece.Length.Cmp(longest) <= 0 {
		return []Cut{{
			Demand: piece.ID,
			Index:  0,
			Of:     1,
			Span:   piece.Length,
		}}, nil
	}
	waste := piece.SpliceWaste
	reach, ok := longest.Sub(waste)
	if !ok || reach.IsZero() {
		return nil, ErrInfeasible
	}
	beyond, ok := piece.Length.Sub(longest)
	if !ok {
		return nil, ErrInfeasible
	}
	n := 1 + beyond.CeilDiv(reach)
	if n > maxSegments {
		return nil, ErrInfeasible
	}
	joints, ok := waste.Times(n - 1)
	if !ok {
		return nil, ErrInfeasible
	}
	total, ok := piece.Length.Add(joints)
	if !ok {
		return nil, ErrInfeasible
	}
	parts := total.Split(int(n))
	out := make([]Cut, len(parts))
	for i, length := range parts {
		var joint solver.Length
		if i > 0 {
			joint = waste
		}
		span, ok := length.Sub(joint)
		if !ok {
			return nil, ErrInfeasible
		}
		out[i] = Cut{
			Demand: piece.ID,
			Index:  i,
			Of:     len(parts),
			Span:   span,
			Joint:  joint,
		}
	}
	return out, nil
}

func groupFromPlan(section Section, lines []Offer, cuts []Cut, plan solver.Plan) (Group, error) {
	purchases, err := purchasesFrom(lines, plan)
	if err != nil {
		return Group{}, err
	}
	boards, err := boardsFrom(lines, cuts, plan)
	if err != nil {
		return Group{}, err
	}
	var cost solver.Cents
	for _, p := range purchases {
		next, ok := addCents(cost, p.LineCents)
		if !ok {
			return Group{}, &Error{Field: "costCents", Problem: "overflows"}
		}
		cost = next
	}
	return Group{
		Section:   section,
		status:    plan.Status(),
		Cost:      cost,
		Waste:     plan.Waste(),
		Purchases: purchases,
		Boards:    boards,
	}, nil
}

func purchasesFrom(lines []Offer, plan solver.Plan) ([]Purchase, error) {
	raw := plan.Purchases()
	out := make([]Purchase, 0, len(raw))
	for _, p := range raw {
		if p.Stock < 0 || p.Stock >= len(lines) {
			return nil, fmt.Errorf("board stock %d", p.Stock)
		}
		line := lines[p.Stock]
		cents, ok := mulCents(line.PriceCents, p.Count)
		if !ok {
			return nil, &Error{Field: "costCents", Problem: "overflows"}
		}
		out = append(out, Purchase{
			Material:  line.Material,
			Length:    line.Length,
			Count:     p.Count,
			UnitCents: line.PriceCents,
			LineCents: cents,
		})
	}
	return out, nil
}

func boardsFrom(lines []Offer, cuts []Cut, plan solver.Plan) ([]Board, error) {
	raw := plan.Boards()
	boards := make([]Board, 0, len(raw))
	for _, b := range raw {
		if b.Stock < 0 || b.Stock >= len(lines) {
			return nil, fmt.Errorf("board stock %d", b.Stock)
		}
		if b.Count < 0 {
			return nil, &Error{Field: "count", Problem: "is negative"}
		}
		line := lines[b.Stock]
		mapped := make([]Cut, len(b.Cuts))
		for i, demand := range b.Cuts {
			if demand < 0 || demand >= len(cuts) {
				return nil, fmt.Errorf("board demand %d", demand)
			}
			mapped[i] = cuts[demand]
		}
		boards = append(boards, Board{
			Material: line.Material,
			Length:   line.Length,
			Count:    b.Count,
			Cuts:     mapped,
			Leftover: b.Leftover,
		})
	}
	return boards, nil
}

func addCents(a, b solver.Cents) (solver.Cents, bool) {
	if b < 0 || (b > 0 && a > math.MaxInt64-b) {
		return 0, false
	}
	return a + b, true
}

func mulCents(unit solver.Cents, count int) (solver.Cents, bool) {
	if unit < 0 || count < 0 {
		return 0, false
	}
	if unit == 0 || count == 0 {
		return 0, true
	}
	if int64(count) > int64(math.MaxInt64)/int64(unit) {
		return 0, false
	}
	return solver.Cents(int64(unit) * int64(count)), true
}
