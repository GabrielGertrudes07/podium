package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 144: sessão parada por limite_conta, sem conta livre para onde ir (plano 108), espera na mesma conta. Em vez de ficar parada a
// noite inteira, ganha uma retomada agendada para o instante em que a janela de cota reabre (+ folga): o daemon manda o "continue"
// uma única vez. O agendamento é um evento no banco (sobrevive ao reinício; o timer em memória é refeito). No máximo uma retomada
// por janela (JanelaTrocaCota): um 429 depois da retomada não agenda outra, a sessão fica parada para o dono. O dono que escreveu
// na sessão antes da hora cancela. A decisão passa pelo motor de automações no tipo trocar_conta (nunca = cancela; perguntar = cartão
// na mãe, ou na própria sessão se for orquestradora ou não tiver mãe, como no 108; o cartão aprovado roda executarRetomadaCota).

const (
	EventoRetomadaCotaAgendada  = "retomada_cota_agendada"  // {at, account}: o horário em que o "continue" sai
	EventoRetomadaCota          = "retomada_cota"           // o "continue" foi mandado (e trava a 2ª retomada na janela)
	EventoRetomadaCotaCancelada = "retomada_cota_cancelada" // {motivo}: o agendamento terminou sem enviar
	// AlvoRetomadaCota prefixa o alvo do pedido de automação para distinguir a retomada da troca de conta ("<sessão>@<conta>").
	AlvoRetomadaCota = "retomar:"

	// FolgaReaberturaPadrao é a espera depois do horário de reabertura (a janela pode reabrir alguns segundos depois do resets_at).
	FolgaReaberturaPadrao = 90 * time.Second
)

func (m *Manager) agora() time.Time {
	if m.opt.Relogio != nil {
		return m.opt.Relogio()
	}
	return time.Now()
}

func (m *Manager) folgaReabertura() time.Duration {
	if m.opt.FolgaReabertura > 0 {
		return m.opt.FolgaReabertura
	}
	return FolgaReaberturaPadrao
}

func (m *Manager) retomouNaJanela(ctx context.Context, id string) (bool, error) {
	since := time.Now().UTC().Add(-JanelaTrocaCota).Format(time.RFC3339)
	n, err := m.st.CountEventsSince(ctx, id, EventoRetomadaCota, since)
	return n > 0, err
}

// agendaPendente devolve o horário do último agendamento ainda sem desfecho (nem retomada nem cancelamento depois dele).
func (m *Manager) agendaPendente(ctx context.Context, id string) (time.Time, bool) {
	evs, err := m.st.Events(ctx, id)
	if err != nil {
		return time.Time{}, false
	}
	for i := len(evs) - 1; i >= 0; i-- {
		switch evs[i].Type {
		case EventoRetomadaCota, EventoRetomadaCotaCancelada:
			return time.Time{}, false
		case EventoRetomadaCotaAgendada:
			var d struct {
				At string `json:"at"`
			}
			if json.Unmarshal([]byte(evs[i].Data), &d) != nil {
				return time.Time{}, false
			}
			at, err := time.Parse(time.RFC3339, d.At)
			return at, err == nil
		}
	}
	return time.Time{}, false
}

func (m *Manager) cancelarAgendaCota(ctx context.Context, id, motivo string) {
	d, _ := json.Marshal(map[string]any{"motivo": motivo})
	_ = m.st.AddEvent(ctx, id, EventoRetomadaCotaCancelada, string(d), store.Now())
}

// agendarRetomadaCota grava o horário da reabertura da janela e arma o timer. Idempotente: o mesmo horário não grava duas vezes.
func (m *Manager) agendarRetomadaCota(ctx context.Context, s store.Session) {
	if m.opt.ReaberturaConta == nil {
		return
	}
	if ja, err := m.retomouNaJanela(ctx, s.ID); err != nil || ja {
		// 429 depois da retomada (ou contador ilegível): sem laço; a sessão fica parada com o aviso de sempre.
		if pend, ok := m.agendaPendente(ctx, s.ID); ok && !pend.IsZero() {
			m.cancelarAgendaCota(ctx, s.ID, "ja_retomou_nesta_janela")
		}
		return
	}
	reabre, ok := m.opt.ReaberturaConta(ctx, s.Account)
	if !ok {
		log.Printf("podiumd: sessão %s parada por cota: não sei quando a janela da conta %s reabre; sem retomada agendada", s.ID, s.Account)
		return
	}
	at := reabre.Add(m.folgaReabertura()).UTC()
	if pend, ok := m.agendaPendente(ctx, s.ID); !ok || !pend.Equal(at) {
		d, _ := json.Marshal(map[string]any{"at": at.Format(time.RFC3339), "account": s.Account})
		if err := m.st.AddEvent(ctx, s.ID, EventoRetomadaCotaAgendada, string(d), store.Now()); err != nil {
			log.Printf("podiumd: sessão %s: não consegui gravar a retomada por cota (não agendo): %v", s.ID, err)
			return
		}
	}
	m.armarRetomadaCota(s.ID, at, 0)
}

