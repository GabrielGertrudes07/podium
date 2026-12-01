package funcionario

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

type cliente struct {
	t   *testing.T
	ts  *httptest.Server
	amb *ambiente
}

func novoCliente(t *testing.T) *cliente {
	t.Helper()
	a := novoAmbiente(t)
	mux := http.NewServeMux()
	RegisterRoutes(mux, a.s) // também prova que os padrões do mux não conflitam (conflito = panic aqui)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return &cliente{t: t, ts: ts, amb: a}
}

func (c *cliente) req(method, path string, body any, hdr ...string) (int, []byte) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	r, _ := http.NewRequest(method, c.ts.URL+path, rd)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (c *cliente) criar(nome, comando string) api.Funcionario {
	c.t.Helper()
	st, b := c.req("POST", "/v1/funcionarios", map[string]any{"nome": nome, "tipo": "script", "comando_coleta": comando, "pasta": c.t.TempDir(), "prazo_s": 30})
	if st != 201 {
		c.t.Fatalf("criar: %d %s", st, b)
	}
	var f api.Funcionario
	_ = json.Unmarshal(b, &f)
	return f
}

func codigo(b []byte) (string, string) {
	var e api.FuncionarioErro
	_ = json.Unmarshal(b, &e)
	return e.Codigo, e.Desde
}

func TestHTTPCriarListarEditarExecutarHistorico(t *testing.T) {
	c := novoCliente(t)
	f := c.criar("Coletor", "echo oi")
	if f.Estado != "rascunho" || f.Versao != 1 {
		t.Fatalf("criado = %+v, quer rascunho v1", f)
	}
	st, b := c.req("GET", "/v1/funcionarios", nil)
	var l api.FuncionarioLista
	_ = json.Unmarshal(b, &l)
	if st != 200 || len(l.Funcionarios) != 1 || l.Funcionarios[0].ID != f.ID {
		t.Fatalf("lista: %d %s", st, b)
	}
	st, b = c.req("PATCH", "/v1/funcionarios/"+f.ID, map[string]any{"papel": "coleta diária"})
	var ed api.Funcionario
	_ = json.Unmarshal(b, &ed)
	if st != 200 || ed.Versao != 2 || ed.Papel != "coleta diária" || ed.Nome != "Coletor" {
		t.Fatalf("editar: %d %s, quer versão 2 sem perder o nome", st, b)
	}
	if st, b = c.req("POST", "/v1/funcionarios/"+f.ID+"/estado", map[string]string{"estado": "ativo"}); st != 200 {
		t.Fatalf("ativar: %d %s", st, b)
	}

	// a mesma Idempotency-Key duas vezes = uma execução só
	var ids []string
	for i := 0; i < 2; i++ {
		st, b = c.req("POST", "/v1/funcionarios/"+f.ID+"/executar", nil, "Idempotency-Key", "chave-1")
		var e api.FuncionarioExecucao
		_ = json.Unmarshal(b, &e)
		if st != 202 || e.ID == "" {
			t.Fatalf("executar #%d: %d %s", i, st, b)
		}
		ids = append(ids, e.ID)
	}
	c.amb.s.Aguardar()
	if ids[0] != ids[1] {
		t.Errorf("a mesma chave gerou duas execuções: %v", ids)
	}
	if n := len(c.amb.execs(t, f.ID)); n != 1 {
		t.Errorf("histórico com %d execuções, quer 1", n)
	}
	// mais duas com chaves novas → 3 no total; página de 2 + resto
	for _, k := range []string{"chave-2", "chave-3"} {
		if st, b = c.req("POST", "/v1/funcionarios/"+f.ID+"/executar", nil, "Idempotency-Key", k); st != 202 {
			t.Fatalf("executar %s: %d %s", k, st, b)
		}
		c.amb.s.Aguardar()
	}
	var p1, p2 api.FuncionarioExecucoes
	st, b = c.req("GET", "/v1/funcionarios/"+f.ID+"/execucoes?limite=2", nil)
	_ = json.Unmarshal(b, &p1)
	if st != 200 || len(p1.Execucoes) != 2 || p1.ProximoAntes != p1.Execucoes[1].ID {
		t.Fatalf("página 1: %d %s", st, b)
	}
	st, b = c.req("GET", "/v1/funcionarios/"+f.ID+"/execucoes?limite=2&antes="+p1.ProximoAntes, nil)
	_ = json.Unmarshal(b, &p2)
	if st != 200 || len(p2.Execucoes) != 1 || p2.ProximoAntes != "" || p2.Execucoes[0].ID != ids[0] {
		t.Fatalf("página 2: %d %s, quer só a execução mais antiga e sem próxima", st, b)
	}
	// detalhe traz o texto da entrega
	st, b = c.req("GET", "/v1/funcionarios/execucoes/"+ids[0], nil)
	var det api.FuncionarioExecucao
	_ = json.Unmarshal(b, &det)
	if st != 200 || det.Estado != "entregue" || !strings.Contains(det.Entrega, "oi") {
		t.Errorf("detalhe: %d %s, quer entregue com o texto 'oi'", st, b)
	}
	// o limite máximo é 100 (pedir mais não dá erro nem passa disso)
	if st, _ = c.req("GET", "/v1/funcionarios/"+f.ID+"/execucoes?limite=5000", nil); st != 200 {
		t.Errorf("limite 5000: %d, quer 200 (limitado a 100)", st)
	}
	if st, _ = c.req("GET", "/v1/funcionarios/nao-existe", nil); st != 404 {
		t.Errorf("GET inexistente: %d, quer 404", st)
	}
}

