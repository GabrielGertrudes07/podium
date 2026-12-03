package orchestrator

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 178: registrar_pedido, o campo aditivo pedidos de criar_plano e o aviso do daemon quando o plano não tem pedido.

type daemonPedidos struct {
	*daemonEsforco
	mu       sync.Mutex
	registro []string
	vinculos []api.PedidoVincularRequest
	aviso    string // devolvido pelo /vincular quando a lista vem vazia
	vincCod  int    // 0 = 200; 404 simula o daemon anterior ao plano 178 (a rota não existe)
	vincMsg  string
	dup      bool
}

func novoDaemonPedidos(t *testing.T) *daemonPedidos {
	t.Helper()
	base := novoDaemonEsforco(t)
	d := &daemonPedidos{daemonEsforco: base}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"id": r.PathValue("id"), "orchestrator": true, "folder": d.pasta, "agent": "claude", "model": "m", "effort": "e"})
	})
	mux.HandleFunc("POST /v1/sessions/{id}/efforts/{nome}/adopt", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"id": "ef1", "slug": r.PathValue("nome"), "state": "executando"})
	})
	mux.HandleFunc("POST /v1/sessions/{id}/pedidos", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req api.PedidoNovoRequest
		_ = json.Unmarshal(b, &req)
		d.mu.Lock()
		d.registro = append(d.registro, req.Texto)
		n := len(d.registro)
		d.mu.Unlock()
		api.WriteJSON(w, 200, api.PedidoNovoResponse{ID: int64(40 + n), Duplicado: d.dup, Estado: api.PedidoAnotado})
	})
	mux.HandleFunc("POST /v1/sessions/{id}/pedidos/vincular", func(w http.ResponseWriter, r *http.Request) {
		if d.vincCod != 0 {
			api.WriteError(w, d.vincCod, api.CodeInvalidRequest, d.vincMsg)
			return
		}
		var req api.PedidoVincularRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		d.mu.Lock()
		d.vinculos = append(d.vinculos, req)
		d.mu.Unlock()
		out := api.PedidoVincularResponse{Vinculados: len(req.Pedidos)}
		if len(req.Pedidos) == 0 {
			out.Aviso = d.aviso
		}
		api.WriteJSON(w, 200, out)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	d.srv = srv
	return d
}

func (d *daemonPedidos) mcp() *MCP {
	return &MCP{Cfg: Config{API: d.srv.URL, Token: "pst_x", Parent: "sessao", Role: "", DataDir: filepath.Join(d.pasta, "dados")},
		HTTP: d.srv.Client(), Poll: 10 * time.Millisecond, Grace: time.Millisecond}
}

func TestRegistrarPedidoDevolveOIdEUsaOTextoDoDono(t *testing.T) {
	d := novoDaemonPedidos(t)
	out, err := chamarAuto(t, d.mcp(), "registrar_pedido", `{"texto":"quero ver o que já está no app"}`)
	if err != nil || !strings.Contains(out, "id 41") || !strings.Contains(out, "pedidos=[41]") {
		t.Fatalf("saída = %q, %v", out, err)
	}
	if len(d.registro) != 1 || d.registro[0] != "quero ver o que já está no app" {
		t.Fatalf("o daemon recebeu %v", d.registro)
	}
	d.dup = true
	if out, err := chamarAuto(t, d.mcp(), "registrar_pedido", `{"texto":"de novo"}`); err != nil || !strings.Contains(out, "já registrado") {
		t.Fatalf("repetido = %q, %v", out, err)
	}
	if _, err := chamarAuto(t, d.mcp(), "registrar_pedido", `{"texto":"  "}`); err == nil {
		t.Fatal("texto vazio devia ser erro")
	}
}

// Contrato antigo: os mesmos argumentos de antes (sem pedidos) seguem criando o plano com a mesma saída; o que muda é só o aviso.
func TestCriarPlanoSemPedidosSegueIgualEAcrescentaOAvisoDoDaemon(t *testing.T) {
	d := novoDaemonPedidos(t)
	d.aviso = "Este plano não está ligado a nenhum pedido do dono"
	out, err := chamarAuto(t, d.mcp(), "criar_plano", argsPlano("meu-esforco", "Frente A"))
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(d.pasta, ".podium", "esforcos", "meu-esforco", "01-plano.md")
	if !strings.HasPrefix(out, "plano criado: "+caminho+"\nAbra a executora com criar_sessao plano=") {
		t.Fatalf("o começo da saída mudou: %q", out)
	}
	if !strings.Contains(out, "\nAVISO: "+d.aviso) {
		t.Fatalf("faltou o aviso do daemon: %q", out)
	}
	if _, err := os.Stat(caminho); err != nil {
		t.Fatal(err)
	}
	if len(d.vinculos) != 1 || len(d.vinculos[0].Pedidos) != 0 || d.vinculos[0].Esforco != "meu-esforco" || d.vinculos[0].PlanoN != 1 {
		t.Fatalf("vínculo enviado = %+v", d.vinculos)
	}
}

func TestCriarPlanoComPedidosVinculaEJaNaoAvisa(t *testing.T) {
	d := novoDaemonPedidos(t)
	d.aviso = "não deveria aparecer"
	args := `{"esforco":"meu-esforco","titulo":"Frente A","contexto":"c","itens":["a"],"pronto_quando":"go test ./... verde","pedidos":[41,"42"]}`
	out, err := chamarAuto(t, d.mcp(), "criar_plano", args)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "AVISO") || strings.Contains(out, "ATENÇÃO") {
		t.Fatalf("com pedido não há aviso: %q", out)
	}
	if len(d.vinculos) != 1 || len(d.vinculos[0].Pedidos) != 2 || d.vinculos[0].Pedidos[0] != 41 || d.vinculos[0].Pedidos[1] != 42 {
		t.Fatalf("vínculo enviado = %+v, queria [41 42] (número e texto numérico)", d.vinculos)
	}
	// repetir o plano idêntico só vincula de novo (idempotente)
	out, err = chamarAuto(t, d.mcp(), "criar_plano", args)
	if err != nil || !strings.Contains(out, "plano já existia (idêntico)") || len(d.vinculos) != 2 {
		t.Fatalf("repetido = %q, %v, vínculos %d", out, err, len(d.vinculos))
	}
}

