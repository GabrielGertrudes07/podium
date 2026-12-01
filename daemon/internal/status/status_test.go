package status

import (
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

const (
	ativa    = api.StatusAtiva
	precisa  = api.StatusPrecisaVoce
	parada   = api.StatusParada
	encerrad = api.StatusEncerrada
)

func ev(k Kind) Event             { return Event{Kind: k} }
func sub(k Kind, id string) Event { return Event{Kind: k, AgentID: id} }
func tool(name string) Event      { return Event{Kind: PreTool, Tool: name} }

// Cada caso é uma sequência de eventos com o status esperado DEPOIS de cada um (escrito à mão).
func TestTransicoes(t *testing.T) {
	type step struct {
		e    Event
		want string
	}
	cases := []struct {
		name  string
		steps []step
	}{
		{"estado inicial sem processo é encerrada", []step{{ev(SessionStart), encerrad}}},
		{"processo vivo sem turno é parada", []step{{ev(ProcessStarted), parada}, {ev(SessionStart), parada}}},
		{"turno completo: ativa e volta a parada", []step{
			{ev(ProcessStarted), parada}, {ev(UserPrompt), ativa}, {tool("Bash"), ativa}, {ev(PostTool), ativa}, {ev(Stop), parada}}},
		{"aprovação abre precisa_voce e PostTool fecha", []step{
			{ev(ProcessStarted), parada}, {ev(UserPrompt), ativa}, {tool("Bash"), ativa}, {ev(Permission), precisa},
			{ev(PostTool), ativa}, {ev(Stop), parada}}},
		{"pergunta aberta (AskUserQuestion) precisa de você até a resposta", []step{
			{ev(ProcessStarted), parada}, {ev(UserPrompt), ativa}, {tool("AskUserQuestion"), precisa}, {ev(PostTool), ativa}}},
		{"Stop fecha aprovação pendente (negada)", []step{
			{ev(ProcessStarted), parada}, {ev(UserPrompt), ativa}, {ev(Permission), precisa}, {ev(Stop), parada}}},
		{"aprovação vale mais que agente em segundo plano", []step{
			{ev(ProcessStarted), parada}, {sub(SubagentStart, "a1"), ativa}, {ev(Permission), precisa}, {ev(PostTool), ativa}}},
		{"agente em segundo plano mantém ativa depois do Stop", []step{
			{ev(ProcessStarted), parada}, {ev(UserPrompt), ativa}, {sub(SubagentStart, "a1"), ativa}, {ev(Stop), ativa},
			{sub(SubagentStop, "a1"), parada}}},
		{"dois agentes: só para quando o último termina", []step{
			{ev(ProcessStarted), parada}, {sub(SubagentStart, "a1"), ativa}, {sub(SubagentStart, "a2"), ativa},
			{sub(SubagentStop, "a1"), ativa}, {sub(SubagentStop, "a2"), parada}}},
		{"SubagentStop de agente desconhecido é ignorado", []step{
			{ev(ProcessStarted), parada}, {sub(SubagentStop, "fantasma"), parada}}},
		{"SubagentStart sem id é ignorado", []step{{ev(ProcessStarted), parada}, {sub(SubagentStart, ""), parada}}},
		{"envio de texto marca ativa até o timeout se o agente não confirmar", []step{
			{ev(ProcessStarted), parada}, {ev(InputSent), ativa}, {ev(PendingTimeout), parada}}},
		{"envio de texto seguido de UserPrompt vira turno confirmado", []step{
			{ev(ProcessStarted), parada}, {ev(InputSent), ativa}, {ev(UserPrompt), ativa}, {ev(PendingTimeout), ativa}, {ev(Stop), parada}}},
		{"idle_prompt encerra turno que o Stop não fechou (Esc do dono)", []step{
			{ev(ProcessStarted), parada}, {ev(UserPrompt), ativa}, {ev(IdlePrompt), parada}}},
		{"idle_prompt não derruba agente em segundo plano", []step{
			{ev(ProcessStarted), parada}, {ev(UserPrompt), ativa}, {sub(SubagentStart, "a1"), ativa}, {ev(IdlePrompt), ativa}}},
		{"processo morto: encerrada e eventos atrasados não ressuscitam", []step{
			{ev(ProcessStarted), parada}, {ev(UserPrompt), ativa}, {ev(ProcessExited), encerrad}, {ev(UserPrompt), encerrad},
			{sub(SubagentStart, "a1"), encerrad}, {ev(Permission), encerrad}}},
		{"morte limpa agentes e aprovação: religar começa parada", []step{
			{ev(ProcessStarted), parada}, {sub(SubagentStart, "a1"), ativa}, {ev(Permission), precisa}, {ev(ProcessExited), encerrad},
			{ev(ProcessStarted), parada}}},
		{"ferramenta sem Permission não vira precisa_voce", []step{
			{ev(ProcessStarted), parada}, {tool("Read"), ativa}, {tool("Bash"), ativa}}},
		{"evento desconhecido não derruba", []step{{ev(ProcessStarted), parada}, {ev(Kind("coisa_nova")), parada}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var s State
			for i, st := range c.steps {
				s = Apply(s, st.e)
				if got := s.Status(); got != st.want {
					t.Fatalf("passo %d (%s): status = %q, quer %q", i+1, st.e.Kind, got, st.want)
				}
			}
		})
	}
}

// Caso nomeado: um monitor que lê a tela e um agente em segundo plano redesenhando o terminal
// mantinha a sessão PARADA como ATIVA. Aqui a tela não é entrada: sem turno e sem agente vivo,
// nenhum volume de "saída" muda o status.
func TestAgenteEmSegundoPlanoRedesenhandoATelaNaoMantemSessaoParadaComoAtiva(t *testing.T) {
	s := Apply(State{}, ev(ProcessStarted))
	s = Apply(s, ev(UserPrompt))
	s = Apply(s, sub(SubagentStart, "bg-1"))
	s = Apply(s, ev(Stop))
	if s.Status() != ativa {
		t.Fatalf("com agente vivo deveria estar ativa, veio %q", s.Status())
	}
	s = Apply(s, sub(SubagentStop, "bg-1"))
	// O terminal continua redesenhando (spinner, status line), mas isso não gera evento nenhum.
	for i := 0; i < 1000; i++ {
		s = Apply(s, ev(Kind("tela_redesenhada")))
	}
	if s.Status() != parada {
		t.Fatalf("sem turno e sem agente deveria estar parada, veio %q", s.Status())
	}
}

func TestSessaoParadaNuncaEAtiva(t *testing.T) {
	// Para qualquer sequência que termine sem turno, sem pendência e sem agente, o status é parada.
	kinds := []Kind{SessionStart, UserPrompt, PreTool, Permission, PostTool, Stop, IdlePrompt, InputSent, PendingTimeout}
	for _, a := range kinds {
		for _, b := range kinds {
			s := Apply(Apply(Apply(State{}, ev(ProcessStarted)), ev(a)), ev(b))
			s = Apply(Apply(s, ev(Stop)), ev(PendingTimeout))
			if got := s.Status(); got != parada {
				t.Errorf("após %s,%s,Stop,PendingTimeout status = %q, quer parada", a, b, got)
			}
		}
	}
}

func TestIdempotenteEPura(t *testing.T) {
	events := []Event{ev(UserPrompt), tool("Bash"), ev(Permission), ev(PostTool), sub(SubagentStart, "a"), ev(Stop), sub(SubagentStop, "a"), ev(InputSent)}
	for _, e := range events {
		base := Apply(State{}, ev(ProcessStarted))
		once := Apply(base, e)
		twice := Apply(once, e)
		if once.Status() != twice.Status() {
			t.Errorf("%s repetido mudou o status: %q -> %q", e.Kind, once.Status(), twice.Status())
		}
	}
	// pureza: Apply não altera o estado de entrada
	s := Apply(Apply(State{}, ev(ProcessStarted)), sub(SubagentStart, "x"))
	_ = Apply(s, sub(SubagentStop, "x"))
	if len(s.Agents) != 1 {
		t.Fatal("Apply alterou o estado de entrada")
	}
}
