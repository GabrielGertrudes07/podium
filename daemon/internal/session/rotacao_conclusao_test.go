package session

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 53: "conclusão manda". Filha que reportou concluida=true não abre sessão nova por teto de contexto, e o input do
// próprio daemon (aviso, ordem, retomada) não a "reabre"; só a mensagem do dono.

// filhaConcluidaAcimaDoTeto devolve uma filha parada, concluída, acima do teto e sem sucessora. O ESTADO ainda não está gravado:
// cada teste chama gravaEstado no momento certo (gravar antes deixa a troca disparar sozinha na parada).
func filhaConcluidaAcimaDoTeto(t *testing.T) (*Manager, string, func() int, func()) {
	t.Helper()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	m.LigarAutomacao(&autoFalsa{dec: automacao.Executar}, nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	if err := st.SetFlag(ctx, f.ID, flagRotEvt, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	custo(t, m, f.ID, 1, 160_000) // passou do teto; sem ESTADO a troca ainda não acontece
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	relatarConcluida(t, m, f.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	esperaParada(t, m, f.ID)
	row, _ := st.GetSession(ctx, f.ID)
	if !row.Concluded {
		t.Fatal("pré-condição: a filha devia estar concluída")
	}
	gravaEstado := func() {
		cur, _ := st.GetSession(ctx, f.ID)
		if err := os.WriteFile(m.estadoPath(ctx, cur), []byte("feito: x\nfalta: y\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return m, f.ID, func() int { return len(sucessoras(t, st, f.ID)) }, gravaEstado
}

func TestRotacaoNaoAbreSessaoParaFilhaConcluida(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, id, nSucessoras, gravaEstado := filhaConcluidaAcimaDoTeto(t)
	gravaEstado()
	m.rotacaoAoParar(ctx, id)
	if n := m.ScanRotacoes(ctx); n != 0 {
		t.Errorf("a varredura reavaliou filha concluída (n=%d)", n)
	}
	if n := nSucessoras(); n != 0 {
		t.Fatalf("filha concluída rotacionou: %d sessão(ões) nova(s)", n)
	}
}

// Caso real do PLANO 41: concluída às 00:47:47, input do daemon às 00:47:58 zerou `concluded`, parada às 00:48:46 rotacionou.
func TestInputDoDaemonNaoReabreFilhaConcluida(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, id, nSucessoras, gravaEstado := filhaConcluidaAcimaDoTeto(t)
	if err := m.Input(ctx, id, "[Podium] aviso do daemon"); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt})
	gravaEstado()
	m.Apply(ctx, id, status.Event{Kind: status.Stop})
	esperaParada(t, m, id)
	row, _ := m.st.GetSession(ctx, id)
	if !row.Concluded {
		t.Fatal("o input do daemon zerou `concluded`")
	}
	m.rotacaoAoParar(ctx, id)
	if n := nSucessoras(); n != 0 {
		t.Fatalf("filha concluída rotacionou depois de input do daemon: %d sessão(ões) nova(s)", n)
	}
}

// Plano 53b (item 1 da revisão do PR #194): o hook "ativa" chega DEPOIS de o Input do daemon voltar (a janela já fechou) e não pode
// zerar `concluded`: só a origem (dono) zera, nunca o hook de status.
func TestHookAtivaDepoisDoInputDoDaemonNaoZeraConcluded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, id, _, _ := filhaConcluidaAcimaDoTeto(t)
	if err := m.Input(ctx, id, "[Podium] aviso do daemon"); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, id, status.Event{Kind: status.Stop}) // o turno do input terminou, a sessão está parada de novo
	esperaParada(t, m, id)
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt}) // o hook que o agente dispara ao processar o texto, já sem janela
	row, _ := m.st.GetSession(ctx, id)
	if row.Status != api.StatusAtiva || !row.Concluded {
		t.Fatalf("status=%s concluded=%v: o hook de status zerou `concluded`", row.Status, row.Concluded)
	}
}

// Plano 53b (item 2): a mensagem do dono zera `concluded` mesmo concorrente com um input do daemon na mesma sessão.
func TestMensagemDoDonoConcorrenteComInputDoDaemonZeraConcluded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, id, _, _ := filhaConcluidaAcimaDoTeto(t)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _ = m.Input(ctx, id, "[Podium] aviso do daemon") }()
	go func() { defer wg.Done(); _ = m.InputDoDono(ctx, id, "mais uma coisa") }()
	wg.Wait()
	row, _ := m.st.GetSession(ctx, id)
	if row.Concluded {
		t.Fatal("a mensagem do dono (concorrente com input do daemon) devia zerar `concluded`")
	}
}

// A mensagem do dono (ou da mãe) pelo HTTP continua reabrindo a filha concluída: é trabalho novo.
func TestMensagemDoDonoReabreFilhaConcluida(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, id, _, _ := filhaConcluidaAcimaDoTeto(t)
	if err := m.InputDoDono(ctx, id, "mais uma coisa"); err != nil {
		t.Fatal(err)
	}
	row, _ := m.st.GetSession(ctx, id)
	if row.Concluded {
		t.Fatal("a mensagem do dono devia zerar `concluded`")
	}
}

