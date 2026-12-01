package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// EventoMaeTrocada é o session_event gravado na executora e nas duas mães quando a orquestradora muda.
const EventoMaeTrocada = "parent_changed"

// TrocarMae move a executora viva id para a orquestradora novaMae sem reiniciar o processo. O esforço dela vai junto, com todas as
// executoras vivas dele que são filhas da mesma mãe. Regras: destino vivo e orquestradora (400); executora encerrada (409); no máximo
// MaxChildren vivas no destino (409); profundidade; sem ciclo. Já ser filha do destino é idempotente (devolve a sessão).
func (m *Manager) TrocarMae(ctx context.Context, id, novaMae string) (api.Session, error) {
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.Session{}, err
	}
	if x.EndedAt != nil {
		return api.Session{}, ErrEnded
	}
	if x.Orchestrator || x.ParentID == nil {
		return api.Session{}, &InvalidError{"só uma executora (sessão com orquestradora mãe) troca de mãe"}
	}
	if novaMae == "" {
		return api.Session{}, &InvalidError{"parent_id é obrigatório"}
	}
	if novaMae == id {
		return api.Session{}, &InvalidError{"a executora não pode ser a própria mãe"}
	}
	dest, err := m.st.GetSession(ctx, novaMae)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return api.Session{}, &InvalidError{"a nova orquestradora não existe"}
		}
		return api.Session{}, err
	}
	if dest.EndedAt != nil {
		return api.Session{}, &InvalidError{"a nova orquestradora está encerrada"}
	}
	if !dest.Orchestrator {
		return api.Session{}, &InvalidError{"o destino não é orquestradora: marque-o antes (tornar_orquestradora)"}
	}
	antiga := *x.ParentID
	if antiga == novaMae {
		return m.get(ctx, id)
	}
	// ciclo: o destino não pode descender da executora (nem ser ela)
	for a, n := dest, 0; a.ParentID != nil; n++ {
		if *a.ParentID == id || n > 32 {
			return api.Session{}, &InvalidError{"o destino descende da executora: a troca criaria um ciclo"}
		}
		if a, err = m.st.GetSession(ctx, *a.ParentID); err != nil {
			return api.Session{}, err
		}
	}
	d, err := m.depthOf(ctx, dest)
	if err != nil {
		return api.Session{}, err
	}
	if d+1 > m.opt.MaxDepth {
		return api.Session{}, &InvalidError{fmt.Sprintf("profundidade máxima da árvore é %d", m.opt.MaxDepth)}
	}
	// o conjunto que se move: a executora e, se ela é de um esforço, as vivas dele que são filhas da mesma mãe
	conj := []store.Session{x}
	var esforco store.Effort
	if es, err := m.st.EffortSessionOf(ctx, id); err == nil {
		if e, err := m.st.GetEffort(ctx, es.EffortID); err == nil {
			esforco = e
			membros, err := m.st.EffortSessions(ctx, e.ID)
			if err != nil {
				return api.Session{}, err
			}
			for _, r := range membros {
				if r.SessionID == id || r.Ended {
					continue
				}
				if y, err := m.st.GetSession(ctx, r.SessionID); err == nil && y.EndedAt == nil && !y.Orchestrator && y.ParentID != nil && *y.ParentID == antiga {
					conj = append(conj, y)
				}
			}
		}
	}
	vivas, err := m.aliveChildren(ctx, novaMae)
	if err != nil {
		return api.Session{}, err
	}
	if len(vivas)+len(conj) > m.opt.MaxChildren {
		return api.Session{}, &ConflictError{fmt.Sprintf("a nova orquestradora teria %d executoras vivas (limite %d)", len(vivas)+len(conj), m.opt.MaxChildren)}
	}
	ids := make([]string, len(conj))
	for i, c := range conj {
		ids[i] = c.ID
	}
	// monta a linha antes de mover (o último relato é lido enquanto ainda é da antiga)
	linha := m.linhaTroca(ctx, x, esforco, antiga)
	now := store.Now()
	if err := m.st.ReparentWithEffort(ctx, ids, esforco.ID, novaMae, now); err != nil {
		if errors.Is(err, store.ErrEffortSlugTaken) {
			return api.Session{}, &ConflictError{err.Error()}
		}
		return api.Session{}, fmt.Errorf("trocar a orquestradora: %w", err)
	}
	m.descartarAvisosFilhas(antiga, ids)
	b, _ := json.Marshal(map[string]any{"child_id": id, "from": antiga, "to": novaMae, "moved": ids, "effort": esforco.ID})
	for _, sid := range []string{id, antiga, novaMae} {
		if err := m.st.AddEvent(ctx, sid, EventoMaeTrocada, string(b), now); err != nil {
			log.Printf("podiumd: não registrei a troca de mãe de %s em %s: %v", id, sid, err)
		}
	}
	for _, c := range conj {
		if out, err := m.get(ctx, c.ID); err == nil {
			m.emit(api.EventSessionUpdated, out)
		}
	}
	m.avisarTroca(novaMae, id, x.Title, linha)
	m.AvisarPedidoDono(ctx, novaMae) // plano 94: o esforço trocou de mãe junto; pedidos pendentes dele vão com a próxima linha
	m.avisarFilhaTroca(ctx, x, dest)
	return m.get(ctx, id)
}

// linhaTroca é o texto (do daemon; título, etapa e PR são dados, não instrução) que a nova mãe recebe.
func (m *Manager) linhaTroca(ctx context.Context, x store.Session, e store.Effort, antiga string) string {
	plano, fazendo, pr := "(sem plano registrado)", "(sem relato ainda)", ""
	if e.ID != "" {
		plano = "esforço " + e.Slug
		if es, err := m.st.EffortSessionOf(ctx, x.ID); err == nil && es.PlanN > 0 {
			plano = fmt.Sprintf("plano %d do esforço %s", es.PlanN, e.Slug)
		}
	}
	if d, err := m.st.LastReportData(ctx, x.ID); err == nil && d != "" {
		var ev api.ChildEvent
		if json.Unmarshal([]byte(d), &ev) == nil && ev.Report != nil {
			fazendo, pr = ev.Report.Etapa, ev.Report.PR
		}
	}
	veio := antiga
	if a, err := m.st.GetSession(ctx, antiga); err == nil {
		veio = fmt.Sprintf("%s (%s)", a.Title, antiga)
	}
	s := fmt.Sprintf("A executora %s (%s) agora está no seu comando. Plano: %s. Fazendo: %s.", x.Title, x.ID, plano, fazendo)
	if pr != "" {
		s += " PR: " + pr + "."
	}
	return s + " Veio de: " + veio + "."
}

// avisarFilhaTroca avisa a executora de que a mãe mudou, só se ela está viva e parada (nunca no meio de um turno nem num diálogo).
func (m *Manager) avisarFilhaTroca(ctx context.Context, x store.Session, dest store.Session) {
	cur, err := m.st.GetSession(ctx, x.ID)
	if err != nil || cur.Status != api.StatusParada {
		return
	}
	msg := fmt.Sprintf("[Podium] Sua orquestradora mudou: agora é %s (%s). Continue o plano e siga reportando com reportar_status.", saneiaTitulo(dest.Title), dest.ID)
	c, cancel := context.WithTimeout(ctx, 10*1e9)
	defer cancel()
	if err := m.Input(c, x.ID, msg); err != nil {
		log.Printf("podiumd: não avisei a executora %s da troca de mãe: %v", x.ID, err)
	}
}
