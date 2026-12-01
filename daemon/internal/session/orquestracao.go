package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// ActiveChildrenError é o "voltar a normal" recusado porque a orquestradora ainda tem executoras vivas (plano 71, 409
// orchestrator_has_children). Não confundir com ErrActiveChildren (encerrar a mãe, has_active_children).
type ActiveChildrenError struct{ N int }

func (e *ActiveChildrenError) Error() string {
	if e.N == 1 {
		return "a sessão ainda tem 1 executora viva: encerre ou conclua a executora antes de voltar a normal"
	}
	return fmt.Sprintf("a sessão ainda tem %d executoras vivas: encerre ou conclua as executoras antes de voltar a normal", e.N)
}

// depthOf conta quantos ancestrais a sessão tem (raiz = 0). Ciclo em dado corrompido vira erro.
func (m *Manager) depthOf(ctx context.Context, x store.Session) (int, error) {
	d := 0
	for x.ParentID != nil {
		d++
		if d > 32 {
			return d, &InvalidError{"árvore de sessões com ciclo"}
		}
		p, err := m.st.GetSession(ctx, *x.ParentID)
		if err != nil {
			return d, err
		}
		x = p
	}
	return d, nil
}

func (m *Manager) aliveChildren(ctx context.Context, id string) ([]store.Session, error) {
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

// checkParent valida a mãe de uma executora nova e devolve a área dela. Chamar com lifeMu preso.
// replay: a Idempotency-Key já criou a sessão; só confere que a mãe existe (a repetição devolve a antiga).
func (m *Manager) checkParent(ctx context.Context, parentID string, replay bool) (string, error) {
	p, err := m.st.GetSession(ctx, parentID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", &InvalidError{"parent_id não existe"}
		}
		return "", err
	}
	if replay {
		return p.Area, nil
	}
	if p.EndedAt != nil {
		return "", &InvalidError{"a sessão mãe está encerrada: abra a executora em uma sessão viva"}
	}
	if !p.Orchestrator {
		return "", &InvalidError{"a sessão mãe não é orquestradora: marque-a antes de abrir executoras (no MCP do Podium, chame tornar_orquestradora)"}
	}
	d, err := m.depthOf(ctx, p)
	if err != nil {
		return "", err
	}
	if d+1 > m.opt.MaxDepth {
		return "", &InvalidError{fmt.Sprintf("profundidade máxima da árvore é %d", m.opt.MaxDepth)}
	}
	kids, err := m.aliveChildren(ctx, parentID)
	if err != nil {
		return "", err
	}
	sub := ciclo.SubstituiDe(ctx) // rotação (plano 91.3): a sessão trocada ainda está viva, a nova toma a vaga dela
	conta := len(kids)
	for _, k := range kids {
		if sub != "" && k.ID == sub {
			conta--
		}
	}
	if conta >= m.opt.MaxChildren {
		return "", &InvalidError{fmt.Sprintf("limite de %d executoras vivas por orquestradora atingido", m.opt.MaxChildren)}
	}
	return p.Area, nil
}

// IsChildOf diz se child é executora direta de parent (e existe).
func (m *Manager) IsChildOf(ctx context.Context, parent, child string) (bool, error) {
	x, err := m.st.GetSession(ctx, child)
	if err != nil {
		return false, err
	}
	return x.ParentID != nil && *x.ParentID == parent, nil
}

// AguardaDecisao diz se a sessão está parada num pedido de permissão (item de aprovação pendente na fila ou diálogo nativo do
// Claude Code): só quem decide o pedido (o dono, ou a mãe pela rota própria) pode respondê-lo; digitar nela por `enviar`
// contornaria a política de aprovação. Pergunta (AskUserQuestion) e outros diálogos não entram: a mãe responde por `enviar`.
func (m *Manager) AguardaDecisao(ctx context.Context, id string) bool {
	m.mu.Lock()
	l := m.live[id]
	nativo := l != nil && l.nativo
	m.mu.Unlock()
	if nativo {
		return true
	}
	return m.opt.AprovacaoPendente != nil && m.opt.AprovacaoPendente(id)
}

