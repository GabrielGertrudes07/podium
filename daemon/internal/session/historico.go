package session

// Plano 07: Histórico, busca global, Renovar e linha do tempo da orquestradora.
// Nada aqui abre sessão sozinho: Renew só roda com o resumo que o dono aprovou, numa chamada explícita.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/renew"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Summarizer gera o resumo por agente (renew.Agent). Devolve o texto e o custo em US$.
type Summarizer interface {
	Summarize(ctx context.Context, input string) (string, float64, error)
}

// CostPoint é o custo de uma mensagem em um instante (série da linha do tempo).
type CostPoint struct {
	At      time.Time
	CostUSD float64
}

const maxFirstPrompt = 2000

// firstPrompt é o que fica guardado (e indexado) do primeiro pedido: mascarado e com teto.
func firstPrompt(text string) string {
	t := strings.TrimSpace(MaskSecrets(text))
	if r := []rune(t); len(r) > maxFirstPrompt {
		t = string(r[:maxFirstPrompt])
	}
	return t
}

func createdData(x store.Session, motivoConta string) string {
	d := map[string]any{"title": x.Title, "parent_id": x.ParentID, "renewed_from": x.RenewedFrom}
	if motivoConta != "" { // plano 259: filha de orquestradora: qual conta foi escolhida e por quê
		d["account"], d["account_reason"] = x.Account, motivoConta
	}
	b, _ := json.Marshal(d)
	return string(b)
}

// ---- Histórico e busca ----

func historyItem(x store.Session) api.HistoryItem {
	var sum *string
	if x.Summary != "" {
		s := x.Summary
		sum = &s
	}
	end := ""
	if x.EndedAt != nil {
		end = *x.EndedAt
	}
	return api.HistoryItem{SessionID: x.ID, Title: x.Title, Area: x.Area, Agent: x.Agent, Model: x.Model, Account: x.Account,
		Summary: sum, Orchestrator: x.Orchestrator, ContextTokens: x.ContextTokens, CostUSD: x.CostUSD, EndedAt: end}
}

// History lista as sessões encerradas (mais recente primeiro), com busca opcional em q.
func (m *Manager) History(ctx context.Context, q string, limit int, cursor string) (api.HistoryList, error) {
	fts := ""
	if strings.TrimSpace(q) != "" {
		var err error
		if fts, err = store.FTSQuery(q); err != nil {
			return api.HistoryList{}, err
		}
	}
	page, err := m.st.History(ctx, fts, limit, cursor)
	if err != nil {
		return api.HistoryList{}, err
	}
	out := api.HistoryList{Items: make([]api.HistoryItem, 0, len(page.Items))}
	for _, x := range page.Items {
		out.Items = append(out.Items, historyItem(x))
	}
	if page.Next != "" {
		n := page.Next
		out.NextCursor = &n
	}
	return out, nil
}

// Search é a busca global (sessões vivas e encerradas); q vazio é 400.
func (m *Manager) Search(ctx context.Context, q string, limit int) (api.SearchList, error) {
	fts, err := store.FTSQuery(q)
	if err != nil {
		return api.SearchList{}, err
	}
	hits, err := m.st.Search(ctx, fts, limit)
	if err != nil {
		return api.SearchList{}, err
	}
	out := api.SearchList{Items: make([]api.SearchHit, 0, len(hits))}
	for _, h := range hits {
		x := h.Session
		out.Items = append(out.Items, api.SearchHit{SessionID: x.ID, Title: x.Title, Status: x.Status, Area: x.Area, Agent: x.Agent,
			Account: x.Account, Folder: x.Folder, Orchestrator: x.Orchestrator, EndedAt: x.EndedAt, Snippet: h.Snippet})
	}
	return out, nil
}

// SearchConteudo é a busca no texto das conversas (plano 147; dona != "" limita à árvore da orquestradora, plano 160): o que o dono escreveu e a resposta final do agente. q vazio é 400.
func (m *Manager) SearchConteudo(ctx context.Context, q string, limit int, dona string) (api.SearchList, error) {
	fts, err := store.FTSQuery(q)
	if err != nil {
		return api.SearchList{}, err
	}
	hits, err := m.st.SearchConteudo(ctx, fts, limit, dona)
	if err != nil {
		return api.SearchList{}, err
	}
	out := api.SearchList{Items: make([]api.SearchHit, 0, len(hits))}
	for _, h := range hits {
		x := h.Session
		out.Items = append(out.Items, api.SearchHit{SessionID: x.ID, Title: x.Title, Status: x.Status, Area: x.Area, Agent: x.Agent,
			Account: x.Account, Folder: x.Folder, Orchestrator: x.Orchestrator, EndedAt: x.EndedAt, Snippet: h.Snippet,
			Role: h.Role, MsgOrd: h.Ord, MsgID: h.UUID})
	}
	return out, nil
}

