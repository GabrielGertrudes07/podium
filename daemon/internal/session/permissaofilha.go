package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 57 (F): a mãe decide os pedidos de permissão das filhas. Dois caminhos, ambos por evento (nunca por leitura de tela):
//   - o pedido passa pela fila (hook PermissionRequest): a fila chama PedidoDeFilha ao criar o item e a mãe decide por
//     decidir_pedido (aprovar ou negar, conforme o risco e a política);
//   - o Claude Code mostra um diálogo nativo (hook Notification permission_prompt) e nenhum item aparece na fila: depois de
//     PermissionGrace a filha segue em precisa_voce sem item, o daemon grava o aviso "nativo" e a mãe só pode negar (Esc) ou
//     encaminhar ao dono.

// PedidoDeFilha trata um item novo da fila de uma executora. Chamado pela fila (OnAdded); não bloqueia.
//
// Plano 92 (item 8): o pedido que a política da mãe permite aprovar (padrão: risco baixo e médio) é decidido AGORA pelo daemon, sem
// turno de LLM e sem acordar a mãe: decided_by "politica:<mãe>" e o motivo no item. Só o que a política não cobre (risco alto,
// so_baixo/so_dono) segue para a mãe/dono pelo child_permission, como antes. Se a decisão automática falhar (o hook já foi embora,
// o terminal assumiu), o pedido cai no caminho de antes: a mãe é avisada.
func (m *Manager) PedidoDeFilha(it api.QueueItem) {
	if it.Kind != api.QueueAprovacao || m.fechando() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if m.decidirPorPolitica(ctx, it) {
			return
		}
		m.avisarPermissao(ctx, it.SessionID, "item:"+it.ID, &api.ChildPermission{ItemID: it.ID, Command: it.Command, Risk: it.Risk, Preview: it.Preview})
	}()
}

// ByPolitica é o decided_by das aprovações automáticas pela política da mãe.
func ByPolitica(mae string) string { return "politica:" + mae }

// decidirPorPolitica aprova o pedido da filha quando a política da mãe orquestradora o cobre. true = decidido (nada a avisar).
func (m *Manager) decidirPorPolitica(ctx context.Context, it api.QueueItem) bool {
	if m.opt.DecidirFila == nil {
		return false
	}
	x, err := m.st.GetSession(ctx, it.SessionID)
	if err != nil || x.ParentID == nil || x.EndedAt != nil {
		return false
	}
	mae := *x.ParentID
	row, err := m.st.GetSession(ctx, mae)
	if err != nil || !row.Orchestrator || row.EndedAt != nil {
		return false
	}
	pol := politica(m, ctx, mae)
	if !queue.PodeAprovar(pol, it.Risk) {
		return false
	}
	nota := fmt.Sprintf("aprovado pela política %q da orquestradora (risco %s)", queue.RotuloPolitica(pol), it.Risk)
	if err := m.opt.DecidirFila(ctx, it.ID, api.DecisaoAprovar, ByPolitica(mae), nota); err != nil {
		log.Printf("podiumd: aprovação automática do pedido %s da executora %s falhou (a mãe decide): %v", it.ID, it.SessionID, err)
		return false
	}
	return true
}

// PerguntaDeFilha (plano 92, item 9; plano 97) repassa à mãe a pergunta de uma executora (AskUserQuestion): a linha [Podium] já leva as
// perguntas e as opções; a mãe pergunta ao dono no chat dela e devolve com responder_filha. Só vale para executora de orquestradora;
// as demais perguntas seguem só para o dono. O cartão da executora NUNCA some antes da resposta: quem responder primeiro (a mãe ou o
// dono) fecha o item. Fallback (plano 97): mãe encerrada ou parada no teto de contexto/orçamento → a mãe nem é avisada e a pergunta
// fica com o dono (ela é avisada depois que ele responder); mãe sem turno em PerguntaTurnoMax → o aviso pendente é retirado.
func (m *Manager) PerguntaDeFilha(it api.QueueItem, ask *api.ChatAskEvent) {
	if ask == nil || ask.Kind != api.AskQuestion || m.fechando() {
		return
	}
	qs := append([]api.ChatQuestion(nil), ask.Questions...)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		mae, ok := m.maeAtendePergunta(ctx, it.SessionID)
		if !ok {
			return // fallback: fica com o dono no cartão da executora
		}
		m.avisarPermissao(ctx, it.SessionID, "item:"+it.ID, &api.ChildPermission{ItemID: it.ID, Command: it.Command, Risk: it.Risk, Preview: it.Preview,
			AskKind: "question", Questions: qs})
		time.AfterFunc(m.opt.PerguntaTurnoMax, func() {
			if !m.fechando() {
				m.retirarAvisoPergunta(mae, it.ID)
			}
		})
	}()
}

