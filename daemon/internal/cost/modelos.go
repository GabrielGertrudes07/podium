package cost

import (
	"net/http"
	"sort"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Catalogo devolve os modelos da tabela de preços na ordem da lista (campo "ordem", depois o id). É a única fonte
// da lista de modelos e das janelas de contexto: o app lê daqui (GET /v1/models), sem lista própria.
func (p *Prices) Catalogo() []api.ModelInfo {
	out := make([]api.ModelInfo, 0, len(p.Modelos))
	ordem := map[string]int{}
	for id, m := range p.Modelos {
		agente := m.Agente
		if agente == "" {
			agente = api.AgentClaude
		}
		rot := m.Rotulo
		if rot == "" {
			rot = id
		}
		ordem[id] = m.Ordem
		out = append(out, api.ModelInfo{ID: id, Agent: agente, Label: rot, ContextWindow: m.Contexto, HasPrice: !m.SemPreco, Efforts: esforcosDe(m)})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ordem[a.ID] != ordem[b.ID] {
			return ordem[a.ID] < ordem[b.ID]
		}
		return a.ID < b.ID
	})
	return out
}

func esforcosDe(m Price) []string {
	if len(m.Esforcos) == 0 {
		return append([]string(nil), api.EffortsPadrao...)
	}
	return append([]string(nil), m.Esforcos...)
}

// EsforcosDe devolve os esforços que o modelo do agente aceita; ok=false se o modelo não está no catálogo.
func (p *Prices) EsforcosDe(model, agent string) (lista []string, ok bool) {
	m, found := p.Modelos[model]
	if !found || !p.Valido(model, agent) {
		return nil, false
	}
	return esforcosDe(m), true
}

// Valido diz se o modelo está no catálogo do agente (plano 88: PATCH /v1/sessions/{id} só aceita modelo da lista).
func (p *Prices) Valido(model, agent string) bool {
	m, ok := p.Modelos[model]
	if !ok {
		return false
	}
	a := m.Agente
	if a == "" {
		a = api.AgentClaude
	}
	return a == agent
}

// RegisterModelRoutes liga GET /v1/models (o token vem do mux de quem chama).
func RegisterModelRoutes(mux *http.ServeMux, p *Prices) {
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		api.WriteJSON(w, http.StatusOK, api.ModelList{PricesVersion: p.Version, Models: p.Catalogo()})
	})
}
