package ciclo

import (
	"context"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

const maxPedidoBytes = 4000

func paraAPI(p store.PedidoDono) api.EffortPedido {
	return api.EffortPedido{ID: p.ID, Texto: p.Texto, Estado: p.Estado, CriadoEm: p.CriadoEm, EntregueEm: p.EntregueEm}
}

// DeixarPedido guarda um pedido do dono na caixa do esforço (plano 94, item D) e arma a entrega à orquestradora vigente. O mesmo
// client_id repetido devolve o pedido que já existe, sem duplicar. Esforço já concluído ou recusado não aceita pedido.
func (s *Service) DeixarPedido(ctx context.Context, effortID string, req api.EffortPedidoRequest) (api.EffortPedido, error) {
	texto := store.LimparTexto(req.Text)
	switch {
	case texto == "":
		return api.EffortPedido{}, invalid("text é obrigatório")
	case len(texto) > maxPedidoBytes:
		return api.EffortPedido{}, invalid("text passa de %d bytes", maxPedidoBytes)
	case len(req.ClientID) > 100:
		return api.EffortPedido{}, invalid("client_id passa de 100 bytes")
	}
	e, err := s.st.GetEffort(ctx, effortID)
	if err != nil {
		return api.EffortPedido{}, mapNF(err)
	}
	if e.State == api.EffortConcluido || e.State == api.EffortRecusado {
		return api.EffortPedido{}, conflict("o esforço %q está %s: não aceita pedidos", e.Slug, e.State)
	}
	p, dup, err := s.st.AddPedidoDono(ctx, e.ID, texto, req.ClientID, s.now())
	if err != nil {
		return api.EffortPedido{}, err
	}
	if !dup && s.opt.AvisarPedido != nil {
		s.opt.AvisarPedido(ctx, e.OrchestratorID)
	}
	return paraAPI(p), nil
}

// PedidosDoEsforco lista a caixa do esforço, do mais antigo ao mais novo, com o estado de cada um (pendente | entregue).
func (s *Service) PedidosDoEsforco(ctx context.Context, effortID string) ([]api.EffortPedido, error) {
	if _, err := s.st.GetEffort(ctx, effortID); err != nil {
		return nil, mapNF(err)
	}
	ps, err := s.st.PedidosDoEsforco(ctx, effortID)
	if err != nil {
		return nil, err
	}
	out := make([]api.EffortPedido, 0, len(ps))
	for _, p := range ps {
		out = append(out, paraAPI(p))
	}
	return out, nil
}

func registrarPedidos(mux *http.ServeMux, s *Service, soDono func(func(http.ResponseWriter, *http.Request)) http.HandlerFunc) {
	mux.HandleFunc("POST /v1/efforts/{id}/requests", soDono(func(w http.ResponseWriter, r *http.Request) {
		var req api.EffortPedidoRequest
		if !corpo(w, r, &req) {
			return
		}
		out, err := s.DeixarPedido(r.Context(), r.PathValue("id"), req)
		if err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusCreated, out)
	}))
	mux.HandleFunc("GET /v1/efforts/{id}/requests", soDono(func(w http.ResponseWriter, r *http.Request) {
		out, err := s.PedidosDoEsforco(r.Context(), r.PathValue("id"))
		if err != nil {
			erro(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, api.EffortPedidoList{Requests: out})
	}))
}
