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
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 52: mover de conta com a sessão trabalhando. O daemon faz tudo: interrompe o turno (Esc, como o dono faria),
// espera a sessão parar POR EVENTO (hook/arquivo de sessão: nunca leitura de tela), encerra, retoma na conta nova
// (mesmo caminho do Resume do plano 38) e manda a mensagem de retomada. A tela só chama e mostra "movendo para X…".

const (
	// MoverEsperaPadrao é o prazo para a sessão parar depois do Esc. Passou, o mover é abandonado e nada muda.
	MoverEsperaPadrao = 60 * time.Second
	moverPollPadrao   = 100 * time.Millisecond

	eventoMover       = "move"        // session_event da troca concluída (linha do tempo)
	eventoMoverFalhou = "move_failed" // session_event da troca que falhou
)

// ConflictError é um pedido válido que o estado atual da sessão não permite (409 session_busy, mensagem própria).
type ConflictError struct{ Msg string }

func (e *ConflictError) Error() string { return e.Msg }

// MensagemMovida é o que a sessão lê ao voltar na conta nova.
func MensagemMovida(conta string) string {
	return fmt.Sprintf("Você foi movida para a conta %s porque o dono pediu; continue exatamente de onde parou.", conta)
}

// movingSet devolve conta de destino por sessão em movimento (uma leitura só para listas).
func (m *Manager) movingSet() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.moving) == 0 {
		return nil
	}
	out := make(map[string]string, len(m.moving))
	for id, to := range m.moving {
		out[id] = to
	}
	return out
}

func (m *Manager) moverEspera() time.Duration {
	if m.opt.MoverEspera > 0 {
		return m.opt.MoverEspera
	}
	return MoverEsperaPadrao
}

func (m *Manager) moverPoll() time.Duration {
	if m.opt.MoverPoll > 0 {
		return m.opt.MoverPoll
	}
	return moverPollPadrao
}

// Mover valida e dispara a troca de conta em segundo plano; devolve a sessão já com moving_to. Idempotente: repetir o
// mesmo destino enquanto a operação roda devolve o mesmo estado, sem segunda operação; outro destino é 409.
// Sessão parada move direto (sem Esc e sem mensagem: nada foi interrompido); trabalhando exige Interrupt;
// esperando decisão do dono (precisa_voce) nunca é interrompida.
func (m *Manager) Mover(ctx context.Context, id string, req api.MoveRequest) (api.Session, error) {
	to := strings.TrimSpace(req.Account)
	if to == "" {
		return api.Session{}, &InvalidError{"account é obrigatória: escolha a conta de destino"}
	}
	to = m.resolverConta(to) // plano 258: o nome de exibição ("Conta-A") vale como o id
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.Session{}, err
	}
	if s.EndedAt != nil {
		return api.Session{}, ErrEnded
	}
	m.mu.Lock()
	if cur, ok := m.moving[id]; ok {
		m.mu.Unlock()
		if cur != to {
			return api.Session{}, &ConflictError{fmt.Sprintf("a sessão já está sendo movida para a conta %s: espere terminar", cur)}
		}
		return m.get(ctx, id)
	}
	m.mu.Unlock()
	if to == s.Account {
		return api.Session{}, &InvalidError{"a sessão já está nessa conta: escolha outra"}
	}
	if _, err := m.checkAccount(to, s.Agent); err != nil {
		return api.Session{}, err
	}
	switch {
	case s.Status == api.StatusPrecisaVoce:
		return api.Session{}, &ConflictError{"a sessão espera uma resposta do dono: responda antes de mover de conta"}
	case s.Status == api.StatusAtiva && !req.Interrupt:
		return api.Session{}, &ConflictError{"a sessão está trabalhando: confirme a interrupção (interrupt: true) ou espere ela parar"}
	}
	m.mu.Lock()
	l := m.live[id]
	if l == nil {
		m.mu.Unlock()
		return api.Session{}, ErrEnded
	}
	if cur, ok := m.moving[id]; ok { // outra chamada ganhou a corrida
		m.mu.Unlock()
		if cur != to {
			return api.Session{}, &ConflictError{fmt.Sprintf("a sessão já está sendo movida para a conta %s: espere terminar", cur)}
		}
		return m.get(ctx, id)
	}
	if m.moving == nil {
		m.moving = map[string]string{}
	}
	m.moving[id] = to
	m.mu.Unlock()

	out, err := m.get(ctx, id)
	if err != nil {
		m.fimDoMover(id)
		return api.Session{}, err
	}
	m.emit(api.EventSessionUpdated, out)
	go m.rodarMover(id, l, s.Account, to, req.Interrupt)
	return out, nil
}

