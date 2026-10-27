package store

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"lumbercalc/backend/internal/solver"
)

const (
	beamID  = "00000000-0000-4000-8000-000000000101"
	railID  = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	stileID = "00000000-0000-4000-8000-000000000002"
)

func TestCutsHonorLengthContinuity(t *testing.T) {
	stock := cutStock(t, "96", "120")
	for _, tc := range []struct {
		name       string
		lengthIn   string
		continuity string
		waste      string
		stock      []solver.Stock
		want       []Cut
		demands    []string
	}{
		{
			name: "continuous beam", lengthIn: "168", continuity: `{"x":true,"y":false,"z":false}`, waste: "6", stock: stock,
			want:    []Cut{beamCut(t, 0, 1, "168", "0")},
			demands: []string{"168"},
		},
		{
			name: "spliceable beam", lengthIn: "168", continuity: `{"x":false,"y":false,"z":false}`, waste: "6", stock: stock,
			want:    []Cut{beamCut(t, 0, 2, "87", "0"), beamCut(t, 1, 2, "81", "6")},
			demands: []string{"87", "87"},
		},
		{
			name: "continuous beam, cross flags flipped", lengthIn: "168", continuity: `{"x":true,"y":true,"z":true}`, waste: "6", stock: stock,
			want:    []Cut{beamCut(t, 0, 1, "168", "0")},
			demands: []string{"168"},
		},
		{
			name: "spliceable beam, cross flags flipped", lengthIn: "168", continuity: `{"x":false,"y":true,"z":true}`, waste: "6", stock: stock,
			want:    []Cut{beamCut(t, 0, 2, "87", "0"), beamCut(t, 1, 2, "81", "6")},
			demands: []string{"87", "87"},
		},
		{
			name: "spliceable beam, two splices", lengthIn: "300", continuity: `{"x":false,"y":false,"z":false}`, waste: "6", stock: stock,
			want:    []Cut{beamCut(t, 0, 3, "104", "0"), beamCut(t, 1, 3, "98", "6"), beamCut(t, 2, 3, "98", "6")},
			demands: []string{"104", "104", "104"},
		},
		{
			name: "spliceable beam, odd total", lengthIn: "100", continuity: `{"x":false,"y":false,"z":false}`, waste: "1", stock: cutStock(t, "60"),
			want:    []Cut{beamCut(t, 0, 2, "50.5", "0"), beamCut(t, 1, 2, "49.5", "1")},
			demands: []string{"50.5", "50.5"},
		},
		{
			name: "spliceable beam that fits the longest stock", lengthIn: "120", continuity: `{"x":false,"y":false,"z":false}`, waste: "6", stock: stock,
			want:    []Cut{beamCut(t, 0, 1, "120", "0")},
			demands: []string{"120"},
		},
		{
			name: "continuous beam with no stock", lengthIn: "168", continuity: `{"x":true,"y":false,"z":false}`, waste: "6",
			want:    []Cut{beamCut(t, 0, 1, "168", "0")},
			demands: []string{"168"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := beamDocument(t, tc.lengthIn, tc.continuity, tc.waste)
			got, err := doc.cuts([]int{0}, tc.stock)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("cuts = %v, want %v", got, tc.want)
			}
			if demands := cutLengths(got); !slices.Equal(demands, tc.demands) {
				t.Fatalf("demands = %v, want %v", demands, tc.demands)
			}
		})
	}
}

