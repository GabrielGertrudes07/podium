package feed

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func novo(t *testing.T) (*Servico, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	agora := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	return &Servico{DB: st.DB(), Now: func() time.Time { return agora }}, st
}

func sessao(t *testing.T, st *store.Store, id, conta string, custo float64, fim, motivo string) {
	t.Helper()
	_, err := st.DB().Exec(`INSERT INTO session(id,title,area,agent,model,effort,account,folder,status,cost_usd,created_at,updated_at,ended_at,end_reason)
		VALUES (?,?,'pessoal','claude','m','low',?,'/x','encerrada',?,'2026-12-01T00:00:00Z','2026-12-01T00:00:00Z',?,?)`, id, "T "+id, conta, custo, fim, motivo)
	if err != nil {
		t.Fatal(err)
	}
}

func TestFeedPorMarca(t *testing.T) {
	s, st := novo(t)
	ctx := context.Background()
	sessao(t, st, "velha", "a", 1, "2026-12-02T08:00:00Z", "concluída: x")
	sessao(t, st, "nova", "a", 2, "2026-12-02T10:00:00Z", "concluída: a própria sessão")
	sessao(t, st, "rot", "b", 3, "2026-12-02T11:00:00Z", "rotacionada: contexto cheio")
	_, err := st.DB().Exec(`INSERT INTO child_event(parent_id,child_id,kind,key,at,data) VALUES ('nova','nova','child_report','k1','2026-12-02T10:30:00Z','{"report":{"pr":"#12","testes":"verde"}}')`)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Ler(ctx, "local", "2026-12-02T09:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	var tipos []string
	for _, i := range r.Itens {
		tipos = append(tipos, i.Tipo+":"+i.Link)
	}
	want := "sessao_rotacionada:sessao/rot,pr:sessao/nova,sessao_concluida:sessao/nova"
	if got := strings.Join(tipos, ","); got != want {
		t.Fatalf("itens = %s, quero %s", got, want)
	}
	if len(r.Gasto) != 2 || r.Gasto[0].Conta != "b" || r.Gasto[0].USD != 3 || r.Gasto[1].USD != 2 {
		t.Fatalf("gasto = %+v", r.Gasto)
	}
}

func TestFeedVazioEJanelaPadrao(t *testing.T) {
	s, st := novo(t)
	r, err := s.Ler(context.Background(), "local", "")
	if err != nil || r.Itens == nil || len(r.Itens) != 0 || r.Cortado || len(r.Gasto) != 0 {
		t.Fatalf("vazio: %+v %v", r, err)
	}
	if r.Desde != "2026-12-01T12:00:00Z" {
		t.Fatalf("janela padrão = %s", r.Desde)
	}
	sessao(t, st, "fora", "a", 1, "2026-11-30T00:00:00Z", "x")
	if r, _ = s.Ler(context.Background(), "local", ""); len(r.Itens) != 0 {
		t.Fatalf("item antigo entrou: %+v", r.Itens)
	}
}

func TestFeedMarcasIndependentes(t *testing.T) {
	s, st := novo(t)
	ctx := context.Background()
	sessao(t, st, "s1", "a", 1, "2026-12-02T10:00:00Z", "x")
	if _, err := s.MarcarVisto(ctx, "celular", ""); err != nil {
		t.Fatal(err)
	}
	cel, _ := s.Ler(ctx, "celular", "")
	loc, _ := s.Ler(ctx, "local", "")
	if len(cel.Itens) != 0 || len(loc.Itens) != 1 {
		t.Fatalf("celular=%d local=%d", len(cel.Itens), len(loc.Itens))
	}
}

func TestMarcarVistoNaoRecuaNemVaiAoFuturo(t *testing.T) {
	s, _ := novo(t)
	ctx := context.Background()
	v, _ := s.MarcarVisto(ctx, "d", "2026-12-02T11:00:00Z")
	if v != "2026-12-02T11:00:00Z" {
		t.Fatal(v)
	}
	if v, _ = s.MarcarVisto(ctx, "d", "2026-12-02T09:00:00Z"); v != "2026-12-02T11:00:00Z" {
		t.Fatalf("recuou: %s", v)
	}
	if v, _ = s.MarcarVisto(ctx, "d", "2030-01-01T00:00:00Z"); v != "2026-12-02T12:00:00Z" {
		t.Fatalf("futuro: %s", v)
	}
	if _, err := s.MarcarVisto(ctx, "d", "lixo"); err == nil {
		t.Fatal("aceitou ate inválido")
	}
}

func TestFeedTetoDeItens(t *testing.T) {
	s, st := novo(t)
	for i := 0; i < TetoItens+10; i++ {
		id := "s" + string(rune('A'+i/26)) + string(rune('a'+i%26))
		sessao(t, st, id, "a", 0, time.Date(2026, 12, 2, 10, 0, i, 0, time.UTC).Format(time.RFC3339), "x")
	}
	r, _ := s.Ler(context.Background(), "local", "")
	if len(r.Itens) != TetoItens || !r.Cortado {
		t.Fatalf("n=%d cortado=%v", len(r.Itens), r.Cortado)
	}
	if r.Itens[0].Em < r.Itens[len(r.Itens)-1].Em {
		t.Fatal("ordem não é do mais recente ao mais antigo")
	}
}

func TestRotasHTTP(t *testing.T) {
	s, _ := novo(t)
	mux := http.NewServeMux()
	RegisterRoutes(mux, s)
	for _, c := range []struct {
		m, u, b string
		cod     int
	}{
		{"GET", "/v1/feed?desde=lixo", "", 400},
		{"GET", "/v1/feed", "", 200},
		{"POST", "/v1/feed/visto", `{"ate":"x"}`, 400},
		{"POST", "/v1/feed/visto", ``, 200},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(c.m, c.u, strings.NewReader(c.b)))
		if w.Code != c.cod {
			t.Errorf("%s %s = %d, quero %d", c.m, c.u, w.Code, c.cod)
		}
	}
}

