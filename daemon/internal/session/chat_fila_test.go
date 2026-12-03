package session

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 92 (item 6): a fila de mensagens do dono vive no daemon. Cada teste pega um defeito nomeado.

func enfileirar(t *testing.T, r *ChatRunner, id, texto string) api.ChatMessageResponse {
	t.Helper()
	res, err := r.SendOrQueue(api.ChatMessageRequest{ClientID: id, Text: texto})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// textoDoUsuario devolve o texto da próxima mensagem do dono que aparecer depois da "lento" que abriu o turno.
// textoDoUsuario devolve o que o dono mandou na entrega da fila: um evento por mensagem (plano 167), juntos por linha em branco aqui.
func textoDoUsuario(t *testing.T, ch chan api.ChatEvent) string {
	t.Helper()
	var textos []string
	espera(t, ch, "mensagens do dono", func(e api.ChatEvent) bool {
		if e.Kind == api.ChatMessage && e.Role == "user" {
			var partes []string
			for _, b := range e.Blocks {
				if b.Type == api.BlockText {
					partes = append(partes, b.Text)
				}
			}
			if x := strings.Join(partes, ""); x != "lento" {
				textos = append(textos, x)
			}
		}
		return e.Kind == api.ChatQueue && e.Queue != nil && e.Queue.Action == api.QueueSent
	})
	return strings.Join(textos, "\n\n")
}

// Plano 167 — Defeito: 3 mensagens da fila viravam UMA bolha. Cada pendente é um evento de usuário próprio (e ao agente vai uma só).
func TestFilaEntregaGeraUmEventoPorMensagem(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c0", "lento")
	espera(t, ch, "turn_start", kind(api.ChatTurnStart))
	for _, m := range []string{"a", "b", "c"} {
		enfileirar(t, r, "id-"+m, m)
	}
	if ok, err := r.InterruptTurn(); err != nil || !ok {
		t.Fatalf("interrupt = %v %v", ok, err)
	}
	var got []string
	espera(t, ch, "entrega", func(e api.ChatEvent) bool {
		if e.Kind == api.ChatMessage && e.Role == "user" && len(e.Blocks) > 0 && e.Blocks[0].Text != "lento" {
			got = append(got, e.Blocks[0].Text)
		}
		return e.Kind == api.ChatQueue && e.Queue != nil && e.Queue.Action == api.QueueSent
	})
	if strings.Join(got, "|") != "a|b|c" {
		t.Fatalf("eventos de usuário = %v, quer [a b c]", got)
	}
}

// 6a — Defeito: mensagem escrita com o turno em andamento ficava só no app (ou ia ao claude e se perdia). Agora não vai ao claude
// durante o turno, não se perde e sai JUNTA, na ordem, quando o turno fecha.
func TestFilaMensagemComTurnoEmAndamentoSaiJuntaAoFecharOTurno(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c0", "lento") // o helper só fecha este turno quando for interrompido
	espera(t, ch, "turn_start", kind(api.ChatTurnStart))
	a := enfileirar(t, r, "m1", "primeira")
	b := enfileirar(t, r, "m2", "segunda")
	if !a.Queued || a.ID != "m1" || !b.Queued || b.ID != "m2" {
		t.Fatalf("respostas = %+v %+v, quer queued com id", a, b)
	}
	if n := r.QueueLen(); n != 2 {
		t.Fatalf("fila = %d, quer 2", n)
	}
	// com o turno aberto o helper ecoaria qualquer mensagem que chegasse ao claude: nada pode ter chegado
	time.Sleep(200 * time.Millisecond)
	if n := r.QueueLen(); n != 2 {
		t.Fatalf("a fila esvaziou com o turno aberto: %d", n)
	}
	if ok, err := r.InterruptTurn(); err != nil || !ok {
		t.Fatalf("interrupt = %v %v", ok, err)
	}
	if got := textoDoUsuario(t, ch); got != "primeira\n\nsegunda" {
		t.Fatalf("mensagem combinada = %q, quer as duas juntas em ordem, separadas por linha em branco", got)
	}
	espera(t, ch, "eco da combinada no claude", func(e api.ChatEvent) bool {
		if e.Kind != api.ChatMessage || e.Role != "assistant" {
			return false
		}
		return len(e.Blocks) > 0 && e.Blocks[0].Text == "eco:primeira\n\nsegunda"
	})
	if n := r.QueueLen(); n != 0 {
		t.Errorf("fila depois de entregar = %d", n)
	}
}

// 6b — Defeito: cancelar na tela não tirava a mensagem de quem já a tinha aceitado. Cancelada não sai.
func TestFilaMensagemCanceladaNaoSai(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c0", "lento")
	espera(t, ch, "turn_start", kind(api.ChatTurnStart))
	enfileirar(t, r, "m1", "fica")
	enfileirar(t, r, "m2", "cancelada")
	enfileirar(t, r, "m3", "tambem fica")
	if !r.CancelQueued("m2") {
		t.Fatal("não cancelou m2")
	}
	if r.CancelQueued("m2") {
		t.Error("cancelar de novo devia dizer que não está na fila")
	}
	if _, err := r.InterruptTurn(); err != nil {
		t.Fatal(err)
	}
	got := textoDoUsuario(t, ch)
	if strings.Contains(got, "cancelada") || got != "fica\n\ntambem fica" {
		t.Fatalf("mensagem combinada = %q", got)
	}
}

// 6d — Defeito: "Parar e enviar a fila" interrompia mas entregava só uma, ou fora de ordem. Interromper entrega TODAS, em ordem.
func TestFilaPararEEnviarEntregaTodasEmOrdem(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c0", "lento")
	espera(t, ch, "turn_start", kind(api.ChatTurnStart))
	for i := 1; i <= 5; i++ {
		enfileirar(t, r, fmt.Sprintf("m%d", i), fmt.Sprintf("msg%d", i))
	}
	if ok, err := r.InterruptTurn(); err != nil || !ok {
		t.Fatalf("interrupt = %v %v", ok, err)
	}
	if got := textoDoUsuario(t, ch); got != "msg1\n\nmsg2\n\nmsg3\n\nmsg4\n\nmsg5" {
		t.Fatalf("combinada = %q", got)
	}
	if r.QueueLen() != 0 {
		t.Errorf("sobrou fila: %d", r.QueueLen())
	}
}

// 6e — Defeito: duas mensagens ao mesmo tempo duplicavam ou se invertiam. Concorrência: cada id entra uma vez, a ordem do retrato é a
// ordem em que o daemon aceitou, e é a que sai.
func TestFilaMensagensSimultaneasNaoDuplicamNemInvertem(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c0", "lento")
	espera(t, ch, "turn_start", kind(api.ChatTurnStart))
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2) // cada mensagem é enviada DUAS vezes ao mesmo tempo (mesmo client_id): só uma pode valer
		for k := 0; k < 2; k++ {
			go func(i int) {
				defer wg.Done()
				_, _ = r.SendOrQueue(api.ChatMessageRequest{ClientID: fmt.Sprintf("m%02d", i), Text: fmt.Sprintf("t%02d", i)})
			}(i)
		}
	}
	wg.Wait()
	if n := r.QueueLen(); n != 20 {
		t.Fatalf("fila = %d, quer 20 (sem duplicar)", n)
	}
	r.mu.Lock()
	var ordem []string
	for _, p := range r.queue {
		ordem = append(ordem, p.text)
	}
	r.mu.Unlock()
	if _, err := r.InterruptTurn(); err != nil {
		t.Fatal(err)
	}
	got := textoDoUsuario(t, ch)
	if want := strings.Join(ordem, "\n\n"); got != want {
		t.Fatalf("saiu %q, a fila estava %q", got, want)
	}
	for i := 0; i < 20; i++ {
		if n := strings.Count(got, fmt.Sprintf("t%02d", i)); n != 1 {
			t.Errorf("t%02d apareceu %d vezes", i, n)
		}
	}
}

