package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"lumbercalc/backend/internal/solver"
	"lumbercalc/backend/internal/store/internal/q"
)

type DimensionBasis struct{ s string }

var dimensionBases = [...]DimensionBasis{{s: "nominal"}, {s: "actual"}}

var (
	ErrBadKerf           = errors.New("kerf is not a positive length in whole microinches")
	ErrBadDimensionBasis = errors.New("dimension basis is not nominal or actual")
)

func ParseDimensionBasis(raw string) (DimensionBasis, error) {
	for _, basis := range dimensionBases {
		if raw == basis.s {
			return basis, nil
		}
	}
	return DimensionBasis{}, ErrBadDimensionBasis
}

func (b DimensionBasis) String() string { return b.s }

func ParseKerf(raw string) (solver.Length, error) {
	length, err := solver.ParseLength(raw)
	if err != nil || length.IsZero() {
		return solver.Length{}, ErrBadKerf
	}
	return length, nil
}

type OptimizeFlags struct {
	kerf  solver.Length
	basis DimensionBasis
}

func (f OptimizeFlags) Kerf() solver.Length { return f.kerf }

func (f OptimizeFlags) Basis() DimensionBasis { return f.basis }

func NewOptimizeFlags(kerf solver.Length, basis DimensionBasis) (OptimizeFlags, error) {
	if basis.s == "" {
		return OptimizeFlags{}, ErrBadDimensionBasis
	}
	return OptimizeFlags{kerf: kerf, basis: basis}, nil
}

type FlagChoice struct {
	Kerf  *solver.Length
	Basis *DimensionBasis
}

type OptimizeInput struct {
	Design   DesignID
	Version  int32
	Document Document
	Flags    OptimizeFlags

	materials map[MaterialID]Material
	prices    []Price
}

type OptimizationRunID struct{ v [16]byte }

func (id OptimizationRunID) String() string { return formatUUID(id.v) }

type OptimizeResult struct {
	Flags OptimizeFlags
	// Run is nil when the document has no pieces. Nothing was solved or stored.
	Run *OptimizationRun
}

type OptimizationRun struct {
	ID        OptimizationRunID
	InputHash InputHash
	CostCents int32
	Solution  Solution
}

// Optimize solves the caller's design with the caller's prices and stores one succeeded
// optimization_runs row per call. A call with the same input hash as an earlier call in
// this process reuses that plan without a new search, and still stores its own row.
// A failed search stores no row.
func (s *Store) Optimize(ctx context.Context, owner UserID, id DesignID, choice FlagChoice) (OptimizeResult, error) {
	if err := ctx.Err(); err != nil {
		return OptimizeResult{}, err
	}
	in, err := s.getOptimizeInput(ctx, owner, id, choice)
	if err != nil {
		return OptimizeResult{}, err
	}
	if in.Document.empty() {
		return OptimizeResult{Flags: in.Flags}, nil
	}
	key, err := inputHash(in)
	if err != nil {
		return OptimizeResult{}, err
	}
	kept, err := s.plans.take(ctx, key, func(ctx context.Context) (Solution, error) {
		return in.solve(ctx, s.solveGroup)
	})
	if err != nil {
		return OptimizeResult{}, err
	}
	row, err := s.q.InsertSucceededOptimizationRun(ctx, q.InsertSucceededOptimizationRunParams{
		OwnerID:        uuidPG(owner.v),
		DesignID:       uuidPG(in.Design.v),
		InputHash:      key.String(),
		Result:         kept.result,
		TotalCostCents: pgtype.Int4{Int32: kept.cost, Valid: true},
	})
	if err != nil {
		return OptimizeResult{}, fmt.Errorf("optimization_runs: %w", err)
	}
	return OptimizeResult{
		Flags: in.Flags,
		Run: &OptimizationRun{
			ID:        OptimizationRunID{v: row.ID.Bytes},
			InputHash: key,
			CostCents: kept.cost,
			Solution:  Solution{Groups: slices.Clone(kept.sol.Groups)},
		},
	}, nil
}

