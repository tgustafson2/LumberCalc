package store

import (
	"fmt"
	"math"
	"slices"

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

func nominalSection(m Material) (SectionKey, error) {
	return sectionKey(m.NominalThicknessIn, m.NominalWidthIn)
}

func actualSection(m Material, roughCut bool) (SectionKey, error) {
	cs := m.CrossSection(roughCut)
	return sectionKey(cs.ThicknessIn, cs.WidthIn)
}

func sectionKey(thickness, width Inches) (SectionKey, error) {
	t, err := solver.ParseLength(thickness.String())
	if err != nil {
		return SectionKey{}, err
	}
	w, err := solver.ParseLength(width.String())
	if err != nil {
		return SectionKey{}, err
	}
	return SectionKey{thickness: t, width: w}, nil
}

func (b DimensionBasis) section(m Material, roughCut bool) (SectionKey, error) {
	switch b.s {
	case "nominal":
		return nominalSection(m)
	case "actual":
		return actualSection(m, roughCut)
	default:
		panic("DimensionBasis is empty")
	}
}

type group struct {
	section   SectionKey
	pieces    []int
	materials []MaterialID
}

func groupPieces(doc Document, basis DimensionBasis, materials map[MaterialID]Material) ([]group, error) {
	index := make(map[SectionKey]int)
	var groups []group
	for i, p := range doc.pieces {
		var id MaterialID
		if err := decodeUUID(p.materialID, &id.v); err != nil {
			panic(err)
		}
		m, ok := materials[id]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrMaterialUnusable, id)
		}
		key, err := basis.section(m, p.roughCut)
		if err != nil {
			return nil, err
		}
		n, ok := index[key]
		if !ok {
			n = len(groups)
			index[key] = n
			groups = append(groups, group{section: key})
		}
		groups[n].pieces = append(groups[n].pieces, i)
		if !hasMaterial(groups[n].materials, id) {
			groups[n].materials = append(groups[n].materials, id)
		}
	}
	slices.SortFunc(groups, func(a, b group) int {
		if c := a.section.thickness.Cmp(b.section.thickness); c != 0 {
			return c
		}
		return a.section.width.Cmp(b.section.width)
	})
	return groups, nil
}

func hasMaterial(ids []MaterialID, id MaterialID) bool {
	for _, existing := range ids {
		if existing == id {
			return true
		}
	}
	return false
}

type stockLine struct {
	material MaterialID
	length   solver.Length
	cents    int32
}

type groupRequest struct {
	req   solver.Request
	cuts  []Cut
	stock []stockLine
}

type priceOffer struct {
	material MaterialID
	cents    int32
	order    int
}

// The cheapest price wins for one length. An earlier material in the group breaks a tie.
// An empty slice means no caller price applies to the group.
func (g group) offer(prices []Price) ([]stockLine, error) {
	order := make(map[MaterialID]int, len(g.materials))
	for i, id := range g.materials {
		order[id] = i
	}
	chosen := make(map[solver.Length]priceOffer)
	var lengths []solver.Length
	for _, price := range prices {
		docOrder, ok := order[price.Key.Material]
		if !ok {
			continue
		}
		length, err := solver.ParseLength(price.Key.Length.String())
		if err != nil {
			return nil, err
		}
		next := priceOffer{
			material: price.Key.Material,
			cents:    price.Cents.Int32(),
			order:    docOrder,
		}
		prev, seen := chosen[length]
		if seen {
			cheaper := next.cents < prev.cents
			earlierTie := next.cents == prev.cents && next.order < prev.order
			if !cheaper && !earlierTie {
				continue
			}
		} else {
			lengths = append(lengths, length)
		}
		chosen[length] = next
	}
	lines := make([]stockLine, len(lengths))
	for i, length := range lengths {
		pick := chosen[length]
		lines[i] = stockLine{material: pick.material, length: length, cents: pick.cents}
	}
	return lines, nil
}

func (g group) request(doc Document, prices []Price, kerf solver.Length) (groupRequest, error) {
	lines, err := g.offer(prices)
	if err != nil {
		return groupRequest{}, err
	}
	stock := make([]solver.Stock, len(lines))
	for i, line := range lines {
		stock[i] = solver.Stock{Length: line.length, Price: solver.Cents(line.cents)}
	}

	cuts, err := doc.cuts(g.pieces, stock)
	if err != nil {
		return groupRequest{}, err
	}
	demands := make([]solver.Demand, len(cuts))
	for i, c := range cuts {
		demands[i] = solver.Demand{Length: c.Length(), Quantity: 1}
	}
	return groupRequest{
		req: solver.Request{
			Demands:    demands,
			Stock:      stock,
			Kerf:       kerf,
			MinRemnant: solver.Length{},
			Budget:     groupBudget,
		},
		cuts:  cuts,
		stock: lines,
	}, nil
}

// Purchases is the buy list for this group, in stock order.
// Count sums patterns of one stock length. LineCents is unit cents times count.
func (g GroupPlan) Purchases() ([]Purchase, error) {
	counts := make([]int, len(g.stock))
	for _, board := range g.plan.Boards() {
		if board.Stock < 0 || board.Stock >= len(counts) {
			return nil, fmt.Errorf("board stock %d", board.Stock)
		}
		if board.Count < 0 || counts[board.Stock] > math.MaxInt-board.Count {
			return nil, errCostOverflow
		}
		counts[board.Stock] += board.Count
	}
	out := make([]Purchase, 0)
	for i, count := range counts {
		if count == 0 {
			continue
		}
		line := g.stock[i]
		cents, ok := lineCents(line.cents, count)
		if !ok {
			return nil, errCostOverflow
		}
		out = append(out, Purchase{
			Material:  line.material,
			Length:    line.length,
			Count:     count,
			UnitCents: line.cents,
			LineCents: cents,
		})
	}
	return out, nil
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
