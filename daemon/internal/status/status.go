// Package status é a máquina de estados pura do status de uma sessão.
//
// Regra do produto (docs/STACK.md): o status vem só de EVENTOS (hook do Claude, arquivo de sessão
// do Codex, ações do próprio daemon). Nunca de leitura de tela.
//
//	ativa        = turno em andamento OU agente em segundo plano vivo
//	precisa_voce = aprovação ou pergunta aberta
//	parada       = processo vivo, sem turno e sem agente em segundo plano
//	encerrada    = processo morto
//
// O pacote não faz E/S nem lê relógio: o chamador injeta os eventos (inclusive PendingTimeout).
package status

import "github.com/GabrielGertrudes07/podium/daemon/internal/api"

// Kind é o tipo de evento aceito pela máquina.
type Kind string

const (
	ProcessStarted Kind = "process_started" // o daemon criou o processo
	ProcessExited  Kind = "process_exited"  // o processo morreu
	SessionStart   Kind = "session_start"   // hook SessionStart: agente de pé, sem turno
	UserPrompt     Kind = "user_prompt"     // um turno começou (hook UserPromptSubmit / task_started do Codex)
	PreTool        Kind = "pre_tool"        // agente vai usar uma ferramenta (Tool preenchido quando conhecido)
	Permission     Kind = "permission_request"
	PostTool       Kind = "post_tool" // ferramenta terminou (ok ou falha): aprovação resolvida
	Stop           Kind = "stop"      // turno terminou (hook Stop / task_complete / turn_aborted)
	IdlePrompt     Kind = "idle_prompt"
	SubagentStart  Kind = "subagent_start"
	SubagentStop   Kind = "subagent_stop"
	InputSent      Kind = "input_sent"      // o daemon enviou texto ao agente (ação própria, não leitura de tela)
	PendingTimeout Kind = "pending_timeout" // o agente não confirmou o turno a tempo: não presumir ativa
	// ApprovalSync (plano 12): o daemon reavaliou se há aprovação de esforço pendente da sessão (Event.Hold).
	ApprovalSync Kind = "approval_sync"
)

// QuestionTools são ferramentas que, ao serem chamadas, significam "pergunta aberta para o dono".
var QuestionTools = map[string]bool{"AskUserQuestion": true, "request_user_input": true}

// Event é uma entrada da máquina.
type Event struct {
	Kind    Kind
	AgentID string // SubagentStart/Stop: identifica o agente em segundo plano
	Tool    string // PreTool: nome da ferramenta
	Prompt  string // UserPrompt: texto do pedido, quando o hook o traz (plano 53c: distingue o dono no terminal do input do daemon)
	// Err e ErrDetail (plano 42): no Stop que veio do hook StopFailure, o tipo do erro de API que encerrou o turno
	// ("server_error", "rate_limit", "authentication_failed"...) e o texto dele. Vazios no fim normal ou no Esc.
	Err       string
	ErrDetail string
	// Hold (plano 12): vale em todo evento que o daemon aplica; é a verdade do banco sobre "há aprovação de esforço
	// pendente desta sessão" no momento do evento.
	Hold bool
}

// State é o estado completo. Valor zero = processo ainda não criado (encerrada).
type State struct {
	Alive    bool
	Turn     bool // turno em andamento (confirmado por evento do agente)
	Pending  bool // o daemon enviou texto e espera o agente confirmar o turno
	Approval bool // aprovação ou pergunta aberta
	Hold     bool // plano 12: aprovação de esforço pendente do dono (sobrevive a turno e Stop; vem do banco)
	Agents   map[string]struct{}
}

// Status traduz o estado para o enum da API.
func (s State) Status() string {
	switch {
	case !s.Alive:
		return api.StatusEncerrada
	case s.Approval || s.Hold:
		return api.StatusPrecisaVoce
	case s.Turn || s.Pending || len(s.Agents) > 0:
		return api.StatusAtiva
	default:
		return api.StatusParada
	}
}

// Apply devolve o novo estado. É pura e idempotente: o mesmo evento duas vezes dá o mesmo
// resultado; evento fora de ordem ou desconhecido nunca derruba nem ressuscita processo morto.
func Apply(s State, e Event) State {
	n := State{Alive: s.Alive, Turn: s.Turn, Pending: s.Pending, Approval: s.Approval, Hold: s.Hold, Agents: copyAgents(s.Agents)}
	switch e.Kind {
	case ProcessStarted:
		return State{Alive: true, Hold: e.Hold}
	case ProcessExited:
		return State{}
	}
	if !n.Alive {
		return n // processo morto: eventos atrasados não ressuscitam a sessão
	}
	if e.Kind == ApprovalSync || e.Hold {
		n.Hold = e.Hold
	}
	switch e.Kind {
	case ApprovalSync:
		// só atualiza Hold
	case UserPrompt:
		n.Turn, n.Pending, n.Approval = true, false, false
	case InputSent:
		if !n.Turn {
			n.Pending = true
		}
	case PendingTimeout:
		n.Pending = false
	case PreTool:
		n.Turn, n.Pending = true, false
		if QuestionTools[e.Tool] {
			n.Approval = true
		}
	case Permission:
		n.Turn, n.Pending, n.Approval = true, false, true
	case PostTool:
		n.Turn, n.Pending, n.Approval = true, false, false
	case Stop, IdlePrompt:
		n.Turn, n.Pending, n.Approval = false, false, false
	case SubagentStart:
		if e.AgentID != "" {
			if n.Agents == nil {
				n.Agents = map[string]struct{}{}
			}
			n.Agents[e.AgentID] = struct{}{}
		}
	case SubagentStop:
		delete(n.Agents, e.AgentID)
		if len(n.Agents) == 0 {
			n.Agents = nil
		}
	case SessionStart:
		// só confirma que o agente está de pé; não muda turno nem aprovação
	}
	return n
}

func copyAgents(m map[string]struct{}) map[string]struct{} {
	if len(m) == 0 {
		return nil
	}
	c := make(map[string]struct{}, len(m))
	for k := range m {
		c[k] = struct{}{}
	}
	return c
}
