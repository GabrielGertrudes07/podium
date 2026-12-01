package ciclo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// RegisterRoutes monta as rotas do ciclo (plano 59B) no mux de quem chama (o token vem de fora):
//
//	GET  /v1/efforts[?state=]                       lista (só token mestre)
//	GET  /v1/efforts/{id}                           um esforço (só token mestre)
//	POST /v1/efforts/{id}/approve|adjust|reject     decisão do dono (só token mestre)
//	POST /v1/efforts/{id}/plans/{n}/hold            segurar/soltar o PR do plano nos lotes (plano 73; só token mestre)
//	POST|GET /v1/efforts/{id}/requests              caixa de pedidos do dono à orquestradora (plano 94; só token mestre)
//	GET  /v1/sessions/{ela}/efforts                 esforços da orquestradora
//	GET  /v1/sessions/{ela}/efforts/{nome}          um esforço da orquestradora (estado_esforco, custo_esforco)
//	POST /v1/sessions/{ela}/efforts/{nome}/request-approval   pedir_aprovacao
//	POST /v1/sessions/{ela}/efforts/{nome}/conclude           concluir_esforco
//	POST /v1/sessions/{ela}/efforts/{nome}/integrate          integrar_rodada: monta e abre a integradora (plano 91.6)
//	POST /v1/sessions/{ela}/efforts/{nome}/new-request        pedido_novo: abre a decisora do pedido novo do dono (plano 20)
//	POST /v1/sessions/{ela}/efforts/{nome}/adopt              criar_plano: cria ou adota a linha do esforço e registra os planos da pasta (plano 52)
//	POST /v1/sessions/{ela}/efforts/{nome}/assume             assumir_esforco: pede ao dono o esforço de outra orquestradora viva (plano 52)
//	GET  /v1/sessions/{ela}/effort                  o esforço da planejadora/cortadora (ler_esforco)
//	POST /v1/sessions/{ela}/effort/deliver          a planejadora/cortadora entregam a proposta (entregar_planos)
//
// scopeFrom devolve a sessão dona do token de escopo ("" = token mestre). As rotas do dono recusam token de escopo; as rotas por
// sessão só valem para a própria sessão do token (o Guard já confere; aqui de novo, sem confiar só nele).
func RegisterRoutes(mux *http.ServeMux, s *Service, scopeFrom func(context.Context) string) {
	if scopeFrom == nil {
		scopeFrom = func(context.Context) string { return "" }
	}
	soDono := func(h func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if scopeFrom(r.Context()) != "" {
				api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o dono decide e lista esforços")
				return
			}
			h(w, r)
		}
	}
	propria := func(h func(w http.ResponseWriter, r *http.Request, id string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			if sc := scopeFrom(r.Context()); sc != "" && sc != id {
				api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "o token de escopo só alcança a própria sessão")
				return
			}
			h(w, r, id)
		}
	}
	mux.HandleFunc("GET /v1/efforts", soDono(func(w http.ResponseWriter, r *http.Request) {
		out, err := s.Lista(r.Context(), r.URL.Query().Get("state"))
		if err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, api.EffortList{Efforts: out})
	}))
	mux.HandleFunc("GET /v1/efforts/{id}", soDono(func(w http.ResponseWriter, r *http.Request) {
		out, err := s.GetCompleto(r.Context(), r.PathValue("id")) // plano 94: com o resumo vivo e a caixa de pedidos
		escreve(w, out, err)
	}))
	registrarPedidos(mux, s, soDono)
	mux.HandleFunc("POST /v1/efforts/{id}/plans/{n}/hold", soDono(func(w http.ResponseWriter, r *http.Request) { // plano 73: segurar o PR do plano fora dos lotes
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n < 1 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "número de plano inválido")
			return
		}
		var req api.EffortHoldRequest
		if !corpo(w, r, &req) {
			return
		}
		out, err := s.Segurar(r.Context(), r.PathValue("id"), n, req.Held)
		escreve(w, out, err)
	}))
	for rota, d := range map[string]Decisao{"approve": Aprovar, "adjust": Ajustar, "reject": Recusar} {
		mux.HandleFunc("POST /v1/efforts/{id}/"+rota, soDono(func(w http.ResponseWriter, r *http.Request) {
			var req api.EffortDecideRequest
			if !corpo(w, r, &req) {
				return
			}
			out, err := s.Decidir(r.Context(), r.PathValue("id"), d, req)
			escreve(w, out, err)
		}))
	}
	mux.HandleFunc("GET /v1/sessions/{id}/efforts", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		rows, err := s.st.ListEffortsOf(r.Context(), id)
		if err != nil {
			erro(w, err)
			return
		}
		out := make([]api.Effort, 0, len(rows))
		for _, e := range rows {
			x, err := s.montar(r.Context(), e)
			if err != nil {
				erro(w, err)
				return
			}
			out = append(out, x)
		}
		api.WriteJSON(w, http.StatusOK, api.EffortList{Efforts: out})
	}))
	mux.HandleFunc("GET /v1/sessions/{id}/efforts/{nome}", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		out, err := s.DaMae(r.Context(), id, r.PathValue("nome"))
		escreve(w, out, err)
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/efforts/{nome}/request-approval", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		out, err := s.PedirAprovacao(r.Context(), id, r.PathValue("nome"))
		escreve(w, out, err)
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/efforts/{nome}/conclude", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		out, err := s.Concluir(r.Context(), id, r.PathValue("nome"))
		escreve(w, out, err)
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/efforts/{nome}/integrate", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		var req api.EffortIntegrateRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) { // corpo vazio = sem forçar
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo inválido")
			return
		}
		out, err := s.Integrar(r.Context(), id, r.PathValue("nome"), ForcaIntegrar{Forcar: req.Forcar, Motivo: req.Motivo})
		if err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, api.EffortIntegrateResponse{Plan: out.Plano, SessionID: out.SessionID, Existed: out.Existia})
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/efforts/{nome}/new-request", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		var req struct {
			Text string `json:"text"`
		}
		if !corpo(w, r, &req) {
			return
		}
		out, err := s.PedidoNovo(r.Context(), id, r.PathValue("nome"), req.Text)
		if err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]string{"result": out})
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/efforts/{nome}/adopt", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		e, err := s.Adotar(r.Context(), id, r.PathValue("nome"), true)
		if err != nil {
			erro(w, err)
			return
		}
		out, err := s.DaMae(r.Context(), id, e.Slug)
		escreve(w, out, err)
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/efforts/{nome}/assume", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		it, err := s.PedirAssumir(r.Context(), id, r.PathValue("nome"))
		if err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, it)
	}))
	mux.HandleFunc("GET /v1/sessions/{id}/effort", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		out, err := s.DaSessao(r.Context(), id)
		escreve(w, out, err)
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/effort/deliver", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		var req api.EffortDeliverRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10))
		if err := dec.Decode(&req); err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo inválido: esperado {summary, plans:[...], questions:[...]}")
			return
		}
		out, err := s.Entregar(r.Context(), id, req)
		escreve(w, out, err)
	}))
}

