package fake

// Plano 07 no fake: busca global, Renovar (preview + renew) e linha do tempo da orquestradora.
// Mesmo contrato do daemon real (docs/API.md); os dados vêm do estado de exemplo.

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func (s *Server) mountHistorico(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/search", s.search)
	mux.HandleFunc("POST /v1/sessions/{id}/renew/preview", s.renewPreview)
	mux.HandleFunc("POST /v1/sessions/{id}/renew", s.renew)
	mux.HandleFunc("GET /v1/sessions/{id}/timeline", s.timeline)
}

func words(q string) []string {
	return strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// search: cada palavra vira prefixo e todas precisam aparecer (como o FTS5 do daemon real).
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 50 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "limit deve ser de 1 a 50")
			return
		}
		limit = n
	}
	ws := words(r.URL.Query().Get("q"))
	if len(ws) == 0 {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "a busca precisa de ao menos uma palavra ou número")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	items := []api.SearchHit{}
	add := func(id, title, sub, status, area, agent, account, folder string, orq bool, ended *string) {
		hay := words(title + " " + sub)
		for _, w := range ws {
			ok := false
			for _, h := range hay {
				if strings.HasPrefix(h, w) {
					ok = true
					break
				}
			}
			if !ok {
				return
			}
		}
		for _, h := range items {
			if h.SessionID == id {
				return
			}
		}
		items = append(items, api.SearchHit{SessionID: id, Title: title, Status: status, Area: area, Agent: agent, Account: account,
			Folder: folder, Orchestrator: orq, EndedAt: ended, Snippet: snippet(title+" — "+sub, ws[0])})
	}
	for _, x := range s.st.sessions {
		add(x.ID, x.Title, x.Subtitle, x.Status, x.Area, x.Agent, x.Account, x.Folder, x.Orchestrator, x.EndedAt)
	}
	for _, h := range s.st.historyAll() {
		add(h.SessionID, h.Title, deref(h.Summary), api.StatusEncerrada, h.Area, h.Agent, h.Account, "/Users/voce/projetos", h.Orchestrator, &h.EndedAt)
	}
	if len(items) > limit {
		items = items[:limit]
	}
	api.WriteJSON(w, http.StatusOK, api.SearchList{Items: items})
}

// snippet marca a primeira palavra achada com «», como o snippet() do FTS5.
func snippet(text, w string) string {
	i := strings.Index(strings.ToLower(text), w)
	if i < 0 {
		return text
	}
	j := i
	for j < len(text) && !strings.ContainsRune(" .,;:—-()", rune(text[j])) {
		j++
	}
	return text[:i] + "«" + text[i:j] + "»" + text[j:]
}

// renewable acha a sessão (viva ou só no histórico). Viva no meio de um turno → 409.
func (s *Server) renewable(w http.ResponseWriter, id string) (api.Session, bool) {
	if x := s.st.session(id); x != nil {
		if x.Status == api.StatusAtiva {
			api.WriteError(w, http.StatusConflict, api.CodeSessionBusy, "a sessão está no meio de um turno: espere ficar parada para renovar")
			return api.Session{}, false
		}
		return *x, true
	}
	for _, h := range s.st.history {
		if h.SessionID == id {
			end := h.EndedAt
			return api.Session{ID: h.SessionID, Title: h.Title, Area: h.Area, Agent: h.Agent, Model: h.Model, Account: h.Account,
				Effort: api.EffortMedium, Folder: "/Users/voce/projetos", Status: api.StatusEncerrada, Orchestrator: h.Orchestrator, EndedAt: &end}, true
		}
	}
	notFound(w, "sessão")
	return api.Session{}, false
}

func mechanicalFor(x api.Session) string {
	return "Resumo feito sem agente, a partir da conversa anterior (revise antes de abrir).\n\nTítulo: " + x.Title +
		"\n\nÚltimos pedidos do dono:\n- (conversa de exemplo do fake)\n\nArquivos citados: docs/API.md, daemon/internal/store/store.go\n\nPRs citados: #812"
}

