package store

import (
	"encoding/json"
	"errors"
	"testing"

	"lumbercalc/backend/internal/cutlist"
	"lumbercalc/backend/internal/solver"
)

const (
	beamID  = "00000000-0000-4000-8000-000000000101"
	railID  = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	stileID = "00000000-0000-4000-8000-000000000002"
	matID   = "11111111-2222-4333-8444-555555555555"
	matTwo  = "22222222-3333-4444-8555-666666666666"
)

func TestJobUsesLengthContinuityOnly(t *testing.T) {
	for _, tc := range []struct {
		name       string
		continuity string
		want       bool
	}{
		{name: "continuous", continuity: `{"x":true,"y":false,"z":false}`, want: true},
		{name: "spliceable", continuity: `{"x":false,"y":false,"z":false}`, want: false},
		{name: "continuous, cross flags flipped", continuity: `{"x":true,"y":true,"z":true}`, want: true},
		{name: "spliceable, cross flags flipped", continuity: `{"x":false,"y":true,"z":true}`, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := jobFromBeam(t, tc.continuity)
			piece := job.Demands[0]
			if piece.Continuous != tc.want || piece.SpliceWaste.String() != "6" || piece.Length.String() != "168" {
				t.Fatalf("piece continuous %v waste %s length %s", piece.Continuous, piece.SpliceWaste, piece.Length)
			}
		})
	}
}

func TestJobIgnoresWasteBetweenTwoPieces(t *testing.T) {
	const raw = `{
		"schemaVersion": 1,
		"units": "in",
		"pieces": [
			{
				"id": "` + railID + `",
				"name": "rail",
				"materialId": "` + matID + `",
				"lengthIn": 12,
				"continuity": {"x": true, "y": false, "z": false},
				"transform": {"positionIn": [1, 2, 3], "rotationDeg": [0, 0, 0]}
			},
			{
				"id": "` + stileID + `",
				"name": "stile",
				"materialId": "` + matTwo + `",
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
	job := mustJob(t, doc)
	if job.Demands[0].Continuous != true || !job.Demands[0].SpliceWaste.IsZero() || job.Demands[0].Length.String() != "12" {
		t.Fatalf("rail = %+v", job.Demands[0])
	}
	if job.Demands[1].Continuous != false || !job.Demands[1].SpliceWaste.IsZero() || job.Demands[1].Length.String() != "36" {
		t.Fatalf("stile = %+v", job.Demands[1])
	}
}

func TestJobRepeatsASectionPieceOncePerBoard(t *testing.T) {
	raw := `{"schemaVersion":1,"units":"in","pieces":[{
		"id":"` + beamID + `","name":"post","materialId":"` + matID + `","lengthIn":96,
		"section":{"thicknessIn":4,"widthIn":4},
		"continuity":{"x":true,"y":false,"z":true},
		"transform":{"positionIn":[0,0,0],"rotationDeg":[0,0,0]}
	}],"connections":[]}`
	var doc Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	job := mustJob(t, doc)
	if len(job.Demands) != 2 {
		t.Fatalf("demands = %d, want 2", len(job.Demands))
	}
	for _, piece := range job.Demands {
		if piece.ID != beamID || piece.Length.String() != "96" || !piece.Continuous {
			t.Fatalf("demand = %+v", piece)
		}
	}
}

func TestJobRejectsASectionThatDoesNotTile(t *testing.T) {
	raw := `{"schemaVersion":1,"units":"in","pieces":[{
		"id":"` + beamID + `","name":"post","materialId":"` + matID + `","lengthIn":96,
		"section":{"thicknessIn":3,"widthIn":3.5},
		"continuity":{"x":true,"y":true,"z":true},
		"transform":{"positionIn":[0,0,0],"rotationDeg":[0,0,0]}
	}],"connections":[]}`
	var doc Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	basis, err := ParseDimensionBasis("actual")
	if err != nil {
		t.Fatal(err)
	}
	flags, err := NewOptimizeFlags(solver.Length{}, basis)
	if err != nil {
		t.Fatal(err)
	}
	materials := map[MaterialID]Material{doc.materialIDs()[0]: testMaterial(t, doc.materialIDs()[0])}
	_, err = cutlistJob(OptimizeInput{Document: doc, Flags: flags, materials: materials})
	if !errors.Is(err, cutlist.ErrInfeasible) {
		t.Fatalf("err = %v, want infeasible", err)
	}
}

func jobFromBeam(t *testing.T, continuity string) cutlist.Job {
	t.Helper()
	raw := `{"schemaVersion":1,"units":"in",
		"pieces":[{"id":"` + beamID + `","name":"beam",
			"materialId":"` + matID + `","lengthIn":168,
			"continuity":` + continuity + `,
			"transform":{"positionIn":[0,0,0],"rotationDeg":[0,0,0]}}],
		"connections":[{"id":"splice-1","pieceAId":"` + beamID + `","pieceBId":"` + beamID + `",
			"joinType":"lap","faceA":"end","faceB":"end","wasteIn":6}]}`
	var doc Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	return mustJob(t, doc)
}

func mustJob(t *testing.T, doc Document) cutlist.Job {
	t.Helper()
	basis, err := ParseDimensionBasis("nominal")
	if err != nil {
		t.Fatal(err)
	}
	flags, err := NewOptimizeFlags(solver.Length{}, basis)
	if err != nil {
		t.Fatal(err)
	}
	materials := make(map[MaterialID]Material, len(doc.materialIDs()))
	for _, id := range doc.materialIDs() {
		materials[id] = testMaterial(t, id)
	}
	job, err := cutlistJob(OptimizeInput{Document: doc, Flags: flags, materials: materials})
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func testMaterial(t *testing.T, id MaterialID) Material {
	t.Helper()
	inches := func(token string) Inches {
		t.Helper()
		n, err := ParseInches(token)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	return Material{
		ID:                 id,
		NominalThicknessIn: inches("2"),
		NominalWidthIn:     inches("4"),
		ActualThicknessIn:  inches("1.5"),
		ActualWidthIn:      inches("3.5"),
		RoughThicknessIn:   inches("1.75"),
		RoughWidthIn:       inches("3.5"),
	}
}
