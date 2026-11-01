package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"lumbercalc/backend/internal/dbtest"
	"lumbercalc/backend/internal/solver"
	"lumbercalc/backend/internal/store"
)

func TestOptimizeResolvesFlagsForAnEmptyDesign(t *testing.T) {
	pool := dbtest.Migrated(t)
	s := store.New(pool)
	solves := store.CountSolves(s)
	ctx := context.Background()
	owner := testUser(t, s, "user_optimize_flags")
	name, err := store.ParseName("Bench")
	if err != nil {
		t.Fatal(err)
	}
	empty, err := s.Save(ctx, owner, store.CreateDraft{
		Name:     name,
		Document: store.Document{},
	})
	if err != nil {
		t.Fatal(err)
	}

	run, err := s.Optimize(ctx, owner, empty.ID, store.FlagChoice{})
	if err != nil {
		t.Fatal(err)
	}
	assertFailed(t, run, store.FailureEmptyDesign, nil)
	again, err := s.Optimize(ctx, owner, empty.ID, store.FlagChoice{})
	if err != nil {
		t.Fatal(err)
	}
	if again.ID() == run.ID() || again.Input() != run.Input() {
		t.Fatalf("second run %s %s, first %s %s", again.ID(), again.Input(), run.ID(), run.Input())
	}
	assertFailed(t, again, store.FailureEmptyDesign, nil)
	got, err := s.GetOptimization(ctx, owner, run.ID())
	if err != nil {
		t.Fatal(err)
	}
	sameRun(t, got, run)
	other := testUser(t, s, "user_optimize_flags_other")
	if _, err := s.GetOptimization(ctx, other, run.ID()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other owner err = %v, want ErrNotFound", err)
	}

	if _, err := pool.Exec(ctx, `
		UPDATE user_settings
		SET default_use_kerf = true, default_kerf_in = 0.0625
		WHERE user_id = $1
	`, owner.String()); err != nil {
		t.Fatal(err)
	}
	withKerf, err := s.Optimize(ctx, owner, empty.ID, store.FlagChoice{})
	if err != nil {
		t.Fatal(err)
	}
	if withKerf.Input() == run.Input() {
		t.Fatal("settings kerf did not change the input hash")
	}
	actual, err := store.ParseDimensionBasis("actual")
	if err != nil {
		t.Fatal(err)
	}
	withBasis, err := s.Optimize(ctx, owner, empty.ID, store.FlagChoice{Basis: &actual})
	if err != nil {
		t.Fatal(err)
	}
	if withBasis.Input() == withKerf.Input() {
		t.Fatal("basis overlay did not change the input hash")
	}
	off := solver.Length{}
	kerfOff, err := s.Optimize(ctx, owner, empty.ID, store.FlagChoice{Kerf: &off})
	if err != nil {
		t.Fatal(err)
	}
	if kerfOff.Input() == withKerf.Input() || kerfOff.Input() != run.Input() {
		t.Fatalf("kerf off hash %s, settings hash %s, default hash %s", kerfOff.Input(), withKerf.Input(), run.Input())
	}

	missing, err := store.ParseDesignID("aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Optimize(ctx, owner, missing, store.FlagChoice{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing design err = %v, want ErrNotFound", err)
	}
	if n := solves.Load(); n != 0 {
		t.Fatalf("solves = %d, want 0", n)
	}
	if n := optimizationRunCount(t, pool, empty.ID); n != 5 {
		t.Fatalf("optimization_runs = %d, want 5", n)
	}
}

