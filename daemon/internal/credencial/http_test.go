package credencial_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/credencial"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

const (
	mestre  = "token-mestre-de-teste"
	segredo = "s3gr3d0-QUE-NAO-PODE-VAZAR-9f8e7d"
)

// trilha junta tudo o que sai do daemon além do arquivo: eventos do hub, log e corpos de resposta.
type trilha struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (t *trilha) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.Write(p)
}

func (t *trilha) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}

type parentesco struct{}

func (parentesco) IsChildOf(context.Context, string, string) (bool, error) { return false, nil }

type ambiente struct {
	ts      *httptest.Server
	fila    *queue.Service
	cofre   *credencial.Cofre
	scopes  *orchestrator.Scopes
	sid     string
	saida   *trilha
	eventos *trilha
}

func novoAmbiente(t *testing.T) *ambiente {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sid := api.NewUUIDv7()
	n := store.Now()
	if _, _, err := st.InsertSession(context.Background(), store.Session{ID: sid, Title: "t", Area: "pessoal", Agent: "claude", Model: "m",
		Effort: "low", Account: "principal", Folder: "/tmp", Status: api.StatusAtiva, CreatedAt: n, UpdatedAt: n}, "", ""); err != nil {
		t.Fatal(err)
	}
	a := &ambiente{sid: sid, saida: &trilha{}, eventos: &trilha{}, scopes: orchestrator.NewScopes(time.Hour),
		cofre: &credencial.Cofre{Dir: filepath.Join(t.TempDir(), "credenciais")}}
	a.fila = queue.New(st.DB(), queue.Options{Publish: func(typ string, data any) {
		b, _ := json.Marshal(data)
		fmt.Fprintf(a.eventos, "%s %s\n", typ, b)
	}})
	mux := http.NewServeMux()
	queue.RegisterRoutes(mux, a.fila)
	credencial.RegisterRoutes(mux, a.cofre, a.fila, orchestrator.ScopeFrom)
	h := orchestrator.Guard(mestre, a.scopes, parentesco{}, mux)
	// grava o corpo de toda resposta na trilha (o que o app, o MCP e qualquer proxy veriam)
	a.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		fmt.Fprintf(a.saida, "%s %s -> %d %s\n", r.Method, r.URL.Path, rec.Code, rec.Body.String())
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}))
	t.Cleanup(a.ts.Close)
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(a.saida, prev))
	t.Cleanup(func() { log.SetOutput(prev) })
	return a
}