func (s *Store) getOptimizeInput(ctx context.Context, owner UserID, id DesignID, choice FlagChoice) (OptimizeInput, error) {
	row, err := s.q.GetLiveDesign(ctx, q.GetLiveDesignParams{
		ID:      uuidPG(id.v),
		OwnerID: uuidPG(owner.v),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return OptimizeInput{}, ErrNotFound
	}
	if err != nil {
		return OptimizeInput{}, err
	}
	summary, doc, err := parseDesignRow(row)
	if err != nil {
		return OptimizeInput{}, err
	}
	settings, err := s.q.GetUserSettings(ctx, uuidPG(owner.v))
	if err != nil {
		return OptimizeInput{}, fmt.Errorf("user_settings: %w", err)
	}
	defaults, err := settingsFlags(settings)
	if err != nil {
		return OptimizeInput{}, err
	}
	visible, err := s.ListMaterials(ctx, owner)
	if err != nil {
		return OptimizeInput{}, err
	}
	materials, err := namedMaterials(visible, doc.materialIDs())
	if err != nil {
		return OptimizeInput{}, err
	}
	prices, err := s.ListPrices(ctx, owner)
	if err != nil {
		return OptimizeInput{}, err
	}
	return OptimizeInput{
		Design:    summary.ID,
		Version:   summary.Version,
		Document:  doc,
		Flags:     choice.over(defaults),
		materials: materials,
		prices:    prices,
	}, nil
}

func namedMaterials(visible []Material, ids []MaterialID) (map[MaterialID]Material, error) {
	byID := make(map[MaterialID]Material, len(visible))
	for _, m := range visible {
		byID[m.ID] = m
	}
	named := make(map[MaterialID]Material, len(ids))
	for _, id := range ids {
		m, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrMaterialUnusable, id)
		}
		named[id] = m
	}
	return named, nil
}

// groupBudget is not zero because a zero budget gives each demand its own board.
const groupBudget = time.Second

type Solution struct {
	Groups []GroupPlan
}

func (in OptimizeInput) solve(ctx context.Context, solveGroup func(context.Context, solver.Request) (solver.Plan, error)) (Solution, error) {
	if in.Flags.Basis() == (DimensionBasis{}) {
		return Solution{}, ErrBadDimensionBasis
	}
	groups, err := groupPieces(in.Document, in.Flags.Basis(), in.materials)
	if err != nil {
		return Solution{}, err
	}
	out := make([]GroupPlan, 0, len(groups))
	for _, g := range groups {
		if err := ctx.Err(); err != nil {
			return Solution{}, err
		}
		req, err := g.request(in.Document, in.prices, in.Flags.Kerf())
		if err != nil {
			return Solution{}, err
		}
		plan, err := solveGroup(ctx, req.req)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Solution{}, ctxErr
			}
			return Solution{}, fmt.Errorf("group %s: %w", g.section, err)
		}
		out = append(out, GroupPlan{
			Section: g.section,
			plan:    plan,
			cuts:    req.cuts,
			stock:   req.stock,
		})
	}
	return Solution{Groups: out}, nil
}

type GroupPlan struct {
	Section SectionKey

	plan solver.Plan
	// cuts[i] is demand i.
	cuts []Cut
	// stock[i] is the material and length of stock i.
	stock []stockLine
}

type BoardCut struct {
	Material MaterialID
	Length   solver.Length
	Count    int
	// Cuts lists the parts in saw order.
	Cuts     []Cut
	Leftover solver.Leftover
}

func (g GroupPlan) Boards() []BoardCut {
	raw := g.plan.Boards()
	boards := make([]BoardCut, len(raw))
	for i, b := range raw {
		cuts := make([]Cut, len(b.Cuts))
		for j, demand := range b.Cuts {
			cuts[j] = g.cuts[demand]
		}
		line := g.stock[b.Stock]
		boards[i] = BoardCut{
			Material: line.material,
			Length:   line.length,
			Count:    b.Count,
			Cuts:     cuts,
			Leftover: b.Leftover,
		}
	}
	return boards
}

func (g GroupPlan) Cost() solver.Cents    { return g.plan.Cost() }
func (g GroupPlan) Waste() solver.Length  { return g.plan.Waste() }
func (g GroupPlan) Status() solver.Status { return g.plan.Status() }

func settingsFlags(row q.GetUserSettingsRow) (OptimizeFlags, error) {
	var kerf solver.Length
	if row.DefaultUseKerf {
		inches, err := inchesFromNumeric(row.DefaultKerfIn)
		if err != nil {
			return OptimizeFlags{}, fmt.Errorf("user_settings: %w", err)
		}
		kerf, err = ParseKerf(inches.String())
		if err != nil {
			// %v stops ErrBadKerf from matching a request error. The row is not a request.
			return OptimizeFlags{}, fmt.Errorf("user_settings: %v", err)
		}
	}
	basis, err := ParseDimensionBasis(row.DefaultDimensionBasis)
	if err != nil {
		return OptimizeFlags{}, fmt.Errorf("user_settings: %v", err)
	}
	return OptimizeFlags{kerf: kerf, basis: basis}, nil
}

func (c FlagChoice) over(defaults OptimizeFlags) OptimizeFlags {
	if c.Kerf != nil {
		defaults.kerf = *c.Kerf
	}
	if c.Basis != nil {
		defaults.basis = *c.Basis
	}
	return defaults
}
