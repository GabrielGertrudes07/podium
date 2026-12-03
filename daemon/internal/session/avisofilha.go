package session

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 21: o daemon é a fonte de verdade de "a filha parou"; a mãe descobre por eventos persistidos
// (child_event) e pelo esperar_filhas, sem depender de a filha avisar.

// Limites do reportar_status (bytes).
const (
	MaxReportEtapa  = 500
	MaxReportPR     = 300
	MaxReportCommit = 100
	MaxReportTestes = 500
)

// ChildEventsOpts controla a leitura dos avisos da mãe. Sem Peek, devolve o que é novo desde o cursor da
// mãe e o avança. Com Peek, lê a partir de After sem mexer no cursor (reler).
type ChildEventsOpts struct {
	Peek  bool
	After int64
	Limit int
}

// avisarMae grava o child_state para a mãe da sessão (se houver). key distingue a transição; gravar de novo a
// mesma chave não duplica. Erro de gravação é logado e nunca derruba a mudança de status.
func (m *Manager) avisarMae(ctx context.Context, id, key, from, to, reason string) {
	m.avisarMaeX(ctx, id, key, from, to, reason, true)
}

// avisarMaeX é o avisarMae com escolha de acordar ou não a mãe (plano 29): push=false grava o evento, mas não
// escreve no input dela (encerramento pedido por quem opera).
func (m *Manager) avisarMaeX(ctx context.Context, id, key, from, to, reason string, push bool) {
	x, err := m.st.GetSession(ctx, id)
	if err != nil || x.ParentID == nil {
		return
	}
	now := store.Now()
	ev := api.ChildEvent{Kind: store.ChildState, ChildID: id, Title: x.Title, From: from, To: to, StoppedReason: reason, At: now}
	if reason == StopLimiteConta && to == api.StatusParada { // plano 10: a mãe precisa das contas para decidir se move a executora
		if p, err := m.st.GetSession(ctx, *x.ParentID); err == nil && p.Account != x.Account {
			ev.Account, ev.ParentAccount = x.Account, p.Account
		}
	}
	evID, novo := m.gravarAviso(ctx, *x.ParentID, ev, "state:"+id+":"+key)
	if novo && push {
		m.enfileirarAviso(ctx, *x.ParentID, evID, ev, x.Concluded)
	}
}

func (m *Manager) gravarAviso(ctx context.Context, parent string, ev api.ChildEvent, key string) (int64, bool) {
	b, _ := json.Marshal(ev)
	id, novo, err := m.st.AddChildEvent(ctx, parent, ev.ChildID, ev.Kind, key, ev.At, string(b))
	if err != nil {
		log.Printf("podiumd: não consegui gravar o aviso %s da filha %s para a mãe %s: %v", ev.Kind, ev.ChildID, parent, err)
		return 0, false
	}
	return id, novo
}

// ScanStalled registra um child_stalled (uma vez por parada) para cada filha viva parada há mais de
// StallAfter sem ter reportado concluida. now é injetado (relógio no daemon, testável). Devolve quantos
// avisos novos gravou. A chave vem do instante da parada, que está no banco: o reinício não repete.
func (m *Manager) ScanStalled(ctx context.Context, now time.Time) (int, error) {
	n := 0
	// plano 07, N: esperar tarefa de fundo (preflight, Monitor) é trabalho, em qualquer duração: não gera child_stalled
	// (o aviso de teto de 45 min acordava a mãe à toa). Só as paradas de verdade entram.
	for _, bg := range []bool{false} { // (a variável fica: StalledCandidates ainda distingue background)
		limite := m.opt.StallAfter
		cands, err := m.st.StalledCandidates(ctx, now.UTC().Add(-limite).Format(time.RFC3339), bg)
		if err != nil {
			return n, err
		}
		for _, c := range cands {
			// plano 07, N: tarefa de fundo pendente agora (inclusive uma relançada logo depois de outra terminar, antes de o
			// status voltar a "background") significa que a filha trabalha
			if m.temTarefaDeFundo(c.ID) {
				continue
			}
			// plano 07, N: orquestradora parada com executora viva está acompanhando, não parou; sem filha viva, alarma como antes
			if c.Orchestrator {
				if vivas, err := m.liveChildrenOf(ctx, c.ID); err == nil && len(vivas) > 0 {
					continue
				}
			}
			since := c.StoppedAt
			if since == "" {
				since = c.UpdatedAt
			}
			t0, err := time.Parse(time.RFC3339, since)
			if err != nil || c.ParentID == nil {
				continue
			}
			ev := api.ChildEvent{Kind: store.ChildStalled, ChildID: c.ID, Title: c.Title, From: api.StatusParada, To: api.StatusParada,
				StoppedReason: c.StoppedReason, StalledMin: int(now.Sub(t0) / time.Minute), At: now.UTC().Format(time.RFC3339)}
			if evID, novo := m.gravarAviso(ctx, *c.ParentID, ev, "stalled:"+c.ID+":"+since); novo {
				n++
				m.enfileirarAviso(ctx, *c.ParentID, evID, ev, false)
			}
		}
	}
	return n, nil
}

// RunStallWatcher roda o ScanStalled a cada interval até ctx acabar.
func (m *Manager) RunStallWatcher(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := m.ScanStalled(ctx, time.Now()); err != nil {
				log.Printf("podiumd: varredura de filhas paradas: %v", err)
			}
			if _, err := m.ScanConcluded(ctx, time.Now()); err != nil { // plano 29: rede de segurança do relógio de cada filha
				log.Printf("podiumd: varredura de filhas concluídas: %v", err)
			}
			m.ReconciliarSessoes(ctx) // plano 55: linha viva sem processo e status do banco atrás da memória
			m.ScanRotacoes(ctx)       // plano 22: troca por contexto que ficou pendente (reinício, prazo do ESTADO, rascunho expirado)
		}
	}
}