// SetOrchestrator marca ou desmarca a sessão como orquestradora sem opções (não interrompe turno; desmarcar com executora viva
// é ActiveChildrenError, 409 orchestrator_has_children). Idempotente.
func (m *Manager) SetOrchestrator(ctx context.Context, id string, on bool) (api.Session, error) {
	return m.SetOrchestratorOpts(ctx, id, api.OrchestratorRequest{Orchestrator: on})
}

// MensagemVirouOrquestradora é o que a sessão recebe ao voltar já orquestradora depois de ter o turno interrompido para isso.
const MensagemVirouOrquestradora = "O Podium reabriu esta sessão como ORQUESTRADORA a pedido do dono: o servidor MCP \"podium\" e as instruções de orquestradora " +
	"já estão carregados (criar_sessao, esperar_filhas, ler, enviar, decidir_pedido...). O turno anterior foi interrompido só para isso: " +
	"continue exatamente de onde parou e, de agora em diante, delegue o trabalho pesado a executoras."

// SetOrchestratorOpts é o SetOrchestrator completo (plano 57). Marcar: a marca vale na hora (banco); carregar o MCP exige reabrir o
// agente com resume: parada, reabre já; no meio de um turno só reabre SEM cortar o turno (orchestrator_pending, aplicado quando a
// sessão parar, plano 33) — ou, com Interrupt, o daemon interrompe o turno, espera parar por evento, reabre e retoma com uma
// mensagem explicando. Desmarcar com executora viva: sempre recusa (plano 71; o campo Children do plano 57 é ignorado).
func (m *Manager) SetOrchestratorOpts(ctx context.Context, id string, req api.OrchestratorRequest) (api.Session, error) {
	on := req.Orchestrator
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.Session{}, err
	}
	if s.EndedAt != nil {
		return api.Session{}, ErrEnded
	}
	m.mu.Lock()
	_, movendo := m.moving[id]
	m.mu.Unlock()
	if movendo {
		return api.Session{}, &ConflictError{"a sessão está sendo movida de conta: espere terminar"}
	}
	if s.Orchestrator == on {
		return m.get(ctx, id)
	}
	interromper := false
	if !on {
		kids, err := m.aliveChildren(ctx, id)
		if err != nil {
			return api.Session{}, err
		}
		if len(kids) > 0 {
			// plano 71 (A): com executora viva a sessão não volta a normal (nem por "end" nem por "keep"): as executoras ficariam
			// sem quem as acompanhe, ou seriam encerradas por um clique. O dono encerra ou conclui as executoras antes.
			return api.Session{}, &ActiveChildrenError{N: len(kids)}
		}
		if err := m.st.SetOrchestrator(ctx, id, false, store.Now()); err != nil {
			return api.Session{}, err
		}
		// plano 58: o dono desmarcou; a sessão não volta a se marcar sozinha (tornar_orquestradora recusa depois disto)
		_ = m.st.AddEvent(ctx, id, eventoDonoDesmarcou, "{}", store.Now())
		m.setPending(id, false) // nunca carregou o MCP: nada a aplicar quando parar
		if m.opt.OnRevoke != nil {
			m.opt.OnRevoke(id) // o token de escopo some; o MCP já carregado passa a receber 401
		}
	} else {
		if err := m.promote(ctx, s); err != nil {
			return api.Session{}, err
		}
		interromper = req.Interrupt
	}
	out, err := m.get(ctx, id)
	if err == nil {
		m.emit(api.EventSessionUpdated, out)
		m.link(ctx, id)
	}
	if interromper {
		m.interromperParaVirar(id)
	}
	return out, err
}

