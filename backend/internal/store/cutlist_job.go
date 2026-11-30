package store

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"lumbercalc/backend/internal/cutlist"
	"lumbercalc/backend/internal/solver"
)

func cutlistJob(in OptimizeInput) (cutlist.Job, error) {
	basis, err := cutlist.ParseBasis(in.Flags.Basis().String())
	if err != nil {
		return cutlist.Job{}, err
	}
	ids := in.Document.materialIDs()
	materials := make([]cutlist.Material, 0, len(ids))
	known := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		m, ok := in.materials[id]
		if !ok {
			return cutlist.Job{}, fmt.Errorf("%w: %s", ErrMaterialUnusable, id)
		}
		item, err := cutlistMaterial(m)
		if err != nil {
			return cutlist.Job{}, err
		}
		materials = append(materials, item)
		known[item.ID] = struct{}{}
	}
	joints, err := selfJoints(in.Document)
	if err != nil {
		return cutlist.Job{}, err
	}
	byMaterial := make(map[string]cutlist.Material, len(materials))
	for _, item := range materials {
		byMaterial[item.ID] = item
	}
	demands := make([]cutlist.Piece, 0, len(in.Document.pieces))
	for _, p := range in.Document.pieces {
		length, err := solver.ParseLength(string(p.lengthIn))
		if err != nil {
			return cutlist.Job{}, err
		}
		count := 1
		if p.section != nil {
			count, err = boardsForSection(p, byMaterial[p.materialID], basis)
			if err != nil {
				return cutlist.Job{}, err
			}
		}
		one := cutlist.Piece{
			ID:          p.id,
			Material:    p.materialID,
			Length:      length,
			RoughCut:    p.roughCut,
			Continuous:  p.continuity.x,
			SpliceWaste: joints[p.id],
		}
		for range count {
			demands = append(demands, one)
		}
	}
	stock := make([]cutlist.Offer, 0, len(in.prices))
	for _, price := range in.prices {
		id := price.Key.Material.String()
		if _, ok := known[id]; !ok {
			continue
		}
		length, err := solver.ParseLength(price.Key.Length.String())
		if err != nil {
			return cutlist.Job{}, err
		}
		stock = append(stock, cutlist.Offer{
			Material:   id,
			Length:     length,
			PriceCents: solver.Cents(price.Cents.Int32()),
		})
	}
	return cutlist.Job{
		Basis:     basis,
		Kerf:      in.Flags.Kerf(),
		Materials: materials,
		Demands:   demands,
		Stock:     stock,
	}, nil
}

// A section piece becomes one demand per stock board that fills it.
// continuity.y false allows more than one board through the thickness.
// continuity.z false allows more than one board across the width.
func boardsForSection(p piece, material cutlist.Material, basis cutlist.Basis) (int, error) {
	stock, err := material.Section(basis, p.roughCut)
	if err != nil {
		return 0, err
	}
	thickness, err := solver.ParseLength(string(p.section.thickness))
	if err != nil {
		return 0, err
	}
	width, err := solver.ParseLength(string(p.section.width))
	if err != nil {
		return 0, err
	}
	count := cutlist.BoardsInSection(
		cutlist.Size{Thickness: thickness, Width: width},
		cutlist.Size{Thickness: stock.Thickness(), Width: stock.Width()},
		!p.continuity.y,
		!p.continuity.z,
	)
	if count == 0 {
		return 0, cutlist.ErrInfeasible
	}
	return count, nil
}

func cutlistMaterial(m Material) (cutlist.Material, error) {
	nominal, err := cutlistSize(m.NominalThicknessIn, m.NominalWidthIn)
	if err != nil {
		return cutlist.Material{}, err
	}
	dressed, err := cutlistSize(m.ActualThicknessIn, m.ActualWidthIn)
	if err != nil {
		return cutlist.Material{}, err
	}
	rough, err := cutlistSize(m.RoughThicknessIn, m.RoughWidthIn)
	if err != nil {
		return cutlist.Material{}, err
	}
	return cutlist.Material{
		ID:      m.ID.String(),
		Nominal: nominal,
		Dressed: dressed,
		Rough:   rough,
	}, nil
}

func cutlistSize(thickness, width Inches) (cutlist.Size, error) {
	t, err := solver.ParseLength(thickness.String())
	if err != nil {
		return cutlist.Size{}, err
	}
	w, err := solver.ParseLength(width.String())
	if err != nil {
		return cutlist.Size{}, err
	}
	return cutlist.Size{Thickness: t, Width: w}, nil
}

// A self-joint is the splice waste for that piece. A joint between two pieces is not.
// The last self-joint for one piece wins.
func selfJoints(doc Document) (map[string]solver.Length, error) {
	joints := make(map[string]solver.Length)
	for _, c := range doc.connections {
		if c.pieceA != c.pieceB {
			continue
		}
		waste, err := solver.ParseLength(string(c.waste))
		if err != nil {
			return nil, err
		}
		joints[c.pieceA] = waste
	}
	return joints, nil
}

