package queue

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Testes dos pedidos do chat (plano 67a): sem prazo, idempotentes, fechados só por decisão ou interrupção.

func askChat(t *testing.T, e *env, kind, key string) (api.QueueItem, func(context.Context) Answer) {
	t.Helper()
	it, wait, err := e.svc.Ask(context.Background(), e.sid, Request{Kind: kind, Command: "cmd", Risk: api.RiscoBaixo, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return it, wait
}

func esperaAnswer(t *testing.T, wait func(context.Context) Answer, ctx context.Context) <-chan Answer {
	t.Helper()
	c := make(chan Answer, 1)
	go func() { c <- wait(ctx) }()
	return c
}

// O pedido do chat espera o dono sem prazo: com o timeout do serviço em 50ms, passa muito do prazo e segue pendente.
func TestChatPedidoEsperaSemPrazo(t *testing.T) {
	e := newEnv(t, 50*time.Millisecond)
	it, wait := askChat(t, e, api.QueueAprovacao, "r1")
	if it.ExpiresAt != nil {
		t.Fatalf("expires_at = %v, quer nulo (sem prazo)", *it.ExpiresAt)
	}
	got := esperaAnswer(t, wait, context.Background())
	time.Sleep(300 * time.Millisecond)
	select {
	case a := <-got:
		t.Fatalf("o pedido do chat fechou sozinho: %+v", a)
	default:
	}
	cur, _ := e.svc.Get(context.Background(), it.ID)
	if cur.Status != api.QueuePendente {
		t.Fatalf("status = %s, quer pendente", cur.Status)
	}
	if _, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar); err != nil {
		t.Fatal(err)
	}
	if a := <-got; a.Behavior != "allow" || a.By != ByDono {
		t.Errorf("resposta = %+v, quer allow do dono", a)
	}
}

// Decisão repetida igual é idempotente (e entrega uma resposta só); outra decisão é conflito.
func TestChatDecisaoRepetidaIdempotente(t *testing.T) {
	e := newEnv(t, time.Minute)
	it, wait := askChat(t, e, api.QueueAprovacao, "r1")
	got := esperaAnswer(t, wait, context.Background())
	ctx := context.Background()
	if _, err := e.svc.DecideFull(ctx, it.ID, api.DecisaoNegar, ByDono, "use o make", Extra{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DecideFull(ctx, it.ID, api.DecisaoNegar, ByDono, "use o make", Extra{}); err != nil {
		t.Errorf("repetir a mesma decisão = %v, quer nil", err)
	}
	if _, err := e.svc.Decide(ctx, it.ID, api.DecisaoAprovar); !errors.Is(err, ErrAlreadyDecided) {
		t.Errorf("decisão contrária = %v, quer ErrAlreadyDecided", err)
	}
	a := <-got
	if a.Behavior != "deny" || a.Message == "" {
		t.Errorf("resposta = %+v, quer deny com mensagem", a)
	}
	if n := e.bus.count(api.EventQueueDecided); n != 1 {
		t.Errorf("queue.decided publicado %d vezes, quer 1", n)
	}
}

func TestChatPerguntaExigeRespostasEVoltaAoAgente(t *testing.T) {
	e := newEnv(t, time.Minute)
	ctx := context.Background()
	it, wait := askChat(t, e, api.QueuePergunta, "r1")
	got := esperaAnswer(t, wait, context.Background())
	if _, err := e.svc.Decide(ctx, it.ID, api.DecisaoAprovar); !errors.Is(err, ErrAnswersNeeded) {
		t.Fatalf("aprovar sem respostas = %v, quer ErrAnswersNeeded", err)
	}
	if cur, _ := e.svc.Get(ctx, it.ID); cur.Status != api.QueuePendente {
		t.Fatalf("a tentativa sem respostas fechou o item: %s", cur.Status)
	}
	ans := map[string]string{"Qual abordagem?": "jsonl"}
	if _, err := e.svc.DecideFull(ctx, it.ID, api.DecisaoAprovar, ByDono, "", Extra{Answers: ans}); err != nil {
		t.Fatal(err)
	}
	a := <-got
	if a.Behavior != "allow" || a.Extra.Answers["Qual abordagem?"] != "jsonl" {
		t.Errorf("resposta = %+v, quer allow com as respostas", a)
	}
}

// A pergunta do terminal (hook PermissionRequest) continua sem decisão pelo Podium.
func TestPerguntaDoTerminalContinuaNaoDecidivel(t *testing.T) {
	e := newEnv(t, time.Minute)
	it, _, err := e.svc.Enqueue(context.Background(), e.sid, Request{Kind: api.QueuePergunta, Command: "q", Risk: api.RiscoBaixo})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DecideFull(context.Background(), it.ID, api.DecisaoAprovar, ByDono, "", Extra{Answers: map[string]string{"a": "b"}}); !errors.Is(err, ErrNotDecidable) {
		t.Errorf("= %v, quer ErrNotDecidable", err)
	}
}

func TestChatPlanoAprovaELevaOInputEditado(t *testing.T) {
	e := newEnv(t, time.Minute)
	ctx := context.Background()
	it, wait := askChat(t, e, api.QueuePlano, "r1")
	got := esperaAnswer(t, wait, context.Background())
	in := []byte(`{"plan":"editado"}`)
	if _, err := e.svc.DecideFull(ctx, it.ID, api.DecisaoAprovar, ByDono, "", Extra{UpdatedInput: in}); err != nil {
		t.Fatal(err)
	}
	if a := <-got; a.Behavior != "allow" || string(a.Extra.UpdatedInput) != string(in) {
		t.Errorf("resposta = %+v", a)
	}
}

// Hooks do terminal (PostToolUse de outra ferramenta, Stop, UserPromptSubmit) não fecham o pedido do chat.
func TestChatObservedNaoFechaPedidoDoChat(t *testing.T) {
	e := newEnv(t, time.Minute)
	it, wait := askChat(t, e, api.QueueAprovacao, "r1")
	got := esperaAnswer(t, wait, context.Background())
	for _, ev := range []string{"PostToolUse", "PostToolUseFailure", "Stop", "UserPromptSubmit", "PermissionDenied"} {
		e.svc.Observed(e.sid, ev, nil)
	}
	if cur, _ := e.svc.Get(context.Background(), it.ID); cur.Status != api.QueuePendente {
		t.Fatalf("um hook fechou o pedido do chat: %s (%s)", cur.Status, cur.Reason)
	}
	select {
	case a := <-got:
		t.Fatalf("o pedido do chat foi resolvido por hook: %+v", a)
	default:
	}
}

// Interromper o turno (ou o processo morrer) nega o pedido pendente, com o motivo certo, e o dono não consegue mais aprovar.
func TestChatInterrupcaoNegaPedidoPendente(t *testing.T) {
	e := newEnv(t, time.Minute)
	it, wait := askChat(t, e, api.QueueAprovacao, "r1")
	ctx, cancel := context.WithCancel(context.Background())
	got := esperaAnswer(t, wait, ctx)
	cancel()
	a := <-got
	if a.Behavior != "deny" || a.Reason != MotivoInterrompido {
		t.Errorf("resposta = %+v, quer deny interrompido", a)
	}
	cur, _ := e.svc.Get(context.Background(), it.ID)
	if cur.Status != api.QueueNegado || cur.Reason != MotivoInterrompido {
		t.Errorf("item = %s/%s, quer negado/interrompido", cur.Status, cur.Reason)
	}
	if _, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar); !errors.Is(err, ErrAlreadyDecided) {
		t.Errorf("aprovar depois de interrompido = %v, quer ErrAlreadyDecided", err)
	}
}

// Sessão encerrada com o pedido pendente: nega (nunca aprova por conta própria).
func TestChatSessaoEncerradaNegaPedidoPendente(t *testing.T) {
	e := newEnv(t, time.Minute)
	it, wait := askChat(t, e, api.QueueAprovacao, "r1")
	got := esperaAnswer(t, wait, context.Background())
	e.svc.SessionEnded(e.sid)
	a := <-got
	if a.Behavior != "deny" {
		t.Errorf("resposta = %+v, quer deny (nunca allow por conta própria)", a)
	}
	if cur, _ := e.svc.Get(context.Background(), it.ID); cur.Status != api.QueueNegado || cur.Reason != MotivoSessaoEncerrada {
		t.Errorf("item = %s/%s", cur.Status, cur.Reason)
	}
}

func TestChatMesmoPedidoNaoDuplica(t *testing.T) {
	e := newEnv(t, time.Minute)
	askChat(t, e, api.QueueAprovacao, "mesmo")
	if _, _, err := e.svc.Ask(context.Background(), e.sid, Request{Kind: api.QueueAprovacao, Command: "cmd", Risk: api.RiscoBaixo, Key: "mesmo"}); err == nil {
		t.Error("o mesmo request_id pendente criou outro pedido")
	}
	if l, _ := e.svc.List(context.Background(), nil); len(l) != 1 {
		t.Errorf("fila tem %d itens, quer 1", len(l))
	}
}

// ---- plano 67c: filha em chat, decisão dupla e "permitir sempre" ----

// A filha em chat pede permissão pelo Ask (não pelo hook): a mãe decide pela política do 57, o risco alto vai ao dono, e a
// resposta que volta ao claude diz quem decidiu.
func TestChatFilhaPedePermissaoMaeDecidePelaPoliticaERiscoAltoVaiAoDono(t *testing.T) {
	a := novaArvore(t)
	ctx := context.Background()
	pede := func(cmd, key string) (api.QueueItem, <-chan Answer) {
		rq := Classify("Bash", inputJSONRaw(map[string]any{"command": cmd}), "/tmp/proj")
		rq.Key = key
		it, wait, err := a.svc.Ask(ctx, a.filha, rq)
		if err != nil {
			t.Fatal(err)
		}
		return it, esperaAnswer(t, wait, ctx)
	}
	baixo, gotBaixo := pede("echo oi", "r1")
	alto, gotAlto := pede("rm -rf /Users/x/node_modules", "r2")
	if baixo.Risk != api.RiscoBaixo || alto.Risk != api.RiscoAlto {
		t.Fatalf("o teste precisa de um pedido baixo e um alto: %s / %s", baixo.Risk, alto.Risk)
	}
	if _, lista, _ := a.svc.ChildRequests(ctx, a.mae); len(lista) != 2 {
		t.Fatalf("a lista da mãe deve ter os dois pedidos da filha em chat: %+v", lista)
	}
	if _, err := a.svc.DecideAsMother(ctx, a.mae, baixo.ID, api.DecisaoAprovar, ""); err != nil {
		t.Fatal(err)
	}
	if r := <-gotBaixo; r.Behavior != "allow" || r.By != ByOrquestradora(a.mae) {
		t.Errorf("baixo: %+v, quer allow pela orquestradora", r)
	}
	if _, err := a.svc.DecideAsMother(ctx, a.mae, alto.ID, api.DecisaoAprovar, ""); !errors.Is(err, ErrPolicy) {
		t.Fatalf("aprovar risco alto pela mãe: %v, quer ErrPolicy", err)
	}
	select {
	case r := <-gotAlto:
		t.Fatalf("o pedido de risco alto fechou sem o dono: %+v", r)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := a.svc.Decide(ctx, alto.ID, api.DecisaoAprovar); err != nil {
		t.Fatal(err)
	}
	if r := <-gotAlto; r.Behavior != "allow" || r.By != ByDono {
		t.Errorf("alto: %+v, quer allow pelo dono", r)
	}
}

// Dois dispositivos decidem o mesmo cartão ao mesmo tempo (um aprova, outro nega): vale UMA decisão, a outra recebe conflito, e o
// agente recebe exatamente a que venceu.
func TestChatDecisaoDuplaEmDoisDispositivosValeUma(t *testing.T) {
	for i := 0; i < 20; i++ {
		e := newEnv(t, time.Minute)
		ctx := context.Background()
		it, wait := askChat(t, e, api.QueueAprovacao, "r1")
		got := esperaAnswer(t, wait, ctx)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for n, d := range []string{api.DecisaoAprovar, api.DecisaoNegar} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[n] = e.svc.DecideFull(ctx, it.ID, d, ByDono, "", Extra{})
			}()
		}
		wg.Wait()
		ok := 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case !errors.Is(err, ErrAlreadyDecided):
				t.Fatalf("erro inesperado: %v", err)
			}
		}
		if ok != 1 {
			t.Fatalf("rodada %d: %d decisões valeram, quer exatamente 1 (%v)", i, ok, errs)
		}
		cur, _ := e.svc.Get(ctx, it.ID)
		r := <-got
		if (cur.Status == api.QueueAprovado) != (r.Behavior == "allow") {
			t.Fatalf("o item ficou %s mas o agente recebeu %s", cur.Status, r.Behavior)
		}
	}
}

// "Permitir sempre" leva ao agente só a sugestão escolhida (o destino que o dono marcou), não as outras.
func TestChatPermitirSempreLevaSoADestinoEscolhido(t *testing.T) {
	e := newEnv(t, time.Minute)
	ctx := context.Background()
	it, wait := askChat(t, e, api.QueueAprovacao, "r1")
	got := esperaAnswer(t, wait, ctx)
	escolhida := json.RawMessage(`{"type":"addRules","destination":"localSettings","behavior":"allow","rules":[{"toolName":"Bash","ruleContent":"echo oi *"}]}`)
	if _, err := e.svc.DecideFull(ctx, it.ID, api.DecisaoAprovar, ByDono, "", Extra{UpdatedPermissions: []json.RawMessage{escolhida}}); err != nil {
		t.Fatal(err)
	}
	a := <-got
	if len(a.Extra.UpdatedPermissions) != 1 || string(a.Extra.UpdatedPermissions[0]) != string(escolhida) {
		t.Errorf("permissões levadas = %s, quer só a escolhida", a.Extra.UpdatedPermissions)
	}
}