// interromperParaVirar, depois de a marca estar gravada com o relançamento pendente numa sessão que trabalha: manda o Esc em segundo
// plano e espera a sessão parar por evento; a parada dispara aplicarPendencia (reabre com o MCP e entrega a mensagem). Se a sessão
// não parar no prazo, nada se perde: a pendência segue valendo para a próxima parada natural, sem a mensagem de "interrompida".
func (m *Manager) interromperParaVirar(id string) {
	m.mu.Lock()
	l := m.live[id]
	pendente := l != nil && l.mcpPending
	if pendente && l.state.Status() == api.StatusAtiva {
		l.mcpMsg = MensagemVirouOrquestradora
	} else {
		pendente = false // parada (já reabriu) ou esperando o dono (não se interrompe diálogo de permissão)
	}
	m.mu.Unlock()
	if !pendente {
		return
	}
	go func() {
		ctx := context.Background()
		res := m.interromper(ctx, id, l, m.moverEspera())
		if res == escParou {
			return // a parada já disparou aplicarPendencia
		}
		m.mu.Lock()
		l.mcpMsg = ""
		m.mu.Unlock()
		motivo := map[resultadoEsc]string{
			escSumiu:       "a sessão foi encerrada",
			escSemTerminal: "o terminal da sessão não respondeu ao Esc",
			escPrazo:       "a sessão não parou no prazo depois do Esc",
		}[res]
		data, _ := json.Marshal(map[string]string{"reason": motivo})
		_ = m.st.AddEvent(ctx, id, "orchestrator_interrupt_failed", string(data), store.Now())
		log.Printf("podiumd: a sessão %s não foi interrompida para virar orquestradora (%s); a reabertura fica para quando ela parar", id, motivo)
		if out, err := m.get(ctx, id); err == nil {
			m.emit(api.EventSessionUpdated, out)
		}
	}()
}

// encerrarDescendentes encerra as executoras vivas (da mais funda para a mais rasa), sem encerrar a própria sessão. lifeMu preso.
func (m *Manager) encerrarDescendentes(ctx context.Context, id string) error {
	var order []string
	var walk func(id string, depth int) error
	walk = func(id string, depth int) error {
		if depth > 32 {
			return &InvalidError{"árvore de sessões com ciclo"}
		}
		kids, err := m.aliveChildren(ctx, id)
		if err != nil {
			return err
		}
		for _, k := range kids {
			if err := walk(k.ID, depth+1); err != nil {
				return err
			}
			order = append(order, k.ID)
		}
		return nil
	}
	if err := walk(id, 0); err != nil {
		return err
	}
	for _, x := range order {
		if err := m.end(ctx, x); err != nil {
			return err
		}
	}
	return nil
}

// promote liga a marca e, se há processo vivo parado, o troca por um com o MCP (resume). Com a sessão no meio
// de um turno só grava a marca e deixa o relançamento pendente (aplicarPendencia, quando parar). Chamar com lifeMu preso.
func (m *Manager) promote(ctx context.Context, s store.Session) error {
	m.mu.Lock()
	l := m.live[s.ID]
	m.mu.Unlock()
	if l == nil {
		return m.st.SetOrchestrator(ctx, s.ID, true, store.Now())
	}
	if s.Agent == api.AgentCodex && s.AgentSessionID == "" {
		return &InvalidError{"a sessão do Codex ainda não tem id de conversa: espere o primeiro turno e tente de novo"}
	}
	l.wmu.Lock() // nenhum input passa enquanto trocamos o processo
	defer l.wmu.Unlock()
	cur, err := m.st.GetSession(ctx, s.ID)
	if err != nil {
		return err
	}
	if cur.Status != api.StatusParada {
		if err := m.st.SetOrchestrator(ctx, s.ID, true, store.Now()); err != nil {
			return err
		}
		m.setPending(s.ID, true)
		return nil
	}
	return m.relaunchAsOrchestrator(ctx, cur, l, "")
}

// relaunchAsOrchestrator grava a marca e troca o processo parado por um com o MCP. Chamar com lifeMu e l.wmu
// presos e a sessão parada.
func (m *Manager) relaunchAsOrchestrator(ctx context.Context, cur store.Session, l *live, prompt string) error {
	id := cur.ID
	if err := m.st.SetOrchestrator(ctx, id, true, store.Now()); err != nil {
		return err
	}
	// sai do mapa antes de parar: o watch do processo antigo vê "não é o atual" e não encerra a sessão
	m.mu.Lock()
	delete(m.live, id)
	m.mu.Unlock()
	l.proc.Stop(m.opt.StopGrace)
	cur.Orchestrator = true
	// --resume só com conversa gravada; sem ela, --session-id (novo) + MCP
	if err := m.launchGuarded(ctx, cur, m.canResume(cur), prompt, true); err != nil {
		// volta ao que era: sem a marca, relança normal; se nem isso, encerra com o motivo
		_ = m.st.SetOrchestrator(ctx, id, false, store.Now())
		cur.Orchestrator = false
		if err2 := m.launch(ctx, cur, m.canResume(cur), ""); err2 != nil {
			m.endWithReason(ctx, id, "falha ao reabrir: "+err2.Error())
		}
		return fmt.Errorf("reabrir como orquestradora: %w", err)
	}
	return nil
}

