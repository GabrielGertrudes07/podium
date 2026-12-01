package accounts

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/agentbin"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

// maxBody: o corpo de uma conta é um nome, um provedor e uma pasta.
const maxBody = 8 << 10

// RegisterRoutes liga as rotas de contas ao mux (o token é do mux de quem chama): lista, cadastro, renomeio,
// remoção e sugestões detectadas neste Mac. O token de escopo de orquestradora e o de dispositivo não alcançam nenhuma
// delas (listas fechadas em orchestrator.Guard e no Edge do remoto).
func RegisterRoutes(mux *http.ServeMux, s *Service) {
	mux.HandleFunc("GET /v1/accounts", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, api.AccountList{Items: s.List(r.Context())})
	})
	mux.HandleFunc("GET /v1/accounts/sugestoes", func(w http.ResponseWriter, r *http.Request) {
		items := s.Suggestions(r.Context())
		if items == nil {
			items = []api.AccountSuggestion{}
		}
		api.WriteJSON(w, http.StatusOK, api.AccountSuggestionList{Items: items})
	})
	mux.HandleFunc("POST /v1/accounts", func(w http.ResponseWriter, r *http.Request) {
		var req api.CreateAccountRequest
		if !decode(w, r, &req) {
			return
		}
		a, err := s.Add(r.Context(), req)
		if err != nil {
			writeErr(w, err)
			return
		}
		api.WriteJSON(w, http.StatusCreated, a)
	})
	mux.HandleFunc("PATCH /v1/accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req api.RenameAccountRequest
		if !decode(w, r, &req) {
			return
		}
		var a api.Account
		var err error
		if req.NoAutomation != nil {
			a, err = s.SetNoAutomation(r.Context(), r.PathValue("id"), *req.NoAutomation)
		}
		if err == nil && (req.Name != "" || req.NoAutomation == nil) {
			a, err = s.Rename(r.Context(), r.PathValue("id"), req.Name)
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, a)
	})
	mux.HandleFunc("DELETE /v1/accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Remove(r.Context(), r.PathValue("id")); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	registerLogin(mux, s)
}

// registerLogin liga o login sem terminal (plano 72): POST começa (202), GET acompanha, POST /code entrega o código do Claude e DELETE
// cancela. O código colado não aparece em log nem na resposta.
func registerLogin(mux *http.ServeMux, s *Service) {
	conta := func(w http.ResponseWriter, r *http.Request) (string, Entry, bool) {
		if s.Logins == nil {
			api.WriteError(w, http.StatusNotImplemented, api.CodeNotImplemented, "o login pelo daemon não está ligado")
			return "", Entry{}, false
		}
		id := r.PathValue("id")
		e, ok := s.Reg.Get(id)
		if !ok {
			writeErr(w, ErrNotFound)
			return "", Entry{}, false
		}
		return id, e, true
	}
	mux.HandleFunc("POST /v1/accounts/{id}/login", func(w http.ResponseWriter, r *http.Request) {
		id, e, ok := conta(w, r)
		if !ok {
			return
		}
		f, err := s.Logins.Start(id, e)
		if err != nil {
			writeErr(w, err)
			return
		}
		api.WriteJSON(w, http.StatusAccepted, f)
	})
	mux.HandleFunc("GET /v1/accounts/{id}/login", func(w http.ResponseWriter, r *http.Request) {
		if id, _, ok := conta(w, r); ok {
			api.WriteJSON(w, http.StatusOK, s.Logins.Get(id))
		}
	})
	mux.HandleFunc("POST /v1/accounts/{id}/login/code", func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := conta(w, r)
		if !ok {
			return
		}
		// Decodifica sem ecoar o erro do JSON (o corpo tem o código; a resposta não pode repeti-lo, nem em parte).
		var req api.AccountLoginCodeRequest
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: envie {"code": "<código mostrado no navegador>"}`)
			return
		}
		f, err := s.Logins.Code(id, req.Code)
		if err != nil {
			writeErr(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, f)
	})
	mux.HandleFunc("DELETE /v1/accounts/{id}/login", func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := conta(w, r)
		if !ok {
			return
		}
		f, err := s.Logins.Cancel(id)
		if err != nil {
			writeErr(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, f)
	})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido: "+err.Error())
		return false
	}
	return true
}

func writeErr(w http.ResponseWriter, err error) {
	var inv *session.InvalidError
	var conf *ConflictError
	var semAgente *agentbin.NotFoundError
	switch {
	case errors.As(err, &semAgente):
		api.WriteError(w, http.StatusFailedDependency, api.CodeAgentNotFound, semAgente.Error())
	case errors.As(err, &inv):
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, inv.Msg)
	case errors.As(err, &conf):
		api.WriteError(w, http.StatusConflict, api.CodeConflict, conf.Msg)
	case errors.Is(err, ErrNotFound):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "conta não encontrada")
	default:
		log.Printf("podiumd: contas: %v", err)
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
	}
}
