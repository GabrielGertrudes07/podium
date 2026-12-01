package session

import (
	"encoding/json"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// RegisterAutoResumeRoutes monta GET e PUT /v1/auto-resume (plano 42; o token vem do mux de quem chama).
func RegisterAutoResumeRoutes(mux *http.ServeMux, m *Manager) {
	mux.HandleFunc("GET /v1/auto-resume", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, api.AutoResume{Ligado: m.RetomadaAutomatica(r.Context())})
	})
	mux.HandleFunc("PUT /v1/auto-resume", func(w http.ResponseWriter, r *http.Request) {
		var req api.AutoResumeRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil || req.Ligado == nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"ligado": true|false}`)
			return
		}
		if err := m.SetRetomadaAutomatica(r.Context(), *req.Ligado); err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui salvar a chave")
			return
		}
		api.WriteJSON(w, http.StatusOK, api.AutoResume{Ligado: *req.Ligado})
	})
}