// Plano 53 / E19: um input em voo (já escrito no terminal, ainda aplicando o status) quando a troca começa fazia a antiga voltar a
// "ativa" DEPOIS da checagem de "parada" e DEPOIS de a nova abrir com o prompt: duas sessões na mesma pasta, a antiga trabalhando.
// A nova só pode abrir depois de a antiga estar confirmadamente parada sob a trava da troca.
func TestRotacaoEsperaInputEmVooEnaoAbreANovaComAAntigaTrabalhando(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	prontaParaRotacionar(t, m, st, f.ID, 160_000)
	esperaParada(t, m, f.ID)

	m.mu.Lock()
	l := m.live[f.ID]
	m.mu.Unlock()
	l.wmu.Lock() // o input em voo: segura a escrita da antiga
	res := make(chan error, 1)
	go func() { _, err := m.Rotacionar(ctx, f.ID); res <- err }()
	waitFor(t, "a troca começar", func() bool { return m.trocaEmCurso(f.ID) != nil })
	time.Sleep(200 * time.Millisecond) // dá chance de a (errada) abrir a nova por cima do input em voo
	if n := len(sucessoras(t, st, f.ID)); n != 0 {
		l.wmu.Unlock()
		t.Fatalf("a nova abriu (%d) com um input em voo na antiga: dois agentes na mesma pasta", n)
	}
	m.apply(ctx, f.ID, l, status.Event{Kind: status.InputSent}) // o input em voo termina: a antiga volta a trabalhar
	l.wmu.Unlock()

	var re *RotacaoError
	if err := <-res; !errors.As(err, &re) {
		t.Fatalf("a antiga voltou a trabalhar antes da nova abrir: devia recusar com RotacaoError, veio %v", err)
	}
	if n := len(sucessoras(t, st, f.ID)); n != 0 {
		t.Fatalf("abriu %d sessão nova com a antiga trabalhando", n)
	}
	if got := statusOf(m, f.ID); got == api.StatusEncerrada {
		t.Fatal("a antiga não pode ser encerrada no meio do turno")
	}
}

// Plano 53c (item 1): o dono digita direto no terminal anexado; o hook traz um texto que o daemon não enviou: `concluded` zera.
func TestHookComTextoQueODaemonNaoEnviouZeraConcluded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, id, _, _ := filhaConcluidaAcimaDoTeto(t)
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt, Prompt: "faz mais isso aqui"})
	row, _ := m.st.GetSession(ctx, id)
	if row.Concluded {
		t.Fatal("o dono digitou no terminal (texto que o daemon não enviou): devia zerar `concluded`")
	}
}

// Plano 53c (item 1): o input do daemon volta no hook com o mesmo texto (espaços/quebras normalizados) e não zera; a 2ª vez, sim.
func TestHookComTextoQueODaemonEnviouNaoZeraConcluded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, id, _, _ := filhaConcluidaAcimaDoTeto(t)
	if err := m.Input(ctx, id, "[Podium] aviso\ndo daemon"); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt, Prompt: "[Podium] aviso do daemon "})
	if row, _ := m.st.GetSession(ctx, id); !row.Concluded {
		t.Fatal("o hook com o texto que o daemon enviou zerou `concluded`")
	}
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt, Prompt: "[Podium] aviso do daemon"}) // já consumido: agora é o dono
	if row, _ := m.st.GetSession(ctx, id); row.Concluded {
		t.Fatal("o envio do daemon vale uma vez só; a repetição veio do dono e devia zerar")
	}
}

// Plano 53c (item 2): input do dono inválido ou em sessão encerrada não reabre a filha concluída.
func TestInputDoDonoInvalidoOuEncerradaNaoZeraConcluded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, id, _, _ := filhaConcluidaAcimaDoTeto(t)
	if err := m.InputDoDono(ctx, id, ""); err == nil {
		t.Fatal("texto vazio devia falhar")
	}
	if err := m.InputDoDono(ctx, id, strings.Repeat("x", 100001)); err == nil {
		t.Fatal("texto grande demais devia falhar")
	}
	if row, _ := m.st.GetSession(ctx, id); !row.Concluded {
		t.Fatal("input inválido zerou `concluded`")
	}
	m.mu.Lock()
	delete(m.live, id)
	m.mu.Unlock()
	if err := m.InputDoDono(ctx, id, "oi"); err == nil {
		t.Fatal("sessão sem processo vivo devia falhar")
	}
	if row, _ := m.st.GetSession(ctx, id); !row.Concluded {
		t.Fatal("input em sessão encerrada zerou `concluded`")
	}
}

// Plano 73d: a integradora rotacionada leva o lote aberto para a sucessora (sem isso o lote fecha como falhou e o cartão de merge não chega).
func TestRotacaoDaIntegradoraPassaOLoteParaASucessora(t *testing.T) {
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	vincularEsforco(t, st, "ef1", o.ID, "alfa", f.ID)
	n, err := st.AbrirLote(ctx, "ef1", "[]", "2026-01-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.VincularLote(ctx, "ef1", n, f.ID); err != nil {
		t.Fatal(err)
	}
	prontaParaRotacionar(t, m, st, f.ID, 160_000)
	esperaParada(t, m, f.ID)
	res, err := m.Rotacionar(ctx, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	l, ok, _ := st.LoteDaSessao(ctx, res.NewID)
	if !ok || l.N != n || l.FechadoEm != "" {
		t.Fatalf("o lote devia seguir aberto na sucessora %s: %+v ok=%v", res.NewID, l, ok)
	}
	if _, ok, _ := st.LoteDaSessao(ctx, f.ID); ok {
		t.Fatal("a antiga não pode continuar dona do lote")
	}
}
