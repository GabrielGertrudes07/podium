package queue

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Pedido normal: vira item pendente do tipo pedido_orquestradora, com texto = comando e prévia fixa.
func TestPedirCriaItemPendenteComPreviewFixo(t *testing.T) {
	e := newEnv(t, time.Minute)
	it, created, err := e.svc.Pedir(context.Background(), e.sid, "  Posso abrir 10 executoras?  ")
	if err != nil || !created {
		t.Fatalf("Pedir = %+v %v %v", it, created, err)
	}
	if it.Kind != api.QueuePedidoOrquestradora || it.Status != api.QueuePendente || it.Command != "Posso abrir 10 executoras?" ||
		it.Risk != api.RiscoBaixo || it.Preview != PreviewPedido {
		t.Errorf("item = %+v", it)
	}
	if e.bus.count(api.EventQueueAdded) != 1 {
		t.Errorf("queue.added = %d", e.bus.count(api.EventQueueAdded))
	}
}

func TestPedirMesmoTextoNaoDuplicaEVazioOuGrandeOuInvalidoDa400(t *testing.T) {
	e := newEnv(t, time.Minute)
	a, c1, _ := e.svc.Pedir(context.Background(), e.sid, "preciso de mais executoras")
	b, c2, err := e.svc.Pedir(context.Background(), e.sid, "preciso de mais executoras")
	if err != nil || !c1 || c2 || a.ID != b.ID {
		t.Fatalf("repetição: %v %v %v %q %q", err, c1, c2, a.ID, b.ID)
	}
	if items, _ := e.svc.List(context.Background(), nil); len(items) != 1 {
		t.Errorf("pendentes = %d, quer 1", len(items))
	}
	for nome, txt := range map[string]string{"vazio": "   ", "grande": strings.Repeat("a", MaxPedidoBytes+1), "utf8": "ok\xff\xfe"} {
		if _, _, err := e.svc.Pedir(context.Background(), e.sid, txt); !errors.Is(err, ErrBadRequest) {
			t.Errorf("%s: err = %v, quer ErrBadRequest", nome, err)
		}
	}
	if _, _, err := e.svc.Pedir(context.Background(), e.sid, strings.Repeat("a", MaxPedidoBytes)); err != nil {
		t.Errorf("no limite deve valer: %v", err)
	}
}

