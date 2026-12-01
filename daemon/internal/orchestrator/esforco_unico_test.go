package orchestrator

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 52: criar_plano adota o esforço no daemon antes de escrever; assumir_esforco pede ao dono.

type daemonEsforco struct {
	srv      *httptest.Server
	pasta    string
	adopts   atomic.Int32
	slugs    sync.Map
	adoptCod int    // 0 = 200
	adoptMsg string // mensagem do erro quando adoptCod != 0
	assumeSt atomic.Value
}

func novoDaemonEsforco(t *testing.T) *daemonEsforco {
	t.Helper()
	d := &daemonEsforco{pasta: t.TempDir()}
	d.assumeSt.Store("pendente")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"id": r.PathValue("id"), "orchestrator": true, "folder": d.pasta, "agent": "claude", "model": "m", "effort": "e"})
	})
	mux.HandleFunc("POST /v1/sessions/{id}/efforts/{nome}/adopt", func(w http.ResponseWriter, r *http.Request) {
		d.adopts.Add(1)
		d.slugs.Store(r.PathValue("nome"), true)
		if d.adoptCod != 0 {
			api.WriteError(w, d.adoptCod, api.CodeConflict, d.adoptMsg)
			return
		}
		api.WriteJSON(w, 200, map[string]any{"id": "ef1", "slug": r.PathValue("nome"), "state": "executando"})
	})
	mux.HandleFunc("POST /v1/sessions/{id}/efforts/{nome}/assume", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"id": "q9", "status": d.assumeSt.Load().(string)})
	})
	mux.HandleFunc("GET /v1/queue/{id}", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"id": r.PathValue("id"), "status": d.assumeSt.Load().(string), "reason": "dono"})
	})
	d.srv = httptest.NewServer(mux)
	t.Cleanup(d.srv.Close)
	return d
}

func (d *daemonEsforco) mcp() *MCP {
	return &MCP{Cfg: Config{API: d.srv.URL, Token: "pst_x", Parent: "sessao", Role: "", DataDir: filepath.Join(d.pasta, "dados")},
		HTTP: d.srv.Client(), Poll: 10 * time.Millisecond, Grace: time.Millisecond}
}

func argsPlano(esforco, titulo string) string {
	b, _ := json.Marshal(map[string]any{"esforco": esforco, "titulo": titulo, "contexto": "c", "itens": []string{"a"}, "pronto_quando": "go test ./... verde"})
	return string(b)
}

func TestCriarPlanoAdotaOEsforcoNoDaemonAntesDeEscrever(t *testing.T) {
	d := novoDaemonEsforco(t)
	out, err := chamarAuto(t, d.mcp(), "criar_plano", argsPlano("Meu Esforço", "Frente A"))
	if err != nil {
		t.Fatal(err)
	}
	if n := d.adopts.Load(); n < 1 {
		t.Fatalf("criar_plano não chamou a adoção (chamadas: %d)", n)
	}
	if _, ok := d.slugs.Load("meu-esforco"); !ok {
		t.Error("a adoção devia usar o slug da pasta (meu-esforco)")
	}
	if !strings.Contains(out, filepath.Join(d.pasta, ".podium", "esforcos", "meu-esforco", "01-plano.md")) {
		t.Fatalf("saída = %q", out)
	}
}

// Esforço que é de outra orquestradora viva: o erro do daemon chega à orquestradora e NENHUM arquivo é escrito.
func TestCriarPlanoEmEsforcoDeOutraDonaNaoEscreve(t *testing.T) {
	d := novoDaemonEsforco(t)
	d.adoptCod = 403
	d.adoptMsg = `o esforço "x" já é da orquestradora "Mãe velha" (id abc), que está viva: para assumi-lo use assumir_esforco (o dono decide)`
	_, err := chamarAuto(t, d.mcp(), "criar_plano", argsPlano("x", "Frente"))
	if err == nil || !strings.Contains(err.Error(), "Mãe velha") || !strings.Contains(err.Error(), "abc") {
		t.Fatalf("erro = %v, queria a dona (título e id)", err)
	}
	if _, err := os.Stat(filepath.Join(d.pasta, ".podium", "esforcos", "x")); err == nil {
		t.Fatal("criou a pasta do esforço de outra dona")
	}
}

// Compatibilidade: MCP novo com daemon antigo (sem a rota de adoção) segue escrevendo o plano.
func TestCriarPlanoComDaemonAntigoSegueFuncionando(t *testing.T) {
	d := novoDaemonEsforco(t)
	d.adoptCod = 404
	d.adoptMsg = "rota não encontrada"
	if _, err := chamarAuto(t, d.mcp(), "criar_plano", argsPlano("velho", "Frente")); err != nil {
		t.Fatalf("daemon antigo derrubou criar_plano: %v", err)
	}
	if _, err := os.Stat(filepath.Join(d.pasta, ".podium", "esforcos", "velho", "01-plano.md")); err != nil {
		t.Fatal(err)
	}
}

// Vários criar_plano ao mesmo tempo no mesmo esforço: cada um ganha um número próprio, nenhum arquivo é sobrescrito.
func TestCriarPlanoConcorrenteNaoSobrescreve(t *testing.T) {
	d := novoDaemonEsforco(t)
	m := d.mcp()
	const n = 8
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := chamarAuto(t, m, "criar_plano", argsPlano("conc", "Frente "+string(rune('A'+i)))); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	arqs, _ := filepath.Glob(filepath.Join(d.pasta, ".podium", "esforcos", "conc", "[0-9][0-9]-plano.md"))
	if len(arqs) != n {
		t.Fatalf("%d arquivos de plano, queria %d: %v", len(arqs), n, arqs)
	}
	titulos := map[string]bool{}
	for _, a := range arqs {
		b, _ := os.ReadFile(a)
		titulos[strings.SplitN(string(b), "\n", 2)[0]] = true
	}
	if len(titulos) != n {
		t.Fatalf("planos sobrescritos: só %d títulos distintos de %d", len(titulos), n)
	}
}

func TestAssumirEsforcoAprovadoNegadoEPendente(t *testing.T) {
	cases := []struct{ status, quer string }{
		{"aprovado", "APROVOU"},
		{"negado", "NEGOU"},
		{"pendente", "Ainda sem resposta"},
	}
	for _, c := range cases {
		t.Run(c.status, func(t *testing.T) {
			d := novoDaemonEsforco(t)
			d.assumeSt.Store(c.status)
			out, err := chamarAuto(t, d.mcp(), "assumir_esforco", `{"esforco":"podium","timeout_s":1}`)
			if err != nil || !strings.Contains(out, c.quer) {
				t.Fatalf("saída = %q, %v; queria %q", out, err, c.quer)
			}
		})
	}
	d := novoDaemonEsforco(t)
	if _, err := chamarAuto(t, d.mcp(), "assumir_esforco", `{"esforco":"podium","timeout_s":9999}`); err == nil {
		t.Error("timeout_s acima de 600 devia ser recusado")
	}
}