// ---- Renovar ----

var previewLocks sync.Map // id da sessão → *sync.Mutex: dois previews da mesma sessão não gastam agente duas vezes

func lockFor(id string) *sync.Mutex {
	v, _ := previewLocks.LoadOrStore(id, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// renewable confere que a sessão pode ser renovada: existe e não está no meio de um turno.
func (m *Manager) renewable(ctx context.Context, id string) (store.Session, error) {
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return x, err
	}
	if x.EndedAt == nil && x.Status == api.StatusAtiva {
		return x, ErrBusy
	}
	return x, nil
}

func (m *Manager) conversation(x store.Session) string {
	if m.opt.Transcript == nil {
		return ""
	}
	p := m.opt.Transcript(x)
	if p == "" {
		return ""
	}
	t, err := ConversationText(p)
	if err != nil {
		return ""
	}
	return t
}

// aliveChildren: executoras vivas da sessão (ordem estável por criação).
func (m *Manager) liveChildrenOf(ctx context.Context, id string) ([]store.Session, error) {
	all, err := m.st.ListAlive(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.Session
	for _, c := range all {
		if c.ParentID != nil && *c.ParentID == id {
			out = append(out, c)
		}
	}
	return out, nil
}

func childrenList(cs []store.Session) string {
	var b strings.Builder
	b.WriteString("\n\nExecutoras vivas da orquestradora anterior (continuam ligadas a ela, salvo se você mandou reparentar):\n")
	for _, c := range cs {
		fmt.Fprintf(&b, "- %s (%s, %s)\n", clipRunes(c.Title, 120), c.ID, c.Status)
	}
	return strings.TrimRight(b.String(), "\n")
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// RenewPreview gera (ou devolve o guardado) o resumo para o dono revisar. Não cria nada.
// Sessão no meio de um turno: ErrBusy. Falha do agente nunca bloqueia: vira o resumo mecânico.
func (m *Manager) RenewPreview(ctx context.Context, id string) (api.PreviewResponse, error) {
	if _, err := m.renewable(ctx, id); err != nil {
		return api.PreviewResponse{}, err
	}
	mu := lockFor(id)
	mu.Lock()
	defer mu.Unlock()
	x, err := m.renewable(ctx, id) // reconfere: pode ter virado "ativa" enquanto esperava a vez
	if err != nil {
		return api.PreviewResponse{}, err
	}
	conv := m.conversation(x)
	input := renew.BuildInput(x.Title, x.FirstPrompt, conv)
	hash := renew.Hash(input)
	resp := api.PreviewResponse{}
	cached, ok, err := m.st.GetPreview(ctx, id)
	if err != nil {
		return resp, err
	}
	// o resumo mecânico guardado não impede de tentar o agente de novo (a falha pode ter sido passageira)
	if ok && cached.InputHash == hash && (cached.Source == api.SummaryAgent || m.opt.Summarizer == nil) {
		resp = api.PreviewResponse{Summary: cached.Summary, Source: cached.Source, CostUSD: cached.CostUSD, Cached: true}
	} else {
		resp = m.summarize(ctx, x, conv, input)
		if err := m.st.PutPreview(ctx, id, store.Preview{InputHash: hash, Summary: resp.Summary, Source: resp.Source, CostUSD: resp.CostUSD}, store.Now()); err != nil {
			return resp, err
		}
	}
	if x.Orchestrator {
		if cs, err := m.liveChildrenOf(ctx, id); err == nil && len(cs) > 0 {
			resp.Summary += childrenList(cs) // a lista vai ao dono dentro do texto: ele vê e edita o que será o primeiro prompt
		}
	}
	return resp, nil
}

func (m *Manager) summarize(ctx context.Context, x store.Session, conv, input string) api.PreviewResponse {
	if m.opt.Summarizer != nil {
		txt, cost, err := m.opt.Summarizer.Summarize(ctx, input)
		if err == nil {
			return api.PreviewResponse{Summary: MaskSecrets(txt), Source: api.SummaryAgent, CostUSD: cost}
		}
		// o motivo não vai ao cliente (pode citar conteúdo); o log fica só com o texto do erro
		log.Printf("podiumd: resumo por agente falhou (%s): %v; usando o resumo mecânico\n", x.ID, err)
	}
	return api.PreviewResponse{Summary: MaskSecrets(renew.Mechanical(x.Title, x.FirstPrompt, conv)), Source: api.SummaryMechanical}
}

// Renew abre a sessão nova com o resumo que o dono aprovou como primeiro prompt. Idempotency-Key obrigatória.
// replay=true: a chave já abriu a sessão e ela é devolvida sem abrir outra.
func (m *Manager) Renew(ctx context.Context, id string, req api.RenewRequest, idemKey, bodyHash string) (api.Session, bool, error) {
	if strings.TrimSpace(idemKey) == "" {
		return api.Session{}, false, &InvalidError{"Idempotency-Key é obrigatória em /renew (repetir não pode abrir duas sessões)"}
	}
	sum := strings.TrimSpace(req.Summary)
	if sum == "" {
		return api.Session{}, false, &InvalidError{"summary é obrigatório: é o texto que a sessão nova recebe"}
	}
	if len([]rune(sum)) > renew.MaxSummaryChars {
		return api.Session{}, false, &InvalidError{fmt.Sprintf("summary tem no máximo %d caracteres", renew.MaxSummaryChars)}
	}
	old, err := m.renewable(ctx, id)
	if err != nil {
		return api.Session{}, false, err
	}
	acc := old.Account
	if strings.TrimSpace(req.Account) != "" {
		acc = req.Account
	}
	title := clipRunes(strings.TrimSpace(old.Title), 180) + " (renovada)"
	modo := api.ModeTerminal // a sessão renovada fica no modo da anterior (o padrão novo é chat, mas quem abriu em terminal de propósito continua nele)
	if old.Mode == api.ModeChat && m.opt.ChatEnabled {
		modo = api.ModeChat
	}
	switch req.Mode {
	case "":
	case api.ModeTerminal:
		modo = api.ModeTerminal
	case api.ModeChat:
		if !m.opt.ChatEnabled {
			return api.Session{}, false, &InvalidError{"mode=chat indisponível: o modo chat não está habilitado"}
		}
		modo = api.ModeChat
	default:
		return api.Session{}, false, &InvalidError{"mode deve ser terminal ou chat"}
	}
	creq := api.CreateSessionRequest{Title: title, Area: old.Area, Agent: old.Agent, Model: old.Model, Effort: old.Effort,
		Account: acc, Folder: old.Folder, Orchestrator: old.Orchestrator, Prompt: sum, Mode: modo}
	from := id
	out, existed, err := m.create(ctx, creq, idemKey, bodyHash, &from, nil)
	if err != nil || existed {
		return out, existed, err
	}
	if old.Orchestrator && req.ReparentChildren {
		if err := m.reparent(ctx, old.ID, out.ID); err != nil {
			// falha a meio: a sessão nova não fica de pé, e repetir com a mesma chave tenta de novo
			m.lifeMu.Lock()
			_ = m.end(ctx, out.ID)
			m.lifeMu.Unlock()
			_ = m.st.ForgetIdempotency(ctx, out.ID)
			return api.Session{}, false, err
		}
		out, _ = m.get(ctx, out.ID)
	}
	// o texto que o dono aprovou passa a ser o resumo da sessão antiga: aparece no Histórico e entra na busca
	if err := m.st.SetSummary(ctx, old.ID, MaskSecrets(sum)); err != nil {
		log.Printf("podiumd: não guardou o resumo de %s: %v\n", old.ID, err)
	}
	return out, false, nil
}

// reparent move as executoras vivas da mãe antiga para a nova, tudo ou nada, respeitando o limite.
func (m *Manager) reparent(ctx context.Context, oldID, newID string) error {
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	cs, err := m.liveChildrenOf(ctx, oldID)
	if err != nil {
		return err
	}
	if len(cs) > m.opt.MaxChildren {
		return &InvalidError{fmt.Sprintf("a orquestradora tem %d executoras vivas e a nova aceita no máximo %d: encerre algumas ou renove sem reparentar", len(cs), m.opt.MaxChildren)}
	}
	ids := make([]string, len(cs))
	for i, c := range cs {
		ids[i] = c.ID
	}
	if err := m.st.Reparent(ctx, ids, newID, store.Now()); err != nil {
		return fmt.Errorf("mover as executoras: %w", err)
	}
	for _, id := range ids {
		if out, err := m.get(ctx, id); err == nil {
			m.emit(api.EventSessionUpdated, out)
		}
	}
	return nil
}

// ---- linha do tempo ----

const maxTimelineLimit = 200

// Timeline lista os eventos da orquestradora e das executoras, em ordem estável, com o custo acumulado.
// Sessão que não é orquestradora responde como inexistente (ErrNotFound).
func (m *Manager) Timeline(ctx context.Context, id string, limit int, cursor string) (api.TimelineList, error) {
	root, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.TimelineList{}, err
	}
	if !root.Orchestrator {
		return api.TimelineList{}, ErrNotFound
	}
	var after int64
	if cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || n < 0 {
			return api.TimelineList{}, store.ErrBadCursor
		}
		after = n
	}
	if limit < 1 || limit > maxTimelineLimit {
		limit = 50
	}
	rows, err := m.st.TimelineEvents(ctx, id, after, limit+1)
	if err != nil {
		return api.TimelineList{}, err
	}
	out := api.TimelineList{Items: make([]api.TimelineItem, 0, len(rows))}
	if len(rows) > limit {
		rows = rows[:limit]
		c := strconv.FormatInt(rows[limit-1].ID, 10)
		out.NextCursor = &c
	}
	var series []CostPoint
	if m.opt.Series != nil && len(rows) > 0 {
		if last, err := time.Parse(time.RFC3339, rows[len(rows)-1].At); err == nil {
			series, _ = m.opt.Series(ctx, id, last)
		}
	}
	var acc float64
	next := 0
	for _, r := range rows {
		it := timelineItem(r, id)
		if at, err := time.Parse(time.RFC3339, r.At); err == nil {
			for next < len(series) && !series[next].At.After(at) {
				acc += series[next].CostUSD
				next++
			}
		}
		it.CostUSD = acc
		out.Items = append(out.Items, it)
	}
	return out, nil
}

func timelineItem(r store.TimelineRow, root string) api.TimelineItem {
	it := api.TimelineItem{ID: r.ID, At: r.At, Type: r.Type, SessionID: r.SessionID, SessionTitle: r.SessionTitle}
	var d struct {
		Status      string  `json:"status"`
		Reason      string  `json:"reason"`
		RenewedFrom *string `json:"renewed_from"`
	}
	_ = json.Unmarshal([]byte(r.Data), &d)
	t := "«" + clipRunes(r.SessionTitle, 80) + "»"
	switch r.Type {
	case "created":
		switch {
		case d.RenewedFrom != nil:
			it.Type, it.State, it.Label = "renewed", "renovada", "Sessão renovada: "+t+" nasceu de um resumo da anterior"
		case r.SessionID == root:
			it.State, it.Label = "criada", "Orquestradora criada: "+t
		default:
			it.State, it.Label = "criada", "Criou a executora "+t
		}
	case "status":
		it.State = d.Status
		switch d.Status {
		case api.StatusAtiva:
			it.Label = t + " começou a trabalhar"
		case api.StatusPrecisaVoce:
			it.Label = t + " pediu uma decisão"
		case api.StatusParada:
			it.Label = t + " concluiu o turno e parou"
		default:
			it.Label = t + " mudou de estado"
		}
	case "ended":
		it.State = api.StatusEncerrada
		it.Label = t + " foi encerrada"
		if d.Reason != "" {
			it.Label += ": " + clipRunes(MaskSecrets(d.Reason), 120)
		}
	case "move_failed":
		var mv struct {
			To, Error string
		}
		_ = json.Unmarshal([]byte(r.Data), &mv)
		it.State = "movida_falhou"
		it.Label = t + ": não consegui mover para a conta " + clipRunes(mv.To, 60)
		if mv.Error != "" {
			it.Label += " (" + clipRunes(MaskSecrets(mv.Error), 120) + ")"
		}
	case "move":
		var mv struct {
			From, To, Reason string
			Interrupted      bool
		}
		_ = json.Unmarshal([]byte(r.Data), &mv)
		it.State = "movida"
		it.Label = t + " foi movida da conta " + clipRunes(mv.From, 60) + " para " + clipRunes(mv.To, 60)
		if mv.Interrupted {
			it.Label += " (o turno foi interrompido)"
		}
		if mv.Reason != "" {
			it.Label += ": " + clipRunes(mv.Reason, 60)
		}
	default:
		it.State, it.Label = r.Type, t+": "+r.Type
	}
	return it
}
