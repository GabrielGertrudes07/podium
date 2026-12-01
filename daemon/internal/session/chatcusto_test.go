package session

import (
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 87 (A/B): num mesmo processo o claude entrega total_cost_usd ACUMULADO (medido: 0,0045 → 0,0065 → 0,0070 em 3 turnos
// de Haiku) e usage POR TURNO. O fim de turno tem de mostrar o custo daquele turno, com o cache lido separado.
func turnEnds(t *testing.T, r *ChatRunner) []*api.ChatTurnEndEvent {
	t.Helper()
	back, _, _ := r.Subscribe(0)
	var out []*api.ChatTurnEndEvent
	for _, e := range back {
		if e.Kind == api.ChatTurnEnd {
			out = append(out, e.TurnEnd)
		}
	}
	return out
}

func novoRunnerSemProcesso() *ChatRunner {
	return &ChatRunner{opt: ChatOptions{Now: time.Now}, ring: newChatRing(0, 0), tools: map[string]*chatTool{}, subs: map[*ChatSub]struct{}{}, artPend: map[string][]string{}, arts: map[string]*artEstado{}}
}

func TestFimDeTurnoMostraCustoDoTurnoNaoOAcumulado(t *testing.T) {
	t.Parallel()
	r := novoRunnerSemProcesso()
	// medição real (Haiku, mesmo processo): custo acumulado e usage por turno
	r.handleLine([]byte(`{"type":"result","subtype":"success","total_cost_usd":0.0045,"usage":{"input_tokens":2,"cache_creation_input_tokens":21576,"cache_read_input_tokens":12330,"output_tokens":109}}`))
	r.handleLine([]byte(`{"type":"result","subtype":"success","total_cost_usd":0.0065,"usage":{"input_tokens":2,"cache_creation_input_tokens":8012,"cache_read_input_tokens":33906,"output_tokens":105}}`))
	r.handleLine([]byte(`{"type":"result","subtype":"success","total_cost_usd":0.0070,"usage":{"input_tokens":2,"cache_creation_input_tokens":261,"cache_read_input_tokens":41918,"output_tokens":4}}`))
	te := turnEnds(t, r)
	if len(te) != 3 {
		t.Fatalf("turnos: %d", len(te))
	}
	for i, quer := range []float64{0.0045, 0.0020, 0.0005} {
		if !perto(te[i].CostUSD, quer) {
			t.Errorf("turno %d: custo %.6f, quer %.6f (delta, não o acumulado)", i+1, te[i].CostUSD, quer)
		}
	}
	if te[1].CacheReadTokens != 33906 || te[1].InputTokens != 2+8012+33906 {
		t.Errorf("turno 2: cache lido %d, entrada %d", te[1].CacheReadTokens, te[1].InputTokens)
	}
}

// Result sem total_cost_usd (erro, aborto) não zera o acumulado: o turno seguinte mostra só o seu custo, não o total da conversa.
func TestFimDeTurnoSemCustoNoMeioNaoReaproveitaOAcumulado(t *testing.T) {
	t.Parallel()
	r := novoRunnerSemProcesso()
	r.handleLine([]byte(`{"type":"result","subtype":"success","total_cost_usd":0.0065,"usage":{"input_tokens":2,"output_tokens":9}}`))
	r.handleLine([]byte(`{"type":"result","subtype":"error_during_execution","is_error":true,"usage":{"input_tokens":0,"output_tokens":0}}`))
	r.handleLine([]byte(`{"type":"result","subtype":"success","total_cost_usd":0.0075,"usage":{"input_tokens":2,"output_tokens":9}}`))
	te := turnEnds(t, r)
	for i, quer := range []float64{0.0065, 0, 0.0010} {
		if !perto(te[i].CostUSD, quer) {
			t.Errorf("turno %d: custo %.6f, quer %.6f", i+1, te[i].CostUSD, quer)
		}
	}
}
