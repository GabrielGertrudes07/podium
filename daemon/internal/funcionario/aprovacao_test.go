package funcionario

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/push"
)

// Plano 142: aprovação humana. Casos de uso: (1) a estimativa passa do teto por execução e o dono libera uma vez; (2) agente pausado por
// teto pede para ser retomado. Cada teste abaixo pega um defeito nomeado na máquina de estados, na idempotência, na expiração ou no reinício.

// claudeContador instala um claude falso que conta quantas vezes foi chamado (uma linha por chamada) e guarda os argumentos da última.
func (a *ambiente) claudeContador(t *testing.T) (chamadas func() int, args string) {
	t.Helper()
	dir := t.TempDir()
	contador, argsPath := filepath.Join(dir, "chamadas.txt"), filepath.Join(dir, "args.txt")
	saida, _ := json.Marshal(okJSON("ok"+blocoOK, 0.001))
	script := "#!/bin/sh\ncat > /dev/null\necho x >> '" + contador + "'\nprintf '%s\\n' \"$@\" > '" + argsPath + "'\ncat <<'EOF_FALSO'\n" + string(saida) + "\nEOF_FALSO\n"
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	a.s.o.ClaudeBin = func() (string, error) { return bin, nil }
	return func() int {
		b, err := os.ReadFile(contador)
		if err != nil {
			return 0
		}
		return strings.Count(string(b), "x")
	}, argsPath
}

// apertado cria um analista cujo teto por execução (US$ 0,0005) é menor que qualquer estimativa: toda execução pede aprovação.
func (a *ambiente) apertado(t *testing.T) Funcionario {
	t.Helper()
	return a.novoAnalista(t, "Apertado", func(n *Novo) { n.TetoExecucaoUSD = 0.0005 })
}

