package cutlist

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"

	"lumbercalc/backend/internal/solver"
)

func TestExecuteRejectsAJSONNumberLength(t *testing.T) {
	const raw = `{"version":1,"basis":"nominal","kerfIn":0,"materials":[],"demands":[],"stock":[]}`
	stdout, stderr, code := Execute(context.Background(), []byte(raw))
	if code != 1 || len(stdout) != 0 || !bytes.Contains(stderr, []byte("kerfIn is not a string\n")) {
		t.Fatalf("code %d stdout %q stderr %q", code, stdout, stderr)
	}
}

func TestCheckRejectsADirectoryWithNoFixture(t *testing.T) {
	if err := Check(t.TempDir()); err == nil {
		t.Fatal("empty directory err = nil")
	}
}

func TestSplitPiece(t *testing.T) {
	stock := func(lengths ...string) solver.Length {
		t.Helper()
		var longest solver.Length
		for _, token := range lengths {
			length := mustLength(t, token)
			if length.Cmp(longest) > 0 {
				longest = length
			}
		}
		return longest
	}
	piece := func(length, waste string, continuous bool) Piece {
		return Piece{
			ID:          "beam",
			Length:      mustLength(t, length),
			Continuous:  continuous,
			SpliceWaste: mustLength(t, waste),
		}
	}
	cut := func(index, of int, span, joint string) Cut {
		return Cut{
			Demand: "beam",
			Index:  index,
			Of:     of,
			Span:   mustLength(t, span),
			Joint:  mustLength(t, joint),
		}
	}
	longest := stock("96", "120")
	for _, tc := range []struct {
		name       string
		piece      Piece
		longest    solver.Length
		want       []Cut
		demands    []string
		infeasible bool
	}{
		{
			name:    "continuous beam",
			piece:   piece("168", "6", true),
			longest: longest,
			want:    []Cut{cut(0, 1, "168", "0")},
			demands: []string{"168"},
		},
		{
			name:    "spliceable beam",
			piece:   piece("168", "6", false),
			longest: longest,
			want:    []Cut{cut(0, 2, "87", "0"), cut(1, 2, "81", "6")},
			demands: []string{"87", "87"},
		},
		{
			name:    "spliceable beam, two splices",
			piece:   piece("300", "6", false),
			longest: longest,
			want:    []Cut{cut(0, 3, "104", "0"), cut(1, 3, "98", "6"), cut(2, 3, "98", "6")},
			demands: []string{"104", "104", "104"},
		},
		{
			name:    "spliceable beam, odd total",
			piece:   piece("100", "1", false),
			longest: stock("60"),
			want:    []Cut{cut(0, 2, "50.5", "0"), cut(1, 2, "49.5", "1")},
			demands: []string{"50.5", "50.5"},
		},
		{
			name:    "spliceable beam that fits the longest stock",
			piece:   piece("120", "6", false),
			longest: longest,
			want:    []Cut{cut(0, 1, "120", "0")},
			demands: []string{"120"},
		},
		{
			name:    "continuous beam with no stock",
			piece:   piece("168", "6", true),
			longest: solver.Length{},
			want:    []Cut{cut(0, 1, "168", "0")},
			demands: []string{"168"},
		},
		{name: "no stock", piece: piece("168", "6", false), infeasible: true},
		{name: "waste as long as the longest stock", piece: piece("168", "120", false), longest: longest, infeasible: true},
		{name: "more than 64 segments", piece: piece("10000", "6", false), longest: stock("96"), infeasible: true},
		{name: "spliced length overflows", piece: piece("9223372036854.775807", "1", false), longest: stock("9223372036854"), infeasible: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := splitPiece(tc.piece, tc.longest)
			if tc.infeasible {
				if !errors.Is(err, ErrInfeasible) || got != nil {
					t.Fatalf("err = %v, cuts = %v, want ErrInfeasible", err, got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("cuts = %+v, want %+v", got, tc.want)
			}
			demands := make([]string, len(got))
			for i, c := range got {
				length, ok := c.Span.Add(c.Joint)
				if !ok {
					t.Fatal("span plus joint overflows")
				}
				demands[i] = length.String()
			}
			if !slices.Equal(demands, tc.demands) {
				t.Fatalf("demands = %v, want %v", demands, tc.demands)
			}
		})
	}
}

func TestRunBuysTwoShortBoardsForASplice(t *testing.T) {
	result, err := Run(context.Background(), beamJob(t, false))
	if err != nil {
		t.Fatal(err)
	}
	if result.Cost != 1600 || len(result.Groups) != 1 {
		t.Fatalf("cost %d groups %d", result.Cost, len(result.Groups))
	}
	group := result.Groups[0]
	if group.Status() != "exact" || group.Cost != 1600 {
		t.Fatalf("status %s cost %d", group.Status(), group.Cost)
	}
	if len(group.Purchases) != 1 || group.Purchases[0].Length.String() != "96" || group.Purchases[0].Count != 2 {
		t.Fatalf("purchases = %+v", group.Purchases)
	}
	var spans []string
	for _, board := range group.Boards {
		if board.Length.String() != "96" {
			t.Fatalf("board length %s", board.Length)
		}
		for _, cut := range board.Cuts {
			spans = append(spans, cut.Span.String()+"+"+cut.Joint.String())
		}
	}
	want := []string{"87+0", "81+6"}
	if !slices.Equal(spans, want) {
		t.Fatalf("cuts = %v, want %v", spans, want)
	}
}

func TestRunRejectsAContinuousBeam(t *testing.T) {
	_, err := Run(context.Background(), beamJob(t, true))
	if !errors.Is(err, ErrInfeasible) {
		t.Fatalf("err = %v, want ErrInfeasible", err)
	}
}

func beamJob(t *testing.T, continuous bool) Job {
	t.Helper()
	basis, err := ParseBasis("nominal")
	if err != nil {
		t.Fatal(err)
	}
	return Job{
		Basis: basis,
		Materials: []Material{{
			ID:      "2x4",
			Nominal: Size{Thickness: mustLength(t, "2"), Width: mustLength(t, "4")},
			Dressed: Size{Thickness: mustLength(t, "1.5"), Width: mustLength(t, "3.5")},
			Rough:   Size{Thickness: mustLength(t, "1.75"), Width: mustLength(t, "3.5")},
		}},
		Demands: []Piece{{
			ID:          "beam",
			Material:    "2x4",
			Length:      mustLength(t, "168"),
			Continuous:  continuous,
			SpliceWaste: mustLength(t, "6"),
		}},
		Stock: []Offer{
			{Material: "2x4", Length: mustLength(t, "96"), PriceCents: 800},
			{Material: "2x4", Length: mustLength(t, "120"), PriceCents: 1100},
		},
	}
}

func mustLength(t *testing.T, token string) solver.Length {
	t.Helper()
	length, err := solver.ParseLength(token)
	if err != nil {
		t.Fatal(err)
	}
	return length
}