// setPending liga ou desliga a pendência de MCP do processo vivo da sessão (memória: o reinício do daemon já
// relança a orquestradora com o MCP, pela marca do banco).
func (m *Manager) setPending(id string, on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.live[id]; l != nil {
		l.mcpPending = on
	}
}

// pendingSet devolve os ids com MCP pendente (uma leitura só para listas).
func (m *Manager) pendingSet() map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out map[string]bool
	for id, l := range m.live {
		if l.mcpPending {
			if out == nil {
				out = map[string]bool{}
			}
			out[id] = true
		}
	}
	return out
}

// aplicarPendencia roda quando a sessão para: se a marca foi feita no meio do turno, reabre o agente com o MCP,
// uma vez. Se voltou a trabalhar antes de a trava ser pega, segue pendente para a próxima parada.
func (m *Manager) aplicarPendencia(id string, l *live) {
	m.mu.Lock()
	quer := m.live[id] == l && l.mcpPending
	m.mu.Unlock()
	if !quer {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	m.mu.Lock()
	quer = m.live[id] == l && l.mcpPending
	m.mu.Unlock()
	if !quer {
		return
	}
	cur, err := m.st.GetSession(ctx, id)
	if err != nil || cur.EndedAt != nil || !cur.Orchestrator {
		m.setPending(id, false)
		return
	}
	l.wmu.Lock()
	defer l.wmu.Unlock()
	if cur, err = m.st.GetSession(ctx, id); err != nil || cur.Status != api.StatusParada {
		return // voltou a trabalhar: fica pendente
	}
	m.setPending(id, false)
	m.mu.Lock()
	msg := l.mcpMsg
	m.mu.Unlock()
	if err := m.relaunchAsOrchestrator(ctx, cur, l, msg); err != nil {
		log.Printf("podiumd: a sessão %s parou mas não abriu como orquestradora: %v", id, err)
	}
	if out, err := m.get(ctx, id); err == nil {
		m.emit(api.EventSessionUpdated, out)
		m.link(ctx, id)
	}
}

// revertPromotion trata o processo recém-promovido que morreu logo (falha assíncrona do relançamento):
// tira a marca, revoga o token e relança a sessão normal; só se nem isso subir ela é encerrada, com o motivo.
func (m *Manager) revertPromotion(ctx context.Context, id string, code int) {
	m.lifeMu.Lock() // espera o promote terminar
	defer m.lifeMu.Unlock()
	cur, err := m.st.GetSession(ctx, id)
	if err != nil || cur.EndedAt != nil || !cur.Orchestrator {
		return
	}
	m.mu.Lock()
	taken := m.live[id] != nil
	m.mu.Unlock()
	if taken {
		return
	}
	log.Printf("podiumd: a sessão %s morreu (código %d) ao virar orquestradora; voltando a sessão normal", id, code)
	_ = m.st.SetOrchestrator(ctx, id, false, store.Now())
	if m.opt.OnRevoke != nil {
		m.opt.OnRevoke(id)
	}
	_ = m.st.AddEvent(ctx, id, "orchestrator_revert", fmt.Sprintf(`{"reason":"o processo terminou (código %d) ao virar orquestradora"}`, code), store.Now())
	cur.Orchestrator = false
	if err := m.launch(ctx, cur, m.canResume(cur), ""); err != nil {
		m.endWithReason(ctx, id, "falha ao reabrir: "+err.Error())
		return
	}
	if out, err := m.get(ctx, id); err == nil {
		m.emit(api.EventSessionUpdated, out)
		m.link(ctx, id)
	}
}

// EndCascade encerra as executoras vivas (da mais funda para a mais rasa) e depois a sessão.
// Só por pedido explícito (DELETE ?cascade=true).
func (m *Manager) EndCascade(ctx context.Context, id string) error {
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	if _, err := m.st.GetSession(ctx, id); err != nil {
		return err
	}
	var order []string
	var walk func(id string, depth int) error
	walk = func(id string, depth int) error {
		if depth > 32 {
			return &InvalidError{"árvore de sessões com ciclo"}
		}
		kids, err := m.aliveChildren(ctx, id)
		if err != nil {
			return err
		}
		for _, k := range kids {
			if err := walk(k.ID, depth+1); err != nil {
				return err
			}
			order = append(order, k.ID)
		}
		return nil
	}
	if err := walk(id, 0); err != nil {
		return err
	}
	order = append(order, id)
	for _, x := range order {
		if err := m.end(ctx, x); err != nil {
			return err
		}
	}
	return nil
}

// MaxOutputBytes é o teto de GET /v1/sessions/{id}/output.
const MaxOutputBytes = 64 << 10

// Output devolve a saída recente da sessão viva em texto puro, com segredos mascarados.
func (m *Manager) Output(ctx context.Context, id string, maxBytes int, preferTranscript bool) (api.SessionOutput, error) {
	if maxBytes < 1 || maxBytes > MaxOutputBytes {
		return api.SessionOutput{}, &InvalidError{fmt.Sprintf("bytes deve ser de 1 a %d", MaxOutputBytes)}
	}
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.SessionOutput{}, err
	}
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if s.EndedAt != nil || l == nil {
		return api.SessionOutput{}, ErrEnded
	}
	text, source := "", "tela"
	if preferTranscript && m.opt.Transcript != nil {
		if p := m.opt.Transcript(s); p != "" {
			if t, err := ConversationText(p); err == nil && t != "" {
				text, source = t, "transcript"
			}
		}
	}
	if source == "tela" && s.Mode == api.ModeChat {
		// plano 07, K: em chat não há tela; o texto é a conversa do anel (semeado do jsonl do claude)
		if c := l.chat(); c != nil {
			if t := chatText(c.History()); t != "" {
				text, source = t, "transcript"
			}
		}
	}
	if source == "tela" {
		text = CleanOutput(l.recent())
	}
	trunc := false
	if len(text) > maxBytes {
		text = text[len(text)-maxBytes:]
		for len(text) > 0 && text[0]&0xC0 == 0x80 { // não corta no meio de um caractere UTF-8
			text = text[1:]
		}
		trunc = true
	}
	return api.SessionOutput{SessionID: id, Status: s.Status, Text: text, Truncated: trunc, Source: source}, nil
}

