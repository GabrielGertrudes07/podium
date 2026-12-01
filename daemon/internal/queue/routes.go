package queue

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// RegisterRoutes liga GET /v1/queue e POST /v1/queue/{id}/decide ao mux (o token é do mux de quem chama).
func RegisterRoutes(mux *http.ServeMux, s *Service) {
	RegisterRegraRoutes(mux, s) // plano 106
	mux.HandleFunc("GET /v1/queue", func(w http.ResponseWriter, r *http.Request) {
		var statuses []string
		if v := r.URL.Query().Get("status"); v != "" {
			for _, p := range strings.Split(v, ",") {
				p = strings.TrimSpace(p)
				if p != "all" && p != api.QueuePendente && p != api.QueueAprovado && p != api.QueueNegado {
					api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "status inválido: "+p)
					return
				}
				statuses = append(statuses, p)
			}
		}
		items, err := s.List(r.Context(), statuses)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
			return
		}
		api.WriteJSON(w, http.StatusOK, api.QueueList{Items: items})
	})
	mux.HandleFunc("POST /v1/queue/{id}/decide", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var req api.DecideRequest
		if err := dec.Decode(&req); err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido: "+err.Error())
			return
		}
		it, err := s.DecideFull(r.Context(), r.PathValue("id"), req.Decision, ByDono, req.Note, Extra{Answers: req.Answers, UpdatedInput: req.UpdatedInput, UpdatedPermissions: req.UpdatedPermissions})
		switch {
		case err == nil:
			api.WriteJSON(w, http.StatusOK, it)
		case errors.Is(err, ErrBadDecision), errors.Is(err, ErrNotDecidable), errors.Is(err, ErrAnswersNeeded), errors.Is(err, ErrCredencialSoPeloCartao):
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		case errors.Is(err, ErrNotFound):
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, err.Error())
		case errors.Is(err, ErrAlreadyDecided), errors.Is(err, ErrHookGone):
			api.WriteError(w, http.StatusConflict, api.CodeAlreadyDecided, err.Error()+" (situação: "+it.Status+")")
		default:
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
		}
	})
}