// O pacote não pode importar provider de modelo nem cliente do GitHub: o feed é só leitura do banco.
func TestFeedSemModeloNemGitHub(t *testing.T) {
	for _, f := range []string{"feed.go", "rotas.go"} {
		b, _ := os.ReadFile(f)
		for _, proibido := range []string{"net/http/httputil", "internal/codex", "internal/launcher", "exec.Command", "http.Get", "http.Client"} {
			if strings.Contains(string(b), proibido) {
				t.Errorf("%s usa %s", f, proibido)
			}
		}
	}
}

// Plano 162: as colunas comparadas como TEXTO com `desde` (ended_at, child_event.at, decided_at) são gravadas pelos
// writers reais do store e da fila; o feed acha o item depois da marca e não acha antes. (terminou_em de funcionario_execucao
// é gravada por funcionario.fmtT, que é o mesmo RFC 3339 UTC de segundos; ver Resultado do plano 162.)
func TestFeedComWritersReais(t *testing.T) {
	_, st := novo(t)
	ctx := context.Background()
	for _, id := range []string{"w1"} {
		if _, err := st.DB().Exec(`INSERT INTO session(id,title,area,agent,model,effort,account,folder,status,cost_usd,created_at,updated_at)
			VALUES (?,?,'pessoal','claude','m','low','a','/x','ativa',0,'2026-12-01T00:00:00Z','2026-12-01T00:00:00Z')`, id, "T "+id); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := st.AddChildEvent(ctx, "w1", "w1", "child_report", "k", store.Now(), `{"report":{"pr":"#1","testes":"ok"}}`); err != nil {
		t.Fatal(err)
	}
	fila := queue.New(st.DB(), queue.Options{Timeout: time.Minute})
	it, _, err := fila.Enqueue(ctx, "w1", queue.Request{Kind: api.QueueAutomacao, Command: "x", Risk: api.RiscoBaixo, Key: "automacao:x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fila.Decide(ctx, it.ID, api.DecisaoNegar); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.MarkEnded(ctx, "w1", "concluída: real", store.Now()); err != nil || !ok {
		t.Fatalf("MarkEnded: %v %v", ok, err)
	}
	for _, col := range []struct{ tab, c string }{{"session", "ended_at"}, {"child_event", "at"}, {"queue_item", "decided_at"}} {
		var v string
		if err := st.DB().QueryRow(`SELECT ` + col.c + ` FROM ` + col.tab + ` WHERE ` + col.c + ` IS NOT NULL LIMIT 1`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		if _, err := time.Parse("2006-01-02T15:04:05Z", v); err != nil {
			t.Fatalf("%s.%s = %q fora do formato RFC 3339 UTC de segundos", col.tab, col.c, v)
		}
	}
	agora := time.Now().UTC()
	s := &Servico{DB: st.DB(), Now: func() time.Time { return agora.Add(time.Minute) }}
	depois, err := s.Ler(ctx, "local", agora.Add(-time.Minute).Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	tipos := map[string]bool{}
	for _, i := range depois.Itens {
		tipos[i.Tipo] = true
	}
	for _, w := range []string{"sessao_concluida", "pr", "fila"} {
		if !tipos[w] {
			t.Errorf("sem %q depois da marca: %+v", w, depois.Itens)
		}
	}
	antes, err := s.Ler(ctx, "local", agora.Add(time.Minute).Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	if len(antes.Itens) != 0 {
		t.Fatalf("achou itens antes da marca: %+v", antes.Itens)
	}
}