// pedirAprovacao roda o funcionário e devolve a execução que ficou aguardando e o pedido dela.
func (a *ambiente) pedirAprovacao(t *testing.T, f Funcionario, chave string) (Execucao, Aprovacao) {
	t.Helper()
	e := a.rodar(t, f.ID, chave)
	if e.Estado != ExecAguardando {
		t.Fatalf("execução = %s %q, quer %s", e.Estado, e.Motivo, ExecAguardando)
	}
	in, err := a.s.Inbox(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range in.Itens {
		if it.Aprovacao != nil && it.Aprovacao.ExecucaoID == e.ID {
			return e, *it.Aprovacao
		}
	}
	t.Fatalf("a inbox não tem o pedido da execução %s: %+v", e.ID, in)
	return e, Aprovacao{}
}

func TestEstimativaAcimaDoTetoFicaAguardandoSemCustoNemChamarOClaude(t *testing.T) {
	a := novoAmbiente(t)
	chamadas, _ := a.claudeContador(t)
	f := a.apertado(t)
	e, ap := a.pedirAprovacao(t, f, "k1")
	if e.CustoUSD != 0 || e.TerminouEm != "" || e.TokensIn != 0 {
		t.Errorf("aguardando aprovação gastou ou terminou: custo %v terminou_em %q tokens %d", e.CustoUSD, e.TerminouEm, e.TokensIn)
	}
	if chamadas() != 0 {
		t.Error("o claude foi chamado antes da aprovação")
	}
	if g, _ := a.s.gasto(context.Background(), f.ID, a.s.inicioMes()); g != 0 {
		t.Errorf("gasto do mês = %v, quer 0: o pedido não consome custo", g)
	}
	if ap.Tipo != AprovTetoExecucao || ap.Estado != AprovPendente || ap.FuncionarioID != f.ID || ap.EstimativaUSD <= ap.TetoUSD || ap.TetoUSD != 0.0005 {
		t.Errorf("pedido = %+v, quer estimativa_teto pendente com estimativa > teto 0,0005", ap)
	}
	if want := a.rel.agora().Add(24 * time.Hour); parseT(ap.ExpiraEm) != want {
		t.Errorf("expira_em = %s, quer %s (prazo padrão 24 h)", ap.ExpiraEm, fmtT(want))
	}
	if g, _ := a.s.Obter(context.Background(), f.ID); g.Estado != EstadoAtivo || g.FalhasSeguidas != 0 {
		t.Errorf("funcionário = %s falhas %d: pedir aprovação não pausa nem conta falha", g.Estado, g.FalhasSeguidas)
	}
}

func TestAguardandoNaoSobrepoeAProximaExecucao(t *testing.T) {
	a := novoAmbiente(t)
	chamadas, _ := a.claudeContador(t)
	f := a.apertado(t)
	a.pedirAprovacao(t, f, "k1")
	if n := a.s.Rodando(); n != 0 {
		t.Fatalf("rodando = %d com um pedido aguardando, quer 0", n)
	}
	// O dono sobe o teto e a próxima execução roda normalmente, mesmo com o pedido antigo pendente.
	teto := 0.25
	if _, err := a.s.Editar(context.Background(), f.ID, Edicao{TetoExecucaoUSD: &teto}); err != nil {
		t.Fatal(err)
	}
	e := a.rodar(t, f.ID, "k2")
	if e.Estado != ExecEntregue || chamadas() != 1 {
		t.Fatalf("2ª execução = %s %q (claude %d vezes), quer entregue sem sobreposição", e.Estado, e.Motivo, chamadas())
	}
}

func TestSegundaEstimativaAltaComPedidoPendenteNaoAbreOutroPedido(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeContador(t)
	f := a.apertado(t)
	a.pedirAprovacao(t, f, "k1")
	e := a.rodar(t, f.ID, "k2")
	if e.Estado != ExecTetoEstourado || !strings.Contains(e.Motivo, "pedido") {
		t.Fatalf("2ª execução = %s %q, quer teto_estourado citando o pedido pendente", e.Estado, e.Motivo)
	}
	in, _ := a.s.Inbox(context.Background())
	if in.Pendentes != 1 {
		t.Errorf("pendentes = %d, quer 1 (um pedido por funcionário e tipo)", in.Pendentes)
	}
}

func TestAprovarLiberaSoUmaVezEExecutaComOTetoLiberado(t *testing.T) {
	a := novoAmbiente(t)
	chamadas, args := a.claudeContador(t)
	f := a.apertado(t)
	e, ap := a.pedirAprovacao(t, f, "k1")
	d, err := a.s.Decidir(context.Background(), ap.ID, DecAprovar)
	if err != nil {
		t.Fatal(err)
	}
	if d.Repetido || d.Aprovacao.Estado != AprovAprovado || d.Execucao == nil || d.Execucao.ID != e.ID || d.Execucao.Estado != ExecRodando {
		t.Fatalf("decisão = %+v, quer aprovada, nova, com a MESMA execução rodando", d)
	}
	a.s.Aguardar()
	got, _, _ := a.s.Execucao(context.Background(), e.ID)
	if got.Estado != ExecEntregue || got.CustoUSD != 0.001 || chamadas() != 1 {
		t.Fatalf("execução = %s %q custo %v (claude %d vezes), quer entregue pelo custo real", got.Estado, got.Motivo, got.CustoUSD, chamadas())
	}
	if !strings.Contains(lerArq(t, args), "--max-budget-usd") || strings.Contains(lerArq(t, args), "\n0.0005\n") {
		t.Errorf("o claude rodou com o teto antigo, não com o liberado:\n%s", lerArq(t, args))
	}
	if g, _ := a.s.Obter(context.Background(), f.ID); g.TetoExecucaoUSD != 0.0005 {
		t.Errorf("teto do funcionário = %v: liberar é uma vez só, o teto configurado não muda", g.TetoExecucaoUSD)
	}
	// Na próxima, o teto volta a valer: novo pedido.
	if e2 := a.rodar(t, f.ID, "k2"); e2.Estado != ExecAguardando {
		t.Errorf("execução seguinte = %s, quer aguardando de novo (liberação de uma vez)", e2.Estado)
	}
}

func TestDuasDecisoesSimultaneasGeramUmaExecucaoSo(t *testing.T) {
	a := novoAmbiente(t)
	chamadas, _ := a.claudeContador(t)
	f := a.apertado(t)
	_, ap := a.pedirAprovacao(t, f, "k1")
	const n = 8
	var wg sync.WaitGroup
	res := make([]Decisao, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res[i], errs[i] = a.s.Decidir(context.Background(), ap.ID, DecAprovar)
		}(i)
	}
	wg.Wait()
	a.s.Aguardar()
	novas := 0
	for i := range res {
		if errs[i] != nil {
			t.Fatalf("decisão %d: %v (a segunda aprovação é idempotente, não erro)", i, errs[i])
		}
		if !res[i].Repetido {
			novas++
		}
		if res[i].Aprovacao.Estado != AprovAprovado {
			t.Errorf("decisão %d devolveu pedido %s", i, res[i].Aprovacao.Estado)
		}
	}
	if novas != 1 {
		t.Errorf("%d decisões efetivas, quer exatamente 1", novas)
	}
	if chamadas() != 1 {
		t.Errorf("claude chamado %d vezes, quer 1", chamadas())
	}
	if l := a.execs(t, f.ID); len(l) != 1 || l[0].Estado != ExecEntregue {
		t.Errorf("execuções = %+v, quer uma só, entregue", l)
	}
}