// chatText monta o texto corrido da conversa (mensagens completas, "papel: texto") com segredos mascarados.
func chatText(evs []api.ChatEvent) string {
	var b strings.Builder
	for _, ev := range evs {
		if ev.Kind != "message" {
			continue
		}
		for _, bl := range ev.Blocks {
			if bl.Type == "text" && strings.TrimSpace(bl.Text) != "" {
				b.WriteString(ev.Role + ": " + bl.Text + "\n\n")
			}
		}
	}
	return MaskSecrets(strings.TrimSpace(b.String()))
}

// IsSiblingOf diz se id é executora VIVA de OUTRA orquestradora, na mesma pasta de owner (plano 07, K). A própria árvore
// de owner e outra pasta não são irmãs (a primeira se lê com `ler`).
func (m *Manager) IsSiblingOf(ctx context.Context, owner, id string) (bool, error) {
	me, err := m.st.GetSession(ctx, owner)
	if err != nil {
		return false, err
	}
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return false, err
	}
	if x.EndedAt != nil || x.ParentID == nil || *x.ParentID == owner || x.ID == owner || x.Folder != me.Folder || me.Folder == "" {
		return false, nil
	}
	p, err := m.st.GetSession(ctx, *x.ParentID)
	if err != nil {
		return false, err
	}
	return p.Orchestrator && p.EndedAt == nil, nil
}

// Sibling devolve a visão só-leitura de uma executora (o chamador já conferiu IsSiblingOf).
func (m *Manager) Sibling(ctx context.Context, id string, maxBytes int) (api.SiblingView, error) {
	out, err := m.Output(ctx, id, maxBytes, true)
	if err != nil {
		return api.SiblingView{}, err
	}
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.SiblingView{}, err
	}
	v := api.SiblingView{SessionID: id, Title: s.Title, Status: out.Status, Text: out.Text, Truncated: out.Truncated}
	if d, _ := m.st.LastReportData(ctx, id); d != "" {
		var r api.ChildReport
		if json.Unmarshal([]byte(d), &r) == nil {
			v.Etapa, v.PR = MaskSecrets(r.Etapa), MaskSecrets(r.PR)
		}
	}
	return v, nil
}