func TestOptimizeReusesAPlanForTheSameInput(t *testing.T) {
	pool := dbtest.Migrated(t)
	s := store.New(pool)
	solves := store.CountSolves(s)
	ctx := context.Background()
	owner := testUser(t, s, "user_optimize_cache")
	listed, err := s.ListMaterials(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	twoByFour := systemMaterial(t, listed, "2x4")
	doc := documentFromPieces(t, pieceJSON("00000000-0000-4000-8000-000000000201", twoByFour.ID.String(), "30", false))
	design := saveDocument(t, s, owner, "Cached", doc)
	createPrice(t, s, owner, twoByFour.ID, "96", "800")

	first := optimizeBasis(t, s, owner, design.ID, "nominal")
	if n := solves.Load(); n != 1 {
		t.Fatalf("first call solves = %d, want 1", n)
	}
	second := optimizeBasis(t, s, owner, design.ID, "nominal")
	if n := solves.Load(); n != 1 {
		t.Fatalf("repeat call solves = %d, want 1", n)
	}
	if second.ID() == first.ID() || second.Input() != first.Input() {
		t.Fatalf("runs %s %s and %s %s, want two ids with one hash", first.ID(), first.Input(), second.ID(), second.Input())
	}
	if cost := runCost(t, first); cost != 800 || runCost(t, second) != 800 {
		t.Fatalf("costs = %d and %d, want 800", cost, runCost(t, second))
	}
	if got := groupBySection(t, runResult(t, second), "2x4").CostCents; got != 800 {
		t.Fatalf("replayed 2x4 cost = %d, want 800", got)
	}
	got, err := s.GetOptimization(ctx, owner, first.ID())
	if err != nil {
		t.Fatal(err)
	}
	sameRun(t, got, first)
	stranger := testUser(t, s, "user_optimize_cache_stranger")
	if _, err := s.GetOptimization(ctx, stranger, first.ID()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other owner err = %v, want ErrNotFound", err)
	}
	bought := runResult(t, first)
	if len(bought.Purchases) != 1 || bought.Purchases[0].Count != 1 || bought.Purchases[0].LineCents != 800 {
		t.Fatalf("purchases = %+v", bought.Purchases)
	}
	if len(bought.Groups) != 1 || len(bought.Groups[0].Boards) != 1 || bought.Groups[0].Boards[0].Count != 1 {
		t.Fatalf("groups = %+v", bought.Groups)
	}
	assertRuns(t, pool, design.ID, first.Input().String(), first.Input().String())

	createPrice(t, s, owner, twoByFour.ID, "120", "700")
	repriced := optimizeBasis(t, s, owner, design.ID, "nominal")
	if n := solves.Load(); n != 2 {
		t.Fatalf("repriced solves = %d, want 2", n)
	}
	if repriced.Input() == first.Input() || runCost(t, repriced) != 700 {
		t.Fatalf("repriced hash %s cost %d", repriced.Input(), runCost(t, repriced))
	}

	other := testUser(t, s, "user_optimize_cache_other")
	otherDesign := saveDocument(t, s, other, "Cached", doc)
	createPrice(t, s, other, twoByFour.ID, "96", "900")
	theirs := optimizeBasis(t, s, other, otherDesign.ID, "nominal")
	if n := solves.Load(); n != 3 {
		t.Fatalf("other user solves = %d, want 3", n)
	}
	if theirs.Input() == first.Input() || theirs.Input() == repriced.Input() || runCost(t, theirs) != 900 {
		t.Fatalf("other user hash %s cost %d", theirs.Input(), runCost(t, theirs))
	}
	assertRuns(t, pool, otherDesign.ID, theirs.Input().String())
}

// assertRuns checks the design's runs in insert order. Each is a succeeded row with one 2x4 group.
func assertRuns(t *testing.T, pool *pgxpool.Pool, design store.DesignID, hashes ...string) {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT input_hash, status, result->'groups'->0->>'section'
		FROM optimization_runs WHERE design_id = $1 ORDER BY created_at, id`, design.String())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var hash, status, section string
		if err := rows.Scan(&hash, &status, &section); err != nil {
			t.Fatal(err)
		}
		if status != "succeeded" || section != "2x4" {
			t.Fatalf("run status %s section %s", status, section)
		}
		got = append(got, hash)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !sameStrings(got, hashes) {
		t.Fatalf("run hashes = %v, want %v", got, hashes)
	}
}

func TestParseKerf(t *testing.T) {
	for _, raw := range []string{"0", "-1", "0.0000001"} {
		if _, err := store.ParseKerf(raw); !errors.Is(err, store.ErrBadKerf) {
			t.Fatalf("ParseKerf(%q) err = %v, want ErrBadKerf", raw, err)
		}
	}
	eighth, err := store.ParseKerf("0.125")
	if err != nil {
		t.Fatal(err)
	}
	same, err := store.ParseKerf("1.25e-1")
	if err != nil {
		t.Fatal(err)
	}
	if eighth != same {
		t.Fatalf("ParseKerf(0.125) = %s, ParseKerf(1.25e-1) = %s", eighth, same)
	}
}

func TestNewOptimizeFlagsRejectsAZeroBasis(t *testing.T) {
	if _, err := store.NewOptimizeFlags(solver.Length{}, store.DimensionBasis{}); !errors.Is(err, store.ErrBadDimensionBasis) {
		t.Fatalf("err = %v", err)
	}
	basis, err := store.ParseDimensionBasis("nominal")
	if err != nil {
		t.Fatal(err)
	}
	flags, err := store.NewOptimizeFlags(solver.Length{}, basis)
	if err != nil {
		t.Fatal(err)
	}
	if !flags.Kerf().IsZero() || flags.Basis() != basis {
		t.Fatalf("kerf %s basis %s", flags.Kerf(), flags.Basis())
	}
}

func TestParseDimensionBasis(t *testing.T) {
	for _, raw := range []string{"Actual", ""} {
		if _, err := store.ParseDimensionBasis(raw); !errors.Is(err, store.ErrBadDimensionBasis) {
			t.Fatalf("ParseDimensionBasis(%q) err = %v, want ErrBadDimensionBasis", raw, err)
		}
	}
}

func TestSolveGroupsByCrossSection(t *testing.T) {
	pool := dbtest.Migrated(t)
	s := store.New(pool)
	ctx := context.Background()
	owner := testUser(t, s, "user_optimize_sections")
	listed, err := s.ListMaterials(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	twoByFour := systemMaterial(t, listed, "2x4")
	twoBySix := systemMaterial(t, listed, "2x6")
	twoByEight := systemMaterial(t, listed, "2x8")
	owned, err := s.CreateMaterial(ctx, owner, lumberInput(t, "2x4", "  "))
	if err != nil {
		t.Fatal(err)
	}

	const (
		pieceA = "00000000-0000-4000-8000-000000000001"
		pieceB = "00000000-0000-4000-8000-000000000002"
		pieceC = "00000000-0000-4000-8000-000000000003"
		pieceD = "00000000-0000-4000-8000-000000000004"
	)
	doc := documentFromPieces(t,
		pieceJSON(pieceA, twoByFour.ID.String(), "30", false),
		pieceJSON(pieceB, owned.ID.String(), "30", false),
		pieceJSON(pieceC, twoByEight.ID.String(), "10.000001", false),
		pieceJSON(pieceD, twoBySix.ID.String(), "20", false),
	)
	design := saveDocument(t, s, owner, "Sections", doc)
	createPrice(t, s, owner, twoByFour.ID, "96", "800")
	createPrice(t, s, owner, owned.ID, "96", "500")
	createPrice(t, s, owner, twoByEight.ID, "10.000001", "900")
	createPrice(t, s, owner, twoBySix.ID, "96", "50")
	createPrice(t, s, owner, twoBySix.ID, "120", "100")

	nominal := solveBasis(t, s, owner, design.ID, "nominal")
	if got, want := sectionKeys(nominal), []string{"2x4", "2x6", "2x8"}; !sameStrings(got, want) {
		t.Fatalf("nominal keys = %v, want %v", got, want)
	}
	actual := solveBasis(t, s, owner, design.ID, "actual")
	if got, want := sectionKeys(actual), []string{"1.5x3.5", "1.5x5.5", "1.5x7.25"}; !sameStrings(got, want) {
		t.Fatalf("actual keys = %v, want %v", got, want)
	}

	group := groupBySection(t, nominal, "2x4")
	if group.CostCents != 500 {
		t.Fatalf("2x4 cost = %d, want 500", group.CostCents)
	}
	if group.Status != "exact" {
		t.Fatalf("2x4 status = %s, want exact", group.Status)
	}
	boards := group.Boards
	if len(boards) != 1 {
		t.Fatalf("2x4 boards = %d, want 1", len(boards))
	}
	board := boards[0]
	if board.Material != owned.ID {
		t.Fatalf("2x4 material = %s, want owned %s", board.Material, owned.ID)
	}
	if board.Length.String() != "96" || board.Count != 1 {
		t.Fatalf("2x4 board length %s count %d", board.Length, board.Count)
	}
	if counts := pieceIDCounts(boards); counts[pieceA] != 1 || counts[pieceB] != 1 || len(board.Cuts) != 2 {
		t.Fatalf("2x4 cuts = %v", board.Cuts)
	}

	eight := groupBySection(t, nominal, "2x8")
	if waste := eight.Waste; !waste.IsZero() {
		t.Fatalf("2x8 waste = %s, want 0", waste)
	}
	eightBoards := eight.Boards
	if len(eightBoards) != 1 || eightBoards[0].Length.String() != "10.000001" || eightBoards[0].Material != twoByEight.ID {
		t.Fatalf("2x8 boards = %+v", eightBoards)
	}
}

func TestSolveSeparatesRoughCut(t *testing.T) {
	pool := dbtest.Migrated(t)
	s := store.New(pool)
	ctx := context.Background()
	owner := testUser(t, s, "user_optimize_rough")
	listed, err := s.ListMaterials(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	twoByFour := systemMaterial(t, listed, "2x4")
	const (
		roughID   = "00000000-0000-4000-8000-000000000011"
		dressedID = "00000000-0000-4000-8000-000000000012"
	)
	doc := documentFromPieces(t,
		pieceJSON(roughID, twoByFour.ID.String(), "48", true),
		pieceJSON(dressedID, twoByFour.ID.String(), "36", false),
	)
	design := saveDocument(t, s, owner, "Rough", doc)
	createPrice(t, s, owner, twoByFour.ID, "96", "400")

	actual := solveBasis(t, s, owner, design.ID, "actual")
	if got, want := sectionKeys(actual), []string{"1.5x3.5", "1.75x3.5"}; !sameStrings(got, want) {
		t.Fatalf("actual keys = %v, want %v", got, want)
	}
	dressed := groupBySection(t, actual, "1.5x3.5")
	rough := groupBySection(t, actual, "1.75x3.5")
	if counts := pieceIDCounts(dressed.Boards); len(counts) != 1 || counts[dressedID] != 1 {
		t.Fatalf("dressed pieces = %v", counts)
	}
	if counts := pieceIDCounts(rough.Boards); len(counts) != 1 || counts[roughID] != 1 {
		t.Fatalf("rough pieces = %v", counts)
	}

	nominal := solveBasis(t, s, owner, design.ID, "nominal")
	if got, want := sectionKeys(nominal), []string{"2x4"}; !sameStrings(got, want) {
		t.Fatalf("nominal keys = %v, want %v", got, want)
	}
	counts := pieceIDCounts(nominal.Groups[0].Boards)
	if counts[roughID] != 1 || counts[dressedID] != 1 || len(counts) != 2 {
		t.Fatalf("nominal pieces = %v", counts)
	}
}

func TestSolveSplicesOnlyASpliceableLength(t *testing.T) {
	pool := dbtest.Migrated(t)
	s := store.New(pool)
	ctx := context.Background()
	owner := testUser(t, s, "user_optimize_splice")
	listed, err := s.ListMaterials(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	twoByFour := systemMaterial(t, listed, "2x4")
	createPrice(t, s, owner, twoByFour.ID, "96", "800")
	createPrice(t, s, owner, twoByFour.ID, "120", "1100")

	spliced := saveDocument(t, s, owner, "Spliced", spliceBeam(t, twoByFour.ID.String(), false))
	g := groupBySection(t, solveBasis(t, s, owner, spliced.ID, "nominal"), "2x4")
	if g.CostCents != 1600 {
		t.Fatalf("cost = %d, want 1600", g.CostCents)
	}
	bought := map[string]int{}
	for _, b := range g.Boards {
		bought[b.Length.String()] += b.Count
	}
	if len(bought) != 1 || bought["96"] != 2 {
		t.Fatalf("boards = %v, want two 96 in boards", bought)
	}

	continuous := saveDocument(t, s, owner, "Continuous", spliceBeam(t, twoByFour.ID.String(), true))
	solves := store.CountSolves(s)
	off := solver.Length{}
	var first store.Run
	for i := range 2 {
		run, err := s.Optimize(ctx, owner, continuous.ID, store.FlagChoice{Kerf: &off})
		if err != nil {
			t.Fatal(err)
		}
		assertFailed(t, run, store.FailureInfeasible, nil)
		if i == 0 {
			first = run
		}
	}
	if n := solves.Load(); n != 2 {
		t.Fatalf("solves = %d, want a new search after each failure", n)
	}
	if n := optimizationRunCount(t, pool, continuous.ID); n != 2 {
		t.Fatalf("optimization_runs = %d, want 2", n)
	}
	got, err := s.GetOptimization(ctx, owner, first.ID())
	if err != nil {
		t.Fatal(err)
	}
	sameRun(t, got, first)
	if detail := failedDetail(t, pool, first.ID()); detail != nil {
		t.Fatalf("error_detail = %v, want null", detail)
	}
}

func TestOptimizeRecordsMissingPricesForEveryUnpricedGroup(t *testing.T) {
	pool := dbtest.Migrated(t)
	s := store.New(pool)
	solves := store.CountSolves(s)
	ctx := context.Background()
	owner := testUser(t, s, "user_optimize_gaps")
	listed, err := s.ListMaterials(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	twoByFour := systemMaterial(t, listed, "2x4")
	twoBySix := systemMaterial(t, listed, "2x6")
	doc := documentFromPieces(t,
		pieceJSON("00000000-0000-4000-8000-000000000301", twoByFour.ID.String(), "30", false),
		pieceJSON("00000000-0000-4000-8000-000000000302", twoByFour.ID.String(), "30", false),
		pieceJSON("00000000-0000-4000-8000-000000000303", twoByFour.ID.String(), "48", false),
		pieceJSON("00000000-0000-4000-8000-000000000304", twoBySix.ID.String(), "20", false),
	)
	design := saveDocument(t, s, owner, "Gaps", doc)
	run, err := s.Optimize(ctx, owner, design.ID, store.FlagChoice{})
	if err != nil {
		t.Fatal(err)
	}
	want := []store.PriceGap{
		{Material: twoByFour.ID, Length: mustLength(t, "30")},
		{Material: twoByFour.ID, Length: mustLength(t, "48")},
		{Material: twoBySix.ID, Length: mustLength(t, "20")},
	}
	slices.SortFunc(want, func(a, b store.PriceGap) int {
		if c := strings.Compare(a.Material.String(), b.Material.String()); c != 0 {
			return c
		}
		return a.Length.Cmp(b.Length)
	})
	assertFailed(t, run, store.FailureMissingPrices, want)
	if n := optimizationRunCount(t, pool, design.ID); n != 1 {
		t.Fatalf("optimization_runs = %d, want 1", n)
	}
	got, err := s.GetOptimization(ctx, owner, run.ID())
	if err != nil {
		t.Fatal(err)
	}
	sameRun(t, got, run)

	priced := documentFromPieces(t,
		pieceJSON("00000000-0000-4000-8000-000000000311", twoByFour.ID.String(), "168", false),
		pieceJSON("00000000-0000-4000-8000-000000000312", twoBySix.ID.String(), "24", false),
	)
	mixed := saveDocument(t, s, owner, "Mixed", priced)
	createPrice(t, s, owner, twoByFour.ID, "96", "800")
	mixedRun, err := s.Optimize(ctx, owner, mixed.ID, store.FlagChoice{})
	if err != nil {
		t.Fatal(err)
	}
	assertFailed(t, mixedRun, store.FailureMissingPrices, []store.PriceGap{
		{Material: twoBySix.ID, Length: mustLength(t, "24")},
	})
	if n := solves.Load(); n != 0 {
		t.Fatalf("solves = %d, want 0", n)
	}
}

func TestGetOptimizationHidesAPendingRow(t *testing.T) {
	pool := dbtest.Migrated(t)
	s := store.New(pool)
	ctx := context.Background()
	owner := testUser(t, s, "user_optimize_pending")
	name, err := store.ParseName("Pending")
	if err != nil {
		t.Fatal(err)
	}
	empty, err := s.Save(ctx, owner, store.CreateDraft{Name: name, Document: store.Document{}})
	if err != nil {
		t.Fatal(err)
	}
	var raw string
	err = pool.QueryRow(ctx, `
		INSERT INTO optimization_runs (owner_id, design_id, input_hash, status)
		VALUES ($1, $2, $3, 'pending')
		RETURNING id
	`, owner.String(), empty.ID.String(), strings.Repeat("ab", 32)).Scan(&raw)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := store.ParseOptimizationRunID(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetOptimization(ctx, owner, pending); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("pending err = %v, want ErrNotFound", err)
	}
	run, err := s.Optimize(ctx, owner, empty.ID, store.FlagChoice{})
	if err != nil {
		t.Fatal(err)
	}
	if run.ID() == pending {
		t.Fatal("optimize finished the pending row")
	}
	assertFailed(t, run, store.FailureEmptyDesign, nil)
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM optimization_runs WHERE id = $1`, raw).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "pending" {
		t.Fatalf("pending status = %s", status)
	}
}

