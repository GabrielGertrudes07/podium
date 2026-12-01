package session

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// MotivoSemProcesso é o motivo de encerramento que o reconciliador grava na linha que dizia "viva" sem processo nenhum por trás.
const MotivoSemProcesso = "sem_processo"

// ReconciliarSessoes (plano 55) compara o banco com o que o Manager realmente tem de pé, a cada tique do RunStallWatcher:
//   - sessão com ended_at NULL e sem processo em m.live (a gravação do encerramento falhou, ou o processo sumiu sem o banco saber) é
//     encerrada com o motivo "sem_processo" e o evento "ended": sem isso o card ficava "ativa", a mãe esperava a filha para sempre e o
//     caffeinate (que conta o banco) ficava ligado;
//   - sessão em m.live com o status do banco diferente do da memória é regravada (o SetStatus do apply falhou).
//
// Cada divergência só é corrigida quando vista em duas varreduras seguidas (ou quando o próprio apply a marcou por falha de gravação):
// o intervalo entre criar/reabrir uma linha e subir o processo não pode ser lido como fantasma.
func (m *Manager) ReconciliarSessoes(ctx context.Context) {
	if m.fechando() {
		return
	}
	alive, err := m.st.ListAlive(ctx)
	if err != nil {
		log.Printf("podiumd: reconciliador de sessões: %v", err)
		return
	}
	novas := map[string]string{}
	m.recMu.Lock()
	antes := m.suspeitas
	m.recMu.Unlock()
	for _, row := range alive {
		if m.recusaSeMovendo(row.ID) != nil {
			continue
		}
		m.mu.Lock()
		l := m.live[row.ID]
		var mem string
		var marcada bool
		if l != nil {
			mem = l.state.Status()
			marcada = l.regravar != nil
		}
		m.mu.Unlock()
		switch {
		case l == nil:
			novas[row.ID] = "orfa"
			if antes[row.ID] == "orfa" {
				m.encerrarOrfa(ctx, row.ID)
				delete(novas, row.ID)
			}
		case l.proc.Exited() || mem == api.StatusEncerrada:
			// o watch cuida do que morreu; memória ainda sem ProcessStarted não tem o que comparar
		case row.Status != mem || marcada:
			chave := "div:" + row.Status + ">" + mem
			novas[row.ID] = chave
			if marcada || antes[row.ID] == chave {
				m.regravarStatus(ctx, row.ID, l)
				delete(novas, row.ID)
			}
		}
	}
	m.recMu.Lock()
	m.suspeitas = novas
	m.recMu.Unlock()
}

func (m *Manager) encerrarOrfa(ctx context.Context, id string) {
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l != nil {
		return // subiu entre as duas conferências
	}
	if s, err := m.st.GetSession(ctx, id); err != nil || s.EndedAt != nil {
		return
	}
	log.Printf("podiumd: sessão %s está viva no banco e não tem processo: encerrando (%s)", id, MotivoSemProcesso)
	_ = m.endWithStop(ctx, id, MotivoSemProcesso, "")
}

// regravarStatus leva o banco ao status da memória e refaz o que o apply não fez por causa da falha (evento, aviso à mãe, publicação).
func (m *Manager) regravarStatus(ctx context.Context, id string, l *live) {
	l.amu.Lock()
	defer l.amu.Unlock()
	m.mu.Lock()
	cur := l.state.Status()
	rg := l.regravar
	m.mu.Unlock()
	row, err := m.st.GetSession(ctx, id)
	if err != nil || row.EndedAt != nil || cur == api.StatusEncerrada {
		return
	}
	if row.Status == cur && rg == nil {
		return
	}
	reason, cause, prev := "", "reconciliador", row.Status
	if rg != nil {
		reason, cause, prev = rg.reason, rg.cause, rg.prev
	}
	if cur != api.StatusParada {
		reason = ""
	}
	if err := m.st.SetStatus(ctx, id, cur, reason, store.Now()); err != nil {
		if !errors.Is(err, store.ErrEnded) {
			log.Printf("podiumd: reconciliador não conseguiu regravar o status %q da sessão %s: %v", cur, id, err)
		}
		return
	}
	m.mu.Lock()
	l.regravar = nil
	m.mu.Unlock()
	evID, _ := m.st.AddEventID(ctx, id, "status", fmt.Sprintf(`{"status":%q,"previous":%q,"cause":%q,"stopped_reason":%q}`, cur, prev, cause, reason), store.Now())
	if (cur == api.StatusParada || cur == api.StatusPrecisaVoce) && reason != StopBackground {
		m.avisarMae(ctx, id, fmt.Sprintf("s%d", evID), prev, cur, reason)
	}
	m.emit(api.EventSessionStatus, api.SessionStatusData{SessionID: id, Status: cur, Previous: prev, StoppedReason: reason})
	if out, err := m.get(ctx, id); err == nil {
		m.emit(api.EventSessionUpdated, out)
	}
	m.notifyParent(ctx, id)
}