func (a *ambiente) req(t *testing.T, token, method, path string, body any) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if cru, ok := body.([]byte); ok {
		rd = bytes.NewReader(cru)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	r, _ := http.NewRequest(method, a.ts.URL+path, rd)
	r.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// chamarMCP roda a ferramenta pelo servidor MCP de verdade (o mesmo processo que o claude abre) e devolve o texto do resultado,
// que é o que entra na transcrição da conversa.
func (a *ambiente) chamarMCP(t *testing.T, token, role string, args map[string]any) string {
	t.Helper()
	m := &orchestrator.MCP{Cfg: orchestrator.Config{API: a.ts.URL, Token: token, Parent: a.sid, Role: role}, HTTP: a.ts.Client(), Poll: 20 * time.Millisecond}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "pedir_credencial", "arguments": args}})
	var out bytes.Buffer
	if err := m.Serve(context.Background(), bytes.NewReader(append(b, '\n')), &out); err != nil {
		t.Fatal(err)
	}
	var r struct {
		Result struct {
			Content []struct{ Text string } `json:"content"`
			IsError bool                    `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || len(r.Result.Content) == 0 {
		t.Fatalf("resposta do MCP: %s (%v)", out.String(), err)
	}
	return r.Result.Content[0].Text
}

func (a *ambiente) pendente(t *testing.T) api.QueueItem {
	t.Helper()
	for fim := time.Now().Add(3 * time.Second); time.Now().Before(fim); time.Sleep(10 * time.Millisecond) {
		its, _ := a.fila.List(context.Background(), nil)
		for _, it := range its {
			if it.Kind == api.QueueCredencial {
				return it
			}
		}
	}
	t.Fatal("o pedido de credencial não entrou na fila")
	return api.QueueItem{}
}

// Defeito nomeado: o segredo aparecendo em log, evento do hub, resposta HTTP ou no resultado da ferramenta (transcrição).
// Caminho completo: a EXECUTORA (token limitado) pede pelo MCP, o dono grava pelo app (token mestre), o agente recebe só caminho
// e nomes.
func TestFluxoCompletoNaoVazaOValor(t *testing.T) {
	a := novoAmbiente(t)
	tok := a.scopes.IssueFilha(a.sid)
	resultado := make(chan string, 1)
	go func() {
		resultado <- a.chamarMCP(t, tok, "filha", map[string]any{"servico": "loja", "variaveis": []string{"LOJA_TOKEN"}, "motivo": "emitir nota de teste", "timeout_s": 10})
	}()
	it := a.pendente(t)
	if it.Risk != api.RiscoAlto || !strings.Contains(it.Command, `"servico":"loja"`) || !strings.Contains(it.Command, "LOJA_TOKEN") {
		t.Fatalf("pedido na fila: %+v", it)
	}
	// o dono aprova pelo decide (botão errado): não pode, só gravando
	if code, _ := a.req(t, mestre, "POST", "/v1/queue/"+it.ID+"/decide", map[string]string{"decision": "aprovar"}); code != http.StatusBadRequest {
		t.Fatalf("aprovar pelo decide devolveu %d, quer 400", code)
	}
	code, body := a.req(t, mestre, "POST", "/v1/credenciais", map[string]any{"servico": "loja", "variaveis": map[string]string{"LOJA_TOKEN": segredo}, "pedido": it.ID})
	if code != http.StatusOK {
		t.Fatalf("gravar: %d %s", code, body)
	}
	var out api.SalvarCredencialResponse
	_ = json.Unmarshal(body, &out)
	caminho := filepath.Join(a.cofre.Dir, "loja.env")
	if !out.OK || out.Caminho != caminho || strings.Join(out.Variaveis, ",") != "LOJA_TOKEN" || out.PedidoStatus != api.QueueAprovado {
		t.Fatalf("resposta: %+v", out)
	}
	var txt string
	select {
	case txt = <-resultado:
	case <-time.After(5 * time.Second):
		t.Fatal("o MCP não devolveu")
	}
	if !strings.Contains(txt, caminho) || !strings.Contains(txt, "LOJA_TOKEN") {
		t.Errorf("resultado da ferramenta sem caminho ou nome: %q", txt)
	}
	if b, _ := os.ReadFile(caminho); string(b) != "LOJA_TOKEN="+segredo+"\n" {
		t.Errorf("arquivo: %q", b)
	}
	for nome, s := range map[string]string{"resultado da ferramenta (transcrição)": txt, "respostas HTTP e log": a.saida.String(), "eventos do hub": a.eventos.String()} {
		if strings.Contains(s, segredo) {
			t.Errorf("o valor vazou em %s", nome)
		}
	}
	if !strings.Contains(a.eventos.String(), "queue.decided") {
		t.Error("o pedido aprovado não gerou evento (o cartão não fecharia no app)")
	}
	idx, _ := os.ReadFile(filepath.Join(a.cofre.Dir, "INDEX.md"))
	if strings.Contains(string(idx), segredo) || !strings.Contains(string(idx), "- loja: LOJA_TOKEN") {
		t.Errorf("INDEX.md: %q", idx)
	}
}

// Defeito nomeado: clique repetido em Salvar gravava duas vezes (e a segunda sobrescrevia com outro valor) ou reabria o pedido.
func TestCliqueRepetidoNaoGravaDeNovo(t *testing.T) {
	a := novoAmbiente(t)
	it, _, err := a.fila.PedirCredencial(context.Background(), a.sid, api.CredencialPedido{Servico: "x", Variaveis: []string{"A"}, Motivo: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if code, b := a.req(t, mestre, "POST", "/v1/credenciais", map[string]any{"servico": "x", "variaveis": map[string]string{"A": "primeiro"}, "pedido": it.ID}); code != 200 {
		t.Fatalf("1º: %d %s", code, b)
	}
	code, b := a.req(t, mestre, "POST", "/v1/credenciais", map[string]any{"servico": "x", "variaveis": map[string]string{"A": segredo}, "pedido": it.ID})
	if code != http.StatusConflict {
		t.Fatalf("2º clique: %d %s, quer 409", code, b)
	}
	if strings.Contains(string(b), segredo) {
		t.Error("o erro devolveu o valor")
	}
	if got, _ := os.ReadFile(filepath.Join(a.cofre.Dir, "x.env")); string(got) != "A=primeiro\n" {
		t.Errorf("o 2º clique mexeu no arquivo: %q", got)
	}
	// repetir o pedido pelo MCP com os mesmos argumentos (pendente) não duplica
	p := api.CredencialPedido{Servico: "y", Variaveis: []string{"B", "A"}, Motivo: "m"}
	i1, c1, _ := a.fila.PedirCredencial(context.Background(), a.sid, p)
	p.Variaveis = []string{"A", "B"}
	i2, c2, _ := a.fila.PedirCredencial(context.Background(), a.sid, p)
	if !c1 || c2 || i1.ID != i2.ID {
		t.Errorf("pedido repetido duplicou: %v %v %s %s", c1, c2, i1.ID, i2.ID)
	}
}

// Defeito nomeado: agente (token de escopo) gravando credencial sozinho, ou pedindo em nome de outra sessão; dono gravando
// variáveis diferentes das pedidas dizendo ao agente que as pedidas existem.
func TestPermissoesEValidacaoDaRota(t *testing.T) {
	a := novoAmbiente(t)
	tok := a.scopes.Issue(a.sid)
	if code, _ := a.req(t, tok, "POST", "/v1/credenciais", map[string]any{"servico": "x", "variaveis": map[string]string{"A": segredo}}); code != http.StatusForbidden {
		t.Errorf("token de escopo gravou credencial: %d", code)
	}
	if code, _ := a.req(t, tok, "POST", "/v1/sessions/outra/credencial", map[string]any{"servico": "x", "variaveis": []string{"A"}, "motivo": "m"}); code != http.StatusForbidden {
		t.Errorf("pediu em nome de outra sessão: %d", code)
	}
	if code, _ := a.req(t, tok, "POST", "/v1/sessions/"+a.sid+"/credencial", map[string]any{"servico": "../etc", "variaveis": []string{"A"}, "motivo": "m"}); code != http.StatusBadRequest {
		t.Errorf("serviço com .. aceito no pedido: %d", code)
	}
	if code, _ := a.req(t, tok, "POST", "/v1/sessions/"+a.sid+"/credencial", map[string]any{"servico": "x", "variaveis": []string{"a=b"}, "motivo": "m"}); code != http.StatusBadRequest {
		t.Errorf("variável inválida aceita no pedido: %d", code)
	}
	if _, err := os.Stat(a.cofre.Dir); !os.IsNotExist(err) {
		t.Error("algo foi gravado por pedido recusado")
	}
	it, _, _ := a.fila.PedirCredencial(context.Background(), a.sid, api.CredencialPedido{Servico: "x", Variaveis: []string{"A"}, Motivo: "m"})
	if code, _ := a.req(t, mestre, "POST", "/v1/credenciais", map[string]any{"servico": "x", "variaveis": map[string]string{"OUTRA": "1"}, "pedido": it.ID}); code != http.StatusBadRequest {
		t.Errorf("variável diferente da pedida aceita: %d", code)
	}
	if code, b := a.req(t, mestre, "POST", "/v1/credenciais", map[string]any{"servico": "x", "variaveis": map[string]string{"A": segredo + "\nB=1"}, "pedido": it.ID}); code != http.StatusBadRequest || strings.Contains(string(b), segredo) {
		t.Errorf("quebra de linha: %d %s", code, b)
	}
	if code, b := a.req(t, mestre, "POST", "/v1/credenciais", []byte(`{"servico":"x","variaveis":{"A":"`+segredo+`"},"extra":1}`)); code != http.StatusBadRequest || strings.Contains(string(b), segredo) {
		t.Errorf("JSON inválido: %d %s", code, b)
	}
	if strings.Contains(a.saida.String(), segredo) || strings.Contains(a.eventos.String(), segredo) {
		t.Error("o valor vazou numa recusa")
	}
}

// Defeito nomeado: o MCP dizendo ao agente que a credencial existe quando o dono recusou (ou o pedido venceu).
func TestMCPRecusadoEExpirado(t *testing.T) {
	a := novoAmbiente(t)
	tok := a.scopes.Issue(a.sid)
	resultado := make(chan string, 1)
	go func() {
		resultado <- a.chamarMCP(t, tok, "auto", map[string]any{"servico": "z", "variaveis": []string{"Z_KEY"}, "motivo": "teste", "timeout_s": 10})
	}()
	it := a.pendente(t)
	if code, _ := a.req(t, mestre, "POST", "/v1/queue/"+it.ID+"/decide", map[string]string{"decision": "negar"}); code != http.StatusOK {
		t.Fatalf("recusar: %d", code)
	}
	if txt := <-resultado; !strings.Contains(txt, "RECUSOU") || strings.Contains(txt, "salvou") {
		t.Errorf("recusado: %q", txt)
	}
	// sem resposta no prazo da ferramenta: não é erro, diz que o cartão continua aberto
	txt := a.chamarMCP(t, tok, "auto", map[string]any{"servico": "w", "variaveis": []string{"W"}, "motivo": "teste", "timeout_s": 1})
	if !strings.Contains(txt, "Ainda sem resposta") {
		t.Errorf("sem resposta: %q", txt)
	}
}