func TestCutsIgnoreWasteBetweenTwoPieces(t *testing.T) {
	const raw = `{
		"schemaVersion": 1,
		"units": "in",
		"pieces": [
			{
				"id": "` + railID + `",
				"name": "rail",
				"materialId": "11111111-2222-4333-8444-555555555555",
				"lengthIn": 12,
				"continuity": {"x": true, "y": false, "z": false},
				"transform": {"positionIn": [1, 2, 3], "rotationDeg": [0, 0, 0]}
			},
			{
				"id": "` + stileID + `",
				"name": "stile",
				"materialId": "22222222-3333-4444-8555-666666666666",
				"lengthIn": 36,
				"continuity": {"x": false, "y": true, "z": false},
				"transform": {"positionIn": [4, 5, 6], "rotationDeg": [0, 90, 0]}
			}
		],
		"connections": [{
			"id": "joint-1",
			"pieceAId": "` + railID + `",
			"pieceBId": "` + stileID + `",
			"joinType": "lap",
			"faceA": "end",
			"faceB": "face",
			"wasteIn": 0.25
		}]
	}`
	var doc Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	got, err := doc.cuts([]int{0, 1}, cutStock(t, "96", "120"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Cut{
		{Piece: railID, Segment: Segment{Index: 0, Of: 1}, Span: cutLength(t, "12")},
		{Piece: stileID, Segment: Segment{Index: 0, Of: 1}, Span: cutLength(t, "36")},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("cuts = %v, want %v", got, want)
	}
	if demands := cutLengths(got); !slices.Equal(demands, []string{"12", "36"}) {
		t.Fatalf("demands = %v, want [12 36]", demands)
	}
}

func TestCutsRejectAnUncoveredSpliceableSpan(t *testing.T) {
	for _, tc := range []struct {
		name     string
		lengthIn string
		waste    string
		stock    []solver.Stock
	}{
		{name: "no stock", lengthIn: "168", waste: "6"},
		{name: "waste as long as the longest stock", lengthIn: "168", waste: "120", stock: cutStock(t, "96", "120")},
		{name: "more than 64 segments", lengthIn: "10000", waste: "6", stock: cutStock(t, "96")},
		{name: "spliced length overflows", lengthIn: "9223372036854.775807", waste: "1", stock: cutStock(t, "9223372036854")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := beamDocument(t, tc.lengthIn, `{"x":false,"y":false,"z":false}`, tc.waste)
			got, err := doc.cuts([]int{0}, tc.stock)
			var uncovered *UncoveredSpanError
			if !errors.As(err, &uncovered) || uncovered.Pointer != "/pieces/0/lengthIn" {
				t.Fatalf("err = %v, want an uncovered span at /pieces/0/lengthIn", err)
			}
			if got != nil {
				t.Fatalf("cuts = %v, want none", got)
			}
		})
	}
}

func beamDocument(t *testing.T, lengthIn, continuity, waste string) Document {
	t.Helper()
	raw := `{"schemaVersion":1,"units":"in",
		"pieces":[{"id":"` + beamID + `","name":"beam",
			"materialId":"11111111-2222-4333-8444-555555555555","lengthIn":` + lengthIn + `,
			"continuity":` + continuity + `,
			"transform":{"positionIn":[0,0,0],"rotationDeg":[0,0,0]}}],
		"connections":[{"id":"splice-1","pieceAId":"` + beamID + `","pieceBId":"` + beamID + `",
			"joinType":"lap","faceA":"end","faceB":"end","wasteIn":` + waste + `}]}`
	var doc Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func beamCut(t *testing.T, index, of int, span, joint string) Cut {
	t.Helper()
	return Cut{
		Piece:   beamID,
		Segment: Segment{Index: index, Of: of},
		Span:    cutLength(t, span),
		Joint:   cutLength(t, joint),
	}
}

func cutStock(t *testing.T, lengths ...string) []solver.Stock {
	t.Helper()
	stock := make([]solver.Stock, len(lengths))
	for i, l := range lengths {
		stock[i] = solver.Stock{Length: cutLength(t, l), Price: 100}
	}
	return stock
}

func cutLength(t *testing.T, token string) solver.Length {
	t.Helper()
	l, err := solver.ParseLength(token)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func cutLengths(cuts []Cut) []string {
	out := make([]string, len(cuts))
	for i, c := range cuts {
		out[i] = c.Length().String()
	}
	return out
}
