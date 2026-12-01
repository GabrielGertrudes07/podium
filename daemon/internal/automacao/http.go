package automacao

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// RegisterRoutes monta GET e PUT /v1/automations. Só o token mestre as alcança (o Guard nega o token de escopo).
func RegisterRoutes(mux *http.ServeMux, s *Service) {
	mux.HandleFunc("GET /v1/automations", func(w http.ResponseWriter, r *http.Request) {
		prefs, err := s.Todas(r.Context())
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui ler as preferências")
			return
		}
		api.WriteJSON(w, http.StatusOK, api.Automations{Preferencias: prefs})
	})
	mux.HandleFunc("PUT /v1/automations", func(w http.ResponseWriter, r *http.Request) {
		var req api.AutomationsRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"preferencias": {"<tipo>": "perguntar"|"sempre"|"nunca"}}`)
			return
		}
		if err := s.Definir(r.Context(), req.Preferencias); err != nil {
			var inv *InvalidError
			if errors.As(err, &inv) {
				api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, inv.Msg)
				return
			}
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui salvar as preferências")
			return
		}
		prefs, err := s.Todas(r.Context())
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui ler as preferências")
			return
		}
		api.WriteJSON(w, http.StatusOK, api.Automations{Preferencias: prefs})
	})
}
