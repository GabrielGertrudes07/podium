package session

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 57 (G): sessão morta por sinal externo. Incidente de 29/11: uma executora rodou `pkill -f scripts/preflight.sh` e o
// SIGTERM derrubou quatro outras sessões (processo terminou, código 143). O prompt fora do argv já tira a causa; esta é a
// rede: se o processo morre por SIGTERM/SIGKILL sem pedido do daemon nem do dono, o daemon o retoma UMA vez (resume +
// mensagem) e conta à mãe. A segunda morte por sinal na mesma hora encerra normalmente (sem laço).

const (
	// EventoSinalExterno é o session_event que conta as mortes por sinal (limite de uma retomada por hora).
	EventoSinalExterno = "sinal_externo"
	// MaxRetomadasPorSinal é quantas vezes por hora o daemon retoma sozinho uma sessão morta por sinal.
	MaxRetomadasPorSinal = 1
	// MotivoSinalExterno é o texto do encerramento quando a retomada não é possível ou já foi gasta.
	MotivoSinalExterno = "morta por sinal externo"

	// MensagemSinalExterno é o que a sessão lê ao voltar.
	MensagemSinalExterno = "O seu processo foi derrubado por um sinal externo (SIGTERM/SIGKILL) que não veio do Podium nem do dono, e a sessão foi retomada; continue exatamente de onde parou. Provável causa: algum comando matou processos por nome (pkill/killall). Nunca mate processos por nome: só pelo PID que você mesma guardou."
)

// sinalExterno diz se o código de saída é de morte por sinal: 143 (128+SIGTERM) e 137 (128+SIGKILL) quando o agente repassa o
// sinal como código, ou -1 quando o próprio processo foi morto pelo kernel (Go devolve -1).
func sinalExterno(code int) bool { return code == 143 || code == 137 || code == -1 }

// retomarPorSinal tenta devolver à vida a sessão cujo processo morreu por sinal externo. true = a sessão voltou (o watch não
// a encerra); false = o watch segue o caminho normal e a encerra com o motivo.
func (m *Manager) retomarPorSinal(ctx context.Context, id string, l *live, code int) bool {
	m.lifeMu.Lock() // não corre com End, Resume e mover
	defer m.lifeMu.Unlock()
	m.mu.Lock()
	_, movendo := m.moving[id]
	fechando := m.closing
	atual := m.live[id] == nil // o watch já tirou este processo do mapa; outro lugar pode ter posto um novo
	m.mu.Unlock()
	if movendo || fechando || !atual {
		return false
	}
	cur, err := m.st.GetSession(ctx, id)
	if err != nil || cur.EndedAt != nil {
		return false
	}
	resume := true
	if !m.canResume(cur) || (cur.Agent == api.AgentCodex && cur.AgentSessionID == "") {
		return false // morreu antes de existir conversa: não há o que retomar
	}
	since := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	n, err := m.st.CountEventsSince(ctx, id, EventoSinalExterno, since)
	if err != nil {
		log.Printf("podiumd: não consegui contar as mortes por sinal da sessão %s (não retomo): %v", id, err)
		return false
	}
	retoma := n < MaxRetomadasPorSinal
	data, _ := json.Marshal(map[string]any{"code": code, "resumed": retoma})
	_ = m.st.AddEvent(ctx, id, EventoSinalExterno, string(data), store.Now()) // grava ANTES de religar: é o contador do limite
	motivo := "nao_retomada"
	if retoma {
		motivo = "retomada"
	}
	m.avisarSinal(ctx, cur, motivo)
	if !retoma {
		log.Printf("podiumd: a sessão %s morreu por sinal (código %d) de novo na mesma hora: não retomo outra vez", id, code)
		return false
	}
	log.Printf("podiumd: a sessão %s morreu por sinal externo (código %d); retomando uma vez", id, code)
	if err := m.startX(ctx, cur, resume, MensagemSinalExterno, false, false, true); err != nil {
		log.Printf("podiumd: a sessão %s morreu por sinal e não voltou: %v", id, err)
		return false
	}
	if out, err := m.get(ctx, id); err == nil {
		m.emit(api.EventSessionUpdated, out)
		m.link(ctx, id)
	}
	return true
}

// avisarSinal grava o child_signal para a mãe (se houver) e a acorda. Chave por instante: cada morte é um aviso.
func (m *Manager) avisarSinal(ctx context.Context, x store.Session, motivo string) {
	if x.ParentID == nil {
		return
	}
	now := store.Now()
	ev := api.ChildEvent{Kind: store.ChildSignal, ChildID: x.ID, Title: x.Title, StoppedReason: motivo, At: now}
	if evID, novo := m.gravarAviso(ctx, *x.ParentID, ev, fmt.Sprintf("sinal:%s:%s", x.ID, now)); novo {
		m.enfileirarAviso(ctx, *x.ParentID, evID, ev, false)
	}
}
