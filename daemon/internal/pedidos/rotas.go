package pedidos

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// RegisterRoutes monta as rotas dos pedidos (plano 178):
//
//	GET  /v1/pedidos[?desde=<RFC 3339>]                   a lista do dono, com o estado calculado (só o token mestre)
//	POST /v1/sessions/{ela}/pedidos                       registrar_pedido: anota um pedido novo da orquestradora
//	POST /v1/sessions/{ela}/pedidos/vincular              criar_plano: liga pedidos ao plano e devolve o aviso se não há pedido
func RegisterRoutes(mux *http.ServeMux, s *Service, scopeFrom func(context.Context) string) {
	if scopeFrom == nil {
		scopeFrom = func(context.Context) string { return "" }
	}
	mux.HandleFunc("GET /v1/pedidos", func(w http.ResponseWriter, r *http.Request) {
		if scopeFrom(r.Context()) != "" {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o dono lista os pedidos")
			return
		}
		desde := r.URL.Query().Get("desde")
		if desde != "" {
			if _, err := time.Parse(time.RFC3339, desde); err != nil {
				api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "desde deve ser RFC 3339")
				return
			}
		}
		out, err := s.Listar(r.Context(), desde)
		if err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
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
	mux.HandleFunc("POST /v1/sessions/{id}/pedidos", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		var req api.PedidoNovoRequest
		if !corpo(w, r, &req) {
			return
		}
		out, err := s.Registrar(r.Context(), id, req.Texto)
		if err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	}))
	mux.HandleFunc("POST /v1/sessions/{id}/pedidos/vincular", propria(func(w http.ResponseWriter, r *http.Request, id string) {
		var req api.PedidoVincularRequest
		if !corpo(w, r, &req) {
			return
		}
		out, err := s.Vincular(r.Context(), id, req)
		if err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	}))
}

func corpo(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo inválido")
		return false
	}
	return true
}

func erro(w http.ResponseWriter, err error) {
	var inv *InvalidError
	switch {
	case errors.As(err, &inv):
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, inv.Msg)
	case errors.Is(err, store.ErrNotFound):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "esforço não encontrado")
	default:
		log.Printf("podiumd: pedidos: %v", err)
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
	}
}