func corpo(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := dec.Decode(v); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo inválido")
		return false
	}
	return true
}

func escreve(w http.ResponseWriter, out api.Effort, err error) {
	if err != nil {
		erro(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// Erro diz se err é um erro do ciclo (400/403/404/409) e, se for, já escreve a resposta. Quem recebe o erro de outro caminho
// (criar sessão com papel) usa isto para manter o código da API.
func Erro(w http.ResponseWriter, err error) bool {
	var inv *InvalidError
	var cf *ConflictError
	var fb *ForbiddenError
	if !errors.As(err, &inv) && !errors.As(err, &cf) && !errors.As(err, &fb) && !errors.Is(err, ErrNotFound) {
		return false
	}
	erro(w, err)
	return true
}

func erro(w http.ResponseWriter, err error) {
	var inv *InvalidError
	var cf *ConflictError
	var fb *ForbiddenError
	switch {
	case errors.As(err, &inv):
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, inv.Msg)
	case errors.As(err, &cf):
		api.WriteError(w, http.StatusConflict, cf.Code, cf.Msg)
	case errors.As(err, &fb):
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, fb.Msg)
	case errors.Is(err, ErrNotFound), errors.Is(err, store.ErrNotFound):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "esforço não encontrado")
	default:
		log.Printf("podiumd: ciclo: %v", err)
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
	}
}
