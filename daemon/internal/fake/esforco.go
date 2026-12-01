package fake

import (
	"net/http"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 59B: esforços e ciclo. O fake guarda dois esforços de exemplo em memória (um esperando o dono, outro executando) e
// aplica as mesmas regras de decisão do daemon (versão velha 409, Crítico sem confirmação 409), sem agente vivo.

func (s *Server) registerEsforcos(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/efforts", s.listEfforts)
	mux.HandleFunc("GET /v1/efforts/{id}", s.getEffort)
	mux.HandleFunc("POST /v1/efforts/{id}/approve", s.decideEffort("aprovar"))
	mux.HandleFunc("POST /v1/efforts/{id}/adjust", s.decideEffort("ajustar"))
	mux.HandleFunc("POST /v1/efforts/{id}/reject", s.decideEffort("recusar"))
}

// IDs fixos dos esforços de exemplo (os testes e o app de demonstração apontam para eles).
const (
	IDEsforcoAprovar   = "esf-aprovar"
	IDEsforcoExecutand = "esf-executando"
)

func (s *Server) seedEfforts() {
	if s.esforcos != nil {
		return
	}
	agora := time.Now().UTC().Format(time.RFC3339)
	prop := &api.EffortProposal{
		Version: 1, Kind: "plano", Summary: "Dividir a migração em duas frentes independentes.",
		Plans: []api.EffortPlan{
			{N: 1, Title: "Camada de dados", Objective: "Migrar as tabelas sem perder histórico.", Items: []string{"migration reversível", "script de conferência"},
				Done: "contagens iguais antes e depois", Risk: api.RiscoPlanoAlto, RiskNote: "toca o banco de produção", Model: "claude-sonnet-5-5", ModelEffort: "medium", BudgetUSD: 6},
			{N: 2, Title: "Telas", Objective: "Atualizar as telas para o novo contrato.", Items: []string{"lista", "detalhe"},
				Done: "testes das telas verdes", Risk: api.RiscoPlanoBaixo, Model: "claude-sonnet-5-5", ModelEffort: "low", BudgetUSD: 3, DependsOn: []int{1}},
		},
		Questions: []api.EffortQuestion{{Text: "Manter a coluna antiga por quanto tempo?", Options: []api.EffortOption{
			{Label: "30 dias", TradeOff: "mais seguro, mais espaço", Recommended: true}, {Label: "Apagar já", TradeOff: "sem volta"}}}},
		TotalUSD: 9, CreatedAt: agora,
	}
	s.esforcos = []api.Effort{
		{ID: IDEsforcoAprovar, Title: "Migração do cadastro", Slug: "migracao-cadastro", OrchestratorID: IDOrqA, State: api.EffortAguardandoAprovacao,
			Version: 1, Pending: "plano", Proposal: prop, Approvals: []api.EffortApproval{},
			Sessions:  []api.EffortSession{{SessionID: IDOrqA, Title: "Planejadora", Papel: api.PapelPlanejar, Status: api.StatusParada, Ended: true, Concluded: true, CostUSD: 0.41}},
			BudgetUSD: 9, SpentUSD: 0.41, CreatedAt: agora, UpdatedAt: agora},
		{ID: IDEsforcoExecutand, Title: "Relatório mensal", Slug: "relatorio-mensal", OrchestratorID: IDOrqA, State: api.EffortExecutando,
			Version: 2, Proposal: &api.EffortProposal{Version: 2, Kind: "corte", Plans: []api.EffortPlan{{N: 1, Title: "Gerar o relatório", Objective: "PDF mensal.", Items: []string{"consulta", "layout"}, Done: "PDF gerado", Risk: api.RiscoPlanoBaixo, BudgetUSD: 2}}, TotalUSD: 2, BeforeUSD: 3},
			Approvals: []api.EffortApproval{{Version: 1, Decision: "aprovar", By: "dono", At: agora}},
			Sessions:  []api.EffortSession{{SessionID: IDSolo1, Title: "Executora do plano 1", Papel: api.PapelExecutar, PlanN: 1, Status: api.StatusAtiva, CostUSD: 1.7, BudgetUSD: 2, Alert: "aviso"}},
			BudgetUSD: 2, BudgetBeforeUSD: 3, SpentUSD: 1.7, ExecutionUSD: 1.7, CreatedAt: agora, UpdatedAt: agora},
	}
}

func (s *Server) listEfforts(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seedEfforts()
	out := []api.Effort{}
	for _, e := range s.esforcos {
		if st := r.URL.Query().Get("state"); st == "" || st == e.State {
			out = append(out, e)
		}
	}
	api.WriteJSON(w, http.StatusOK, api.EffortList{Efforts: out})
}

func (s *Server) getEffort(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seedEfforts()
	for _, e := range s.esforcos {
		if e.ID == r.PathValue("id") {
			api.WriteJSON(w, http.StatusOK, e)
			return
		}
	}
	api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "esforço não encontrado")
}

func (s *Server) decideEffort(decisao string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req api.EffortDecideRequest
		if !decodeBody(w, r, &req) {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.seedEfforts()
		for i := range s.esforcos {
			e := &s.esforcos[i]
			if e.ID != r.PathValue("id") {
				continue
			}
			if e.State != api.EffortAguardandoAprovacao {
				api.WriteError(w, http.StatusConflict, api.CodeConflict, "o esforço não espera decisão (estado "+e.State+")")
				return
			}
			if req.Version != e.Version {
				api.WriteError(w, http.StatusConflict, "stale_version", "a proposta mudou: recarregue o cartão")
				return
			}
			if decisao == "ajustar" && strings.TrimSpace(req.Text) == "" {
				api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "diga o que ajustar (text)")
				return
			}
			if decisao == "aprovar" && e.Pending == "plano" && !req.ConfirmCritical && e.Proposal != nil {
				for _, p := range e.Proposal.Plans {
					if p.Risk == api.RiscoPlanoCritico {
						api.WriteError(w, http.StatusConflict, "critico_nao_confirmado", "a proposta tem plano de risco Crítico: confirme (confirm_critical)")
						return
					}
				}
			}
			switch {
			case decisao == "aprovar" && e.Pending == "corte":
				e.State = api.EffortExecutando
			case decisao == "aprovar":
				e.State = api.EffortCortandoOrcamento
				e.CriticoOK = req.ConfirmCritical
			case decisao == "ajustar":
				e.State = api.EffortPlanejando
			default:
				e.State = api.EffortRecusado
			}
			e.Pending = ""
			agora := time.Now().UTC().Format(time.RFC3339)
			e.UpdatedAt = agora
			e.Approvals = append(e.Approvals, api.EffortApproval{Version: req.Version, Decision: decisao, By: "dono", Note: strings.TrimSpace(req.Text), At: agora})
			s.hub.emit(api.EventEffortUpdated, *e)
			api.WriteJSON(w, http.StatusOK, *e)
			return
		}
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "esforço não encontrado")
	}
}
