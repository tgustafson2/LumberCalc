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
	result Result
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
		s.result, s.cost, err = resultOf(sol)
	}
	s.err = err
}

// The cost is the sum of purchase line cents. A sum that does not fit int32 is errCostOverflow.
func resultOf(sol Solution) (Result, int32, error) {
	purchases := make([]Purchase, 0)
	groups := make([]ResultGroup, 0, len(sol.Groups))
	var total int64
	for _, g := range sol.Groups {
		bought, err := g.Purchases()
		if err != nil {
			return Result{}, 0, err
		}
		var groupCost int64
		for _, p := range bought {
			if p.LineCents < 0 || groupCost > math.MaxInt32-int64(p.LineCents) {
				return Result{}, 0, errCostOverflow
			}
			groupCost += int64(p.LineCents)
		}
		if total > math.MaxInt32-groupCost {
			return Result{}, 0, errCostOverflow
		}
		total += groupCost
		status := "feasible"
		if g.Status() == solver.Exact {
			status = "exact"
		}
		groups = append(groups, ResultGroup{
			Section:   g.Section,
			Status:    status,
			CostCents: int32(groupCost),
			Waste:     g.Waste(),
			Boards:    g.Boards(),
		})
		purchases = append(purchases, bought...)
	}
	return Result{Purchases: purchases, Groups: groups}, int32(total), nil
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
