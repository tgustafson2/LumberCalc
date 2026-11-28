package api

import (
	"encoding/json"
	"net/http"

	"lumbercalc/backend/internal/server"
)

func (a *API) getSettings(w http.ResponseWriter, r *http.Request, c Caller) {
	settings, err := a.d.Settings(r.Context(), c.UserID())
	if err != nil {
		a.d.Log.ErrorContext(r.Context(), "settings", "err", err)
		server.WriteError(w, http.StatusInternalServerError)
		return
	}
	server.WriteJSON(w, http.StatusOK, UserSettings{
		DefaultUseKerf:        settings.UseKerf,
		DefaultKerfIn:         json.Number(settings.KerfIn.String()),
		DefaultDimensionBasis: DimensionBasis(settings.Basis.String()),
	})
}
