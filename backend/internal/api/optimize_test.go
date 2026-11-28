package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"lumbercalc/backend/internal/solver"
	"lumbercalc/backend/internal/store"
)

func TestOptimizePassesTheFlagOverlay(t *testing.T) {
	zero := solver.Length{}
	actual := mustBasis(t, "actual")
	nominal := mustBasis(t, "nominal")
	kerf := mustKerf(t, "0.125")
	run := sampleSucceededRun(t)
	tests := []struct {
		name string
		body string
		want store.FlagChoice
	}{
		{name: "omitted", body: "", want: store.FlagChoice{}},
		{name: "whitespace", body: " \n\t", want: store.FlagChoice{}},
		{name: "empty object", body: `{}`, want: store.FlagChoice{}},
		{name: "basis overlay", body: `{"dimensionBasis":"actual"}`, want: store.FlagChoice{Basis: actual}},
		{name: "kerf off", body: `{"useKerf":false}`, want: store.FlagChoice{Kerf: &zero}},
		{name: "kerf off null inches", body: `{"useKerf":false,"kerfInches":null}`, want: store.FlagChoice{Kerf: &zero}},
		{name: "kerf on", body: `{"useKerf":true,"kerfInches":0.125}`, want: store.FlagChoice{Kerf: kerf}},
		{name: "both axes", body: `{"useKerf":false,"dimensionBasis":"nominal"}`, want: store.FlagChoice{Kerf: &zero, Basis: nominal}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got store.FlagChoice
			h := optimizeHandler(t, func(_ context.Context, _ store.UserID, id store.DesignID, choice store.FlagChoice) (store.Run, error) {
				if id.String() != designID {
					t.Fatalf("id = %s", id)
				}
				got = choice
				return run, nil
			}, nil)
			rr := callJSON(h, http.MethodPost, "/v1/designs/"+designID+"/optimize", tt.body)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
			}
			if !strings.Contains(rr.Body.String(), `"status":"succeeded"`) || strings.Contains(rr.Body.String(), "useKerf") {
				t.Fatalf("body = %s", rr.Body.String())
			}
			if !sameChoice(got, tt.want) {
				t.Fatalf("choice %s, want %s", choiceText(got), choiceText(tt.want))
			}
		})
	}
}

func TestOptimizePostStatusFollowsTheRun(t *testing.T) {
	succeeded := sampleSucceededRun(t)
	empty := sampleFailedRun(t, store.FailureEmptyDesign, nil)
	length := mustKerf(t, "96")
	material, err := store.ParseMaterialID("00000000-0000-4000-8000-000000000002")
	if err != nil {
		t.Fatal(err)
	}
	gaps := []store.PriceGap{{Material: material, Length: *length}}
	missing := sampleFailedRun(t, store.FailureMissingPrices, gaps)
	infeasible := sampleFailedRun(t, store.FailureInfeasible, nil)
	tests := []struct {
		name   string
		run    store.Run
		status int
		want   string
	}{
		{name: "succeeded", run: succeeded, status: http.StatusOK, want: `"totalCostCents":800`},
		{name: "empty design", run: empty, status: http.StatusBadRequest, want: `"errorCode":"empty_design"`},
		{name: "missing prices", run: missing, status: http.StatusUnprocessableEntity, want: `"lengthIn":96`},
		{name: "infeasible", run: infeasible, status: http.StatusUnprocessableEntity, want: `"errorDetail":null`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := optimizeHandler(t, func(context.Context, store.UserID, store.DesignID, store.FlagChoice) (store.Run, error) {
				return tt.run, nil
			}, func(context.Context, store.UserID, store.OptimizationRunID) (store.Run, error) {
				return tt.run, nil
			})
			post := callJSON(h, http.MethodPost, "/v1/designs/"+designID+"/optimize", "")
			if post.Code != tt.status || !strings.Contains(post.Body.String(), tt.want) {
				t.Fatalf("post %d %s", post.Code, post.Body.String())
			}
			get := callJSON(h, http.MethodGet, "/v1/optimizations/"+tt.run.ID().String(), "")
			if get.Code != http.StatusOK {
				t.Fatalf("get %d %s", get.Code, get.Body.String())
			}
			if strings.TrimSpace(get.Body.String()) != strings.TrimSpace(post.Body.String()) {
				t.Fatalf("get %s post %s", get.Body.String(), post.Body.String())
			}
		})
	}
}

