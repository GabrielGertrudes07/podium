package session

import "github.com/GabrielGertrudes07/podium/daemon/internal/status"

// Plano 18: o reinício do daemon não pode derrubar o trabalho das sessões.

// MensagemRetomada é enviada, uma vez por reinício, às sessões que estavam trabalhando (ativa).
const MensagemRetomada = "O daemon reiniciou e a sessão foi retomada; continue de onde parou."

// MensagemRetomadaPedido vai às sessões que esperavam o dono (precisa_voce): o pedido pendente foi
// cancelado pelo reinício (ninguém o negou), então a sessão o reapresenta em vez de ficar parada.
const MensagemRetomadaPedido = "O daemon reiniciou e a sessão foi retomada; o pedido de aprovação que estava aberto foi cancelado pelo reinício (o dono não o negou). Repita a ação para o dono decidir."

// MaxRetomadasPorHora limita as retomadas automáticas por sessão (evita loop de reinícios).
const MaxRetomadasPorHora = 3

// EventoRetomadaAuto é o tipo do session_event gravado a cada retomada automática (conta o limite).
const EventoRetomadaAuto = "auto_resume"

// Motivos de a sessão estar parada (api.Session.StoppedReason).
const (
	StopFimDoTurno      = "fim_do_turno"     // o agente terminou o turno (hook Stop, ocioso, último agente de fundo acabou)
	StopDaemonReiniciou = "daemon_reiniciou" // o processo foi relançado pelo reinício e ainda não recebeu trabalho
	StopSemConfirmacao  = "sem_confirmacao"  // o daemon enviou texto e o agente não confirmou o turno a tempo
	StopLimiteRetomadas = "limite_retomadas" // o reinício derrubou o trabalho, mas já houve 3 retomadas automáticas na hora
	StopBackground      = "background"       // plano 62: o agente terminou o turno esperando uma tarefa de segundo plano (preflight, Monitor); é trabalho, não parada
	StopConcluido       = "concluido"        // plano 29: a filha reportou concluida=true, parou e o daemon a encerrou (fica na sessão encerrada)
)

// stopReason traduz o evento que fez a sessão parar no motivo mostrado ao dono. "" = não se sabe.
func stopReason(e status.Event, l *live) string {
	switch e.Kind {
	case status.ProcessStarted:
		if l.restored {
			return StopDaemonReiniciou
		}
	case status.Stop, status.IdlePrompt, status.SubagentStop:
		return StopFimDoTurno
	case status.PendingTimeout:
		return StopSemConfirmacao
	}
	return ""
}
