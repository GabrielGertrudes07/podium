package automacao

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

type amb struct {
	t      *testing.T
	dir    string
	st     *store.Store
	fila   *queue.Service
	svc    *Service
	sid    string
	pasta  string
	mu     sync.Mutex
	pubs   []api.AutomationDoneData
	execs  atomic.Int32
	vistos []Pedido
}

func abrir(t *testing.T, dir string) (*store.Store, string) {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, dir
}

func novaSessao(t *testing.T, st *store.Store) string {
	t.Helper()
	id := api.NewUUIDv7()
	n := store.Now()
	if _, _, err := st.InsertSession(context.Background(), store.Session{ID: id, Title: "t", Area: "pessoal", Agent: "claude", Model: "m",
		Effort: "low", Account: "principal", Folder: "/tmp", Status: api.StatusAtiva, CreatedAt: n, UpdatedAt: n}, "", ""); err != nil {
		t.Fatal(err)
	}
	return id
}

func montar(t *testing.T) *amb {
	t.Helper()
	st, dir := abrir(t, t.TempDir())
	a := &amb{t: t, dir: dir, st: st, pasta: t.TempDir()}
	a.sid = novaSessao(t, st)
	a.ligar(st)
	return a
}

// ligar monta fila e motor sobre o store (de novo, no teste de reinício).
func (a *amb) ligar(st *store.Store) {
	a.st = st
	a.svc = New(Options{Prefs: st, Evento: st.AddEvent,
		Publish: func(typ string, data any) {
			if d, ok := data.(api.AutomationDoneData); ok && typ == api.EventAutomationDone {
				a.mu.Lock()
				a.pubs = append(a.pubs, d)
				a.mu.Unlock()
			}
		},
		Pasta: func(_ context.Context, _, esforco string) (string, error) { return a.pasta, nil }})
	a.fila = queue.New(st.DB(), queue.Options{OnDecided: a.svc.OnDecided})
	a.svc.SetFila(a.fila)
	a.svc.Executor(api.AutoEncerrarConcluida, func(_ context.Context, p Pedido) error {
		a.execs.Add(1)
		a.mu.Lock()
		a.vistos = append(a.vistos, p)
		a.mu.Unlock()
		return nil
	})
}

func (a *amb) pedido() Pedido {
	return Pedido{Tipo: api.AutoEncerrarConcluida, Sessao: a.sid, Alvo: a.sid, Esforco: "meu-esforco", Porque: "o plano 3 terminou e o PR está aberto"}
}

func (a *amb) pendentes() []api.QueueItem {
	a.t.Helper()
	l, err := a.fila.List(context.Background(), nil)
	if err != nil {
		a.t.Fatal(err)
	}
	var out []api.QueueItem
	for _, it := range l {
		if it.Kind == api.QueueAutomacao {
			out = append(out, it)
		}
	}
	return out
}

func (a *amb) pref(tipo string) string {
	a.t.Helper()
	v, err := a.svc.Pref(context.Background(), tipo)
	if err != nil {
		a.t.Fatal(err)
	}
	return v
}

func TestPrimeiraVezPerguntaENaoExecuta(t *testing.T) {
	a := montar(t)
	ctx := context.Background()
	if v := a.pref(api.AutoEncerrarConcluida); v != api.AutoPerguntar {
		t.Fatalf("padrão = %q, queria perguntar", v)
	}
	d, err := a.svc.Decidir(ctx, a.pedido())
	if err != nil || d != Perguntar {
		t.Fatalf("Decidir = %v %v, queria perguntar", d, err)
	}
	a.svc.Esperar()
	if a.execs.Load() != 0 {
		t.Fatal("executou antes do dono aprovar")
	}
	p := a.pendentes()
	if len(p) != 1 || p[0].Status != api.QueuePendente || p[0].SessionID != a.sid || p[0].ExpiresAt != nil {
		t.Fatalf("fila = %+v, queria 1 item automacao pendente e sem prazo", p)
	}
	if !strings.Contains(p[0].Command, "o plano 3 terminou") || p[0].Preview != PreviewPergunta {
		t.Fatalf("item = %+v", p[0])
	}
	if a.pref(api.AutoEncerrarConcluida) != api.AutoPerguntar {
		t.Fatal("a preferência mudou sem o dono decidir")
	}
}