// recusaSeMovendo: enquanto o daemon troca a sessão de conta, End e Resume de fora esperariam o meio da operação (a sessão
// aparece encerrada por instantes): 409 em vez de brigar com ela. O próprio mover usa endAs/resumeCom, sem passar por aqui.
func (m *Manager) recusaSeMovendo(id string) error {
	m.mu.Lock()
	to, ok := m.moving[id]
	m.mu.Unlock()
	if ok {
		return &ConflictError{fmt.Sprintf("a sessão está sendo movida para a conta %s: espere terminar", to)}
	}
	return nil
}

// encerradaAgora: o processo morreu sozinho no meio do mover e o watch já a levou ao Histórico.
func (m *Manager) encerradaAgora(ctx context.Context, id string) bool {
	s, err := m.st.GetSession(ctx, id)
	return err == nil && s.EndedAt != nil
}

func (m *Manager) fimDoMover(id string) {
	m.mu.Lock()
	delete(m.moving, id)
	m.mu.Unlock()
}

// falhaDoMover limpa o estado, grava o motivo na linha do tempo e avisa a tela. ended: a sessão já foi encerrada.
func (m *Manager) falhaDoMover(ctx context.Context, id, to, msg string, ended bool) {
	data, _ := json.Marshal(map[string]any{"to": to, "error": msg, "ended": ended})
	_ = m.st.AddEvent(ctx, id, eventoMoverFalhou, string(data), store.Now()) // grava antes de soltar: moving_to some com o registro já na linha do tempo
	m.fimDoMover(id)
	if ended { // o encerramento foi escondido da mãe durante o mover; agora ele é real
		m.avisarMaeX(ctx, id, "ended-mover", api.StatusParada, api.StatusEncerrada, "", true)
	}
	log.Printf("podiumd: mover a sessão %s para %s falhou: %s", id, to, msg)
	if out, err := m.get(ctx, id); err == nil {
		m.emit(api.EventSessionUpdated, out)
	}
	m.emit(api.EventSessionMoveFailed, api.SessionMoveFailedData{SessionID: id, Account: to, Error: msg, Ended: ended})
}

// statusVivo lê o estado em memória (alimentado só por eventos). gone: o processo já não é o mesmo.
func (m *Manager) statusVivo(id string, l *live) (st string, gone bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return l.state.Status(), m.live[id] != l
}

func (m *Manager) rodarMover(id string, l *live, from, to string, interrupt bool) {
	ctx := context.Background()
	paradaPorLimite := false
	if x, err := m.st.GetSession(ctx, id); err == nil {
		paradaPorLimite = x.Status == api.StatusParada && x.StoppedReason == StopLimiteConta
	}
	st, gone := m.statusVivo(id, l)
	if gone {
		m.falhaDoMover(ctx, id, to, "a sessão foi encerrada antes de eu mover", m.encerradaAgora(ctx, id))
		return
	}
	interrompida := false
	if st == api.StatusAtiva {
		if !interrupt { // pedida parada e o dono digitou antes de eu começar: ele não autorizou cortar este turno
			m.falhaDoMover(ctx, id, to, "a sessão voltou a trabalhar antes de eu trocar de conta; nada mudou. Confirme a interrupção para mover assim mesmo", false)
			return
		}
		switch m.interromper(ctx, id, l, m.moverEspera()) {
		case escSemTerminal:
			m.falhaDoMover(ctx, id, to, "não consegui interromper a sessão (o terminal dela não responde); nada mudou", false)
			return
		case escSumiu:
			m.falhaDoMover(ctx, id, to, "a sessão foi encerrada enquanto eu esperava ela parar", m.encerradaAgora(ctx, id))
			return
		case escPrazo:
			m.falhaDoMover(ctx, id, to, fmt.Sprintf("a sessão não parou em %s depois da interrupção; nada mudou. Tente de novo ou pare-a pelo terminal", duracaoCurta(m.moverEspera())), false)
			return
		}
		interrompida = true
	}

	// Encerra e retoma sob lifeMu (End, Resume e Fork de fora não entram no meio). Se voltou a trabalhar (o dono digitou), não derruba o turno novo
	// (a conferência é de agora; um prompt no instante exato entre ela e o encerramento ainda é possível, janela de microssegundos).
	m.lifeMu.Lock()
	m.mu.Lock()
	fechando := m.closing
	m.mu.Unlock()
	if fechando {
		m.lifeMu.Unlock()
		m.falhaDoMover(ctx, id, to, "o daemon está encerrando; nada mudou", false)
		return
	}
	if st, gone = m.statusVivo(id, l); gone || st != api.StatusParada {
		m.lifeMu.Unlock()
		m.falhaDoMover(ctx, id, to, "a sessão voltou a trabalhar antes de eu trocar de conta; nada mudou", gone && m.encerradaAgora(ctx, id))
		return
	}
	// o encerramento é do dono (a mãe não é acordada por uma troca que ela vai ver acabar)
	err := m.endAsSemGuarda(ctx, id, endReasonDono, "") // plano 57 (B): as executoras são outras sessões; mover a mãe não as afeta
	m.lifeMu.Unlock()
	if err != nil {
		m.falhaDoMover(ctx, id, to, "não consegui encerrar a sessão para trocar de conta: "+err.Error(), false)
		return
	}
	prompt := ""
	if interrompida || paradaPorLimite {
		prompt = MensagemMovida(to) // parada por limite da conta teve o turno cortado: volta continuando (plano 10)
	}
	if _, err := m.resumeCom(ctx, id, to, prompt); err != nil {
		// o Reopen já gravou a conta nova antes de o processo falhar: a sessão encerrada volta a dizer a conta de onde veio.
		// Só se ela segue encerrada: nunca troca a conta de uma sessão que alguém já fez voltar.
		if m.encerradaAgora(ctx, id) {
			if e := m.st.SetAccount(ctx, id, from, store.Now()); e != nil {
				log.Printf("podiumd: não consegui devolver a conta %s à sessão %s: %v", from, id, e)
			}
		}
		m.falhaDoMover(ctx, id, to, fmt.Sprintf("A sessão foi encerrada mas não voltou na conta %s: %v. Ela está no Histórico: retome de lá.", to, err), true)
		return
	}
	data, _ := json.Marshal(map[string]any{"from": from, "to": to, "interrupted": interrompida, "reason": "o dono pediu"})
	_ = m.st.AddEvent(ctx, id, eventoMover, string(data), store.Now())
	m.fimDoMover(id)
	if out, err := m.get(ctx, id); err == nil {
		m.emit(api.EventSessionUpdated, out)
	}
	m.moverExecutoras(ctx, id, from, to)
}