// Defeito: o app perdia a fila ao trocar de sessão/recarregar. Quem conecta depois recebe o retrato da fila; o evento leva a fila toda.
func TestFilaConexaoNovaRecebeORetrato(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c0", "lento")
	espera(t, ch, "turn_start", kind(api.ChatTurnStart))
	e := espera(t, ch, "enqueued", func(e api.ChatEvent) bool {
		enfileirar(t, r, "m1", "uma")
		return e.Kind == api.ChatQueue
	})
	if e.Queue.Action != api.QueueEnqueued || len(e.Queue.Items) != 1 || e.Queue.Items[0].ID != "m1" || e.Queue.Items[0].Text != "uma" {
		t.Fatalf("evento = %+v", e.Queue)
	}
	enfileirar(t, r, "m2", "duas")
	back, _, sub := r.Subscribe(0)
	defer sub.Close()
	var snap *api.ChatQueueEvent
	for _, ev := range back {
		if ev.Kind == api.ChatQueue {
			snap = ev.Queue
		}
	}
	if snap == nil || snap.Action != api.QueueSnapshot || len(snap.Items) != 2 || snap.Items[1].ID != "m2" {
		t.Fatalf("retrato = %+v", snap)
	}
	r.CancelQueued("m1")
	back, _, sub2 := r.Subscribe(0)
	defer sub2.Close()
	for _, ev := range back {
		if ev.Kind == api.ChatQueue {
			snap = ev.Queue
		}
	}
	if len(snap.Items) != 1 || snap.Items[0].ID != "m2" || snap.Version < 3 {
		t.Fatalf("retrato depois de cancelar = %+v", snap)
	}
}

// Defeito: o agente morrer com mensagens na fila as engolia em silêncio. Sai um erro dizendo quantas se perderam.
func TestFilaAgenteMorreComMensagensNaFilaAvisa(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	enviar(t, r, "c0", "lento")
	espera(t, ch, "turn_start", kind(api.ChatTurnStart))
	enfileirar(t, r, "m1", "uma")
	r.Stop(time.Second)
	e := espera(t, ch, "queue_lost", func(e api.ChatEvent) bool { return e.Kind == api.ChatError && e.Error.Code == "queue_lost" })
	if !strings.Contains(e.Error.Message, "1 mensagem") {
		t.Errorf("mensagem = %q", e.Error.Message)
	}
}

// Idempotência: reenviar o mesmo client_id da fila não duplica; e fora de turno a mensagem vai direto (sem fila).
func TestFilaSemTurnoVaiDiretoERepeticaoNaoDuplica(t *testing.T) {
	t.Parallel()
	r, ch := startHelper(t, nil)
	res := enfileirar(t, r, "a", "oi")
	if res.Queued || res.ID != "" {
		t.Fatalf("sem turno não há fila: %+v", res)
	}
	espera(t, ch, "turn_end", kind(api.ChatTurnEnd))
	enviar(t, r, "c0", "lento")
	espera(t, ch, "turn_start", kind(api.ChatTurnStart))
	enfileirar(t, r, "m1", "x")
	if d := enfileirar(t, r, "m1", "x"); !d.Duplicate {
		t.Errorf("repetida = %+v", d)
	}
	if r.QueueLen() != 1 {
		t.Errorf("fila = %d", r.QueueLen())
	}
}
