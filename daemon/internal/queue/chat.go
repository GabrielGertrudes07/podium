package queue

// Pedidos do modo chat (plano 67a). O claude -p manda `can_use_tool` pelo stdout e espera a resposta no stdin; o ChatRunner
// vira isso em item da fila ("Precisa de você") e bloqueia até alguém decidir. O pedido NÃO tem prazo: o dono pode voltar
// horas depois. Só fecham o pedido: a decisão (app, celular, mãe) ou o próprio runner, quando o turno é interrompido ou o
// processo morre. Nunca aprova por conta própria.

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Extra é o que a decisão de um pedido do chat leva ao agente além de permitir ou negar.
type Extra struct {
	Answers            map[string]string // pergunta → resposta (AskUserQuestion)
	UpdatedInput       json.RawMessage   // input editado pelo dono (substitui o da ferramenta)
	UpdatedPermissions []json.RawMessage // permission_suggestions escolhidas ("permitir sempre")
	credencialSalva    bool              // só ConcluirCredencial: o arquivo foi gravado, o pedido de credencial pode ser aprovado
}

// Answer é a decisão de um pedido do chat. Behavior "allow" ou "deny"; By e Reason dizem quem fechou (api.QueueItem).
type Answer struct {
	Behavior string
	Message  string
	Extra    Extra
	Reason   string
	By       string
}

// Ask cria o item do chat e devolve uma função que espera a decisão. É em duas fases para o runner publicar o cartão (com o
// id do item) antes de bloquear. A espera acaba com a decisão ou com ctx (turno interrompido/processo morto), e nesse caso
// o item fecha negado com MotivoInterrompido. Sessão inexistente ou encerrada: erro, sem item.
func (s *Service) Ask(ctx context.Context, sessionID string, r Request) (api.QueueItem, func(context.Context) Answer, error) {
	r.SemPrazo = true
	s.mu.Lock()
	it, created, err := s.enqueueLocked(ctx, sessionID, r)
	if err != nil {
		s.mu.Unlock()
		return it, nil, err
	}
	if !created { // a mesma chave já espera: o pedido repetido não duplica nem cria um segundo ouvinte
		s.mu.Unlock()
		return it, nil, errors.New("pedido repetido: já está esperando decisão")
	}
	ch := make(chan outcome, 1)
	s.waiters[it.ID] = append(s.waiters[it.ID], ch)
	s.chat[it.ID] = true
	s.mu.Unlock()
	id := it.ID
	return it, func(wctx context.Context) Answer {
		select {
		case o := <-ch:
			return s.resposta(id, o)
		case <-wctx.Done():
			s.mu.Lock()
			s.removerEspera(id, ch)
			select { // a decisão pode ter chegado junto com o cancelamento: vale a decisão
			case o := <-ch:
				s.mu.Unlock()
				return s.resposta(id, o)
			default:
			}
			cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			s.closeLocked(cctx, id, api.QueueNegado, MotivoInterrompido, outcome{behavior: "deny", message: "O turno foi interrompido; pedido negado."})
			delete(s.chat, id)
			s.mu.Unlock()
			return Answer{Behavior: "deny", Message: "O turno foi interrompido; pedido negado.", Reason: MotivoInterrompido, By: MotivoInterrompido}
		}
	}, nil
}

func (s *Service) removerEspera(id string, ch chan outcome) {
	list := s.waiters[id]
	for i, c := range list {
		if c == ch {
			s.waiters[id] = append(list[:i:i], list[i+1:]...)
			return
		}
	}
}

// resposta lê no banco quem fechou o item (decided_by/reason) para o cartão "resolvido" dizer a verdade.
func (s *Service) resposta(id string, o outcome) Answer {
	a := Answer{Behavior: o.behavior, Message: o.message, Extra: o.extra, Reason: MotivoDono, By: ByDono}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if it, err := s.Get(ctx, id); err == nil {
		a.Reason = it.Reason
		if it.DecidedBy != "" {
			a.By = it.DecidedBy
		} else {
			a.By = it.Reason
		}
	}
	if a.Behavior == "" { // fechado sem decisão (sessão encerrada): nunca vira "allow"
		a.Behavior, a.Message = "deny", "A sessão foi encerrada; pedido negado."
	}
	return a
}
