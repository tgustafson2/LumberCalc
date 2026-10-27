package store

import (
	"fmt"
	"slices"
	"strconv"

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
}

type groupRequest struct {
	req    solver.Request
	pieces []string
	stock  []stockLine
}

type priceOffer struct {
	material MaterialID
	cents    int32
	order    int
}

func (g group) request(doc Document, prices []Price, kerf solver.Length) (groupRequest, error) {
	pieces := make([]string, len(g.pieces))
	demands := make([]solver.Demand, len(g.pieces))
	for i, index := range g.pieces {
		p := doc.pieces[index]
		length, err := solver.ParseLength(string(p.lengthIn))
		if err != nil {
			return groupRequest{}, &DocumentError{
				Pointer: "/pieces/" + strconv.Itoa(index) + "/lengthIn",
				Problem: "is not a length in whole microinches",
			}
		}
		pieces[i] = p.id
		demands[i] = solver.Demand{Length: length, Quantity: 1}
	}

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
			return groupRequest{}, err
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

	stock := make([]solver.Stock, len(lengths))
	lines := make([]stockLine, len(lengths))
	for i, length := range lengths {
		pick := chosen[length]
		stock[i] = solver.Stock{Length: length, Price: solver.Cents(pick.cents)}
		lines[i] = stockLine{material: pick.material, length: length}
	}
	return groupRequest{
		req: solver.Request{
			Demands:    demands,
			Stock:      stock,
			Kerf:       kerf,
			MinRemnant: solver.Length{},
			Budget:     groupBudget,
		},
		pieces: pieces,
		stock:  lines,
	}, nil
}