// maeAtendePergunta diz se a mãe da executora pode atender uma pergunta agora: orquestradora viva e fora do teto de contexto ou de
// orçamento (parada gravando estado, ela não conversa com o dono).
func (m *Manager) maeAtendePergunta(ctx context.Context, filha string) (string, bool) {
	x, err := m.st.GetSession(ctx, filha)
	if err != nil || x.ParentID == nil || x.EndedAt != nil {
		return "", false
	}
	mae, ok := m.maeParaAvisar(ctx, x)
	if !ok {
		return "", false
	}
	if mae.ContextTokens >= m.ConsumoAjustes(ctx).ContextCeiling {
		return "", false
	}
	flags, err := m.st.Flags(ctx, mae.ID)
	if err != nil || flags[flagRotEvt] != "" || flags[flagRotSelf] != "" || flags[flagBudgetOrdem] != "" {
		return "", false
	}
	return mae.ID, true
}

// retirarAvisoPergunta tira da fila de avisos da mãe a pergunta ainda não entregue (o dono já respondeu ou ela ficou sem turno).
func (m *Manager) retirarAvisoPergunta(mae, itemID string) {
	a := m.push
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.maes[mae]
	if f == nil {
		return
	}
	for k, it := range f.itens {
		if it.Estado == avPermissao && it.Det != nil && it.Det.AskKind == "question" && it.Det.ItemID == itemID {
			delete(f.itens, k)
		}
	}
	if len(f.itens) == 0 {
		f.desde = time.Time{}
		if f.timer != nil {
			f.timer.Stop()
		}
	}
}

// estadoPerguntaRespondida marca o child_effort que avisa a mãe de que o dono respondeu a pergunta no cartão.
const estadoPerguntaRespondida = "pergunta_respondida"

// PerguntaRespondida (plano 97) é o gancho da fila (OnDecided, com a fila presa: não bloqueia). Pergunta de executora decidida: o
// aviso pendente à mãe sai da fila; se quem decidiu foi o dono (no cartão), a mãe é avisada de que não deve perguntar de novo.
func (m *Manager) PerguntaRespondida(it api.QueueItem) {
	if it.Kind != api.QueuePergunta || m.fechando() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		x, err := m.st.GetSession(ctx, it.SessionID)
		if err != nil || x.ParentID == nil {
			return
		}
		mae := *x.ParentID
		m.retirarAvisoPergunta(mae, it.ID)
		if strings.HasPrefix(it.DecidedBy, queue.ByOrquestradora("")) {
			return // foi a própria mãe que respondeu
		}
		acao := "respondida pelo dono no cartão da executora"
		if it.Status == api.QueueNegado {
			acao = "recusada pelo dono no cartão da executora"
		}
		m.AvisarEsforco(ctx, mae, api.ChildEffort{Esforco: "pergunta:" + it.ID, Estado: estadoPerguntaRespondida,
			Texto: fmt.Sprintf("a pergunta (pedido %s) da executora %q foi %s: não pergunte de novo ao dono nem chame responder_filha", it.ID, saneiaTitulo(x.Title), acao)}, x.Title)
	}()
}

// avisarPermissao grava o child_permission para a mãe da sessão e a acorda. A política vai junto (o que a mãe pode fazer).
func (m *Manager) avisarPermissao(ctx context.Context, filha, chave string, p *api.ChildPermission) {
	x, err := m.st.GetSession(ctx, filha)
	if err != nil || x.ParentID == nil || x.EndedAt != nil {
		return
	}
	mae := *x.ParentID
	row, err := m.st.GetSession(ctx, mae)
	if err != nil || !row.Orchestrator {
		return
	}
	switch {
	case p.AskKind == "question":
		p.Policy = "responder"
	case p.Native:
		p.Policy = "so_negar"
	case queue.PodeAprovar(politica(m, ctx, mae), p.Risk):
		p.Policy = "decide"
	default:
		p.Policy = "dono"
	}
	ev := api.ChildEvent{Kind: store.ChildPermission, ChildID: filha, Title: x.Title, Permission: p, At: store.Now()}
	if evID, novo := m.gravarAviso(ctx, mae, ev, "perm:"+filha+":"+chave); novo {
		m.enfileirarAviso(ctx, mae, evID, ev, false)
		if m.opt.OnGatilho != nil && p.Policy != "decide" { // plano 91.10: o que sobrou para a mãe ou o dono é bloqueio da filha
			m.opt.OnGatilho(context.WithoutCancel(ctx), "bloqueio", filha, MaskSecrets("a sessão pediu "+p.Policy+": "+p.Command+" "+p.Preview+" (risco "+p.Risk+")"))
		}
	}
}

