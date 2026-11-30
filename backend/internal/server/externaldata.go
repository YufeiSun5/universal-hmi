package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/YufeiSun5/universal-hmi/backend/internal/authorization"
	"github.com/YufeiSun5/universal-hmi/backend/internal/externaldata"
	"github.com/YufeiSun5/universal-hmi/backend/internal/kinghistorian"
)

// ExternalDataHandler mounts the separate project-level history module.
func ExternalDataHandler(next http.Handler, s *externaldata.Service, devOrigin string) http.Handler {
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any, e error) {
		if errors.Is(e, externaldata.ErrConflict) {
			writeError(w, 409, "revision_conflict", e.Error())
			return
		}
		if errors.Is(e, externaldata.ErrMissing) {
			writeError(w, 404, "not_found", e.Error())
			return
		}
		outcome(w, v, e)
	}
	mux.HandleFunc("GET /api/v1/external/sources", func(w http.ResponseWriter, r *http.Request) {
		v, e := s.Sources(r.Context())
		reply(w, map[string]any{"items": v}, e)
	})
	mux.HandleFunc("POST /api/v1/external/sources", func(w http.ResponseWriter, r *http.Request) {
		var in externaldata.SourceChange
		if !decode(w, r, &in) {
			return
		}
		v, e := s.SaveSource(r.Context(), in)
		reply(w, v, e)
	})
	mux.HandleFunc("POST /api/v1/external/sources/{id}/test", func(w http.ResponseWriter, r *http.Request) {
		e := s.Test(r.Context(), r.PathValue("id"))
		reply(w, map[string]any{"connected": e == nil}, e)
	})
	mux.HandleFunc("GET /api/v1/external/sources/{id}/procedures", func(w http.ResponseWriter, r *http.Request) {
		v, e := s.Procedures(r.Context(), r.PathValue("id"))
		reply(w, map[string]any{"items": v}, e)
	})
	mux.HandleFunc("GET /api/v1/external/screens", func(w http.ResponseWriter, r *http.Request) {
		v, e := s.Screens(r.Context())
		reply(w, map[string]any{"items": v}, e)
	})
	mux.HandleFunc("POST /api/v1/external/screens", func(w http.ResponseWriter, r *http.Request) {
		var in externaldata.Screen
		if !decode(w, r, &in) {
			return
		}
		v, e := s.SaveScreen(r.Context(), in)
		reply(w, v, e)
	})
	mux.HandleFunc("GET /api/v1/external/screens/{id}/stations", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == externaldata.HistorianScreenID {
			v, err := s.HistorianPoints(r.Context())
			reply(w, map[string]any{"items": v}, err)
			return
		}
		switch r.URL.Query().Get("scope") {
		case "water_zones":
			v, e := s.EnergyZones(r.Context(), r.PathValue("id"))
			reply(w, map[string]any{"items": v}, e)
			return
		case "heat_meters":
			v, e := s.EnergyHeatMeters(r.Context(), r.PathValue("id"))
			reply(w, map[string]any{"items": v}, e)
			return
		}
		v, e := s.Stations(r.Context(), r.PathValue("id"))
		reply(w, map[string]any{"items": v}, e)
	})
	mux.HandleFunc("GET /api/v1/external/screens/{id}/heat-prices", func(w http.ResponseWriter, r *http.Request) {
		v, e := s.HeatPrices(r.Context(), r.PathValue("id"))
		editable := true
		if a, ok := authorization.FromContext(r.Context()); ok {
			editable = a.Active() && !a.ReadOnly
		}
		if p, ok := PrincipalFromContext(r.Context()); ok && p.Provider != "identity" {
			editable = p.AllowWrite
		}
		reply(w, map[string]any{"revision": v.Revision, "items": v.Items, "can_edit": editable}, e)
	})
	mux.HandleFunc("POST /api/v1/external/screens/{id}/heat-prices", func(w http.ResponseWriter, r *http.Request) {
		var in externaldata.HeatPriceChange
		if !decode(w, r, &in) {
			return
		}
		v, e := s.SaveHeatPrice(r.Context(), r.PathValue("id"), in)
		reply(w, v, e)
	})
	mux.HandleFunc("POST /api/v1/external/screens/{id}/query", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == externaldata.HistorianScreenID {
			var in kinghistorian.Request
			if !decode(w, r, &in) {
				return
			}
			v, err := s.QueryHistorian(r.Context(), in)
			reply(w, v, err)
			return
		}
		var in externaldata.Request
		if !decode(w, r, &in) {
			return
		}
		if in.Mode == "intensity" && in.Period == "season" {
			response := http.NewResponseController(w)
			_ = response.SetWriteDeadline(time.Now().Add(externaldata.EnergyIntensitySeasonTimeout + 5*time.Second))
		}
		v, e := s.Query(r.Context(), r.PathValue("id"), in)
		reply(w, v, e)
	})
	for _, kind := range []string{"sources", "screens"} {
		mux.HandleFunc("DELETE /api/v1/external/"+kind+"/{id}", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Revision int64 `json:"revision"`
			}
			if !decode(w, r, &in) {
				return
			}
			e := s.Delete(r.Context(), kind, r.PathValue("id"), in.Revision)
			reply(w, map[string]any{"deleted": e == nil}, e)
		})
	}
	guarded := originGuard(permissionGuard(configurationMutationGuard(mux)), devOrigin)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/external/") {
			guarded.ServeHTTP(w, r)
		} else {
			next.ServeHTTP(w, r)
		}
	})
}