func agentFor(x api.Session) string {
	return "Objetivo\nContinuar o trabalho de «" + x.Title + "».\n\nDecisões tomadas\n- Manter o contrato da API como está.\n- Testes antes de mexer em produção.\n\n" +
		"Estado atual\nFeito: migrations e testes de contrato. Pendente: revisão final e deploy.\n\nArquivos e PRs envolvidos\ndocs/API.md; PR #812.\n\nPróximo passo\nRodar o preflight e abrir o PR."
}

// renewPreview: o título decide o caminho de exemplo. Título com "sem agente" simula o agente indisponível (resumo mecânico).
func (s *Server) renewPreview(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.renewable(w, r.PathValue("id"))
	if !ok {
		return
	}
	resp := api.PreviewResponse{Summary: agentFor(x), Source: api.SummaryAgent, CostUSD: 0.0021}
	if strings.Contains(strings.ToLower(x.Title), "sem agente") {
		resp = api.PreviewResponse{Summary: mechanicalFor(x), Source: api.SummaryMechanical}
	}
	if s.previews[x.ID] {
		resp.Cached = true
	}
	if s.previews == nil {
		s.previews = map[string]bool{}
	}
	s.previews[x.ID] = true
	if x.Orchestrator {
		if cs := s.st.children(x.ID); len(cs) > 0 {
			var b strings.Builder
			b.WriteString("\n\nExecutoras vivas da orquestradora anterior (continuam ligadas a ela, salvo se você mandou reparentar):\n")
			for _, c := range cs {
				if c.Status != api.StatusEncerrada {
					b.WriteString("- " + c.Title + " (" + c.ID + ", " + c.Status + ")\n")
				}
			}
			resp.Summary += strings.TrimRight(b.String(), "\n")
		}
	}
	api.WriteJSON(w, http.StatusOK, resp)
}

func (s *Server) renew(w http.ResponseWriter, r *http.Request) {
	var req api.RenewRequest
	if !decodeBody(w, r, &req) {
		return
	}
	bad := func(m string) { api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, m) }
	key := r.Header.Get("Idempotency-Key")
	sum := strings.TrimSpace(req.Summary)
	switch {
	case key == "":
		bad("Idempotency-Key é obrigatória em /renew (repetir não pode abrir duas sessões)")
		return
	case len(key) > 200:
		bad("Idempotency-Key passa de 200 caracteres")
		return
	case sum == "":
		bad("summary é obrigatório: é o texto que a sessão nova recebe")
		return
	case len([]rune(sum)) > 20000:
		bad("summary tem no máximo 20000 caracteres")
		return
	case req.Mode != "" && req.Mode != api.ModeTerminal && req.Mode != api.ModeChat:
		bad("mode deve ser terminal ou chat")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(req)
	hash := sha256.Sum256(append([]byte(r.PathValue("id")+"\n"), b...))
	if e, ok := s.idem["renew:"+key]; ok {
		if e.hash != hash {
			api.WriteError(w, http.StatusConflict, api.CodeIdemConflict, "a Idempotency-Key já foi usada com outro corpo")
			return
		}
		w.Header().Set("Idempotent-Replay", "true")
		api.WriteJSON(w, http.StatusOK, s.st.session(e.id))
		return
	}
	old, ok := s.renewable(w, r.PathValue("id"))
	if !ok {
		return
	}
	acc := old.Account
	if req.Account != "" {
		acc = req.Account
	}
	if !s.checkAccount(w, acc) {
		return
	}
	var live []*api.Session
	if old.Orchestrator && req.ReparentChildren {
		for _, c := range s.st.children(old.ID) {
			if c.Status != api.StatusEncerrada {
				live = append(live, c)
			}
		}
		if len(live) > 8 {
			bad("a orquestradora tem " + strconv.Itoa(len(live)) + " executoras vivas e a nova aceita no máximo 8: encerre algumas ou renove sem reparentar")
			return
		}
	}
	now := api.NowUTC()
	x := &api.Session{ID: api.NewUUIDv7(), Title: old.Title + " (renovada)", Subtitle: "Recém-aberta", Area: old.Area, Agent: old.Agent,
		Model: old.Model, Effort: old.Effort, Account: acc, Folder: old.Folder, Status: api.StatusAtiva, Orchestrator: old.Orchestrator, Skills: true,
		Mode: old.Mode, RenewedFrom: ptr(old.ID), CreatedAt: now, UpdatedAt: now}
	if req.Mode != "" {
		x.Mode = req.Mode
	}
	s.st.sessions = append([]*api.Session{x}, s.st.sessions...)
	s.st.costs[x.ID] = costInfo{}
	s.st.summary[old.ID] = sum
	for _, c := range live {
		c.ParentID = ptr(x.ID)
		c.UpdatedAt = now
		s.hub.emit(api.EventSessionUpdated, c)
	}
	s.idem["renew:"+key] = idemEntry{id: x.ID, hash: hash}
	s.hub.emit(api.EventSessionCreated, x)
	api.WriteJSON(w, http.StatusCreated, x)
}