func TestPedidoRepetidoNaoDuplica(t *testing.T) {
	a := montar(t)
	for i := 0; i < 3; i++ {
		if d, err := a.svc.Decidir(context.Background(), a.pedido()); err != nil || d != Perguntar {
			t.Fatalf("Decidir #%d = %v %v", i, d, err)
		}
	}
	if n := len(a.pendentes()); n != 1 {
		t.Fatalf("%d itens, queria 1", n)
	}
	// outro alvo do mesmo tipo é outro pedido
	p := a.pedido()
	p.Alvo = "outra-sessao"
	if _, err := a.svc.Decidir(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if n := len(a.pendentes()); n != 2 {
		t.Fatalf("%d itens, queria 2 (alvo diferente)", n)
	}
}

func TestAprovadoGravaSempreEExecutaUmaVezSo(t *testing.T) {
	a := montar(t)
	ctx := context.Background()
	if _, err := a.svc.Decidir(ctx, a.pedido()); err != nil {
		t.Fatal(err)
	}
	id := a.pendentes()[0].ID
	for i := 0; i < 3; i++ { // o dono clica três vezes
		if _, err := a.fila.Decide(ctx, id, api.DecisaoAprovar); err != nil {
			t.Fatalf("decide #%d: %v", i, err)
		}
	}
	a.svc.Esperar()
	if n := a.execs.Load(); n != 1 {
		t.Fatalf("executou %d vezes, queria 1", n)
	}
	if a.pref(api.AutoEncerrarConcluida) != api.AutoSempre {
		t.Fatal("aprovar não gravou sempre")
	}
	if d, _ := a.svc.Decidir(ctx, a.pedido()); d != Executar {
		t.Fatalf("depois de aprovar, Decidir = %v, queria executar", d)
	}
	// a execução pendente deixou o registro do porquê
	evs, _ := a.st.Events(ctx, a.sid)
	achou := false
	for _, e := range evs {
		if e.Type == "automation" && strings.Contains(e.Data, "o plano 3 terminou") {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("sem session_event automation: %+v", evs)
	}
	b, err := os.ReadFile(filepath.Join(a.pasta, "COORDENACAO.md"))
	if err != nil || !strings.Contains(string(b), "automação encerrar_concluida") || !strings.Contains(string(b), "o plano 3 terminou") {
		t.Fatalf("COORDENACAO.md = %q %v", b, err)
	}
	if len(a.pubs) != 1 || a.pubs[0].Tipo != api.AutoEncerrarConcluida || a.pubs[0].Esforco != "meu-esforco" {
		t.Fatalf("eventos WS = %+v", a.pubs)
	}
}

func TestRecusarGravaNuncaENaoExecuta(t *testing.T) {
	a := montar(t)
	ctx := context.Background()
	if _, err := a.svc.Decidir(ctx, a.pedido()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.fila.Decide(ctx, a.pendentes()[0].ID, api.DecisaoNegar); err != nil {
		t.Fatal(err)
	}
	a.svc.Esperar()
	if a.execs.Load() != 0 || a.pref(api.AutoEncerrarConcluida) != api.AutoNunca {
		t.Fatalf("execs=%d pref=%s, queria 0 e nunca", a.execs.Load(), a.pref(api.AutoEncerrarConcluida))
	}
}

func TestNuncaNaoExecutaNemPergunta(t *testing.T) {
	a := montar(t)
	ctx := context.Background()
	if err := a.svc.Definir(ctx, map[string]string{api.AutoEncerrarConcluida: api.AutoNunca}); err != nil {
		t.Fatal(err)
	}
	d, err := a.svc.Decidir(ctx, a.pedido())
	if err != nil || d != Nao {
		t.Fatalf("Decidir = %v %v, queria nao", d, err)
	}
	if n := len(a.pendentes()); n != 0 || a.execs.Load() != 0 {
		t.Fatalf("itens=%d execs=%d, queria 0 e 0", n, a.execs.Load())
	}
}

func TestSempreDevolveExecutarSemPerguntar(t *testing.T) {
	a := montar(t)
	ctx := context.Background()
	if err := a.svc.Definir(ctx, map[string]string{api.AutoRotacionar: api.AutoSempre}); err != nil {
		t.Fatal(err)
	}
	p := a.pedido()
	p.Tipo = api.AutoRotacionar
	if d, err := a.svc.Decidir(ctx, p); err != nil || d != Executar {
		t.Fatalf("Decidir = %v %v, queria executar", d, err)
	}
	if len(a.pendentes()) != 0 {
		t.Fatal("criou item de fila com a preferência sempre")
	}
}

func TestSoDecisaoDoDonoVale(t *testing.T) {
	a := montar(t)
	ctx := context.Background()
	if _, err := a.svc.Decidir(ctx, a.pedido()); err != nil {
		t.Fatal(err)
	}
	// a sessão acaba com o pedido pendente: a fila nega por sessao_encerrada, sem o dono
	a.fila.SessionEnded(a.sid)
	a.svc.Esperar()
	if a.execs.Load() != 0 || a.pref(api.AutoEncerrarConcluida) != api.AutoPerguntar {
		t.Fatalf("pedido fechado sem o dono executou (%d) ou gravou preferência (%s)", a.execs.Load(), a.pref(api.AutoEncerrarConcluida))
	}
}

func TestPreferenciaSobreviveAoReinicio(t *testing.T) {
	a := montar(t)
	ctx := context.Background()
	if err := a.svc.Definir(ctx, map[string]string{api.AutoIntegradora: api.AutoSempre, api.AutoContinuarSessao: api.AutoNunca}); err != nil {
		t.Fatal(err)
	}
	a.st.Close()
	st2, _ := abrir(t, a.dir) // o mesmo arquivo, outro processo
	a.ligar(st2)
	todas, err := a.svc.Todas(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{api.AutoEncerrarConcluida: "perguntar", api.AutoRotacionar: "perguntar", api.AutoAbrirPlanos: "perguntar",
		api.AutoIntegradora: "sempre", api.AutoTrocarOrquestradora: "perguntar", api.AutoContinuarSessao: "nunca", api.AutoReiniciarOcioso: "perguntar"}
	for k, v := range want {
		if todas[k] != v {
			t.Errorf("%s = %q, queria %q", k, todas[k], v)
		}
	}
}

func TestDefinirValidaTudoAntesDeGravar(t *testing.T) {
	a := montar(t)
	ctx := context.Background()
	casos := []map[string]string{
		{api.AutoRotacionar: "talvez"},
		{"inventado": "sempre"},
		{api.AutoRotacionar: "sempre", api.AutoAbrirPlanos: "xx"}, // um válido e um inválido: nada muda
		{},
		nil,
	}
	for _, c := range casos {
		err := a.svc.Definir(ctx, c)
		var inv *InvalidError
		if !errors.As(err, &inv) {
			t.Errorf("Definir(%v) = %v, queria InvalidError", c, err)
		}
	}
	if a.pref(api.AutoRotacionar) != api.AutoPerguntar {
		t.Fatal("um pedido inválido gravou parte das preferências")
	}
}

func TestRegistrarSemEsforcoSoGravaEventos(t *testing.T) {
	a := montar(t)
	if err := a.svc.Registrar(context.Background(), a.sid, "", api.AutoRotacionar, "contexto em 92%"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.pasta, "COORDENACAO.md")); err == nil {
		t.Fatal("gravou COORDENACAO.md sem esforço")
	}
	if len(a.pubs) != 1 {
		t.Fatalf("eventos WS = %+v", a.pubs)
	}
	for _, c := range []struct{ sessao, tipo, porque string }{{"", api.AutoRotacionar, "x"}, {a.sid, "nada", "x"}, {a.sid, api.AutoRotacionar, "  "}} {
		if err := a.svc.Registrar(context.Background(), c.sessao, "", c.tipo, c.porque); err == nil {
			t.Errorf("Registrar(%+v) aceitou entrada inválida", c)
		}
	}
}

func TestPorqueLongoEhCortadoSemQuebrarUTF8(t *testing.T) {
	a := montar(t)
	longo := strings.Repeat("ç", MaxPorque) // 2 bytes por letra: o corte cairia no meio de uma
	if err := a.svc.Registrar(context.Background(), a.sid, "e", api.AutoRotacionar, longo); err != nil {
		t.Fatal(err)
	}
	if got := a.pubs[0].Porque; len(got) > MaxPorque || strings.ContainsRune(got, '�') {
		t.Fatalf("porque com %d bytes ou inválido", len(got))
	}
}

var _ = time.Second

// Plano 91.3 (item O): pergunta avulsa. Sempre pergunta (mesmo com a preferência "nunca"), com o preview próprio; aprovar executa só essa
// vez e recusar não grava nada, nem "sempre" nem "nunca".
func TestPerguntaAvulsaIgnoraPreferenciaENaoGravaNada(t *testing.T) {
	a := montar(t)
	ctx := context.Background()
	if err := a.svc.Definir(ctx, map[string]string{api.AutoEncerrarConcluida: api.AutoNunca}); err != nil {
		t.Fatal(err)
	}
	p := a.pedido()
	p.Unica, p.Preview = true, "Aprovar abre uma sessão nova; nada é gravado."
	if d, err := a.svc.Decidir(ctx, p); err != nil || d != Perguntar {
		t.Fatalf("avulsa com a preferência nunca: Decidir = %v %v, queria perguntar", d, err)
	}
	it := a.pendentes()
	if len(it) != 1 || it[0].Preview != p.Preview {
		t.Fatalf("fila = %+v", it)
	}
	if _, err := a.fila.Decide(ctx, it[0].ID, api.DecisaoNegar); err != nil {
		t.Fatal(err)
	}
	a.svc.Esperar()
	if a.execs.Load() != 0 || a.pref(api.AutoEncerrarConcluida) != api.AutoNunca {
		t.Fatalf("recusar a avulsa não pode executar nem mexer na preferência (execs=%d pref=%s)", a.execs.Load(), a.pref(api.AutoEncerrarConcluida))
	}

	// de novo (outro pedido, depois da recusa): pergunta; aprovar executa uma vez e a preferência continua nunca
	if d, _ := a.svc.Decidir(ctx, p); d != Perguntar {
		t.Fatalf("Decidir = %v", d)
	}
	if _, err := a.fila.Decide(ctx, a.pendentes()[len(a.pendentes())-1].ID, api.DecisaoAprovar); err != nil {
		t.Fatal(err)
	}
	a.svc.Esperar()
	if a.execs.Load() != 1 || a.pref(api.AutoEncerrarConcluida) != api.AutoNunca {
		t.Fatalf("aprovar a avulsa executa 1 vez sem gravar sempre (execs=%d pref=%s)", a.execs.Load(), a.pref(api.AutoEncerrarConcluida))
	}
}

// Plano 75: `dreno` só vale para reiniciar_ocioso; nos outros tipos é valor inválido (não vira "perguntar" calado).
func TestDrenoSoValeParaReiniciarOcioso(t *testing.T) {
	a := montar(t)
	ctx := context.Background()
	var inv *InvalidError
	if err := a.svc.Definir(ctx, map[string]string{api.AutoRotacionar: api.AutoDreno}); !errors.As(err, &inv) {
		t.Fatalf("dreno em rotacionar devia ser InvalidError, veio %v", err)
	}
	if err := a.svc.Definir(ctx, map[string]string{api.AutoReiniciarOcioso: api.AutoDreno}); err != nil {
		t.Fatal(err)
	}
	if got := a.pref(api.AutoReiniciarOcioso); got != api.AutoDreno {
		t.Fatalf("pref = %q, queria dreno", got)
	}
	if got := a.pref(api.AutoRotacionar); got != api.AutoPerguntar {
		t.Fatalf("rotacionar mudou: %q", got)
	}
}
