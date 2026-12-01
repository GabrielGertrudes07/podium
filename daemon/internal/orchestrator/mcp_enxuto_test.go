package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Plano 87 (E): a sessão comum (papel auto) lista só tornar_orquestradora e pedir_credencial. As ~30 ferramentas de orquestrar
// (criar_sessao, criar_plano...) pesam em todo turno do chat e só valem depois da marca de orquestradora.

func nomesListados(t *testing.T, m *MCP) ([]string, string) {
	t.Helper()
	var buf strings.Builder
	m.writer = &buf
	m.handle(context.Background(), rpcReq{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "tools/list"})
	var r struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(buf.String(), "\n", 2)[0]), &r); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range r.Result.Tools {
		out = append(out, x.Name)
	}
	sort.Strings(out)
	return out, buf.String()
}

func TestMCPAutoNaoOrquestradoraListaSoAsFerramentasDeSessaoComum(t *testing.T) {
	d := novoDaemonAuto(t)
	nomes, bruto := nomesListados(t, d.mcp(RoleAuto))
	if strings.Join(nomes, ",") != "pedir_credencial,tornar_orquestradora" { // segredos no Podium: pedir_credencial vale em todo papel
		t.Fatalf("sessão comum lista %v", nomes)
	}
	if len(bruto) > 1500 { // plano 91.10: era 4.3 KB (3,2 KB de ferramentas) antes do enxugamento
		t.Errorf("lista de ferramentas da sessão comum com %d bytes: não enxugou", len(bruto))
	}
}

func TestMCPAutoOrquestradoraMarcadaListaTudo(t *testing.T) {
	d := novoDaemonAuto(t)
	d.orquestradora.Store(true)
	nomes, _ := nomesListados(t, d.mcp(RoleAuto))
	tem := map[string]bool{}
	for _, n := range nomes {
		tem[n] = true
	}
	for _, q := range []string{"tornar_orquestradora", "criar_sessao", "criar_plano", "registrar", "pedir_ao_dono", "esperar_filhas"} {
		if !tem[q] {
			t.Errorf("orquestradora marcada sem %s", q)
		}
	}
}

// Ao virar orquestradora no meio da conversa o MCP avisa o claude (tools/list_changed) e passa a listar tudo.
func TestMCPAutoAvisaListaMudouAoVirarOrquestradora(t *testing.T) {
	d := novoDaemonAuto(t)
	m := d.mcp(RoleAuto)
	var buf strings.Builder
	m.writer = &buf
	if _, err := chamarAuto(t, m, "tornar_orquestradora", `{"motivo":"dois planos"}`); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"method":"notifications/tools/list_changed"`) {
		t.Fatalf("sem notifications/tools/list_changed: %q", buf.String())
	}
	nomes, _ := nomesListados(t, m)
	if len(nomes) < 10 {
		t.Errorf("depois de virar, lista %v", nomes)
	}
}

func TestMCPInitializeAnunciaListChanged(t *testing.T) {
	d := novoDaemonAuto(t)
	m := d.mcp(RoleAuto)
	var buf strings.Builder
	m.writer = &buf
	m.handle(context.Background(), rpcReq{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "initialize", Params: json.RawMessage(`{}`)})
	if !strings.Contains(buf.String(), `"listChanged":true`) {
		t.Fatalf("initialize sem listChanged: %q", buf.String())
	}
}

// Daemon lento/reiniciando no tools/list de uma orquestradora JÁ marcada: sai a lista enxuta, mas o MCP reconfirma em segundo plano e
// avisa o claude (tools/list_changed); sem isso ela ficaria sem criar_sessao até o próximo resume.
func TestMCPAutoMarcadaComDaemonForaNoListaReconfirmaEAvisa(t *testing.T) {
	d := novoDaemonAuto(t)
	d.orquestradora.Store(true)
	m := d.mcp(RoleAuto)
	var buf safeBuf
	m.writer = &buf
	fora := &atomic.Bool{}
	fora.Store(true) // daemon fora do ar na abertura
	m.HTTP = &http.Client{Transport: roundTripFalha{fora: fora, real: m.HTTP.Transport}}
	m.RetryTotal = -1
	nomes := m.toolsDaSessao(context.Background())
	if len(nomes) != 2 { // tornar_orquestradora e pedir_credencial (reportar_status não: a sessão comum não tem mãe)
		t.Fatalf("daemon fora: lista %d ferramentas", len(nomes))
	}
	fora.Store(false) // o daemon volta
	deadline := time.Now().Add(8 * time.Second)
	for !strings.Contains(buf.String(), "notifications/tools/list_changed") {
		if time.Now().After(deadline) {
			t.Fatal("o MCP não avisou que a lista mudou depois que o daemon voltou")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type roundTripFalha struct {
	fora *atomic.Bool
	real http.RoundTripper
}

func (r roundTripFalha) RoundTrip(req *http.Request) (*http.Response, error) {
	if r.fora.Load() {
		return nil, errors.New("conexão recusada (teste)")
	}
	if r.real == nil {
		return http.DefaultTransport.RoundTrip(req)
	}
	return r.real.RoundTrip(req)
}

type safeBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *safeBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *safeBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }
