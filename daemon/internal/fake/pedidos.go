package fake

import (
	"encoding/json"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Pedidos salvos (plano 111): o fake guarda a lista em memória e preenche as variáveis como o daemon.
func (s *Server) getPedidos(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps := append([]api.PedidoSalvo{}, s.pedidos...)
	if id := r.URL.Query().Get("sessao"); id != "" {
		x := s.st.session(id)
		if x == nil {
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
			return
		}
		for i := range ps {
			ps[i].Preenchido = api.PreencherPedido(ps[i].Texto, *x)
		}
	}
	api.WriteJSON(w, http.StatusOK, api.PedidosSalvos{Pedidos: ps})
}

func (s *Server) putPedidos(w http.ResponseWriter, r *http.Request) {
	var req api.PedidosSalvos
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo inválido")
		return
	}
	for i := range req.Pedidos {
		req.Pedidos[i].Preenchido = ""
	}
	if m := api.ValidarPedidos(req.Pedidos); m != "" {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, m)
		return
	}
	if req.Pedidos == nil {
		req.Pedidos = []api.PedidoSalvo{}
	}
	s.mu.Lock()
	s.pedidos = req.Pedidos
	s.mu.Unlock()
	api.WriteJSON(w, http.StatusOK, req)
}