func TestDecisaoOpostaDepoisDeDecididoEhConflito(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeContador(t)
	f := a.apertado(t)
	_, ap := a.pedirAprovacao(t, f, "k1")
	if _, err := a.s.Decidir(context.Background(), ap.ID, DecRecusar); err != nil {
		t.Fatal(err)
	}
	var jd *JaDecididoError
	if _, err := a.s.Decidir(context.Background(), ap.ID, DecAprovar); !errors.As(err, &jd) || jd.Estado != AprovRecusado {
		t.Fatalf("aprovar depois de recusar = %v, quer JaDecididoError(recusado)", err)
	}
	if d, err := a.s.Decidir(context.Background(), ap.ID, DecRecusar); err != nil || !d.Repetido {
		t.Errorf("recusar de novo = %+v %v, quer repetido sem erro", d, err)
	}
}

func TestRecusarCancelaAExecucaoSemRodarNemCobrar(t *testing.T) {
	a := novoAmbiente(t)
	chamadas, _ := a.claudeContador(t)
	f := a.apertado(t)
	e, ap := a.pedirAprovacao(t, f, "k1")
	d, err := a.s.Decidir(context.Background(), ap.ID, DecRecusar)
	if err != nil || d.Aprovacao.Estado != AprovRecusado {
		t.Fatalf("recusar = %+v %v", d, err)
	}
	a.s.Aguardar()
	got, _, _ := a.s.Execucao(context.Background(), e.ID)
	if got.Estado != ExecCancelada || got.CustoUSD != 0 || got.TerminouEm == "" || chamadas() != 0 {
		t.Errorf("execução = %s custo %v terminou %q (claude %d), quer cancelada sem custo e sem chamar o claude", got.Estado, got.CustoUSD, got.TerminouEm, chamadas())
	}
	if in, _ := a.s.Inbox(context.Background()); in.Pendentes != 0 {
		t.Errorf("pendentes = %d depois de recusar", in.Pendentes)
	}
}

func TestDecisaoDepoisDeExpirarEhRecusadaComErroClaro(t *testing.T) {
	a := novoAmbiente(t)
	chamadas, _ := a.claudeContador(t)
	f := a.apertado(t)
	e, ap := a.pedirAprovacao(t, f, "k1")
	a.rel.ir("2026-12-08T10:00:01Z") // 24 h e 1 s depois
	if _, err := a.s.Decidir(context.Background(), ap.ID, DecAprovar); !errors.Is(err, ErrPedidoExpirado) {
		t.Fatalf("aprovar depois de expirar = %v, quer ErrPedidoExpirado", err)
	}
	if _, err := a.s.Decidir(context.Background(), ap.ID, DecRecusar); !errors.Is(err, ErrPedidoExpirado) {
		t.Errorf("recusar depois de expirar = %v, quer ErrPedidoExpirado também", err)
	}
	got, _, _ := a.s.Execucao(context.Background(), e.ID)
	if got.Estado != ExecCancelada || !strings.Contains(got.Motivo, "expir") || chamadas() != 0 {
		t.Errorf("execução = %s %q (claude %d), quer cancelada por expiração sem rodar", got.Estado, got.Motivo, chamadas())
	}
	if in, _ := a.s.Inbox(context.Background()); in.Pendentes != 0 {
		t.Errorf("pendentes = %d, o expirado não é mais pendente", in.Pendentes)
	}
}