func TestOptimizeRecordsAnUncoveredSpanAsInfeasible(t *testing.T) {
	pool := dbtest.Migrated(t)
	s := store.New(pool)
	solves := store.CountSolves(s)
	ctx := context.Background()
	owner := testUser(t, s, "user_optimize_uncovered")
	listed, err := s.ListMaterials(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	twoByFour := systemMaterial(t, listed, "2x4")
	createPrice(t, s, owner, twoByFour.ID, "96", "800")
	const id = "00000000-0000-4000-8000-000000000401"
	raw := fmt.Sprintf(`{"schemaVersion":1,"units":"in",
		"pieces":[{"id":"%[1]s","name":"beam","materialId":"%[2]s","lengthIn":168,
			"continuity":{"x":false,"y":false,"z":false},
			"transform":{"positionIn":[0,0,0],"rotationDeg":[0,0,0]}}],
		"connections":[{"id":"splice-1","pieceAId":"%[1]s","pieceBId":"%[1]s",
			"joinType":"lap","faceA":"end","faceB":"end","wasteIn":100}]}`, id, twoByFour.ID.String())
	var doc store.Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	design := saveDocument(t, s, owner, "Uncovered", doc)
	run, err := s.Optimize(ctx, owner, design.ID, store.FlagChoice{})
	if err != nil {
		t.Fatal(err)
	}
	assertFailed(t, run, store.FailureInfeasible, nil)
	if n := solves.Load(); n != 0 {
		t.Fatalf("solves = %d, want 0", n)
	}
	if detail := failedDetail(t, pool, run.ID()); detail != nil {
		t.Fatalf("error_detail = %v, want null", detail)
	}
}

func spliceBeam(t *testing.T, materialID string, continuous bool) store.Document {
	t.Helper()
	const id = "00000000-0000-4000-8000-000000000101"
	raw := fmt.Sprintf(`{"schemaVersion":1,"units":"in",
		"pieces":[{"id":"%[1]s","name":"beam","materialId":"%[2]s","lengthIn":168,
			"continuity":{"x":%[3]t,"y":false,"z":false},
			"transform":{"positionIn":[0,0,0],"rotationDeg":[0,0,0]}}],
		"connections":[{"id":"splice-1","pieceAId":"%[1]s","pieceBId":"%[1]s",
			"joinType":"lap","faceA":"end","faceB":"end","wasteIn":6}]}`, id, materialID, continuous)
	var doc store.Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func systemMaterial(t *testing.T, rows []store.Material, name string) store.Material {
	t.Helper()
	for _, row := range rows {
		if row.System && row.Name.String() == name {
			return row
		}
	}
	t.Fatalf("no system material %s", name)
	return store.Material{}
}

func pieceJSON(id, materialID, length string, rough bool) string {
	roughJSON := ""
	if rough {
		roughJSON = `"roughCut":true,`
	}
	return fmt.Sprintf(`{"id":"%s","name":"piece","materialId":"%s",%s"lengthIn":%s,"continuity":{"x":true,"y":false,"z":false},"transform":{"positionIn":[0,0,0],"rotationDeg":[0,0,0]}}`, id, materialID, roughJSON, length)
}

func documentFromPieces(t *testing.T, pieces ...string) store.Document {
	t.Helper()
	raw := `{"schemaVersion":1,"units":"in","pieces":[` + strings.Join(pieces, ",") + `],"connections":[]}`
	var doc store.Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func saveDocument(t *testing.T, s *store.Store, owner store.UserID, name string, doc store.Document) store.Design {
	t.Helper()
	parsed, err := store.ParseName(name)
	if err != nil {
		t.Fatal(err)
	}
	design, err := s.Save(context.Background(), owner, store.CreateDraft{Name: parsed, Document: doc})
	if err != nil {
		t.Fatal(err)
	}
	return design
}

func createPrice(t *testing.T, s *store.Store, owner store.UserID, material store.MaterialID, length, cents string) {
	t.Helper()
	parsed, err := store.ParseCents(cents)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePrice(context.Background(), owner, store.PriceKey{
		Material: material,
		Length:   mustInches(t, length),
	}, parsed); err != nil {
		t.Fatal(err)
	}
}

func solveBasis(t *testing.T, s *store.Store, owner store.UserID, id store.DesignID, basis string) store.Result {
	t.Helper()
	return runResult(t, optimizeBasis(t, s, owner, id, basis))
}

func optimizeBasis(t *testing.T, s *store.Store, owner store.UserID, id store.DesignID, basis string) store.Run {
	t.Helper()
	parsed, err := store.ParseDimensionBasis(basis)
	if err != nil {
		t.Fatal(err)
	}
	off := solver.Length{}
	run, err := s.Optimize(context.Background(), owner, id, store.FlagChoice{Kerf: &off, Basis: &parsed})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := run.Result(); !ok {
		t.Fatal("run failed")
	}
	return run
}

func runResult(t *testing.T, run store.Run) store.Result {
	t.Helper()
	result, _, ok := run.Result()
	if !ok {
		t.Fatal("run failed")
	}
	return result
}

func runCost(t *testing.T, run store.Run) int32 {
	t.Helper()
	_, cost, ok := run.Result()
	if !ok {
		t.Fatal("run failed")
	}
	return cost
}

func sectionKeys(result store.Result) []string {
	keys := make([]string, len(result.Groups))
	for i, g := range result.Groups {
		keys[i] = g.Section.String()
	}
	return keys
}

func groupBySection(t *testing.T, result store.Result, key string) store.ResultGroup {
	t.Helper()
	for _, g := range result.Groups {
		if g.Section.String() == key {
			return g
		}
	}
	t.Fatalf("no section %s in %v", key, sectionKeys(result))
	return store.ResultGroup{}
}

func assertFailed(t *testing.T, run store.Run, code store.FailureCode, gaps []store.PriceGap) {
	t.Helper()
	if run.Status() != store.StatusFailed {
		t.Fatalf("status = %s", run.Status())
	}
	failure, ok := run.Failure()
	if !ok || failure.Code != code || !sameGaps(failure.Gaps, gaps) {
		t.Fatalf("failure = %+v, want %s %+v", failure, code, gaps)
	}
	if _, _, ok := run.Result(); ok {
		t.Fatal("failed run has a result")
	}
}

func sameGaps(got, want []store.PriceGap) bool {
	if len(got) != len(want) || (got == nil) != (want == nil) {
		return false
	}
	for i := range got {
		if got[i].Material != want[i].Material || got[i].Length != want[i].Length {
			return false
		}
	}
	return true
}

func sameRun(t *testing.T, got, want store.Run) {
	t.Helper()
	if got.ID() != want.ID() || got.Design() != want.Design() || got.Input() != want.Input() || got.Status() != want.Status() {
		t.Fatalf("identity got %s %s %s %s", got.ID(), got.Design(), got.Input(), got.Status())
	}
	if !got.CreatedAt().Equal(want.CreatedAt()) || !got.FinishedAt().Equal(want.FinishedAt()) {
		t.Fatalf("times got %s %s", got.CreatedAt(), got.FinishedAt())
	}
	gf, gok := got.Failure()
	wf, wok := want.Failure()
	if gok != wok || gf.Code != wf.Code || !sameGaps(gf.Gaps, wf.Gaps) {
		t.Fatalf("failure got %+v want %+v", gf, wf)
	}
	gr, gc, grok := got.Result()
	wr, wc, wrok := want.Result()
	if grok != wrok || gc != wc || !reflect.DeepEqual(gr, wr) {
		t.Fatalf("result cost %d %d", gc, wc)
	}
}

func mustLength(t *testing.T, raw string) solver.Length {
	t.Helper()
	length, err := solver.ParseLength(raw)
	if err != nil {
		t.Fatal(err)
	}
	return length
}

func failedDetail(t *testing.T, pool *pgxpool.Pool, id store.OptimizationRunID) []byte {
	t.Helper()
	var detail []byte
	err := pool.QueryRow(context.Background(), `SELECT error_detail FROM optimization_runs WHERE id = $1`, id.String()).Scan(&detail)
	if err != nil {
		t.Fatal(err)
	}
	return detail
}

func pieceIDCounts(boards []store.BoardCut) map[string]int {
	counts := map[string]int{}
	for _, board := range boards {
		for _, cut := range board.Cuts {
			counts[cut.Piece]++
		}
	}
	return counts
}