func TestHTTPSobreposicaoDevolve409ComDesde(t *testing.T) {
	c := novoCliente(t)
	f := c.criar("Lento", "sleep 2")
	c.req("POST", "/v1/funcionarios/"+f.ID+"/estado", map[string]string{"estado": "ativo"})
	if st, b := c.req("POST", "/v1/funcionarios/"+f.ID+"/executar", nil, "Idempotency-Key", "a"); st != 202 {
		t.Fatalf("1ª execução: %d %s", st, b)
	}
	st, b := c.req("POST", "/v1/funcionarios/"+f.ID+"/executar", nil, "Idempotency-Key", "b")
	cod, desde := codigo(b)
	if st != 409 || cod != "rodando" || desde != "2026-12-07T10:00:00Z" {
		t.Errorf("sobreposição: %d %s, quer 409 rodando desde 2026-12-07T10:00:00Z", st, b)
	}
	c.amb.s.Aguardar()
}

func TestHTTPLeitorEInstrucoesGrandes(t *testing.T) {
	c := novoCliente(t)
	f := c.criar("Script", "true")
	// leitor existe desde o plano 72: web+local é 422 "invalido"; perfil web válido cria e devolve perfil_leitura; o tipo não muda por PATCH
	st, b := c.req("POST", "/v1/funcionarios", map[string]any{"nome": "Misto", "tipo": "leitor", "perfil_leitura": "web+local", "pastas_leitura": []string{"/tmp"}, "modelo": modeloHaiku, "teto_execucao_usd": 0.25})
	if cod, _ := codigo(b); st != 422 || cod != "invalido" || !strings.Contains(string(b), "exfiltração") {
		t.Errorf("POST leitor web+local: %d %s, quer 422 invalido explicando a exfiltração", st, b)
	}
	st, b = c.req("POST", "/v1/funcionarios", map[string]any{"nome": "Leitor web", "tipo": "leitor", "perfil_leitura": "web", "modelo": modeloHaiku, "teto_execucao_usd": 0.25})
	if st != 201 || !strings.Contains(string(b), `"perfil_leitura":"web"`) {
		t.Errorf("POST leitor web: %d %s, quer 201 com perfil_leitura", st, b)
	}
	st, b = c.req("PATCH", "/v1/funcionarios/"+f.ID, map[string]any{"tipo": "leitor"})
	if st != 422 {
		t.Errorf("PATCH tipo leitor: %d %s, quer 422 (o tipo não muda)", st, b)
	}
	grande := strings.Repeat("a", 8<<10+1)
	st, b = c.req("POST", "/v1/funcionarios", map[string]any{"nome": "Grande", "tipo": "script", "comando_coleta": "true", "pasta": "/tmp", "instrucoes": grande})
	if cod, _ := codigo(b); st != 422 || cod != "instrucoes_grandes" {
		t.Errorf("instruções de 8 KB+1: %d %s, quer 422 instrucoes_grandes", st, b)
	}
	if st, b = c.req("PATCH", "/v1/funcionarios/"+f.ID, map[string]any{"instrucoes": grande}); st != 422 {
		t.Errorf("PATCH instruções grandes: %d %s, quer 422", st, b)
	}
	ok := strings.Repeat("a", 8<<10)
	if st, b = c.req("PATCH", "/v1/funcionarios/"+f.ID, map[string]any{"instrucoes": ok}); st != 200 {
		t.Errorf("instruções de exatamente 8 KB: %d %s, quer 200", st, b)
	}
	if st, b = c.req("POST", "/v1/funcionarios", map[string]any{"nome": "Sem comando", "tipo": "script"}); st != 422 {
		t.Errorf("script sem comando: %d %s, quer 422", st, b)
	}
	if st, _ = c.req("POST", "/v1/funcionarios", map[string]any{"nome": "X", "campo_que_nao_existe": 1}); st != 400 {
		t.Errorf("campo desconhecido: %d, quer 400", st)
	}
}

