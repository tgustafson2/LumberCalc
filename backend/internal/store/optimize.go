package store

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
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

var ErrBadOptimizationRunID = errors.New("optimization run id is not a uuid")

// ParseOptimizationRunID accepts the same UUID text as ParseDesignID.
func ParseOptimizationRunID(raw string) (OptimizationRunID, error) {
	if !uuidPattern.MatchString(raw) {
		return OptimizationRunID{}, ErrBadOptimizationRunID
	}
	var id OptimizationRunID
	if err := decodeUUID(raw, &id.v); err != nil {
		return OptimizationRunID{}, ErrBadOptimizationRunID
	}
	return id, nil
}

// Run is one finished optimization_runs row.
// A zero Run has no body. Optimize and GetOptimization do not return one with a nil error.
type Run struct {
	meta RunMeta
	body runBody
}

type RunMeta struct {
	ID       OptimizationRunID
	Design   DesignID
	Input    InputHash
	Created  time.Time
	Finished time.Time
}

type runBody interface{ isRunBody() }

type succeededBody struct {
	cost   int32
	result Result
}

type failedBody struct {
	failure Failure
}

func (succeededBody) isRunBody() {}
func (failedBody) isRunBody()    {}

type RunStatus struct{ s string }

var (
	StatusSucceeded = RunStatus{s: "succeeded"}
	StatusFailed    = RunStatus{s: "failed"}
)

func (s RunStatus) String() string { return s.s }

type FailureCode struct{ s string }

var (
	FailureEmptyDesign   = FailureCode{s: "empty_design"}
	FailureMissingPrices = FailureCode{s: "missing_prices"}
	FailureInfeasible    = FailureCode{s: "infeasible"}
)

func (c FailureCode) String() string { return c.s }

// Gaps is non-empty only when Code is FailureMissingPrices.
// Empty design and infeasible keep Gaps nil, which the finish update stores as SQL NULL.
type Failure struct {
	Code FailureCode
	Gaps []PriceGap
}

// Length is that piece's lengthIn from the document.
type PriceGap struct {
	Material MaterialID
	Length   solver.Length
}

// The sum of Purchase.LineCents equals the run cost.
type Result struct {
	Purchases []Purchase
	Groups    []ResultGroup
}

// Count sums every cut pattern of that stock. Two patterns stay two boards in the group.
type Purchase struct {
	Material  MaterialID
	Length    solver.Length
	Count     int
	UnitCents int32
	LineCents int32
}

type ResultGroup struct {
	Section   SectionKey
	Status    string
	CostCents int32
	Waste     solver.Length
	Boards    []BoardCut
}

func (r Run) ID() OptimizationRunID { return r.meta.ID }
func (r Run) Design() DesignID      { return r.meta.Design }
func (r Run) Input() InputHash      { return r.meta.Input }
func (r Run) CreatedAt() time.Time  { return r.meta.Created }
func (r Run) FinishedAt() time.Time { return r.meta.Finished }

func (r Run) Status() RunStatus {
	switch r.body.(type) {
	case succeededBody:
		return StatusSucceeded
	case failedBody:
		return StatusFailed
	default:
		return RunStatus{}
	}
}

// The bool is false when the run failed.
func (r Run) Result() (Result, int32, bool) {
	body, ok := r.body.(succeededBody)
	if !ok {
		return Result{}, 0, false
	}
	return cloneResult(body.result), body.cost, true
}

// The bool is false when the run succeeded.
func (r Run) Failure() (Failure, bool) {
	body, ok := r.body.(failedBody)
	if !ok {
		return Failure{}, false
	}
	return Failure{Code: body.failure.Code, Gaps: slices.Clone(body.failure.Gaps)}, true
}