// ReportStatus grava o relato da própria filha (reportar_status) como child_report para a mãe. Relato
// idêntico repetido não duplica. concluida=true cancela o aviso de parada até a filha voltar a trabalhar.
func (m *Manager) ReportStatus(ctx context.Context, id string, r api.ReportRequest) error {
	r.Etapa, r.PR, r.Commit, r.Testes = strings.TrimSpace(r.Etapa), strings.TrimSpace(r.PR), strings.TrimSpace(r.Commit), strings.TrimSpace(r.Testes)
	switch {
	case r.Etapa == "":
		return &InvalidError{"etapa é obrigatória"}
	case len(r.Etapa) > MaxReportEtapa:
		return &InvalidError{fmt.Sprintf("etapa passa de %d bytes", MaxReportEtapa)}
	case len(r.PR) > MaxReportPR:
		return &InvalidError{fmt.Sprintf("pr passa de %d bytes", MaxReportPR)}
	case len(r.Commit) > MaxReportCommit:
		return &InvalidError{fmt.Sprintf("commit passa de %d bytes", MaxReportCommit)}
	case len(r.Testes) > MaxReportTestes:
		return &InvalidError{fmt.Sprintf("testes passa de %d bytes", MaxReportTestes)}
	}
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return err
	}
	if x.EndedAt != nil {
		return ErrEnded
	}
	if x.ParentID == nil {
		return &InvalidError{"a sessão não tem orquestradora mãe: só executora reporta status"}
	}
	m.registrarSinalDepuracao(ctx, id, r.PreferirCompact) // plano 133
	if r.Concluida {
		if err := m.st.SetConcluded(ctx, id, true); err != nil {
			return err
		}
		m.relatoFinal.Store(id, r) // plano 195: a conferência de entrega confronta o PR citado
	}
	now := store.Now()
	ev := api.ChildEvent{Kind: store.ChildReport, ChildID: id, Title: x.Title, At: now,
		Report: &api.ChildReport{Etapa: r.Etapa, PR: r.PR, Commit: r.Commit, Testes: r.Testes, Concluida: r.Concluida}}
	b, _ := json.Marshal(ev.Report)
	sum := fmt.Sprintf("%x", sha256sum(string(b)))
	evID, novo, err := m.st.AddChildEvent(ctx, *x.ParentID, id, ev.Kind, "report:"+id+":"+sum, now, mustJSON(ev))
	if err != nil {
		return err
	}
	rel, temRelato := relatoDePR(r.PR, r.Etapa)
	if temRelato {
		m.prRelato.Store(id, rel) // plano 91.2: PR pronto/integração: encerra depois da graça (se o gh confirmar) e para de acordar a mãe
	}
	if r.PR != "" {
		m.dispararPRReportado(x, r.PR) // plano 109: vigia de CI e (plano 112) revisão automática
	}
	if r.Concluida {
		if novo {
			m.enfileirarAviso(ctx, *x.ParentID, evID, ev, true)
		}
		m.agendarConclusao(id) // plano 29: parada + concluida = a filha se fecha depois da graça
	} else if temRelato && rel.PR != "" {
		m.agendarConclusao(id) // plano 91.2: PR pronto relatado: depois da graça, se parada e o gh confirmar o PR
	}
	if out, err := m.get(ctx, *x.ParentID); err == nil && out.Orchestrator {
		m.emit(api.EventSessionUpdated, out) // o selo "N filhas paradas" da mãe acompanha o concluida
	}
	return nil
}

// ChildEvents devolve os avisos da mãe. Sem Peek: só os novos (cursor persistido, que avança). Com Peek:
// a partir de After, sem mexer no cursor. O segundo valor é o id do último evento devolvido (ou o cursor).
func (m *Manager) ChildEvents(ctx context.Context, parent string, o ChildEventsOpts) ([]api.ChildEvent, int64, error) {
	if _, err := m.st.GetSession(ctx, parent); err != nil {
		return nil, 0, err
	}
	limit := o.Limit
	if limit < 1 || limit > 200 {
		limit = 50
	}
	var rows []store.ChildEvent
	var cursor int64
	var err error
	if o.Peek {
		rows, err = m.st.ChildEventsAfter(ctx, parent, o.After, limit)
		cursor = o.After
		if len(rows) > 0 {
			cursor = rows[len(rows)-1].ID
		}
	} else {
		rows, cursor, err = m.st.ConsumeChildEvents(ctx, parent, limit)
	}
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.ChildEvent, 0, len(rows))
	for _, r := range rows {
		var ev api.ChildEvent
		if err := json.Unmarshal([]byte(r.Data), &ev); err != nil {
			ev = api.ChildEvent{Kind: r.Kind, ChildID: r.ChildID, At: r.At}
		}
		ev.ID = r.ID
		out = append(out, ev)
	}
	return out, cursor, nil
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func sha256sum(s string) [8]byte {
	h := sha256.Sum256([]byte(s))
	var out [8]byte
	copy(out[:], h[:8])
	return out
}

// temTarefaDeFundo diz se a sessão viva tem tarefa de segundo plano pendente (relê o arquivo de sessão).
func (m *Manager) temTarefaDeFundo(id string) bool {
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	return l != nil && l.bg != nil && len(l.bg.Refresh()) > 0
}
