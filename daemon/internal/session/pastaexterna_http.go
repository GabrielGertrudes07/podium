package session

import (
	"errors"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// RegisterPastaExternaRoutes monta GET e DELETE /v1/approved-folders (plano 99). Só o token mestre as alcança: o Guard nega qualquer rota
// fora de /v1/sessions e da fila para o token de escopo, então a orquestradora não lista nem revoga (nem se auto-aprova).
func RegisterPastaExternaRoutes(mux *http.ServeMux, m *Manager) {
	mux.HandleFunc("GET /v1/approved-folders", func(w http.ResponseWriter, r *http.Request) {
		l, err := m.PastasAprovadas(r.Context())
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui ler as pastas aprovadas")
			return
		}
		out := api.ApprovedFolders{Items: make([]api.ApprovedFolder, 0, len(l))}
		for _, p := range l {
			out.Items = append(out.Items, api.ApprovedFolder{Root: p.Root, ApprovedAt: p.ApprovedAt, ApprovedBy: p.ApprovedBy, SessionID: p.SessionID})
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("DELETE /v1/approved-folders", func(w http.ResponseWriter, r *http.Request) {
		ok, err := m.RevogarPasta(r.Context(), r.URL.Query().Get("path"))
		var inv *InvalidError
		switch {
		case errors.As(err, &inv):
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, inv.Msg)
		case err != nil:
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui revogar")
		case !ok:
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "essa pasta não está aprovada")
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
}
