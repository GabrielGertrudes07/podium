package fake

import (
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

// Plano 59A: modelos, ajustes de consumo, orçamento e rotação. O fake guarda só o desejo (em memória) e calcula o
// estado com o gasto e o contexto que a sessão já tem; não tem agente vivo para receber aviso.

const (
	fakeTetoPadrao = 150_000
	fakeTetoMin    = 100_000
	fakeTetoMax    = 1_000_000
	fakeOrcMax     = 100_000
)

type fakeOrcamento struct{ budget, base float64 }

func (s *Server) registerConsumo(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/models", s.getModelos)
	mux.HandleFunc("GET /v1/consumo", s.getConsumo)
	mux.HandleFunc("PUT /v1/consumo", s.putConsumo)
	mux.HandleFunc("GET /v1/sessions/{id}/budget", s.getBudget)
	mux.HandleFunc("PUT /v1/sessions/{id}/budget", s.putBudget)
	mux.HandleFunc("DELETE /v1/sessions/{id}/budget", s.deleteBudget)
	mux.HandleFunc("GET /v1/sessions/{id}/rotation", s.getRotation)
	mux.HandleFunc("POST /v1/sessions/{id}/rotate", s.rotate)
	mux.HandleFunc("PUT /v1/sessions/{id}/draft", s.putDraft)
}

// putDraft (plano 22): o fake só confere a sessão e o corpo; a troca automática por contexto não existe aqui.
func (s *Server) putDraft(w http.ResponseWriter, r *http.Request) {
	var req api.DraftRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.HasText == nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"has_text": true|false}`)
		return
	}
	s.mu.Lock()
	x := s.st.session(r.PathValue("id"))
	s.mu.Unlock()
	if x == nil {
		notFound(w, "sessão")
		return
	}
	api.WriteJSON(w, http.StatusOK, api.Accepted{Accepted: true})
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// ajustes devolve os ajustes atuais com os padrões do daemon; chamar com s.mu preso.
func (s *Server) ajustes() api.ConsumoAjustes {
	a := s.consumo
	if a.BudgetTolerance == 0 {
		a.BudgetTolerance = 1
	}
	if a.ContextCeiling == 0 {
		a.ContextCeiling = fakeTetoPadrao
	}
	if a.ExecutorCeiling == 0 {
		a.ExecutorCeiling = fakeTetoMin // plano 91.3: 100 mil
	}
	if a.ToolSearchPapeis == nil {
		a.ToolSearchPapeis = []string{"revisora", "integradora"}
	}
	return a
}

func (s *Server) getModelos(w http.ResponseWriter, _ *http.Request) {
	p, err := cost.DefaultPrices()
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "tabela de preços indisponível")
		return
	}
	api.WriteJSON(w, http.StatusOK, api.ModelList{PricesVersion: p.Version, Models: p.Catalogo()})
}

func (s *Server) getConsumo(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	api.WriteJSON(w, http.StatusOK, s.ajustes())
}

func (s *Server) putConsumo(w http.ResponseWriter, r *http.Request) {
	var req api.ConsumoAjustesRequest
	if !decodeBody(w, r, &req) {
		return
	}
	bad := func(m string) { api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, m) }
	if req.BudgetTolerance == nil && req.ContextCeiling == nil && req.ExecutorCeiling == nil && req.ToolSearchPapeis == nil {
		bad("informe budget_tolerance e/ou context_ceiling")
		return
	}
	if t := req.BudgetTolerance; t != nil && (!(*t >= 1) || *t > 1.5) {
		bad("budget_tolerance deve ficar entre 1 e 1,5")
		return
	}
	if c := req.ContextCeiling; c != nil && (*c < fakeTetoMin || *c > fakeTetoMax) {
		bad(fmt.Sprintf("context_ceiling deve ficar entre %d e %d", fakeTetoMin, fakeTetoMax))
		return
	}
	if c := req.ExecutorCeiling; c != nil && (*c < fakeTetoMin || *c > fakeTetoMax) {
		bad(fmt.Sprintf("executor_ceiling deve ficar entre %d e %d", fakeTetoMin, fakeTetoMax))
		return
	}
	if req.ToolSearchPapeis != nil {
		for _, p := range *req.ToolSearchPapeis {
			if !slices.Contains([]string{"revisora", "integradora", "executora", "orquestradora", "planejadora", "decisora", "comum"}, p) {
				bad(fmt.Sprintf("tool_search_papeis: papel %q inválido", p))
				return
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.ajustes()
	if req.ToolSearchPapeis != nil {
		a.ToolSearchPapeis = append([]string{}, *req.ToolSearchPapeis...)
	}
	if req.ExecutorCeiling != nil {
		a.ExecutorCeiling = *req.ExecutorCeiling
	}
	if req.BudgetTolerance != nil {
		a.BudgetTolerance = *req.BudgetTolerance
	}
	if req.ContextCeiling != nil {
		a.ContextCeiling = *req.ContextCeiling
	}
	s.consumo = a
	api.WriteJSON(w, http.StatusOK, a)
}

// orcamento monta a resposta de budget; chamar com s.mu preso e x existente.
func (s *Server) orcamento(x *api.Session) api.SessionBudget {
	out := api.SessionBudget{SessionID: x.ID, State: api.BudgetSem, UsedUSD: x.CostUSD}
	b, ok := s.orc[x.ID]
	if !ok {
		return out
	}
	teto := round2(b.base * s.ajustes().BudgetTolerance)
	out.BudgetUSD, out.BaseUSD, out.MaxRaiseUSD = &b.budget, &b.base, &teto
	out.Pct = round2(x.CostUSD / b.budget * 100)
	switch {
	case x.CostUSD >= b.budget:
		out.State = api.BudgetEsgotado
	case x.CostUSD >= 0.8*b.budget:
		out.State = api.BudgetAviso
	default:
		out.State = api.BudgetOK
	}
	return out
}

func (s *Server) getBudget(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	api.WriteJSON(w, http.StatusOK, s.orcamento(x))
}

func (s *Server) putBudget(w http.ResponseWriter, r *http.Request) {
	var req api.BudgetRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.BudgetUSD == nil || !(*req.BudgetUSD > 0) || *req.BudgetUSD > fakeOrcMax {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "budget_usd deve ser maior que 0 e no máximo 100000")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.EndedAt != nil {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada")
		return
	}
	if s.orc == nil {
		s.orc = map[string]fakeOrcamento{}
	}
	s.orc[x.ID] = fakeOrcamento{budget: *req.BudgetUSD, base: *req.BudgetUSD}
	s.hub.emit(api.EventSessionUpdated, x)
	api.WriteJSON(w, http.StatusOK, s.orcamento(x))
}

func (s *Server) deleteBudget(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	delete(s.orc, x.ID)
	s.hub.emit(api.EventSessionUpdated, x)
	api.WriteJSON(w, http.StatusOK, s.orcamento(x))
}

func (s *Server) getRotation(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	teto := s.ajustes().ContextCeiling
	suf := x.ID
	if len(suf) > 8 {
		suf = suf[len(suf)-8:]
	}
	path := filepath.Join(x.Folder, "ESTADO_ATUAL-"+suf+".md")
	out := api.RotationInfo{SessionID: x.ID, State: api.RotationOK, ContextTokens: x.ContextTokens, Ceiling: teto, HandoverPath: path}
	if x.ContextTokens >= teto {
		out.State = api.RotationAvisada // o fake não tem arquivo: nunca passa de "avisada"
	}
	out.ResumePrompt = fmt.Sprintf("Você continua o trabalho da sessão %q, que passou do teto de contexto. Leia primeiro %s: ele tem o estado gravado (o que foi feito, o que falta, decisões, comandos). O arquivo pode estar velho: antes de agir confira o estado real (git status, git log e, se ele cita PR, gh pr view). O estado real vale mais que o arquivo; se divergirem, siga o real e registre a divergência. Siga a partir do que falta e só não refaça o que o git e o PR confirmam como feito.", strings.TrimSpace(x.Title), path)
	api.WriteJSON(w, http.StatusOK, out)
}

// rotate (plano 91.3): o fake não tem arquivo de estado, então vale a rotação como "pronta" quando o contexto passou do teto.
// Abre a sessão nova (mesma pasta, modelo, conta) e SÓ DEPOIS encerra a antiga; repetir devolve a mesma sessão nova.
func (s *Server) rotate(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	conflito := func(m string) { api.WriteError(w, http.StatusConflict, api.CodeConflict, m) }
	if novo, ok := s.idem["rot:"+id]; ok {
		x := s.st.session(novo.id)
		api.WriteJSON(w, http.StatusOK, api.RotateResult{OldID: id, NewID: novo.id, Title: x.Title, Replay: true, Session: *x})
		return
	}
	old := s.st.session(id)
	if old == nil {
		notFound(w, "sessão")
		return
	}
	switch {
	case old.Status == api.StatusEncerrada:
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada")
		return
	case old.ContextTokens < s.ajustes().ContextCeiling:
		conflito("a sessão ainda não passou do teto de contexto: não há o que rotacionar")
		return
	case old.Status != api.StatusParada:
		conflito("a sessão não está parada no prompt: a rotação espera o fim do turno")
		return
	}
	now := api.NowUTC()
	x := &api.Session{ID: api.NewUUIDv7(), Title: strings.TrimSuffix(old.Title, " (continuação)") + " (continuação)", Subtitle: "Recém-aberta", Area: old.Area,
		Agent: old.Agent, Model: old.Model, Effort: old.Effort, Account: old.Account, Folder: old.Folder, Status: api.StatusAtiva, ParentID: old.ParentID,
		Skills: true, RenewedFrom: ptr(old.ID), CreatedAt: now, UpdatedAt: now}
	// plano 91.5: a orquestradora leva as executoras vivas e os esforços para a nova (o daemon faz uma a uma por TrocarMae)
	var movidas, slugs []string
	if old.Orchestrator {
		x.Orchestrator, x.ParentID = true, nil
		for _, c := range s.st.children(old.ID) {
			if c.Status != api.StatusEncerrada {
				c.ParentID, c.UpdatedAt = ptr(x.ID), now
				movidas = append(movidas, c.ID)
				s.hub.emit(api.EventSessionUpdated, c)
			}
		}
		for i := range s.esforcos {
			if s.esforcos[i].OrchestratorID == old.ID {
				s.esforcos[i].OrchestratorID = x.ID
				slugs = append(slugs, s.esforcos[i].Slug)
			}
		}
	}
	s.st.sessions = append([]*api.Session{x}, s.st.sessions...)
	s.st.costs[x.ID] = costInfo{}
	s.idem["rot:"+id] = idemEntry{id: x.ID}
	s.hub.emit(api.EventSessionCreated, x)
	old.Status, old.EndedAt, old.UpdatedAt = api.StatusEncerrada, &now, now
	s.hub.emit(api.EventSessionUpdated, old)
	s.hub.emit(api.EventSessionRotated, api.SessionRotatedData{OldID: id, NewID: x.ID, Title: x.Title, Message: "Sessão “" + old.Title + "” passou do teto de contexto e continua numa sessão nova."})
	api.WriteJSON(w, http.StatusOK, api.RotateResult{OldID: id, NewID: x.ID, Title: x.Title, Session: *x, MovedChildren: movidas, Efforts: slugs})
}