func TestHTTPConversaEh501(t *testing.T) {
	c := novoCliente(t)
	f := c.criar("Conversa", "echo x")
	c.req("POST", "/v1/funcionarios/"+f.ID+"/estado", map[string]string{"estado": "ativo"})
	e := c.amb.rodar(t, f.ID, "k")
	st, b := c.req("POST", "/v1/funcionarios/execucoes/"+e.ID+"/conversa", nil)
	if cod, _ := codigo(b); st != 501 || cod != "indisponivel" {
		t.Errorf("conversa: %d %s, quer 501 indisponivel", st, b)
	}
	if st, _ = c.req("POST", "/v1/funcionarios/execucoes/nao-existe/conversa", nil); st != 404 {
		t.Errorf("conversa de execução inexistente: %d, quer 404", st)
	}
}

func TestHTTPEstadoMemoriaNaoApagaOCaderno(t *testing.T) {
	c := novoCliente(t)
	f := c.criar("Memória", "true")
	ctx := context.Background()
	if err := c.amb.s.AnotarCaderno(ctx, f.ID, "dono", "", "lembrar do fornecedor X"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.amb.s.o.DB.Exec(`INSERT INTO funcionario_estado(funcionario_id, cursor, notas, atualizado_em) VALUES (?,?,?,?)
		ON CONFLICT(funcionario_id) DO UPDATE SET cursor = excluded.cursor`, f.ID, "pagina=7", "", "2026-12-07T10:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if st, b := c.req("PUT", "/v1/funcionarios/"+f.ID+"/notas", map[string]string{"notas": "só às segundas"}); st != 204 {
		t.Fatalf("notas: %d %s", st, b)
	}
	if st, b := c.req("DELETE", "/v1/funcionarios/"+f.ID+"/estado-memoria", nil); st != 204 {
		t.Fatalf("esquecer: %d %s", st, b)
	}
	st, b := c.req("GET", "/v1/funcionarios/"+f.ID+"/caderno", nil)
	var cd api.FuncionarioCaderno
	_ = json.Unmarshal(b, &cd)
	if st != 200 || len(cd.Itens) != 1 || cd.Itens[0].Texto != "lembrar do fornecedor X" {
		t.Errorf("o caderno sumiu com o DELETE: %d %s", st, b)
	}
	if cd.Cursor != "" || cd.Notas != "só às segundas" {
		t.Errorf("cursor=%q notas=%q, quer cursor vazio e notas preservadas", cd.Cursor, cd.Notas)
	}
	if st, _ = c.req("PUT", "/v1/funcionarios/"+f.ID+"/notas", map[string]string{"notas": strings.Repeat("n", 2049)}); st != 422 {
		t.Errorf("notas > 2 KB: %d, quer 422", st)
	}
}

func TestHTTPResumoETetoGlobal(t *testing.T) {
	c := novoCliente(t)
	if st, b := c.req("PUT", "/v1/funcionarios/teto-global", map[string]float64{"teto_global_mes_usd": 25.5}); st != 200 {
		t.Fatalf("teto: %d %s", st, b)
	}
	st, b := c.req("GET", "/v1/funcionarios/resumo", nil)
	var r api.FuncionariosResumo
	_ = json.Unmarshal(b, &r)
	if st != 200 || r.TetoGlobalMesUSD != 25.5 || r.Atrasados != 0 || r.Rodando != 0 {
		t.Errorf("resumo: %d %s", st, b)
	}
	if st, _ = c.req("PUT", "/v1/funcionarios/teto-global", map[string]float64{"teto_global_mes_usd": -1}); st != 422 {
		t.Errorf("teto negativo: %d, quer 422", st)
	}
	// atrasado = ativo cuja próxima execução venceu há mais de 2 min
	f := c.criar("Atrasado", "true")
	if _, err := c.amb.s.Editar(context.Background(), f.ID, Edicao{AgendaCron: ptr("0 8 * * *")}); err != nil {
		t.Fatal(err)
	}
	c.req("POST", "/v1/funcionarios/"+f.ID+"/estado", map[string]string{"estado": "ativo"})
	c.amb.rel.ir("2026-12-08T12:00:00Z") // passou das 8h de São Paulo (11h UTC) sem o ticker rodar
	_, b = c.req("GET", "/v1/funcionarios/resumo", nil)
	_ = json.Unmarshal(b, &r)
	if r.Atrasados != 1 {
		t.Errorf("resumo com agenda vencida: %s, quer atrasados=1", b)
	}
}

// Os eventos do núcleo viram os cinco eventos WS do contrato (plano 65, item 3).
func TestPublicarTraduzEventos(t *testing.T) {
	var mu sync.Mutex
	var got []string
	pub := Publicar(func(tipo string, data any) {
		mu.Lock()
		defer mu.Unlock()
		d := data.(api.FuncionarioEvento)
		got = append(got, tipo+":"+d.Estado)
	})
	for _, e := range []Evento{
		{Tipo: "funcionario.criado", FuncionarioID: "f", Estado: EstadoRascunho},
		{Tipo: "funcionario.estado", FuncionarioID: "f", Estado: EstadoPausado},
		{Tipo: "funcionario.execucao", FuncionarioID: "f", ExecucaoID: "e", Estado: ExecRodando},
		{Tipo: "funcionario.execucao", FuncionarioID: "f", ExecucaoID: "e", Estado: ExecEntregue},
		{Tipo: "funcionario.execucao", FuncionarioID: "f", ExecucaoID: "e", Estado: ExecFalhouDef},
		{Tipo: "funcionario.execucao", FuncionarioID: "f", ExecucaoID: "e", Estado: ExecPuladaSobrepos},
		{Tipo: "funcionario.execucao", FuncionarioID: "f", ExecucaoID: "e", Estado: ExecPerdida},
	} {
		pub(e)
	}
	quer := "funcionario.alterado:rascunho,funcionario.alterado:pausado,funcionario.pausado:pausado,funcionario.execucao_iniciada:rodando," +
		"funcionario.execucao_terminada:entregue,funcionario.execucao_terminada:falhou_definitiva,funcionario.nao_rodou:pulada_sobreposicao,funcionario.nao_rodou:perdida"
	if strings.Join(got, ",") != quer {
		t.Errorf("eventos = %v\nquer      %s", got, quer)
	}
}