func TestCriarPlanoComIdDePedidoInvalidoNaoCriaOPlano(t *testing.T) {
	d := novoDaemonPedidos(t)
	for _, ped := range []string{`["abc"]`, `[0]`, `[{"a":1}]`, `[-3]`} {
		args := `{"esforco":"x","titulo":"T","contexto":"c","itens":["a"],"pronto_quando":"ok","pedidos":` + ped + `}`
		if _, err := chamarAuto(t, d.mcp(), "criar_plano", args); err == nil || !strings.Contains(err.Error(), "pedidos") {
			t.Fatalf("pedidos=%s: erro = %v", ped, err)
		}
	}
	if _, err := os.Stat(filepath.Join(d.pasta, ".podium", "esforcos", "x")); err == nil {
		t.Fatal("id inválido não pode criar plano")
	}
}

func TestCriarPlanoComDaemonRecusandoOPedidoMostraOMotivo(t *testing.T) {
	d := novoDaemonPedidos(t)
	d.vincCod, d.vincMsg = 400, "pedido 99 não existe: veja o id que registrar_pedido devolveu"
	args := `{"esforco":"x","titulo":"T","contexto":"c","itens":["a"],"pronto_quando":"ok","pedidos":[99]}`
	out, err := chamarAuto(t, d.mcp(), "criar_plano", args)
	if err != nil || !strings.Contains(out, "plano criado") || !strings.Contains(out, "ATENÇÃO") || !strings.Contains(out, "pedido 99 não existe") {
		t.Fatalf("saída = %q, %v", out, err)
	}
}

// Daemon anterior ao plano 178 (sem a rota): criar_plano segue igual, sem aviso nem erro.
func TestCriarPlanoComDaemonSemARotaDePedidosSegueIgual(t *testing.T) {
	d := novoDaemonPedidos(t)
	d.vincCod, d.vincMsg = 404, "rota não encontrada"
	out, err := chamarAuto(t, d.mcp(), "criar_plano", argsPlano("velho", "Frente"))
	if err != nil || strings.Contains(out, "AVISO") || strings.Contains(out, "ATENÇÃO") || !strings.Contains(out, "plano criado") {
		t.Fatalf("saída = %q, %v", out, err)
	}
}