func NewSucceededRun(meta RunMeta, result Result, costCents int32) (Run, error) {
	if costCents < 0 {
		return Run{}, errors.New("optimization cost is negative")
	}
	var sum int64
	for _, p := range result.Purchases {
		line, ok := lineCents(p.UnitCents, p.Count)
		if !ok || line != p.LineCents {
			return Run{}, errors.New("optimization purchase line does not match its unit cost")
		}
		if sum > math.MaxInt64-int64(p.LineCents) {
			return Run{}, errCostOverflow
		}
		sum += int64(p.LineCents)
	}
	if sum != int64(costCents) {
		return Run{}, errors.New("optimization purchase sum does not match the cost")
	}
	return Run{meta: meta, body: succeededBody{cost: costCents, result: cloneResult(result)}}, nil
}

func NewFailedRun(meta RunMeta, failure Failure) (Run, error) {
	switch failure.Code {
	case FailureEmptyDesign, FailureInfeasible:
		if failure.Gaps != nil {
			return Run{}, fmt.Errorf("optimization %s has error detail", failure.Code)
		}
	case FailureMissingPrices:
		if len(failure.Gaps) == 0 {
			return Run{}, errors.New("missing prices has no pairs")
		}
	default:
		return Run{}, fmt.Errorf("optimization error code %q", failure.Code)
	}
	return Run{meta: meta, body: failedBody{failure: Failure{
		Code: failure.Code,
		Gaps: slices.Clone(failure.Gaps),
	}}}, nil
}

func ParseInputHash(raw string) (InputHash, error) {
	if len(raw) != hex.EncodedLen(len(InputHash{}.sum)) {
		return InputHash{}, errors.New("input hash is not 64 hex characters")
	}
	for _, c := range raw {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
		default:
			return InputHash{}, errors.New("input hash is not 64 hex characters")
		}
	}
	var sum [32]byte
	if _, err := hex.Decode(sum[:], []byte(raw)); err != nil {
		return InputHash{}, errors.New("input hash is not 64 hex characters")
	}
	return InputHash{sum: sum}, nil
}

// A crash after the pending insert leaves that row pending.
// The next call inserts a new row and does not read or update the pending row.
// A search error other than infeasible deletes this call's pending row.
// Finish and that delete ignore cancellation so a disconnect after the outcome still settles the row.
func (s *Store) Optimize(ctx context.Context, owner UserID, id DesignID, choice FlagChoice) (Run, error) {
	if err := ctx.Err(); err != nil {
		return Run{}, err
	}
	in, err := s.getOptimizeInput(ctx, owner, id, choice)
	if err != nil {
		return Run{}, err
	}
	if in.Flags.Basis() == (DimensionBasis{}) {
		return Run{}, ErrBadDimensionBasis
	}
	key, err := inputHash(in)
	if err != nil {
		return Run{}, err
	}
	row, err := s.q.InsertPendingOptimizationRun(ctx, q.InsertPendingOptimizationRunParams{
		OwnerID:   uuidPG(owner.v),
		DesignID:  uuidPG(in.Design.v),
		InputHash: key.String(),
	})
	if err != nil {
		return Run{}, fmt.Errorf("optimization_runs: %w", err)
	}
	if !row.ID.Valid || !row.CreatedAt.Valid {
		return Run{}, errors.New("optimization run is missing id or created_at")
	}
	meta := RunMeta{
		ID:      OptimizationRunID{v: row.ID.Bytes},
		Design:  in.Design,
		Input:   key,
		Created: row.CreatedAt.Time.UTC(),
	}
	groups, err := groupPieces(in.Document, in.Flags.Basis(), in.materials)
	if err != nil {
		return Run{}, s.abandon(ctx, meta.ID, err)
	}
	failure, failed, err := domainFailure(in.Document, groups, in.prices)
	if err != nil {
		return Run{}, s.abandon(ctx, meta.ID, err)
	}
	if failed {
		return s.finishFailed(ctx, meta, failure)
	}
	kept, err := s.plans.take(ctx, key, func(ctx context.Context) (Solution, error) {
		return in.solve(ctx, groups, s.solveGroup)
	})
	if err != nil {
		if failure, ok := failureFromSearch(err); ok {
			return s.finishFailed(ctx, meta, failure)
		}
		return Run{}, s.abandon(ctx, meta.ID, err)
	}
	return s.finishSucceeded(ctx, meta, kept.result, kept.cost)
}