func TestExpirarAprovacoesMarcaOsVencidosEPoupaOsDentroDoPrazo(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeContador(t)
	f1 := a.apertado(t)
	_, ap1 := a.pedirAprovacao(t, f1, "k1")
	a.rel.ir("2026-12-07T20:00:00Z")
	f2 := a.novoAnalista(t, "Outro", func(n *Novo) { n.TetoExecucaoUSD = 0.0005 })
	_, ap2 := a.pedirAprovacao(t, f2, "k1")
	a.rel.ir("2026-12-08T11:00:00Z") // o 1º venceu às 10:00; o 2º vence às 20:00
	n, err := a.s.ExpirarAprovacoes(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("expiradas = %d %v, quer 1", n, err)
	}
	in, _ := a.s.Inbox(context.Background())
	if in.Pendentes != 1 {
		t.Errorf("pendentes = %d, quer 1", in.Pendentes)
	}
	if got := a.estadoPedido(t, ap1.ID); got != AprovExpirado {
		t.Errorf("pedido 1 = %s, quer expirado", got)
	}
	if got := a.estadoPedido(t, ap2.ID); got != AprovPendente {
		t.Errorf("pedido 2 = %s, quer pendente", got)
	}
}

func (a *ambiente) estadoPedido(t *testing.T, id string) string {
	t.Helper()
	var e string
	if err := a.st.DB().QueryRow(`SELECT estado FROM funcionario_aprovacao WHERE id = ?`, id).Scan(&e); err != nil {
		t.Fatal(err)
	}
	return e
}

