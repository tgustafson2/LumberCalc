package cutlist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"lumbercalc/backend/internal/solver"
)

// Execute parses version 1 JSON, calls Run, and applies the process policy.
// Success: canonical JSON plus a newline on stdout, empty stderr, exit 0.
// ErrInfeasible: empty stdout, stderr "infeasible\n", exit 1.
// Any other error: empty stdout, the error text on stderr, exit 1.
//
// JSON lengths are strings. A JSON number is an *Error.
// version other than 1 is an *Error. Known fields only.
func Execute(ctx context.Context, input []byte) (stdout, stderr []byte, exitCode int) {
	job, err := parse(input)
	if err != nil {
		return nil, []byte(err.Error() + "\n"), 1
	}
	result, err := Run(ctx, job)
	if err != nil {
		if errors.Is(err, ErrInfeasible) {
			return nil, []byte("infeasible\n"), 1
		}
		return nil, []byte(err.Error() + "\n"), 1
	}
	out, err := format(result)
	if err != nil {
		return nil, []byte(err.Error() + "\n"), 1
	}
	return out, nil, 0
}

// Check walks dir for input.json. It does not read a list of case names.
// It calls Execute. It does not write files. There is no update mode.
// Zero input.json files is an error.
// stdout.json alone: exit 0, empty stderr, stdout bytes match.
// stderr.txt alone: exit 1, empty stdout, stderr bytes match.
// Both files, or neither file, is an error.
func Check(dir string) error {
	var inputs []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == "input.json" {
			inputs = append(inputs, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(inputs) == 0 {
		return fmt.Errorf("%s: no input.json", dir)
	}
	slices.Sort(inputs)
	for _, input := range inputs {
		if err := checkOne(input); err != nil {
			return err
		}
	}
	return nil
}

func checkOne(input string) error {
	body, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	stdout, stderr, code := Execute(context.Background(), body)
	dir := filepath.Dir(input)
	outPath := filepath.Join(dir, "stdout.json")
	errPath := filepath.Join(dir, "stderr.txt")
	hasOut, err := fileExists(outPath)
	if err != nil {
		return err
	}
	hasErr, err := fileExists(errPath)
	if err != nil {
		return err
	}
	if hasOut == hasErr {
		return fmt.Errorf("%s: wants stdout.json or stderr.txt", dir)
	}
	if hasOut {
		want, err := os.ReadFile(outPath)
		if err != nil {
			return err
		}
		if code != 0 || len(stderr) != 0 || !bytes.Equal(stdout, want) {
			return fmt.Errorf("%s: stdout mismatch\ncode %d\nstderr %q\ngot %s\nwant %s", dir, code, stderr, stdout, want)
		}
		return nil
	}
	want, err := os.ReadFile(errPath)
	if err != nil {
		return err
	}
	if code != 1 || len(stdout) != 0 || !bytes.Equal(stderr, want) {
		return fmt.Errorf("%s: stderr mismatch\ncode %d\nstdout %q\ngot %q\nwant %q", dir, code, stdout, stderr, want)
	}
	return nil
}

func fileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func parse(input []byte) (Job, error) {
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.DisallowUnknownFields()
	var wire wireJob
	if err := dec.Decode(&wire); err != nil {
		var jobErr *Error
		if errors.As(err, &jobErr) {
			return Job{}, jobErr
		}
		return Job{}, err
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return Job{}, &Error{Field: "body", Problem: "has trailing data"}
		}
		return Job{}, err
	}
	job, err := jobFromWire(wire)
	if err != nil {
		return Job{}, err
	}
	if err := validate(job); err != nil {
		return Job{}, err
	}
	return job, nil
}

type wireJob struct {
	Version   int             `json:"version"`
	Basis     string          `json:"basis"`
	KerfIn    json.RawMessage `json:"kerfIn"`
	Materials []wireMaterial  `json:"materials"`
	Demands   []wireDemand    `json:"demands"`
	Stock     []wireOffer     `json:"stock"`
}

type wireMaterial struct {
	ID      string   `json:"id"`
	Nominal wireSize `json:"nominal"`
	Dressed wireSize `json:"dressed"`
	Rough   wireSize `json:"rough"`
}

type wireSize struct {
	ThicknessIn json.RawMessage `json:"thicknessIn"`
	WidthIn     json.RawMessage `json:"widthIn"`
}

type wireDemand struct {
	ID            string          `json:"id"`
	Material      string          `json:"material"`
	LengthIn      json.RawMessage `json:"lengthIn"`
	RoughCut      bool            `json:"roughCut"`
	Continuous    bool            `json:"continuous"`
	SpliceWasteIn json.RawMessage `json:"spliceWasteIn"`
}

type wireOffer struct {
	Material   string          `json:"material"`
	LengthIn   json.RawMessage `json:"lengthIn"`
	PriceCents *int64          `json:"priceCents"`
}

func jobFromWire(wire wireJob) (Job, error) {
	if wire.Version != 1 {
		return Job{}, &Error{Field: "version", Problem: "is not 1"}
	}
	basis, err := ParseBasis(wire.Basis)
	if err != nil {
		return Job{}, err
	}
	kerf, err := parseLength("kerfIn", wire.KerfIn, true)
	if err != nil {
		return Job{}, err
	}
	materials := make([]Material, len(wire.Materials))
	for i, raw := range wire.Materials {
		field := fmt.Sprintf("materials[%d]", i)
		nominal, err := parseSize(field+".nominal", raw.Nominal)
		if err != nil {
			return Job{}, err
		}
		dressed, err := parseSize(field+".dressed", raw.Dressed)
		if err != nil {
			return Job{}, err
		}
		rough, err := parseSize(field+".rough", raw.Rough)
		if err != nil {
			return Job{}, err
		}
		materials[i] = Material{
			ID:      raw.ID,
			Nominal: nominal,
			Dressed: dressed,
			Rough:   rough,
		}
	}
	demands := make([]Piece, len(wire.Demands))
	for i, raw := range wire.Demands {
		field := fmt.Sprintf("demands[%d]", i)
		length, err := parseLength(field+".lengthIn", raw.LengthIn, true)
		if err != nil {
			return Job{}, err
		}
		waste, err := parseLength(field+".spliceWasteIn", raw.SpliceWasteIn, false)
		if err != nil {
			return Job{}, err
		}
		demands[i] = Piece{
			ID:          raw.ID,
			Material:    raw.Material,
			Length:      length,
			RoughCut:    raw.RoughCut,
			Continuous:  raw.Continuous,
			SpliceWaste: waste,
		}
	}
	stock := make([]Offer, len(wire.Stock))
	for i, raw := range wire.Stock {
		field := fmt.Sprintf("stock[%d]", i)
		length, err := parseLength(field+".lengthIn", raw.LengthIn, true)
		if err != nil {
			return Job{}, err
		}
		if raw.PriceCents == nil {
			return Job{}, &Error{Field: field + ".priceCents", Problem: "is required"}
		}
		stock[i] = Offer{
			Material:   raw.Material,
			Length:     length,
			PriceCents: solver.Cents(*raw.PriceCents),
		}
	}
	return Job{
		Basis:     basis,
		Kerf:      kerf,
		Materials: materials,
		Demands:   demands,
		Stock:     stock,
	}, nil
}

func parseSize(field string, raw wireSize) (Size, error) {
	thickness, err := parseLength(field+".thicknessIn", raw.ThicknessIn, true)
	if err != nil {
		return Size{}, err
	}
	width, err := parseLength(field+".widthIn", raw.WidthIn, true)
	if err != nil {
		return Size{}, err
	}
	return Size{Thickness: thickness, Width: width}, nil
}

func parseLength(field string, raw json.RawMessage, required bool) (solver.Length, error) {
	if len(raw) == 0 {
		if !required {
			return solver.Length{}, nil
		}
		return solver.Length{}, &Error{Field: field, Problem: "is required"}
	}
	if bytes.Equal(raw, []byte("null")) {
		return solver.Length{}, &Error{Field: field, Problem: "is null"}
	}
	if raw[0] != '"' {
		return solver.Length{}, &Error{Field: field, Problem: "is not a string"}
	}
	var token string
	if err := json.Unmarshal(raw, &token); err != nil {
		return solver.Length{}, &Error{Field: field, Problem: "is not a string"}
	}
	length, err := solver.ParseLength(token)
	if err != nil {
		return solver.Length{}, &Error{Field: field, Problem: "is not a length"}
	}
	return length, nil
}

func format(result Result) ([]byte, error) {
	groups := make([]outGroup, len(result.Groups))
	for i, g := range result.Groups {
		purchases := make([]outPurchase, len(g.Purchases))
		for j, p := range g.Purchases {
			purchases[j] = outPurchase{
				Material:  p.Material,
				LengthIn:  p.Length.String(),
				Count:     p.Count,
				UnitCents: int64(p.UnitCents),
				LineCents: int64(p.LineCents),
			}
		}
		boards := make([]outBoard, len(g.Boards))
		for j, b := range g.Boards {
			cuts := make([]outCut, len(b.Cuts))
			for k, c := range b.Cuts {
				cuts[k] = outCut{
					Demand:  c.Demand,
					Index:   c.Index,
					Of:      c.Of,
					SpanIn:  c.Span.String(),
					JointIn: c.Joint.String(),
				}
			}
			boards[j] = outBoard{
				Material:   b.Material,
				LengthIn:   b.Length.String(),
				Count:      b.Count,
				LeftoverIn: b.Leftover.Length.String(),
				Kept:       b.Leftover.Kept,
				Cuts:       cuts,
			}
		}
		groups[i] = outGroup{
			Section:   g.Section.String(),
			Status:    g.Status(),
			CostCents: int64(g.Cost),
			WasteIn:   g.Waste.String(),
			Purchases: purchases,
			Boards:    boards,
		}
	}
	raw, err := json.Marshal(outDoc{
		Version:   1,
		CostCents: int64(result.Cost),
		Groups:    groups,
	})
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

type outDoc struct {
	Version   int        `json:"version"`
	CostCents int64      `json:"costCents"`
	Groups    []outGroup `json:"groups"`
}

type outGroup struct {
	Section   string        `json:"section"`
	Status    string        `json:"status"`
	CostCents int64         `json:"costCents"`
	WasteIn   string        `json:"wasteIn"`
	Purchases []outPurchase `json:"purchases"`
	Boards    []outBoard    `json:"boards"`
}

type outPurchase struct {
	Material  string `json:"material"`
	LengthIn  string `json:"lengthIn"`
	Count     int    `json:"count"`
	UnitCents int64  `json:"unitCents"`
	LineCents int64  `json:"lineCents"`
}

type outBoard struct {
	Material   string   `json:"material"`
	LengthIn   string   `json:"lengthIn"`
	Count      int      `json:"count"`
	LeftoverIn string   `json:"leftoverIn"`
	Kept       bool     `json:"kept"`
	Cuts       []outCut `json:"cuts"`
}

type outCut struct {
	Demand  string `json:"demand"`
	Index   int    `json:"index"`
	Of      int    `json:"of"`
	SpanIn  string `json:"spanIn"`
	JointIn string `json:"jointIn"`
}