// The query keeps succeeded and failed rows only.
// A pending row, a missing id, and another owner's row are ErrNotFound.
// Soft-delete of the design does not hide the run. Hard delete cascades, so the row is gone.
func (s *Store) GetOptimization(ctx context.Context, owner UserID, id OptimizationRunID) (Run, error) {
	row, err := s.q.GetFinishedOptimizationRun(ctx, q.GetFinishedOptimizationRunParams{
		ID:      uuidPG(id.v),
		OwnerID: uuidPG(owner.v),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	return parseRun(row)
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

func (in OptimizeInput) solve(ctx context.Context, groups []group, solveGroup func(context.Context, solver.Request) (solver.Plan, error)) (Solution, error) {
	if in.Flags.Basis() == (DimensionBasis{}) {
		return Solution{}, ErrBadDimensionBasis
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

// The bool is false when the groups can be solved.
func domainFailure(doc Document, groups []group, prices []Price) (Failure, bool, error) {
	if doc.empty() {
		return Failure{Code: FailureEmptyDesign}, true, nil
	}
	gaps, err := priceGaps(doc, groups, prices)
	if err != nil {
		return Failure{}, false, err
	}
	if len(gaps) > 0 {
		return Failure{Code: FailureMissingPrices, Gaps: gaps}, true, nil
	}
	return Failure{}, false, nil
}

// One material and one length appear once.
// Order is material id text, then length.
// A group whose offer has one length adds no pairs, including pieces whose own material has no price.
func priceGaps(doc Document, groups []group, prices []Price) ([]PriceGap, error) {
	seen := make(map[PriceGap]struct{})
	var gaps []PriceGap
	for _, g := range groups {
		lines, err := g.offer(prices)
		if err != nil {
			return nil, err
		}
		if len(lines) > 0 {
			continue
		}
		for _, index := range g.pieces {
			piece := doc.pieces[index]
			var id MaterialID
			if err := decodeUUID(piece.materialID, &id.v); err != nil {
				return nil, err
			}
			length, err := solver.ParseLength(string(piece.lengthIn))
			if err != nil {
				return nil, err
			}
			gap := PriceGap{Material: id, Length: length}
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

func (s *Store) finishSucceeded(ctx context.Context, meta RunMeta, result Result, cost int32) (Run, error) {
	if _, err := NewSucceededRun(meta, result, cost); err != nil {
		return Run{}, s.abandon(ctx, meta.ID, err)
	}
	raw, err := marshalResult(result)
	if err != nil {
		return Run{}, s.abandon(ctx, meta.ID, err)
	}
	row, err := s.q.FinishSucceededOptimizationRun(context.WithoutCancel(ctx), q.FinishSucceededOptimizationRunParams{
		Result:         raw,
		TotalCostCents: pgtype.Int4{Int32: cost, Valid: true},
		ID:             uuidPG(meta.ID.v),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, fmt.Errorf("optimization run %s is not pending", meta.ID)
	}
	if err != nil {
		return Run{}, fmt.Errorf("optimization_runs: %w", err)
	}
	if !row.FinishedAt.Valid {
		return Run{}, errors.New("optimization run is missing finished_at")
	}
	meta.Finished = row.FinishedAt.Time.UTC()
	return NewSucceededRun(meta, result, cost)
}

func (s *Store) finishFailed(ctx context.Context, meta RunMeta, failure Failure) (Run, error) {
	if _, err := NewFailedRun(meta, failure); err != nil {
		return Run{}, s.abandon(ctx, meta.ID, err)
	}
	detail, err := marshalGaps(failure.Gaps)
	if err != nil {
		return Run{}, s.abandon(ctx, meta.ID, err)
	}
	row, err := s.q.FinishFailedOptimizationRun(context.WithoutCancel(ctx), q.FinishFailedOptimizationRunParams{
		ErrorCode:   pgtype.Text{String: failure.Code.String(), Valid: true},
		ErrorDetail: detail,
		ID:          uuidPG(meta.ID.v),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, fmt.Errorf("optimization run %s is not pending", meta.ID)
	}
	if err != nil {
		return Run{}, fmt.Errorf("optimization_runs: %w", err)
	}
	if !row.FinishedAt.Valid {
		return Run{}, errors.New("optimization run is missing finished_at")
	}
	meta.Finished = row.FinishedAt.Time.UTC()
	return NewFailedRun(meta, failure)
}

func (s *Store) deletePending(ctx context.Context, id OptimizationRunID) error {
	_, err := s.q.DeletePendingOptimizationRun(context.WithoutCancel(ctx), uuidPG(id.v))
	if err != nil {
		return fmt.Errorf("optimization_runs: %w", err)
	}
	return nil
}

func (s *Store) abandon(ctx context.Context, id OptimizationRunID, cause error) error {
	if err := s.deletePending(ctx, id); err != nil {
		return fmt.Errorf("%w; delete pending: %v", cause, err)
	}
	return cause
}

// The bool is false for a context error, a cost overflow, and any other fault.
func failureFromSearch(err error) (Failure, bool) {
	var infeasible *solver.InfeasibleError
	var uncovered *UncoveredSpanError
	if errors.As(err, &infeasible) || errors.As(err, &uncovered) {
		return Failure{Code: FailureInfeasible}, true
	}
	return Failure{}, false
}

func parseRun(row q.GetFinishedOptimizationRunRow) (Run, error) {
	if !row.ID.Valid || !row.DesignID.Valid || !row.CreatedAt.Valid || !row.FinishedAt.Valid {
		return Run{}, errors.New("optimization run row is incomplete")
	}
	hash, err := ParseInputHash(strings.TrimSpace(row.InputHash))
	if err != nil {
		return Run{}, err
	}
	meta := RunMeta{
		ID:       OptimizationRunID{v: row.ID.Bytes},
		Design:   DesignID{v: row.DesignID.Bytes},
		Input:    hash,
		Created:  row.CreatedAt.Time.UTC(),
		Finished: row.FinishedAt.Time.UTC(),
	}
	switch row.Status {
	case StatusSucceeded.String():
		if row.ErrorCode.Valid || len(row.ErrorDetail) != 0 || !row.TotalCostCents.Valid || len(row.Result) == 0 {
			return Run{}, errors.New("succeeded optimization run is incomplete")
		}
		result, err := unmarshalResult(row.Result)
		if err != nil {
			return Run{}, err
		}
		return NewSucceededRun(meta, result, row.TotalCostCents.Int32)
	case StatusFailed.String():
		if !row.ErrorCode.Valid || row.TotalCostCents.Valid || len(row.Result) != 0 {
			return Run{}, errors.New("failed optimization run is incomplete")
		}
		code, err := parseFailureCode(row.ErrorCode.String)
		if err != nil {
			return Run{}, err
		}
		gaps, err := unmarshalGaps(row.ErrorDetail)
		if err != nil {
			return Run{}, err
		}
		return NewFailedRun(meta, Failure{Code: code, Gaps: gaps})
	default:
		return Run{}, fmt.Errorf("optimization run status %q", row.Status)
	}
}

func parseFailureCode(raw string) (FailureCode, error) {
	switch raw {
	case FailureEmptyDesign.String():
		return FailureEmptyDesign, nil
	case FailureMissingPrices.String():
		return FailureMissingPrices, nil
	case FailureInfeasible.String():
		return FailureInfeasible, nil
	default:
		return FailureCode{}, fmt.Errorf("optimization error code %q", raw)
	}
}

func (r Result) MarshalJSON() ([]byte, error) {
	return marshalResult(r)
}

func cloneResult(in Result) Result {
	out := Result{
		Purchases: slices.Clone(in.Purchases),
		Groups:    slices.Clone(in.Groups),
	}
	for i := range out.Groups {
		out.Groups[i].Boards = slices.Clone(in.Groups[i].Boards)
		for j := range out.Groups[i].Boards {
			out.Groups[i].Boards[j].Cuts = slices.Clone(in.Groups[i].Boards[j].Cuts)
		}
	}
	return out
}

type storedResult struct {
	Purchases []storedPurchase `json:"purchases"`
	Groups    []storedGroup    `json:"groups"`
}

type storedPurchase struct {
	MaterialID string      `json:"materialId"`
	LengthIn   json.Number `json:"lengthIn"`
	Count      int         `json:"count"`
	UnitCents  int32       `json:"unitCents"`
	LineCents  int32       `json:"lineCents"`
}

type storedGroup struct {
	Section   string        `json:"section"`
	Status    string        `json:"status"`
	CostCents int32         `json:"costCents"`
	WasteIn   json.Number   `json:"wasteIn"`
	Boards    []storedBoard `json:"boards"`
}

type storedBoard struct {
	MaterialID string      `json:"materialId"`
	LengthIn   json.Number `json:"lengthIn"`
	Count      int         `json:"count"`
	LeftoverIn json.Number `json:"leftoverIn"`
	Kept       bool        `json:"kept"`
	Cuts       []storedCut `json:"cuts"`
}

type storedCut struct {
	PieceID string      `json:"pieceId"`
	Index   int         `json:"index"`
	Of      int         `json:"of"`
	SpanIn  json.Number `json:"spanIn"`
	JointIn json.Number `json:"jointIn"`
}

type storedGap struct {
	MaterialID string      `json:"materialId"`
	LengthIn   json.Number `json:"lengthIn"`
}

func marshalResult(result Result) ([]byte, error) {
	body := storedResult{
		Purchases: make([]storedPurchase, len(result.Purchases)),
		Groups:    make([]storedGroup, len(result.Groups)),
	}
	for i, p := range result.Purchases {
		body.Purchases[i] = storedPurchase{
			MaterialID: p.Material.String(),
			LengthIn:   json.Number(p.Length.String()),
			Count:      p.Count,
			UnitCents:  p.UnitCents,
			LineCents:  p.LineCents,
		}
	}
	for i, g := range result.Groups {
		boards := make([]storedBoard, len(g.Boards))
		for j, b := range g.Boards {
			cuts := make([]storedCut, len(b.Cuts))
			for k, c := range b.Cuts {
				cuts[k] = storedCut{
					PieceID: c.Piece,
					Index:   c.Segment.Index,
					Of:      c.Segment.Of,
					SpanIn:  json.Number(c.Span.String()),
					JointIn: json.Number(c.Joint.String()),
				}
			}
			boards[j] = storedBoard{
				MaterialID: b.Material.String(),
				LengthIn:   json.Number(b.Length.String()),
				Count:      b.Count,
				LeftoverIn: json.Number(b.Leftover.Length.String()),
				Kept:       b.Leftover.Kept,
				Cuts:       cuts,
			}
		}
		body.Groups[i] = storedGroup{
			Section:   g.Section.String(),
			Status:    g.Status,
			CostCents: g.CostCents,
			WasteIn:   json.Number(g.Waste.String()),
			Boards:    boards,
		}
	}
	return json.Marshal(body)
}

func unmarshalResult(raw []byte) (Result, error) {
	var body storedResult
	if err := json.Unmarshal(raw, &body); err != nil {
		return Result{}, fmt.Errorf("optimization result: %w", err)
	}
	if body.Purchases == nil || body.Groups == nil {
		return Result{}, errors.New("optimization result is incomplete")
	}
	result := Result{
		Purchases: make([]Purchase, len(body.Purchases)),
		Groups:    make([]ResultGroup, len(body.Groups)),
	}
	for i, p := range body.Purchases {
		material, err := ParseMaterialID(p.MaterialID)
		if err != nil {
			return Result{}, err
		}
		length, err := solver.ParseLength(p.LengthIn.String())
		if err != nil {
			return Result{}, err
		}
		result.Purchases[i] = Purchase{
			Material:  material,
			Length:    length,
			Count:     p.Count,
			UnitCents: p.UnitCents,
			LineCents: p.LineCents,
		}
	}
	for i, g := range body.Groups {
		if g.Status != "exact" && g.Status != "feasible" {
			return Result{}, fmt.Errorf("optimization group status %q", g.Status)
		}
		section, err := parseSection(g.Section)
		if err != nil {
			return Result{}, err
		}
		waste, err := solver.ParseLength(g.WasteIn.String())
		if err != nil {
			return Result{}, err
		}
		if g.Boards == nil {
			return Result{}, errors.New("optimization group has no boards")
		}
		boards := make([]BoardCut, len(g.Boards))
		for j, b := range g.Boards {
			material, err := ParseMaterialID(b.MaterialID)
			if err != nil {
				return Result{}, err
			}
			length, err := solver.ParseLength(b.LengthIn.String())
			if err != nil {
				return Result{}, err
			}
			leftover, err := solver.ParseLength(b.LeftoverIn.String())
			if err != nil {
				return Result{}, err
			}
			if b.Cuts == nil {
				return Result{}, errors.New("optimization board has no cuts")
			}
			cuts := make([]Cut, len(b.Cuts))
			for k, c := range b.Cuts {
				span, err := solver.ParseLength(c.SpanIn.String())
				if err != nil {
					return Result{}, err
				}
				joint, err := solver.ParseLength(c.JointIn.String())
				if err != nil {
					return Result{}, err
				}
				cuts[k] = Cut{
					Piece:   c.PieceID,
					Segment: Segment{Index: c.Index, Of: c.Of},
					Span:    span,
					Joint:   joint,
				}
			}
			boards[j] = BoardCut{
				Material: material,
				Length:   length,
				Count:    b.Count,
				Cuts:     cuts,
				Leftover: solver.Leftover{Length: leftover, Kept: b.Kept},
			}
		}
		result.Groups[i] = ResultGroup{
			Section:   section,
			Status:    g.Status,
			CostCents: g.CostCents,
			Waste:     waste,
			Boards:    boards,
		}
	}
	return result, nil
}

func parseSection(raw string) (SectionKey, error) {
	thickness, width, ok := strings.Cut(raw, "x")
	if !ok || strings.Contains(width, "x") {
		return SectionKey{}, fmt.Errorf("section %q", raw)
	}
	t, err := solver.ParseLength(thickness)
	if err != nil {
		return SectionKey{}, err
	}
	w, err := solver.ParseLength(width)
	if err != nil {
		return SectionKey{}, err
	}
	return SectionKey{thickness: t, width: w}, nil
}

func marshalGaps(gaps []PriceGap) ([]byte, error) {
	if gaps == nil {
		return nil, nil
	}
	body := make([]storedGap, len(gaps))
	for i, gap := range gaps {
		body[i] = storedGap{
			MaterialID: gap.Material.String(),
			LengthIn:   json.Number(gap.Length.String()),
		}
	}
	return json.Marshal(body)
}

func unmarshalGaps(raw []byte) ([]PriceGap, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var body []storedGap
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("optimization error detail: %w", err)
	}
	if body == nil {
		return nil, nil
	}
	gaps := make([]PriceGap, len(body))
	for i, gap := range body {
		material, err := ParseMaterialID(gap.MaterialID)
		if err != nil {
			return nil, err
		}
		length, err := solver.ParseLength(gap.LengthIn.String())
		if err != nil {
			return nil, err
		}
		gaps[i] = PriceGap{Material: material, Length: length}
	}
	return gaps, nil
}
