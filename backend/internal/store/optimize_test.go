package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"lumbercalc/backend/internal/dbtest"
	"lumbercalc/backend/internal/solver"
	"lumbercalc/backend/internal/store"
)

func TestGetOptimizeInputResolvesFlags(t *testing.T) {
	pool := dbtest.Migrated(t)
	s := store.New(pool)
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

	in, err := s.GetOptimizeInput(ctx, owner, empty.ID, store.FlagChoice{})
	if err != nil {
		t.Fatal(err)
	}
	if !in.Flags.Kerf().IsZero() || in.Flags.Basis().String() != "nominal" {
		t.Fatalf("schema defaults: kerf %s basis %s", in.Flags.Kerf(), in.Flags.Basis())
	}
	if in.Design != empty.ID || in.Version != empty.Version {
		t.Fatalf("design %s version %d, saved %s version %d", in.Design, in.Version, empty.ID, empty.Version)
	}
	assertDocument(t, in.Document, store.Document{})
	sol, err := in.Solve(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(sol.Groups) != 0 {
		t.Fatalf("groups = %d, want 0", len(sol.Groups))
	}

	if _, err := pool.Exec(ctx, `
		UPDATE user_settings
		SET default_use_kerf = true, default_kerf_in = 0.0625
		WHERE user_id = $1
	`, owner.String()); err != nil {
		t.Fatal(err)
	}
	actual, err := store.ParseDimensionBasis("actual")
	if err != nil {
		t.Fatal(err)
	}
	in, err = s.GetOptimizeInput(ctx, owner, empty.ID, store.FlagChoice{Basis: &actual})
	if err != nil {
		t.Fatal(err)
	}
	if in.Flags.Kerf().String() != "0.0625" || in.Flags.Basis() != actual {
		t.Fatalf("overlay: kerf %s basis %s", in.Flags.Kerf(), in.Flags.Basis())
	}

	off := solver.Length{}
	in, err = s.GetOptimizeInput(ctx, owner, empty.ID, store.FlagChoice{Kerf: &off})
	if err != nil {
		t.Fatal(err)
	}
	if !in.Flags.Kerf().IsZero() {
		t.Fatalf("kerf off kept %s", in.Flags.Kerf())
	}
	if in.Flags.Basis().String() != "nominal" {
		t.Fatalf("basis = %s, want the settings basis", in.Flags.Basis())
	}

	missing, err := store.ParseDesignID("aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetOptimizeInput(ctx, owner, missing, store.FlagChoice{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing design err = %v, want ErrNotFound", err)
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
	if group.Cost() != 500 {
		t.Fatalf("2x4 cost = %d, want 500", group.Cost())
	}
	if group.Status() != solver.Exact {
		t.Fatalf("2x4 status = %v, want Exact", group.Status())
	}
	boards := group.Boards()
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
	if waste := eight.Waste(); !waste.IsZero() {
		t.Fatalf("2x8 waste = %s, want 0", waste)
	}
	eightBoards := eight.Boards()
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
	if counts := pieceIDCounts(dressed.Boards()); len(counts) != 1 || counts[dressedID] != 1 {
		t.Fatalf("dressed pieces = %v", counts)
	}
	if counts := pieceIDCounts(rough.Boards()); len(counts) != 1 || counts[roughID] != 1 {
		t.Fatalf("rough pieces = %v", counts)
	}

	nominal := solveBasis(t, s, owner, design.ID, "nominal")
	if got, want := sectionKeys(nominal), []string{"2x4"}; !sameStrings(got, want) {
		t.Fatalf("nominal keys = %v, want %v", got, want)
	}
	counts := pieceIDCounts(nominal.Groups[0].Boards())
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
	if g.Cost() != 1600 {
		t.Fatalf("cost = %d, want 1600", g.Cost())
	}
	bought := map[string]int{}
	for _, b := range g.Boards() {
		bought[b.Length.String()] += b.Count
	}
	if len(bought) != 1 || bought["96"] != 2 {
		t.Fatalf("boards = %v, want two 96 in boards", bought)
	}

	continuous := saveDocument(t, s, owner, "Continuous", spliceBeam(t, twoByFour.ID.String(), true))
	off := solver.Length{}
	in, err := s.GetOptimizeInput(ctx, owner, continuous.ID, store.FlagChoice{Kerf: &off})
	if err != nil {
		t.Fatal(err)
	}
	var infeasible *solver.InfeasibleError
	if _, err := in.Solve(ctx); !errors.As(err, &infeasible) {
		t.Fatalf("err = %v, want *solver.InfeasibleError", err)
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

func solveBasis(t *testing.T, s *store.Store, owner store.UserID, id store.DesignID, basis string) store.Solution {
	t.Helper()
	parsed, err := store.ParseDimensionBasis(basis)
	if err != nil {
		t.Fatal(err)
	}
	off := solver.Length{}
	in, err := s.GetOptimizeInput(context.Background(), owner, id, store.FlagChoice{Kerf: &off, Basis: &parsed})
	if err != nil {
		t.Fatal(err)
	}
	sol, err := in.Solve(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return sol
}

func sectionKeys(sol store.Solution) []string {
	keys := make([]string, len(sol.Groups))
	for i, g := range sol.Groups {
		keys[i] = g.Section.String()
	}
	return keys
}

func groupBySection(t *testing.T, sol store.Solution, key string) store.GroupPlan {
	t.Helper()
	for _, g := range sol.Groups {
		if g.Section.String() == key {
			return g
		}
	}
	t.Fatalf("no section %s in %v", key, sectionKeys(sol))
	return store.GroupPlan{}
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