func TestOptimizeRejectsABadBody(t *testing.T) {
	h := optimizeHandler(t, func(context.Context, store.UserID, store.DesignID, store.FlagChoice) (store.Run, error) {
		t.Fatal("optimize was called")
		return store.Run{}, nil
	}, nil)
	bodies := []string{
		`null`,
		`{}{}`,
		`{"nope":true}`,
		`[]`,
		`1`,
		`"nominal"`,
		`{"kerfInches":0.125}`,
		`{"useKerf":null}`,
		`{"useKerf":true}`,
		`{"useKerf":true,"kerfInches":null}`,
		`{"useKerf":true,"kerfInches":0}`,
		`{"useKerf":true,"kerfInches":"0.125"}`,
		`{"useKerf":false,"kerfInches":0.125}`,
		`{"useKerf":"false"}`,
		`{"dimensionBasis":null}`,
		`{"dimensionBasis":1}`,
		`{"dimensionBasis":"rough"}`,
	}
	for _, body := range bodies {
		t.Run(body, func(t *testing.T) {
			rr := callJSON(h, http.MethodPost, "/v1/designs/"+designID+"/optimize", body)
			assertStatus(t, rr, http.StatusBadRequest, "bad request")
		})
	}
}

func TestOptimizeMissingDesign(t *testing.T) {
	h := optimizeHandler(t, func(context.Context, store.UserID, store.DesignID, store.FlagChoice) (store.Run, error) {
		return store.Run{}, store.ErrNotFound
	}, func(context.Context, store.UserID, store.OptimizationRunID) (store.Run, error) {
		return store.Run{}, store.ErrNotFound
	})
	rr := callJSON(h, http.MethodPost, "/v1/designs/"+designID+"/optimize", "")
	assertStatus(t, rr, http.StatusNotFound, "not found")

	h = optimizeHandler(t, func(context.Context, store.UserID, store.DesignID, store.FlagChoice) (store.Run, error) {
		t.Fatal("optimize was called")
		return store.Run{}, nil
	}, nil)
	rr = callJSON(h, http.MethodPost, "/v1/designs/not-a-uuid/optimize", "")
	assertStatus(t, rr, http.StatusNotFound, "not found")
	rr = callJSON(h, http.MethodGet, "/v1/optimizations/not-a-uuid", "")
	assertStatus(t, rr, http.StatusNotFound, "not found")
}

func TestOptimizeSettingsErrorStays500(t *testing.T) {
	h := optimizeHandler(t, func(context.Context, store.UserID, store.DesignID, store.FlagChoice) (store.Run, error) {
		return store.Run{}, fmt.Errorf("user_settings: %w", store.ErrBadKerf)
	}, nil)
	rr := callJSON(h, http.MethodPost, "/v1/designs/"+designID+"/optimize", "")
	assertStatus(t, rr, http.StatusInternalServerError, "internal server error")
}