func politica(m *Manager, ctx context.Context, mae string) string {
	p, _ := m.st.ChildApproval(ctx, mae)
	return p
}

// vigiarPromptNativo, depois de PermissionGrace, confere se a filha segue parada no pedido sem que a fila tenha criado item.
func (m *Manager) vigiarPromptNativo(id string, turno uint64) {
	if m.opt.TemPedidoNaFila == nil || m.fechando() {
		return
	}
	inicio := time.Now()
	time.AfterFunc(m.opt.PermissionGrace, func() {
		m.mu.Lock()
		l := m.live[id]
		visto := l != nil && l.turnoVisto == turno && !l.nativo
		m.mu.Unlock()
		if !visto || l.proc.Exited() || m.opt.TemPedidoNaFila(id, inicio.Add(-10*time.Second)) {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if x, err := m.st.GetSession(ctx, id); err != nil || x.ParentID == nil || x.Status != api.StatusPrecisaVoce {
			return
		}
		m.mu.Lock()
		if l.turnoVisto != turno { // respondido entre a conferência e agora
			m.mu.Unlock()
			return
		}
		l.nativo = true
		m.mu.Unlock()
		m.avisarPermissao(ctx, id, fmt.Sprintf("nativo:%d", turno), &api.ChildPermission{Native: true,
			Preview: "Diálogo de permissão do próprio Claude Code (não passa pela fila do Podium). O Podium não sabe o que ele pede."})
	})
}

// PedidosNativos implementa queue.Nativo: as filhas diretas da mãe presas num diálogo nativo.
func (m *Manager) PedidosNativos(ctx context.Context, mae string) []api.ChildRequest {
	out := []api.ChildRequest{}
	m.mu.Lock()
	var ids []string
	for id, l := range m.live {
		if l.nativo {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	sort.Strings(ids)
	for _, id := range ids {
		k, err := m.st.GetSession(ctx, id)
		if err != nil || k.ParentID == nil || *k.ParentID != mae || k.EndedAt != nil {
			continue
		}
		out = append(out, api.ChildRequest{ID: queue.PrefixoNativo + k.ID, ChildID: k.ID, Title: k.Title, Native: true, Risk: api.RiscoMedio,
			Preview:   "Diálogo de permissão do próprio Claude Code: a orquestradora só pode negar (Esc) ou encaminhar ao dono.",
			CreatedAt: k.UpdatedAt, Decide: "so_negar"})
	}
	return out
}

// NegarNativo implementa queue.Nativo: manda UM Esc (rejeita o diálogo) à filha direta da mãe que segue num diálogo nativo.
func (m *Manager) NegarNativo(ctx context.Context, mae, filha string) error {
	x, err := m.st.GetSession(ctx, filha)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return queue.ErrNotFound
		}
		return err
	}
	if x.ParentID == nil || *x.ParentID != mae {
		return queue.ErrNotChild
	}
	m.mu.Lock()
	l := m.live[filha]
	ok := l != nil && l.nativo
	if ok {
		l.nativo = false
	}
	m.mu.Unlock()
	if !ok {
		return queue.ErrNotFound
	}
	l.wmu.Lock()
	_, err = l.proc.Write([]byte{0x1b})
	l.wmu.Unlock()
	if err != nil {
		m.mu.Lock()
		l.nativo = true // o Esc não chegou: o diálogo segue aberto e a mãe pode tentar de novo ou encaminhar ao dono
		m.mu.Unlock()
		return ErrEnded
	}
	b, _ := json.Marshal(map[string]string{"by": queue.ByOrquestradora(mae), "kind": "native"})
	_, _ = m.st.AddEventID(ctx, filha, "permission_denied_by_parent", string(b), store.Now())
	return nil
}
