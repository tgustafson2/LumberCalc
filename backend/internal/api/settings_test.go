package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"lumbercalc/backend/internal/clerkauth"
	"lumbercalc/backend/internal/store"
)

func TestGetSettingsReturnsTheCallerRow(t *testing.T) {
	h := newHandler(t, okAuth, okEnsure, okName)
	rr := callJSON(h, http.MethodGet, "/v1/settings", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	want := `{"defaultDimensionBasis":"actual","defaultKerfIn":0.0625,"defaultUseKerf":false}`
	if strings.TrimSpace(rr.Body.String()) != want {
		t.Fatalf("body = %s, want %s", rr.Body.String(), want)
	}
}

func TestGetSettingsWithoutASessionReturns401(t *testing.T) {
	h := newHandler(t, func(*http.Request) (store.ClerkUserID, error) {
		return store.ClerkUserID{}, clerkauth.ErrUnauthenticated
	}, okEnsure, okName)
	rr := call(h, http.MethodGet, "/v1/settings", "")
	assertUnauthorized(t, rr)
}

func TestGetSettingsStoreErrorReturns500(t *testing.T) {
	const dbErr = "synthetic-settings-failure"
	d := handlerDeps(t, io.Discard, okAuth, okEnsure, okName)
	d.Settings = func(context.Context, store.UserID) (store.Settings, error) {
		return store.Settings{}, errors.New(dbErr)
	}
	h, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	rr := callJSON(h, http.MethodGet, "/v1/settings", "")
	assertInternal(t, rr, dbErr)
}

func TestNewRejectsANilSettings(t *testing.T) {
	d := handlerDeps(t, io.Discard, okAuth, okEnsure, okName)
	d.Settings = nil
	_, err := New(d)
	if err == nil || err.Error() != "settings is required" {
		t.Fatalf("err = %v", err)
	}
}

// fixedSettings keeps use kerf off with a stored width, so the response shows the width is not dropped.
func fixedSettings(context.Context, store.UserID) (store.Settings, error) {
	kerf, err := store.ParseInches("0.0625")
	if err != nil {
		return store.Settings{}, err
	}
	basis, err := store.ParseDimensionBasis("actual")
	if err != nil {
		return store.Settings{}, err
	}
	return store.Settings{UseKerf: false, KerfIn: kerf, Basis: basis}, nil
}
