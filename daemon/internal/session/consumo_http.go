package session

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
)

// RegisterConsumoRoutes monta as rotas de consumo do plano 59A (o token vem do mux de quem chama):
//
//	GET|PUT /v1/consumo                    ajustes globais (tolerância do orçamento, teto de contexto)
//	GET|PUT|DELETE /v1/sessions/{id}/budget orçamento da sessão
//	GET /v1/sessions/{id}/rotation          rotação por contexto e prompt de retomada
//	PUT /v1/sessions/{id}/draft             {"has_text": bool}: o dono tem texto não enviado no campo (adia a troca; plano 22; só o dono)
//	POST /v1/sessions/{id}/rotate           abre a sessão nova e encerra a antiga (plano 91.3; token mestre ou a mãe dona)
//
// scopeFrom devolve o id da orquestradora dona do token de escopo ("" = token mestre, o dono). Quem usa token de
// escopo é a orquestradora: ela só sobe o orçamento até base × tolerância. As rotas de ajuste e o DELETE são só
// do token mestre.
func RegisterConsumoRoutes(mux *http.ServeMux, m *Manager, scopeFrom func(context.Context) string) {
	if scopeFrom == nil {
		scopeFrom = func(context.Context) string { return "" }
	}
	mux.HandleFunc("GET /v1/consumo", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, m.ConsumoAjustes(r.Context()))
	})
	mux.HandleFunc("PUT /v1/consumo", func(w http.ResponseWriter, r *http.Request) {
		if scopeFrom(r.Context()) != "" {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o dono muda os ajustes de consumo")
			return
		}
		var req api.ConsumoAjustesRequest
		if !decodeCorpo(w, r, &req) {
			return
		}
		out, err := m.SetConsumoAjustes(r.Context(), req)
		if err != nil {
			erroConsumo(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/budget", func(w http.ResponseWriter, r *http.Request) {
		out, err := m.Budget(r.Context(), r.PathValue("id"))
		if err != nil {
			erroConsumo(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("PUT /v1/sessions/{id}/budget", func(w http.ResponseWriter, r *http.Request) {
		var req api.BudgetRequest
		if !decodeCorpo(w, r, &req) {
			return
		}
		if req.BudgetUSD == nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"budget_usd": número}`)
			return
		}
		out, err := m.SetBudget(r.Context(), r.PathValue("id"), *req.BudgetUSD, scopeFrom(r.Context()) != "")
		if err != nil {
			erroConsumo(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("DELETE /v1/sessions/{id}/budget", func(w http.ResponseWriter, r *http.Request) {
		if scopeFrom(r.Context()) != "" {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o dono tira o orçamento de uma sessão")
			return
		}
		id := r.PathValue("id")
		if err := m.ClearBudget(r.Context(), id); err != nil {
			erroConsumo(w, err)
			return
		}
		out, err := m.Budget(r.Context(), id)
		if err != nil {
			erroConsumo(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/rotation", func(w http.ResponseWriter, r *http.Request) {
		out, err := m.Rotation(r.Context(), r.PathValue("id"))
		if err != nil {
			erroConsumo(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("PUT /v1/sessions/{id}/draft", func(w http.ResponseWriter, r *http.Request) {
		if scopeFrom(r.Context()) != "" {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o dono avisa do texto no campo")
			return
		}
		var req api.DraftRequest
		if !decodeCorpo(w, r, &req) || req.HasText == nil {
			if req.HasText == nil {
				api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"has_text": true|false}`)
			}
			return
		}
		if err := m.SetRascunho(r.Context(), r.PathValue("id"), *req.HasText); err != nil {
			erroConsumo(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, api.Accepted{Accepted: true})
	})
	mux.HandleFunc("POST /v1/sessions/{id}/rotate", func(w http.ResponseWriter, r *http.Request) {
		out, err := m.Rotacionar(r.Context(), r.PathValue("id"))
		if err != nil {
			erroConsumo(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
}

func decodeCorpo(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo inválido")
		return false
	}
	return true
}

func erroConsumo(w http.ResponseWriter, err error) {
	var inv *InvalidError
	var fb *ForbiddenError
	var rot *RotacaoError
	switch {
	case errors.As(err, &rot):
		api.WriteError(w, http.StatusConflict, api.CodeConflict, rot.Msg)
	case errors.As(err, &inv):
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, inv.Msg)
	case errors.As(err, &fb):
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, fb.Msg)
	case errors.Is(err, ErrNotFound):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
	case errors.Is(err, ErrEnded):
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada")
	case ciclo.Erro(w, err): // rotação de executora: o ciclo pode recusar (esforço fora de "executando", plano…)
	default:
		log.Printf("podiumd: consumo: %v", err)
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "erro interno")
	}
}
