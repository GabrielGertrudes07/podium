package server

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Pedidos salvos do compositor (plano 111): lista JSON na tabela meta, sem migration.
const metaPedidos = "pedidos_salvos"

func (s *Server) mountPedidos(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/pedidos-salvos", s.getPedidos)
	mux.HandleFunc("PUT /v1/pedidos-salvos", s.putPedidos)
}

func (s *Server) lerPedidos(ctx context.Context) ([]api.PedidoSalvo, error) {
	v, err := s.m.GetMeta(ctx, metaPedidos)
	if err == store.ErrNotFound {
		return []api.PedidoSalvo{}, nil
	}
	if err != nil {
		return nil, err
	}
	ps := []api.PedidoSalvo{}
	if json.Unmarshal([]byte(v), &ps) != nil {
		return []api.PedidoSalvo{}, nil
	}
	return ps, nil
}

func (s *Server) getPedidos(w http.ResponseWriter, r *http.Request) {
	ps, err := s.lerPedidos(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if id := r.URL.Query().Get("sessao"); id != "" {
		sess, err := s.m.Get(r.Context(), id)
		if err != nil {
			writeErr(w, err)
			return
		}
		for i := range ps {
			ps[i].Preenchido = api.PreencherPedido(ps[i].Texto, sess)
		}
	}
	api.WriteJSON(w, http.StatusOK, api.PedidosSalvos{Pedidos: ps})
}

func (s *Server) putPedidos(w http.ResponseWriter, r *http.Request) {
	var req api.PedidosSalvos
	if !decodeBody(w, r, &req, false) {
		return
	}
	if req.Pedidos == nil {
		req.Pedidos = []api.PedidoSalvo{}
	}
	for i := range req.Pedidos {
		req.Pedidos[i].Preenchido = ""
	}
	if m := api.ValidarPedidos(req.Pedidos); m != "" {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, m)
		return
	}
	b, _ := json.Marshal(req.Pedidos)
	if err := s.m.SetMeta(r.Context(), metaPedidos, string(b)); err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, req)
}