// rearmarRetomadaCota (reinício do daemon): refaz o timer a partir do evento gravado. Passou do horário: sai depois do recuo mínimo.
func (m *Manager) rearmarRetomadaCota(ctx context.Context, s store.Session) {
	at, ok := m.agendaPendente(ctx, s.ID)
	if !ok {
		return
	}
	m.armarRetomadaCota(s.ID, at, m.recuo(0))
}

// armarRetomadaCota (re)arma o timer da sessão para `at`, com espera mínima `piso`. Substitui o timer anterior.
func (m *Manager) armarRetomadaCota(id string, at time.Time, piso time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.live[id]
	if m.closing || l == nil {
		return
	}
	if l.cota != nil {
		l.cota.Stop()
	}
	d := max(at.Sub(m.agora()), piso)
	ep, armado := l.atividade, time.Now()
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		m.mu.Lock()
		self := t // armarRetomadaCota segura m.mu até atribuir t
		m.mu.Unlock()
		m.dispararRetomadaCota(id, l, self, ep, armado)
	})
	l.cota = t
}

// dispararRetomadaCota roda na hora marcada: reconfere tudo (o dono pode ter escrito, a automação pode ter sido desligada).
func (m *Manager) dispararRetomadaCota(id string, l *live, t *time.Timer, ep uint64, armado time.Time) {
	m.mu.Lock()
	meu := !m.closing && m.live[id] == l && l.cota == t
	intacta := meu && !l.proc.Exited() && l.state.Status() == api.StatusParada && l.atividade == ep && !l.lastWrite().After(armado)
	if l.cota == t {
		l.cota = nil
	}
	m.mu.Unlock()
	if !meu {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if !intacta {
		m.cancelarAgendaCota(ctx, id, "sessao_mexida_antes_da_hora")
		return
	}
	s, err := m.st.GetSession(ctx, id)
	if err != nil || s.EndedAt != nil || s.Status != api.StatusParada || s.StoppedReason != StopLimiteConta {
		m.cancelarAgendaCota(ctx, id, "sessao_nao_esta_parada_por_limite")
		return
	}
	if ja, err := m.retomouNaJanela(ctx, id); err != nil || ja {
		m.cancelarAgendaCota(ctx, id, "ja_retomou_nesta_janela")
		return
	}
	porque := fmt.Sprintf("a janela de cota da conta %s reabriu; mandar \"continue\" à sessão %q (o cache do contexto esfriou: o retorno custa o contexto inteiro)", m.nomeConta(s.Account), s.Title)
	if m.opt.Automacao != nil {
		dona := id // cartão na mãe da executora; orquestradora e sessão sem mãe, nela mesma (como no 108)
		if s.ParentID != nil {
			dona = *s.ParentID
		}
		dec, err := m.opt.Automacao.Decidir(ctx, automacao.Pedido{Tipo: api.AutoTrocarConta, Sessao: dona, Alvo: AlvoRetomadaCota + id,
			Esforco: m.esforcoDe(ctx, id), Porque: porque})
		if err != nil {
			log.Printf("podiumd: automação da retomada por cota da sessão %s: %v", id, err)
			m.cancelarAgendaCota(ctx, id, "erro_na_automacao")
			return
		}
		switch dec {
		case automacao.Executar:
		case automacao.Perguntar:
			m.cancelarAgendaCota(ctx, id, "cartao_para_o_dono") // o Executor do cartão aprovado manda o continue
			return
		default:
			m.cancelarAgendaCota(ctx, id, "automacao_desligada")
			return
		}
	}
	if err := m.executarRetomadaCota(ctx, id, porque); err != nil {
		log.Printf("podiumd: retomada por cota da sessão %s: %v", id, err)
		return
	}
	if m.opt.Automacao != nil {
		dona := id
		if s.ParentID != nil {
			dona = *s.ParentID
		}
		if err := m.opt.Automacao.Registrar(ctx, dona, m.esforcoDe(ctx, id), api.AutoTrocarConta, porque); err != nil {
			log.Printf("podiumd: retomei a sessão %s por cota mas o registro do porquê falhou: %v", id, err)
		}
	}
}

// executarRetomadaCota grava o evento (trava a 2ª retomada na janela) ANTES de enviar e manda o "continue". Usada pelo caminho
// automático e pelo Executor do cartão aprovado. O aviso de cache frio do plano 24 sai do Input (evento retomada_cache_frio).
func (m *Manager) executarRetomadaCota(ctx context.Context, id, porque string) error {
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return err
	}
	if s.EndedAt != nil || s.Status != api.StatusParada || s.StoppedReason != StopLimiteConta {
		return fmt.Errorf("a sessão já não está parada por limite da conta: nada a retomar")
	}
	if ja, err := m.retomouNaJanela(ctx, id); err != nil || ja {
		return fmt.Errorf("a sessão já foi retomada nesta janela de 5 h (ou não consegui conferir)")
	}
	d, _ := json.Marshal(map[string]any{"account": s.Account, "porque": corta(porque, 300)})
	if err := m.st.AddEvent(ctx, id, EventoRetomadaCota, string(d), store.Now()); err != nil {
		return err
	}
	if err := m.Input(ctx, id, mensagemContinuar); err != nil && !errors.Is(err, ErrEnded) {
		return err
	}
	return nil
}