// timeline: só orquestradora (outra sessão responde 404). Eventos sintéticos a partir da árvore: criação, estado atual, encerramento.
func (s *Server) timeline(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "limit deve ser de 1 a 200")
			return
		}
		limit = n
	}
	after := int64(0)
	if c := r.URL.Query().Get("cursor"); c != "" {
		n, err := strconv.ParseInt(c, 10, 64)
		if err != nil || n < 0 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "cursor inválido")
			return
		}
		after = n
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root := s.st.session(r.PathValue("id"))
	if root == nil || !root.Orchestrator {
		notFound(w, "orquestradora")
		return
	}
	var evs []api.TimelineItem
	var walk func(x *api.Session)
	walk = func(x *api.Session) {
		t := "«" + x.Title + "»"
		switch {
		case x.RenewedFrom != nil:
			evs = append(evs, api.TimelineItem{At: x.CreatedAt, Type: "renewed", State: "renovada", SessionID: x.ID, SessionTitle: x.Title,
				Label: "Sessão renovada: " + t + " nasceu de um resumo da anterior"})
		case x.ID == root.ID:
			evs = append(evs, api.TimelineItem{At: x.CreatedAt, Type: "created", State: "criada", SessionID: x.ID, SessionTitle: x.Title, Label: "Orquestradora criada: " + t})
		default:
			evs = append(evs, api.TimelineItem{At: x.CreatedAt, Type: "created", State: "criada", SessionID: x.ID, SessionTitle: x.Title, Label: "Executora aberta: " + t})
		}
		switch x.Status {
		case api.StatusPrecisaVoce:
			evs = append(evs, api.TimelineItem{At: x.UpdatedAt, Type: "status", State: x.Status, SessionID: x.ID, SessionTitle: x.Title, Label: t + " pediu a sua decisão"})
		case api.StatusParada:
			evs = append(evs, api.TimelineItem{At: x.UpdatedAt, Type: "status", State: x.Status, SessionID: x.ID, SessionTitle: x.Title, Label: t + " ficou parada"})
		case api.StatusEncerrada:
			at := x.UpdatedAt
			if x.EndedAt != nil {
				at = *x.EndedAt
			}
			evs = append(evs, api.TimelineItem{At: at, Type: "ended", State: x.Status, SessionID: x.ID, SessionTitle: x.Title, Label: t + " terminou"})
		}
		for _, c := range s.st.children(x.ID) {
			walk(c)
		}
	}
	walk(root)
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].At < evs[j].At })
	total := s.st.sessionCost(root).TotalUSD
	for i := range evs {
		evs[i].ID = int64(i + 1)
		evs[i].CostUSD = total * float64(i+1) / float64(len(evs)) // cresce com o tempo e fecha no total da árvore
	}
	out := api.TimelineList{Items: []api.TimelineItem{}}
	for _, e := range evs {
		if e.ID <= after {
			continue
		}
		if len(out.Items) == limit {
			out.NextCursor = ptr(strconv.FormatInt(out.Items[limit-1].ID, 10))
			break
		}
		out.Items = append(out.Items, e)
	}
	api.WriteJSON(w, http.StatusOK, out)
}
