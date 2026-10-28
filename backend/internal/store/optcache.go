package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sync"

	"lumbercalc/backend/internal/solver"
)

var (
	errSearchAborted = errors.New("optimize search did not finish")
	errCostOverflow  = errors.New("optimize total cost does not fit integer cents")
)

// planMemo keeps one plan per input hash for the life of the process.
type planMemo struct {
	mu    sync.Mutex
	slots map[InputHash]*slot
}

func newPlanMemo() planMemo { return planMemo{slots: make(map[InputHash]*slot)} }

// slot is one running search or one kept plan. close(done) publishes the other fields,
// so a waiter reads them only after done is closed. A slot with err is already gone from the map.
type slot struct {
	done   chan struct{}
	sol    Solution
	result []byte
	cost   int32
	err    error
}

// take returns the kept plan for key, or runs search once for every concurrent caller of key.
// The search does not stop when the leader's ctx ends, because waiters share it.
// A search that fails or panics is not kept, so the next take searches again.
func (m *planMemo) take(ctx context.Context, key InputHash, search func(context.Context) (Solution, error)) (*slot, error) {
	m.mu.Lock()
	s, found := m.slots[key]
	if !found {
		s = &slot{done: make(chan struct{})}
		m.slots[key] = s
	}
	m.mu.Unlock()

	if found {
		select {
		case <-s.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	} else {
		m.lead(context.WithoutCancel(ctx), key, s, search)
	}
	if s.err != nil {
		return nil, s.err
	}
	return s, nil
}

func (m *planMemo) lead(ctx context.Context, key InputHash, s *slot, search func(context.Context) (Solution, error)) {
	s.err = errSearchAborted
	defer func() {
		if s.err != nil {
			m.mu.Lock()
			delete(m.slots, key)
			m.mu.Unlock()
		}
		close(s.done)
	}()
	sol, err := search(ctx)
	if err == nil {
		s.result, s.cost, err = encodePlan(sol)
	}
	s.sol, s.err = sol, err
}

type planGroupJSON struct {
	Section   string          `json:"section"`
	Status    string          `json:"status"`
	CostCents solver.Cents    `json:"costCents"`
	WasteIn   json.Number     `json:"wasteIn"`
	Boards    []planBoardJSON `json:"boards"`
}

type planBoardJSON struct {
	MaterialID string        `json:"materialId"`
	LengthIn   json.Number   `json:"lengthIn"`
	Count      int           `json:"count"`
	LeftoverIn json.Number   `json:"leftoverIn"`
	Kept       bool          `json:"kept"`
	Cuts       []planCutJSON `json:"cuts"`
}

type planCutJSON struct {
	PieceID string      `json:"pieceId"`
	Index   int         `json:"index"`
	Of      int         `json:"of"`
	SpanIn  json.Number `json:"spanIn"`
	JointIn json.Number `json:"jointIn"`
}

// encodePlan returns the optimization_runs result and total_cost_cents for sol.
func encodePlan(sol Solution) ([]byte, int32, error) {
	var total int64
	groups := make([]planGroupJSON, len(sol.Groups))
	for i, g := range sol.Groups {
		cost := int64(g.Cost())
		if cost > math.MaxInt32-total {
			return nil, 0, errCostOverflow
		}
		total += cost
		status := "feasible"
		if g.Status() == solver.Exact {
			status = "exact"
		}
		raw := g.Boards()
		boards := make([]planBoardJSON, len(raw))
		for j, b := range raw {
			cuts := make([]planCutJSON, len(b.Cuts))
			for k, c := range b.Cuts {
				cuts[k] = planCutJSON{
					PieceID: c.Piece,
					Index:   c.Segment.Index,
					Of:      c.Segment.Of,
					SpanIn:  json.Number(c.Span.String()),
					JointIn: json.Number(c.Joint.String()),
				}
			}
			boards[j] = planBoardJSON{
				MaterialID: b.Material.String(),
				LengthIn:   json.Number(b.Length.String()),
				Count:      b.Count,
				LeftoverIn: json.Number(b.Leftover.Length.String()),
				Kept:       b.Leftover.Kept,
				Cuts:       cuts,
			}
		}
		groups[i] = planGroupJSON{
			Section:   g.Section.String(),
			Status:    status,
			CostCents: g.Cost(),
			WasteIn:   json.Number(g.Waste().String()),
			Boards:    boards,
		}
	}
	result, err := json.Marshal(groups)
	if err != nil {
		return nil, 0, err
	}
	return result, int32(total), nil
}

// InputHash is the SHA-256 of the canonical optimize input. Only inputHash builds one.
type InputHash struct{ sum [32]byte }

func (h InputHash) String() string { return hex.EncodeToString(h.sum[:]) }

type hashBody struct {
	Version  int32           `json:"version"`
	Document json.RawMessage `json:"document"`
	Flags    json.RawMessage `json:"flags"`
	Prices   []hashPrice     `json:"prices"`
}

type hashFlags struct {
	KerfIn string `json:"kerfIn"`
	Basis  string `json:"basis"`
}

type hashPrice struct {
	MaterialID string `json:"materialId"`
	LengthIn   string `json:"lengthIn"`
	Cents      int32  `json:"cents"`
}

// canonicalInput is the key text. It holds the design version, the document, the flags,
// and the caller's whole price list in ListPrices order. Owner and design ids are not in it,
// so two users with the same input and the same prices share one search.
func canonicalInput(in OptimizeInput) ([]byte, error) {
	doc, err := in.Document.MarshalJSON()
	if err != nil {
		return nil, err
	}
	flags, err := json.Marshal(hashFlags{KerfIn: in.Flags.Kerf().String(), Basis: in.Flags.Basis().String()})
	if err != nil {
		return nil, err
	}
	prices := make([]hashPrice, len(in.prices))
	for i, p := range in.prices {
		length, err := solver.ParseLength(p.Key.Length.String())
		if err != nil {
			return nil, err
		}
		prices[i] = hashPrice{MaterialID: p.Key.Material.String(), LengthIn: length.String(), Cents: p.Cents.Int32()}
	}
	return json.Marshal(hashBody{Version: in.Version, Document: doc, Flags: flags, Prices: prices})
}

func inputHash(in OptimizeInput) (InputHash, error) {
	body, err := canonicalInput(in)
	if err != nil {
		return InputHash{}, err
	}
	return InputHash{sum: sha256.Sum256(body)}, nil
}