// A orquestradora não inunda a fila: do 6º pedido diferente em diante, ErrTooMany. O mesmo texto
// continua devolvendo o pedido existente, e decidir um libera vaga.
func TestPedirLimiteDePendentes(t *testing.T) {
	e := newEnv(t, time.Minute)
	var primeiro api.QueueItem
	for i := 0; i < MaxPedidosPendentes; i++ {
		it, _, err := e.svc.Pedir(context.Background(), e.sid, "pedido "+string(rune('a'+i)))
		if err != nil {
			t.Fatalf("pedido %d: %v", i, err)
		}
		if i == 0 {
			primeiro = it
		}
	}
	if _, _, err := e.svc.Pedir(context.Background(), e.sid, "pedido extra"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("6º pedido: err = %v, quer ErrTooMany", err)
	}
	if _, created, err := e.svc.Pedir(context.Background(), e.sid, "pedido a"); err != nil || created {
		t.Errorf("repetir o 1º com a fila cheia: created=%v err=%v", created, err)
	}
	if _, err := e.svc.Decide(context.Background(), primeiro.ID, "negar"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Pedir(context.Background(), e.sid, "pedido extra"); err != nil {
		t.Errorf("depois de decidir um, deve caber: %v", err)
	}
}

// Sem resposta em Timeout, o pedido NEGA (nunca aprova), igual à aprovação de ferramenta.
func TestPedidoExpiraENega(t *testing.T) {
	e := newEnv(t, 60*time.Millisecond)
	it, _, _ := e.svc.Pedir(context.Background(), e.sid, "posso?")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := e.svc.Get(context.Background(), it.ID)
		if got.Status != api.QueuePendente {
			if got.Status != api.QueueNegado || got.Reason != MotivoExpirou {
				t.Fatalf("expirou como %+v, quer negado/expirou", got)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("o pedido não expirou")
}

// Bug evitado: PostToolUse/Stop da própria orquestradora (que segue trabalhando) fechava o pedido como
// "aprovado/terminal", ou seja, o daemon aprovava o pedido sozinho. Pedido só fecha por Decide, expiração,
// sessão encerrada ou reinício.
func TestObservedNaoFechaNemAprovaPedidoDaOrquestradora(t *testing.T) {
	for _, ev := range []string{"PostToolUse", "PostToolUseFailure", "PermissionDenied", "Stop", "UserPromptSubmit"} {
		e := newEnv(t, time.Minute)
		it, _, _ := e.svc.Pedir(context.Background(), e.sid, "posso?")
		e.svc.Observed(e.sid, ev, nil)
		got, _ := e.svc.Get(context.Background(), it.ID)
		if got.Status != api.QueuePendente {
			t.Errorf("%s fechou o pedido: %+v", ev, got)
		}
	}
	// a aprovação de ferramenta da mesma sessão continua fechando como antes
	e := newEnv(t, time.Minute)
	ped, _, _ := e.svc.Pedir(context.Background(), e.sid, "posso?")
	ap, _, _ := e.svc.Enqueue(context.Background(), e.sid, req("touch a"))
	e.svc.Observed(e.sid, "PostToolUse", payload("Bash", map[string]any{"command": "touch a"}))
	if g, _ := e.svc.Get(context.Background(), ap.ID); g.Status != api.QueueAprovado || g.Reason != MotivoTerminal {
		t.Errorf("aprovação de ferramenta = %+v", g)
	}
	if g, _ := e.svc.Get(context.Background(), ped.ID); g.Status != api.QueuePendente {
		t.Errorf("pedido = %+v", g)
	}
}

func TestPedidoSessaoEncerradaFechaNegado(t *testing.T) {
	e := newEnv(t, time.Minute)
	it, _, _ := e.svc.Pedir(context.Background(), e.sid, "posso?")
	e.svc.SessionEnded(e.sid)
	got, _ := e.svc.Get(context.Background(), it.ID)
	if got.Status != api.QueueNegado || got.Reason != MotivoSessaoEncerrada {
		t.Errorf("item = %+v", got)
	}
	if _, _, err := e.svc.Pedir(context.Background(), "nao-existe", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("sessão inexistente: %v", err)
	}
}

// O dono aprova ou nega; decisão repetida é idempotente; a aprovação não executa nada (só muda o item).
func TestPedidoDecididoPeloDono(t *testing.T) {
	e := newEnv(t, time.Minute)
	it, _, _ := e.svc.Pedir(context.Background(), e.sid, "posso?")
	got, err := e.svc.Decide(context.Background(), it.ID, "aprovar")
	if err != nil || got.Status != api.QueueAprovado || got.Reason != MotivoDono {
		t.Fatalf("aprovar = %+v %v", got, err)
	}
	if again, err := e.svc.Decide(context.Background(), it.ID, "aprovar"); err != nil || again.Status != api.QueueAprovado {
		t.Errorf("repetida = %+v %v", again, err)
	}
	if _, err := e.svc.Decide(context.Background(), it.ID, "negar"); err == nil {
		t.Error("decisão contrária depois de decidido deve falhar")
	}
	if e.bus.count(api.EventQueueDecided) != 1 {
		t.Errorf("queue.decided = %d", e.bus.count(api.EventQueueDecided))
	}
}

// Plano 71: pedido de virar orquestradora. Um pendente por sessão (repetir devolve o mesmo), motivo vazio/grande é 400, expira como
// negado e não aparece nas contagens de "pendente da sessão" que decidem a ação do dono sobre a execução.
func TestPedirVirarCriaItemEhIdempotente(t *testing.T) {
	e := newEnv(t, time.Minute)
	a, c1, err := e.svc.PedirVirar(context.Background(), e.sid, "  duas frentes: relatório e login  ")
	if err != nil || !c1 {
		t.Fatalf("PedirVirar = %+v %v %v", a, c1, err)
	}
	if a.Kind != api.QueueVirarOrquestradora || a.Status != api.QueuePendente || a.Command != "duas frentes: relatório e login" ||
		a.Risk != api.RiscoBaixo || a.Preview != PreviewVirar || a.ExpiresAt == nil {
		t.Errorf("item = %+v", a)
	}
	b, c2, err := e.svc.PedirVirar(context.Background(), e.sid, "outro texto")
	if err != nil || c2 || a.ID != b.ID {
		t.Fatalf("repetição = %+v %v %v (queria o mesmo item sem criar)", b, c2, err)
	}
	if n := e.bus.count(api.EventQueueAdded); n != 1 {
		t.Errorf("queue.added = %d, queria 1", n)
	}
	for nome, txt := range map[string]string{"vazio": "  ", "grande": strings.Repeat("a", MaxMotivoVirar+1), "utf8": "ok\xff"} {
		if _, _, err := e.svc.PedirVirar(context.Background(), e.sid, txt); !errors.Is(err, ErrBadRequest) {
			t.Errorf("%s: err = %v, queria ErrBadRequest", nome, err)
		}
	}
}

func TestPedirVirarExpiraNegadoEPodePedirDeNovo(t *testing.T) {
	e := newEnv(t, 60*time.Millisecond)
	it, _, _ := e.svc.PedirVirar(context.Background(), e.sid, "duas frentes")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := e.svc.Get(context.Background(), it.ID)
		if got.Status != api.QueuePendente {
			if got.Status != api.QueueNegado || got.Reason != MotivoExpirou {
				t.Fatalf("expirou como %+v, queria negado/expirou", got)
			}
			novo, criado, err := e.svc.PedirVirar(context.Background(), e.sid, "duas frentes")
			if err != nil || !criado || novo.ID == it.ID {
				t.Fatalf("depois de vencer = %+v %v %v, queria um item novo", novo, criado, err)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("o pedido de virar não expirou")
}

// O gancho OnDecided só roda para decisão do dono; vencer ou encerrar a sessão não o chama (quem decide marcar é o "sim" do dono).
func TestOnDecidedSoParaDecisaoDoDonoNoPedidoDeVirar(t *testing.T) {
	var vistos []api.QueueItem
	var mu sync.Mutex
	e := newEnv(t, time.Minute)
	e.svc = New(e.st.DB(), Options{Publish: e.bus.publish, Timeout: time.Minute, OnDecided: func(it api.QueueItem) {
		mu.Lock()
		vistos = append(vistos, it)
		mu.Unlock()
	}})
	a, _, _ := e.svc.PedirVirar(context.Background(), e.sid, "duas frentes")
	e.svc.SessionEnded(e.sid) // encerrada: fecha negado sem decisão do dono
	mu.Lock()
	n := len(vistos)
	mu.Unlock()
	if n != 0 {
		t.Fatalf("OnDecided chamado %d vez(es) ao encerrar a sessão", n)
	}
	e2 := newEnv(t, time.Minute)
	e2.svc = New(e2.st.DB(), Options{Publish: e2.bus.publish, Timeout: time.Minute, OnDecided: func(it api.QueueItem) {
		mu.Lock()
		vistos = append(vistos, it)
		mu.Unlock()
	}})
	b, _, _ := e2.svc.PedirVirar(context.Background(), e2.sid, "duas frentes")
	if _, err := e2.svc.Decide(context.Background(), b.ID, api.DecisaoAprovar); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(vistos) != 1 || vistos[0].ID != b.ID || vistos[0].Status != api.QueueAprovado || vistos[0].DecidedBy != ByDono || vistos[0].Kind != api.QueueVirarOrquestradora {
		t.Fatalf("OnDecided = %+v (a = %s)", vistos, a.ID)
	}
}

// O pedido de virar não conta como "pendente que muda a ação do dono": a sessão segue trabalhando enquanto espera.
func TestPedirVirarNaoContaComoPendenteDaSessao(t *testing.T) {
	e := newEnv(t, time.Minute)
	e.svc.PedirVirar(context.Background(), e.sid, "duas frentes")
	if e.svc.HasPendingApproval(e.sid) {
		t.Error("pedido de virar contou como aprovação pendente")
	}
}