// A group with one priced length adds no pairs, including a piece whose own material has no price.
// Order is material id text, then length. One material and one length appear once.
func priceGaps(job cutlist.Job) ([]PriceGap, error) {
	byID := make(map[string]cutlist.Material, len(job.Materials))
	for _, m := range job.Materials {
		byID[m.ID] = m
	}
	type bucket struct {
		materials map[string]struct{}
		pieces    []cutlist.Piece
	}
	buckets := make(map[cutlist.Section]*bucket)
	var order []cutlist.Section
	for _, piece := range job.Demands {
		m, ok := byID[piece.Material]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrMaterialUnusable, piece.Material)
		}
		section, err := m.Section(job.Basis, piece.RoughCut)
		if err != nil {
			return nil, err
		}
		b := buckets[section]
		if b == nil {
			b = &bucket{materials: make(map[string]struct{})}
			buckets[section] = b
			order = append(order, section)
		}
		b.materials[piece.Material] = struct{}{}
		b.pieces = append(b.pieces, piece)
	}
	priced := make(map[string]struct{}, len(job.Stock))
	for _, offer := range job.Stock {
		priced[offer.Material] = struct{}{}
	}
	seen := make(map[PriceGap]struct{})
	var gaps []PriceGap
	for _, section := range order {
		b := buckets[section]
		covered := false
		for id := range b.materials {
			if _, ok := priced[id]; ok {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		for _, piece := range b.pieces {
			id, err := ParseMaterialID(piece.Material)
			if err != nil {
				return nil, err
			}
			gap := PriceGap{Material: id, Length: piece.Length}
			if _, ok := seen[gap]; ok {
				continue
			}
			seen[gap] = struct{}{}
			gaps = append(gaps, gap)
		}
	}
	slices.SortFunc(gaps, func(a, b PriceGap) int {
		if c := strings.Compare(a.Material.String(), b.Material.String()); c != 0 {
			return c
		}
		return a.Length.Cmp(b.Length)
	})
	return gaps, nil
}

func solutionFrom(result cutlist.Result) (Solution, error) {
	purchases := make([]Purchase, 0)
	groups := make([]ResultGroup, 0, len(result.Groups))
	var total int64
	for _, g := range result.Groups {
		bought := make([]Purchase, 0, len(g.Purchases))
		var groupCost int64
		for _, p := range g.Purchases {
			unit, ok := cents32(p.UnitCents)
			if !ok {
				return Solution{}, errCostOverflow
			}
			line, ok := cents32(p.LineCents)
			if !ok {
				return Solution{}, errCostOverflow
			}
			want, ok := lineCents(unit, p.Count)
			if !ok || want != line {
				return Solution{}, errCostOverflow
			}
			if groupCost > math.MaxInt32-int64(line) {
				return Solution{}, errCostOverflow
			}
			groupCost += int64(line)
			id, err := ParseMaterialID(p.Material)
			if err != nil {
				return Solution{}, err
			}
			bought = append(bought, Purchase{
				Material:  id,
				Length:    p.Length,
				Count:     p.Count,
				UnitCents: unit,
				LineCents: line,
			})
		}
		if total > math.MaxInt32-groupCost {
			return Solution{}, errCostOverflow
		}
		total += groupCost
		status := g.Status()
		if status != "exact" && status != "feasible" {
			return Solution{}, fmt.Errorf("optimization group status %q", status)
		}
		boards, err := boardCuts(g.Boards)
		if err != nil {
			return Solution{}, err
		}
		groups = append(groups, ResultGroup{
			Section:   SectionKey{thickness: g.Section.Thickness(), width: g.Section.Width()},
			Status:    status,
			CostCents: int32(groupCost),
			Waste:     g.Waste,
			Boards:    boards,
		})
		purchases = append(purchases, bought...)
	}
	return Solution{
		result: Result{Purchases: purchases, Groups: groups},
		cost:   int32(total),
	}, nil
}

func boardCuts(in []cutlist.Board) ([]BoardCut, error) {
	boards := make([]BoardCut, len(in))
	for i, b := range in {
		id, err := ParseMaterialID(b.Material)
		if err != nil {
			return nil, err
		}
		cuts := make([]Cut, len(b.Cuts))
		for j, c := range b.Cuts {
			cuts[j] = Cut{
				Piece:   c.Demand,
				Segment: Segment{Index: c.Index, Of: c.Of},
				Span:    c.Span,
				Joint:   c.Joint,
			}
		}
		boards[i] = BoardCut{
			Material: id,
			Length:   b.Length,
			Count:    b.Count,
			Cuts:     cuts,
			Leftover: b.Leftover,
		}
	}
	return boards, nil
}

func cents32(c solver.Cents) (int32, bool) {
	if c < 0 || c > math.MaxInt32 {
		return 0, false
	}
	return int32(c), true
}