// Reinício do daemon: outro Service sobre o mesmo banco. Pedido pendente continua pendente, a execução continua aguardando (o Reconciliar
// não a trata como "rodando que ficou para trás") e dá para decidir no Service novo; o vencido é expirado na subida.
func TestReinicioComPedidosPendentesOsMantemEOsVencidosExpiram(t *testing.T) {
	a := novoAmbiente(t)
	chamadas, _ := a.claudeContador(t)
	f := a.apertado(t)
	e, ap := a.pedirAprovacao(t, f, "k1")
	a.rel.ir("2026-12-07T10:30:00Z")
	a2 := &ambiente{rel: a.rel, av: &avisos{}, st: a.st, dados: a.dados}
	a2.s = New(Options{DB: a.st.DB(), DataDir: a.dados, Relogio: a.rel.agora, Avisar: a2.av.avisar, ClaudeBin: a.s.o.ClaudeBin, Graca: 300 * time.Millisecond})
	t.Cleanup(a2.s.Aguardar)
	if err := a2.s.Reconciliar(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _, _ := a2.s.Execucao(context.Background(), e.ID)
	if got.Estado != ExecAguardando {
		t.Fatalf("execução depois do reinício = %s %q, quer continuar aguardando", got.Estado, got.Motivo)
	}
	if in, _ := a2.s.Inbox(context.Background()); in.Pendentes != 1 {
		t.Fatalf("pendentes depois do reinício = %d, quer 1", in.Pendentes)
	}
	if d, err := a2.s.Decidir(context.Background(), ap.ID, DecAprovar); err != nil || d.Aprovacao.Estado != AprovAprovado {
		t.Fatalf("decidir no Service novo = %+v %v", d, err)
	}
	a2.s.Aguardar()
	if chamadas() != 1 {
		t.Errorf("claude chamado %d vezes, quer 1", chamadas())
	}

	// Segundo pedido, que vence com o daemon parado: a subida o expira.
	e2, ap2 := a2.pedirAprovacao(t, f, "k2")
	a.rel.ir("2026-12-09T00:00:00Z")
	a3 := &ambiente{rel: a.rel, av: &avisos{}, st: a.st, dados: a.dados}
	a3.s = New(Options{DB: a.st.DB(), DataDir: a.dados, Relogio: a.rel.agora, Avisar: a3.av.avisar, ClaudeBin: a.s.o.ClaudeBin, Graca: 300 * time.Millisecond})
	t.Cleanup(a3.s.Aguardar)
	if err := a3.s.Reconciliar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a3.estadoPedido(t, ap2.ID) != AprovExpirado {
		t.Errorf("pedido vencido com o daemon parado = %s, quer expirado na subida", a3.estadoPedido(t, ap2.ID))
	}
	if got, _, _ := a3.s.Execucao(context.Background(), e2.ID); got.Estado != ExecCancelada {
		t.Errorf("execução do pedido expirado = %s, quer cancelada", got.Estado)
	}
}

func TestAprovarComOFuncionarioRodandoNaoSobrepoeEMantemOPedido(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeContador(t)
	f := a.apertado(t)
	_, ap := a.pedirAprovacao(t, f, "k1")
	// Outra execução em andamento do mesmo funcionário (linha rodando no banco).
	if _, err := a.st.DB().Exec(`INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, iniciou_em, estado) VALUES ('rodando1',?,1,'kr','manual',?, 'rodando')`, f.ID, fmtT(a.rel.agora())); err != nil {
		t.Fatal(err)
	}
	_, err := a.s.Decidir(context.Background(), ap.ID, DecAprovar)
	var so *SobreposicaoError
	if !errors.As(err, &so) {
		t.Fatalf("aprovar com outra execução rodando = %v, quer SobreposicaoError", err)
	}
	if got := a.estadoPedido(t, ap.ID); got != AprovPendente {
		t.Errorf("pedido = %s, quer continuar pendente para decidir depois", got)
	}
}

func TestPushDeAprovacaoSoLevaTipoEChaveSemTextoLivre(t *testing.T) {
	var kinds []push.Kind
	var chaves []string
	av := AvisarPush(func(k push.Kind, c string) { kinds, chaves = append(kinds, k), append(chaves, c) })
	segredo := "Cliente Secreto: gastar US$ 9,99 token=abc"
	if err := av(context.Background(), Aviso{FuncionarioID: "f1", Nome: segredo, ExecucaoID: "e1", AprovacaoID: "ap1", Tipo: AvisoAprovar, Texto: segredo}); err != nil {
		t.Fatal(err)
	}
	if len(kinds) != 1 || kinds[0] != push.FuncionarioAprovar || chaves[0] != "func-aprovar-ap1" {
		t.Fatalf("push = %v %v, quer FuncionarioAprovar com a chave do pedido", kinds, chaves)
	}
	m := push.Mensagens[push.FuncionarioAprovar]
	if m.Corpo == "" || strings.ContainsAny(m.Corpo, "$0123456789") || strings.Contains(chaves[0], "Secreto") {
		t.Errorf("mensagem %+v ou chave %q com texto livre", m, chaves[0])
	}
}

func TestPedidoDeAprovacaoAvisaOdonoUmaVezPeloAviso(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeContador(t)
	f := a.apertado(t)
	_, ap := a.pedirAprovacao(t, f, "k1")
	var n int
	var guardado Aviso
	a.av.mu.Lock()
	for _, x := range a.av.l {
		if x.Tipo == AvisoAprovar {
			n++
			guardado = x
		}
	}
	a.av.mu.Unlock()
	if n != 1 || guardado.AprovacaoID != ap.ID || guardado.ExecucaoID == "" {
		t.Errorf("avisos de aprovação = %d %+v, quer 1 com o id do pedido", n, guardado)
	}
}

// ---- retomar agente pausado por teto ----

func (a *ambiente) pausarPorTetoDoDia(t *testing.T) Funcionario {
	t.Helper()
	f := a.novoAnalista(t, "Diario", func(n *Novo) { n.TetoDiaUSD = 0.0015 })
	a.rodar(t, f.ID, "k1") // custo 0,001
	a.rodar(t, f.ID, "k2") // 0,002 ≥ 0,0015: pausa por teto do dia
	// O teto do dia menor que a estimativa pausa já na 1ª execução, com custo 0: registra o gasto real do dia para que o teto esteja de fato estourado.
	if _, err := a.s.o.DB.Exec(`UPDATE funcionario_execucao SET custo_usd = 0.002 WHERE funcionario_id = ?`, f.ID); err != nil {
		t.Fatal(err)
	}
	g, _ := a.s.Obter(context.Background(), f.ID)
	if g.Estado != EstadoPausado || !strings.Contains(g.MotivoPausa, "dia") {
		t.Fatalf("funcionário = %s %q, quer pausado por teto do dia", g.Estado, g.MotivoPausa)
	}
	return g
}

func (a *ambiente) pedidoDe(t *testing.T, tipo string) Aprovacao {
	t.Helper()
	in, err := a.s.Inbox(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range in.Itens {
		if it.Aprovacao != nil && it.Aprovacao.Tipo == tipo {
			return *it.Aprovacao
		}
	}
	t.Fatalf("sem pedido %s na inbox: %+v", tipo, in)
	return Aprovacao{}
}

func TestPausaPorTetoPedeRetomadaEAprovarReativaSoQuandoHaSaldo(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeContador(t)
	f := a.pausarPorTetoDoDia(t)
	ap := a.pedidoDe(t, AprovRetomarPausa)
	if ap.FuncionarioID != f.ID || ap.ExecucaoID != "" || !strings.Contains(ap.Motivo, "dia") {
		t.Fatalf("pedido = %+v, quer retomar_pausa sem execução, com o motivo da pausa", ap)
	}
	// No mesmo dia o teto continua estourado: aprovar retomar seria pausar de novo; o erro diz por quê e o pedido fica.
	var inv *InvalidError
	if _, err := a.s.Decidir(context.Background(), ap.ID, DecAprovar); !errors.As(err, &inv) || !strings.Contains(inv.Msg, "teto") {
		t.Fatalf("aprovar sem saldo = %v, quer InvalidError citando o teto", err)
	}
	if g, _ := a.s.Obter(context.Background(), f.ID); g.Estado != EstadoPausado {
		t.Fatalf("estado = %s, quer continuar pausado", g.Estado)
	}
	// Dia seguinte: há saldo.
	a.rel.ir("2026-12-08T04:00:00Z") // 01:00 de SP do dia seguinte, ainda dentro das 24 h do pedido
	d, err := a.s.Decidir(context.Background(), ap.ID, DecAprovar)
	if err != nil || d.Aprovacao.Estado != AprovAprovado {
		t.Fatalf("aprovar com saldo = %+v %v", d, err)
	}
	if g, _ := a.s.Obter(context.Background(), f.ID); g.Estado != EstadoAtivo || g.MotivoPausa != "" {
		t.Errorf("estado = %s %q, quer ativo sem motivo de pausa", g.Estado, g.MotivoPausa)
	}
	if d2, err := a.s.Decidir(context.Background(), ap.ID, DecAprovar); err != nil || !d2.Repetido {
		t.Errorf("aprovar de novo = %+v %v, quer idempotente", d2, err)
	}
}

func TestRecusarRetomadaMantemPausadoEReativarNaMaoFechaOPedido(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeContador(t)
	f := a.pausarPorTetoDoDia(t)
	ap := a.pedidoDe(t, AprovRetomarPausa)
	if d, err := a.s.Decidir(context.Background(), ap.ID, DecRecusar); err != nil || d.Aprovacao.Estado != AprovRecusado {
		t.Fatalf("recusar = %+v %v", d, err)
	}
	if g, _ := a.s.Obter(context.Background(), f.ID); g.Estado != EstadoPausado {
		t.Errorf("estado = %s, quer pausado depois de recusar a retomada", g.Estado)
	}
	// Nova pausa → novo pedido; o dono reativa pela rota de estado: o pedido deixa de estar pendente.
	a.ativar(t, f.ID)
	a.rodar(t, f.ID, "k3")
	g, _ := a.s.Obter(context.Background(), f.ID)
	if g.Estado != EstadoPausado {
		t.Fatalf("estado = %s, quer pausado de novo (mesmo dia)", g.Estado)
	}
	ap2 := a.pedidoDe(t, AprovRetomarPausa)
	a.ativar(t, f.ID)
	if got := a.estadoPedido(t, ap2.ID); got == AprovPendente {
		t.Error("reativar na mão devia fechar o pedido de retomada (não sobrar pendência fantasma na inbox)")
	}
}

// ---- inbox ----

func TestInboxListaPendentesPrimeiroEAlertasFalhasEPausasRecentes(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeContador(t)
	ap := a.apertado(t)
	a.pedirAprovacao(t, ap, "k1")
	rot := a.ativar(t, a.novoScript(t, "Quebrado", "exit 2", "").ID)
	a.rodar(t, rot.ID, "kf")
	in, err := a.s.Inbox(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if in.Pendentes != 1 || len(in.Itens) < 2 || in.Itens[0].Tipo != InboxAprovacao {
		t.Fatalf("inbox = %+v, quer a aprovação em primeiro e pendentes=1", in)
	}
	var falha bool
	for _, it := range in.Itens {
		if it.Tipo == InboxFalha && it.FuncionarioID == rot.ID {
			falha = true
		}
	}
	if !falha {
		t.Errorf("a falha recente não aparece na inbox: %+v", in.Itens)
	}
}