// moverExecutoras (plano 10): a mãe trocou de conta; as executoras vivas dela vão atrás quando estão paradas (e na conta de
// onde a mãe saiu, ou paradas por limite_conta, que é justamente o motivo de a mãe ter trocado). Concluída, esperando tarefa de
// fundo (o encerramento mataria a tarefa) e as de outra conta que não bateram no limite ficam onde estão. Executora que
// trabalha ou espera o dono NUNCA é interrompida: fica na conta antiga e a mãe é avisada para decidir quando ela parar.
// Cada troca é um Mover comum (mesmas travas, linha do tempo e falha própria); falha de uma não impede as outras.
func (m *Manager) moverExecutoras(ctx context.Context, mae, from, to string) {
	all, err := m.st.ListSessions(ctx)
	if err != nil {
		log.Printf("podiumd: não consegui listar as executoras da sessão %s para acompanharem a troca de conta: %v", mae, err)
		return
	}
	for _, c := range all {
		if c.ParentID == nil || *c.ParentID != mae || c.EndedAt != nil || c.Account == to {
			continue
		}
		switch c.Status {
		case api.StatusParada:
			porLimite := c.StoppedReason == StopLimiteConta
			if c.Concluded || c.StoppedReason == StopBackground || (c.Account != from && !porLimite) {
				continue // concluída, esperando tarefa de fundo ou numa conta de propósito: não é com o mover da mãe
			}
			_, err := m.Mover(ctx, c.ID, api.MoveRequest{Account: to})
			if err == nil {
				continue
			}
			if !errors.As(err, new(*ConflictError)) {
				log.Printf("podiumd: executora %s não acompanhou a mãe %s para a conta %s: %v", c.ID, mae, to, err)
				continue
			}
			m.avisarContaAntiga(ctx, mae, c, api.StatusAtiva, to) // 409: voltou a trabalhar neste instante
		case api.StatusAtiva, api.StatusPrecisaVoce:
			if c.Account == from {
				m.avisarContaAntiga(ctx, mae, c, c.Status, to)
			}
		}
	}
}

// avisarContaAntiga grava para a mãe que a executora ficou na conta antiga (child_state com from=to e o rótulo AvisoContaAntiga;
// não acorda a mãe: ela lê no próximo esperar_filhas). Um aviso por troca de conta da mãe.
func (m *Manager) avisarContaAntiga(ctx context.Context, mae string, c store.Session, estado, destino string) {
	ev := api.ChildEvent{Kind: store.ChildState, ChildID: c.ID, Title: c.Title, From: estado, To: estado,
		StoppedReason: AvisoContaAntiga, Account: c.Account, ParentAccount: destino, At: store.Now()}
	if evID, novo := m.gravarAviso(ctx, mae, ev, "conta:"+c.ID+":"+destino+":"+ev.At); novo {
		m.enfileirarAviso(ctx, mae, evID, ev, c.Concluded)
	}
}

func duracaoCurta(d time.Duration) string {
	if d >= time.Second {
		return fmt.Sprintf("%d s", int(d.Round(time.Second)/time.Second))
	}
	return fmt.Sprintf("%d ms", d.Milliseconds())
}
