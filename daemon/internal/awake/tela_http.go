package awake

import (
	"encoding/json"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// RegisterRoutes monta GET e PUT /v1/awake/display (o token vem do mux de quem chama).
func RegisterRoutes(mux *http.ServeMux, t *Tela) {
	mux.HandleFunc("GET /v1/awake/display", func(w http.ResponseWriter, _ *http.Request) {
		api.WriteJSON(w, http.StatusOK, t.Estado())
	})
	mux.HandleFunc("PUT /v1/awake/display", func(w http.ResponseWriter, r *http.Request) {
		var req api.AwakeDisplayRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil || req.Ligado == nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"ligado": true|false}`)
			return
		}
		e, err := t.Definir(r.Context(), *req.Ligado)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui salvar a chave")
			return
		}
		api.WriteJSON(w, http.StatusOK, e)
	})
}
