package funcionario

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func (c *cliente) decidir(id, decisao string) (int, []byte) {
	c.t.Helper()
	return c.req("POST", "/v1/funcionarios/aprovacoes/"+id+"/decidir", map[string]any{"decisao": decisao})
}

func TestHTTPInboxListaOPedidoPendenteComOContratoCompleto(t *testing.T) {
	c := novoCliente(t)
	c.amb.claudeContador(t)
	f := c.amb.apertado(t)
	_, ap := c.amb.pedirAprovacao(t, f, "k1")

	st, b := c.req("GET", "/v1/funcionarios/inbox", nil)
	if st != 200 {
		t.Fatalf("inbox = %d %s", st, b)
	}
	var in api.FuncionarioInbox
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatal(err)
	}
	if in.Pendentes != 1 || len(in.Itens) == 0 || in.Itens[0].Tipo != api.FuncInboxAprovacao || in.Itens[0].Aprovacao == nil {
		t.Fatalf("inbox = %+v, quer 1 pendente com o pedido primeiro", in)
	}
	got := in.Itens[0].Aprovacao
	if got.ID != ap.ID || got.Tipo != api.FuncAprovTetoExecucao || got.Estado != api.FuncAprovPendente || got.FuncionarioNome != f.Nome || got.ExecucaoID == "" {
		t.Errorf("pedido na inbox = %+v, quer o pedido %s estimativa_teto pendente com nome e execução", got, ap.ID)
	}
	// Sem nada pendente a lista é [] (nunca null).
	c2 := novoCliente(t)
	_, b2 := c2.req("GET", "/v1/funcionarios/inbox", nil)
	if string(b2) != "{\"itens\":[],\"pendentes\":0}\n" {
		t.Errorf("inbox vazia = %q", b2)
	}
}

func TestHTTPDecidirAprovarLiberaUmaVezERepetirEIdempotente(t *testing.T) {
	c := novoCliente(t)
	chamadas, _ := c.amb.claudeContador(t)
	f := c.amb.apertado(t)
	_, ap := c.amb.pedirAprovacao(t, f, "k1")

	st, b := c.decidir(ap.ID, api.FuncDecAprovar)
	if st != 200 {
		t.Fatalf("aprovar = %d %s", st, b)
	}
	var d api.FuncionarioDecisao
	_ = json.Unmarshal(b, &d)
	if d.Repetido || d.Aprovacao.Estado != api.FuncAprovAprovado || d.Execucao == nil || d.Execucao.Estado != api.FuncExecRodando {
		t.Fatalf("decisão = %+v, quer aprovado com a execução rodando e não repetido", d)
	}
	st, b = c.decidir(ap.ID, api.FuncDecAprovar)
	var d2 api.FuncionarioDecisao
	_ = json.Unmarshal(b, &d2)
	if st != 200 || !d2.Repetido || d2.Aprovacao.Estado != api.FuncAprovAprovado {
		t.Fatalf("repetir = %d %s, quer 200 repetido", st, b)
	}
	c.amb.s.Aguardar()
	if chamadas() != 1 {
		t.Errorf("claude chamado %d vezes, quer exatamente 1 (aprovar duas vezes libera uma execução)", chamadas())
	}
}

func TestHTTPDecidirErros(t *testing.T) {
	c := novoCliente(t)
	c.amb.claudeContador(t)
	f := c.amb.apertado(t)
	_, ap := c.amb.pedirAprovacao(t, f, "k1")

	if st, b := c.decidir("nao-existe", api.FuncDecAprovar); st != 404 {
		t.Errorf("pedido inexistente = %d %s, quer 404", st, b)
	}
	if st, b := c.req("POST", "/v1/funcionarios/aprovacoes/"+ap.ID+"/decidir", map[string]any{"decisao": "aprovar", "extra": 1}); st != 400 {
		t.Errorf("campo desconhecido = %d %s, quer 400", st, b)
	}
	if st, b := c.decidir(ap.ID, "talvez"); st != 422 {
		t.Errorf("decisão inválida = %d %s, quer 422", st, b)
	}
	if st, b := c.decidir(ap.ID, api.FuncDecRecusar); st != 200 {
		t.Fatalf("recusar = %d %s", st, b)
	}
	st, b := c.decidir(ap.ID, api.FuncDecAprovar)
	if cod, _ := codigo(b); st != 409 || cod != api.FuncErrJaDecidido {
		t.Errorf("aprovar depois de recusar = %d %s, quer 409 ja_decidido", st, b)
	}

	// Pedido vencido: 410 expirado.
	_, ap2 := c.amb.pedirAprovacao(t, f, "k2")
	c.amb.rel.ir(parseT(ap2.ExpiraEm).Add(time.Minute).Format(time.RFC3339))
	st, b = c.decidir(ap2.ID, api.FuncDecAprovar)
	if cod, _ := codigo(b); st != 410 || cod != api.FuncErrExpirado {
		t.Errorf("pedido vencido = %d %s, quer 410 expirado", st, b)
	}
}
