package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"lumbercalc/backend/internal/server"
	"lumbercalc/backend/internal/solver"
	"lumbercalc/backend/internal/store"
)

type optimizeEnvelope struct {
	UseKerf        json.RawMessage `json:"useKerf"`
	KerfInches     json.RawMessage `json:"kerfInches"`
	DimensionBasis json.RawMessage `json:"dimensionBasis"`
}

func (a *API) optimizeDesign(w http.ResponseWriter, r *http.Request, c Caller) {
	id, err := store.ParseDesignID(r.PathValue("id"))
	if err != nil {
		a.writeOptimizeFault(w, r, err)
		return
	}
	choice, err := decodeFlagChoice(r.Body)
	if err != nil {
		a.writeOptimizeFault(w, r, err)
		return
	}
	run, err := a.d.Optimize(r.Context(), c.UserID(), id, choice)
	if err != nil {
		a.writeOptimizeFault(w, r, err)
		return
	}
	writeRun(w, run, postStatus(run))
}

func (a *API) getOptimization(w http.ResponseWriter, r *http.Request, c Caller) {
	id, err := store.ParseOptimizationRunID(r.PathValue("id"))
	if err != nil {
		a.writeOptimizeFault(w, r, err)
		return
	}
	run, err := a.d.GetOptimization(r.Context(), c.UserID(), id)
	if err != nil {
		a.writeOptimizeFault(w, r, err)
		return
	}
	writeRun(w, run, http.StatusOK)
}

func postStatus(run store.Run) int {
	failure, ok := run.Failure()
	if !ok {
		return http.StatusOK
	}
	switch failure.Code {
	case store.FailureEmptyDesign:
		return http.StatusBadRequest
	case store.FailureMissingPrices, store.FailureInfeasible:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

func writeRun(w http.ResponseWriter, run store.Run, status int) {
	if result, cost, ok := run.Result(); ok {
		server.WriteJSON(w, status, succeededRunJSON{
			ID:             run.ID().String(),
			DesignID:       run.Design().String(),
			Status:         run.Status().String(),
			CreatedAt:      run.CreatedAt(),
			FinishedAt:     run.FinishedAt(),
			TotalCostCents: cost,
			Result:         result,
		})
		return
	}
	failure, _ := run.Failure()
	server.WriteJSON(w, status, failedRunJSON{
		ID:          run.ID().String(),
		DesignID:    run.Design().String(),
		Status:      run.Status().String(),
		CreatedAt:   run.CreatedAt(),
		FinishedAt:  run.FinishedAt(),
		ErrorCode:   failure.Code.String(),
		ErrorDetail: gapJSON(failure.Gaps),
	})
}

type succeededRunJSON struct {
	ID             string       `json:"id"`
	DesignID       string       `json:"designId"`
	Status         string       `json:"status"`
	CreatedAt      time.Time    `json:"createdAt"`
	FinishedAt     time.Time    `json:"finishedAt"`
	TotalCostCents int32        `json:"totalCostCents"`
	Result         store.Result `json:"result"`
}

type failedRunJSON struct {
	ID          string    `json:"id"`
	DesignID    string    `json:"designId"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	FinishedAt  time.Time `json:"finishedAt"`
	ErrorCode   string    `json:"errorCode"`
	ErrorDetail any       `json:"errorDetail"`
}

type priceGapJSON struct {
	MaterialID string      `json:"materialId"`
	LengthIn   json.Number `json:"lengthIn"`
}

func gapJSON(gaps []store.PriceGap) any {
	if gaps == nil {
		return nil
	}
	out := make([]priceGapJSON, len(gaps))
	for i, gap := range gaps {
		out[i] = priceGapJSON{
			MaterialID: gap.Material.String(),
			LengthIn:   json.Number(gap.Length.String()),
		}
	}
	return out
}

func (a *API) writeOptimizeFault(w http.ResponseWriter, r *http.Request, err error) {
	a.d.Log.ErrorContext(r.Context(), "optimize", "err", err)
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrBadDesignID), errors.Is(err, store.ErrBadOptimizationRunID):
		server.WriteError(w, http.StatusNotFound)
	case errors.Is(err, errBadBody):
		server.WriteError(w, http.StatusBadRequest)
	case errors.Is(err, store.ErrMaterialUnusable):
		server.WriteJSON(w, http.StatusConflict, server.Error{Error: materialUnavailableMessage})
	default:
		server.WriteError(w, http.StatusInternalServerError)
	}
}

func decodeFlagChoice(body io.Reader) (store.FlagChoice, error) {
	var env optimizeEnvelope
	if err := decodeOptionalJSON(body, &env); err != nil {
		return store.FlagChoice{}, err
	}
	kerf, err := kerfChoice(env.UseKerf, env.KerfInches)
	if err != nil {
		return store.FlagChoice{}, choiceErr(err)
	}
	basis, err := basisChoice(env.DimensionBasis)
	if err != nil {
		return store.FlagChoice{}, choiceErr(err)
	}
	return store.FlagChoice{Kerf: kerf, Basis: basis}, nil
}

func choiceErr(err error) error {
	if errors.Is(err, store.ErrBadKerf) || errors.Is(err, store.ErrBadDimensionBasis) {
		return errBadBody
	}
	return err
}

func kerfChoice(useKerf, kerfInches json.RawMessage) (*solver.Length, error) {
	if omitted(useKerf) {
		if !omitted(kerfInches) {
			return nil, errBadBody
		}
		return nil, nil
	}
	if jsonNull(useKerf) {
		return nil, errBadBody
	}
	var on bool
	if err := json.Unmarshal(useKerf, &on); err != nil {
		return nil, errBadBody
	}
	if !on {
		if omitted(kerfInches) || jsonNull(kerfInches) {
			return new(solver.Length), nil
		}
		return nil, errBadBody
	}
	length, err := kerfInchesChoice(kerfInches)
	if err != nil {
		return nil, err
	}
	return &length, nil
}

func kerfInchesChoice(raw json.RawMessage) (solver.Length, error) {
	if omitted(raw) || jsonNull(raw) {
		return solver.Length{}, errBadBody
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil || dec.More() {
		return solver.Length{}, errBadBody
	}
	num, ok := value.(json.Number)
	if !ok {
		return solver.Length{}, errBadBody
	}
	return store.ParseKerf(num.String())
}

func basisChoice(raw json.RawMessage) (*store.DimensionBasis, error) {
	if omitted(raw) {
		return nil, nil
	}
	if jsonNull(raw) {
		return nil, errBadBody
	}
	var token string
	if err := json.Unmarshal(raw, &token); err != nil {
		return nil, errBadBody
	}
	basis, err := store.ParseDimensionBasis(token)
	if err != nil {
		return nil, err
	}
	return &basis, nil
}

func omitted(raw json.RawMessage) bool {
	return len(bytes.TrimSpace(raw)) == 0
}