func optimizeHandler(
	t *testing.T,
	optimize func(context.Context, store.UserID, store.DesignID, store.FlagChoice) (store.Run, error),
	getRun func(context.Context, store.UserID, store.OptimizationRunID) (store.Run, error),
) http.Handler {
	t.Helper()
	if getRun == nil {
		getRun = func(context.Context, store.UserID, store.OptimizationRunID) (store.Run, error) {
			t.Fatal("get optimization was called")
			return store.Run{}, nil
		}
	}
	h, err := New(Deps{
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		Authenticate: okAuth,
		EnsureUser:   okEnsure,
		DisplayName:  okName,
		Save: func(context.Context, store.UserID, store.Draft) (store.Design, error) {
			t.Fatal("save was called")
			return store.Design{}, nil
		},
		Get: func(context.Context, store.UserID, store.DesignID) (store.Design, error) {
			t.Fatal("get was called")
			return store.Design{}, nil
		},
		List: func(context.Context, store.UserID) ([]store.DesignSummary, error) {
			t.Fatal("list was called")
			return nil, nil
		},
		Delete: func(context.Context, store.UserID, store.DesignID) error {
			t.Fatal("delete was called")
			return nil
		},
		Copy: func(context.Context, store.UserID, store.DesignID) (store.Design, error) {
			t.Fatal("copy was called")
			return store.Design{}, nil
		},
		Publish: func(context.Context, store.UserID, store.DesignID, store.PublicName) (store.PatternID, error) {
			t.Fatal("publish was called")
			return store.PatternID{}, nil
		},
		Unpublish: func(context.Context, store.UserID, store.DesignID) (store.PatternID, error) {
			t.Fatal("unpublish was called")
			return store.PatternID{}, nil
		},
		CreateMaterial:     idleCreateMaterial,
		ListMaterials:      idleListMaterials,
		UpdateMaterial:     idleUpdateMaterial,
		DeleteMaterial:     idleDeleteMaterial,
		CreatePrice:        idleCreatePrice,
		ListPrices:         idleListPrices,
		UpdatePrice:        idleUpdatePrice,
		DeletePrice:        idleDeletePrice,
		Optimize:           optimize,
		GetOptimization:    getRun,
		Settings:           fixedSettings,
		PublicName:         idlePublicName,
		ListPublicPatterns: idleListPublicPatterns,
		GetPattern:         idleGetPattern,
		AddPattern:         idleAddPattern,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func idleOptimize(t *testing.T) func(context.Context, store.UserID, store.DesignID, store.FlagChoice) (store.Run, error) {
	return func(context.Context, store.UserID, store.DesignID, store.FlagChoice) (store.Run, error) {
		t.Fatal("optimize was called")
		return store.Run{}, nil
	}
}

func idleGetOptimization(t *testing.T) func(context.Context, store.UserID, store.OptimizationRunID) (store.Run, error) {
	return func(context.Context, store.UserID, store.OptimizationRunID) (store.Run, error) {
		t.Fatal("get optimization was called")
		return store.Run{}, nil
	}
}

func sampleSucceededRun(t *testing.T) store.Run {
	t.Helper()
	length := mustKerf(t, "96")
	material, err := store.ParseMaterialID("00000000-0000-4000-8000-000000000002")
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.NewSucceededRun(sampleMeta(t), store.Result{
		Purchases: []store.Purchase{{
			Material:  material,
			Length:    *length,
			Count:     1,
			UnitCents: 800,
			LineCents: 800,
		}},
		Groups: []store.ResultGroup{{
			Status:    "exact",
			CostCents: 800,
			Boards:    []store.BoardCut{},
		}},
	}, 800)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func sampleFailedRun(t *testing.T, code store.FailureCode, gaps []store.PriceGap) store.Run {
	t.Helper()
	run, err := store.NewFailedRun(sampleMeta(t), store.Failure{Code: code, Gaps: gaps})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func sampleMeta(t *testing.T) store.RunMeta {
	t.Helper()
	id, err := store.ParseOptimizationRunID("00000000-0000-4000-8000-0000000000aa")
	if err != nil {
		t.Fatal(err)
	}
	design, err := store.ParseDesignID(designID)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := store.ParseInputHash(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	return store.RunMeta{
		ID:       id,
		Design:   design,
		Input:    hash,
		Created:  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Finished: time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC),
	}
}

func mustBasis(t *testing.T, raw string) *store.DimensionBasis {
	t.Helper()
	basis, err := store.ParseDimensionBasis(raw)
	if err != nil {
		t.Fatal(err)
	}
	return &basis
}

func mustKerf(t *testing.T, raw string) *solver.Length {
	t.Helper()
	length, err := solver.ParseLength(raw)
	if err != nil {
		t.Fatal(err)
	}
	return &length
}

func sameChoice(got, want store.FlagChoice) bool {
	if (got.Kerf == nil) != (want.Kerf == nil) || (got.Kerf != nil && *got.Kerf != *want.Kerf) {
		return false
	}
	if (got.Basis == nil) != (want.Basis == nil) || (got.Basis != nil && *got.Basis != *want.Basis) {
		return false
	}
	return true
}

func choiceText(c store.FlagChoice) string {
	kerf := "nil"
	if c.Kerf != nil {
		kerf = c.Kerf.String()
	}
	basis := "nil"
	if c.Basis != nil {
		basis = c.Basis.String()
	}
	return "kerf " + kerf + " basis " + basis
}
