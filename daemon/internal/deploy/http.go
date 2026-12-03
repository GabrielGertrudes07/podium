package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// AutorizarRequest liga (true) ou desliga (false) o "deploy automático após merge verde nesta sessão".
type AutorizarRequest struct {
	Automatico bool `json:"automatico"`
}

// ExecutarRequest: o clique no botão. Sem confirmar=true a rota recusa (nada de deploy por requisição solta).
type ExecutarRequest struct {
	Confirmar bool `json:"confirmar"`
}

// RegisterRoutes monta as rotas de deploy da sessão. Só o dono (token mestre) lê, autoriza e dispara: o token de escopo de
// uma orquestradora ou executora nunca dispara deploy, nem o da própria sessão. naoEncontrada diz se o erro é "sessão inexistente".
func RegisterRoutes(mux *http.ServeMux, s *Service, scopeFrom func(context.Context) string, naoEncontrada func(error) bool) {
	if scopeFrom == nil {
		scopeFrom = func(context.Context) string { return "" }
	}
	if naoEncontrada == nil {
		naoEncontrada = func(error) bool { return false }
	}
	soDono := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if scopeFrom(r.Context()) != "" {
				api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o dono (token mestre) vê, autoriza e dispara deploy")
				return
			}
			h(w, r)
		}
	}
	erro := func(w http.ResponseWriter, err error) {
		var oc *OcupadoError
		var ce *CheckoutError
		switch {
		case errors.As(err, &oc), errors.As(err, &ce):
			api.WriteError(w, http.StatusConflict, api.CodeConflict, err.Error())
		case errors.Is(err, ErrSessaoEncerrada):
			api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, err.Error())
		case errors.Is(err, ErrSemMergeVerde), errors.Is(err, ErrSemChecks), errors.Is(err, ErrNaoAutorizada):
			api.WriteError(w, http.StatusConflict, api.CodeConflict, err.Error())
		case errors.Is(err, ErrSemDeploy), naoEncontrada(err):
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, err.Error())
		default:
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		}
	}
	corpo := func(w http.ResponseWriter, r *http.Request, v any) bool {
		r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
		if err := json.NewDecoder(r.Body).Decode(v); err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido")
			return false
		}
		return true
	}
	mux.HandleFunc("GET /v1/sessions/{id}/deploy", soDono(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, err := s.o.Sessoes.Viva(r.Context(), id); err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, s.Visao(r.Context(), id))
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/deploy/autorizar", soDono(func(w http.ResponseWriter, r *http.Request) {
		var req AutorizarRequest
		if !corpo(w, r, &req) {
			return
		}
		id := r.PathValue("id")
		if req.Automatico {
			if _, err := s.Autorizar(r.Context(), id); err != nil {
				erro(w, err)
				return
			}
		} else {
			s.Revogar(id)
		}
		api.WriteJSON(w, http.StatusOK, s.Visao(r.Context(), id))
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/deploy", soDono(func(w http.ResponseWriter, r *http.Request) {
		var req ExecutarRequest
		if !corpo(w, r, &req) {
			return
		}
		if !req.Confirmar {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "deploy exige confirmar=true (autorização explícita do dono)")
			return
		}
		ex, err := s.Executar(r.Context(), r.PathValue("id"))
		if err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusAccepted, ex)
	}))
}
