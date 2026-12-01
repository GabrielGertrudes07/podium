package session

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 30: correções da revisão do PR #160 (troca automática no teto de contexto).

// Item 2: a sessão nova não abre (pasta/conta sumiu, launch falhou). A varredura de 30 s NÃO pode repetir a tentativa a cada volta:
// uma tentativa por janela de backoff, uma sessão "(continuação)" encerrada no máximo por tentativa.
func TestFalhaAoAbrirANovaNaoRepeteACadaVarredura(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fl := &falhaDepoisLauncher{fakeLauncher: fakeLauncher{script: roteiroSemEco}}
	m, _, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.Launcher = fl })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	prontaParaRotacionar(t, m, st, f.ID, 160_000)
	esperaParada(t, m, f.ID) // ao parar, o daemon já tenta uma vez (e a nova não abre)
	waitFor(t, "a primeira tentativa falhar", func() bool { return contaEventos(t, st, f.ID, "rotacao_falhou") >= 1 })
	for i := 0; i < 8; i++ {
		m.ScanRotacoes(ctx) // 8 varreduras de 30 s
	}
	time.Sleep(200 * time.Millisecond)
	if n := contaEventos(t, st, f.ID, "rotacao_falhou"); n != 1 {
		t.Errorf("rotacao_falhou = %d, quer 1: a varredura repetiu a tentativa sem backoff", n)
	}
	if n := len(sucessoras(t, st, f.ID)); n > 1 {
		t.Errorf("%d sessões \"(continuação)\" criadas pelas tentativas, quer no máximo 1", n)
	}
}

// Item 3: o aviso de filha que sai do lote da orquestradora enquanto ela é trocada tem de chegar na NOVA, nunca morrer com a antiga.
func TestAvisoDuranteATrocaDaMaeVaiParaANovaENaoParaAAntiga(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, optsPush)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt}) // a filha trabalha
	orqPronta(t, m, st, o.ID, 160_000, handoverCompleto)
	esperaParada(t, m, o.ID)
	var naAntiga string
	m.aposNovaMae = func(ctx context.Context, nova string) { // a nova já abriu; a antiga ainda está parada e viva
		m.Apply(ctx, f.ID, status.Event{Kind: status.Stop}) // a filha para: o aviso entra no lote da antiga
		time.Sleep(400 * time.Millisecond)                  // bem além do debounce: o daemon tenta entregar à antiga
		naAntiga = saida(t, m, o.ID)                        // a antiga ainda está viva: lê o que digitaram nela
	}
	res, err := m.Rotacionar(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(naAntiga, "[Podium]") {
		t.Errorf("o aviso foi digitado na orquestradora ANTIGA (que ia ser encerrada): %q", naAntiga)
	}
	m.Apply(ctx, res.NewID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, res.NewID, status.Event{Kind: status.Stop}) // a nova volta ao prompt e pode receber o lote
	waitFor(t, "o aviso chegar na orquestradora nova", func() bool { return strings.Contains(saida(t, m, res.NewID), "[Podium]") })
}

// Item 3 (Input): texto entregue à sessão antiga durante a troca vai para a nova.
func TestInputDuranteATrocaVaiParaANova(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	x, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	o := novaOrq(t, m, dir) // a hook de teste só existe no caminho da orquestradora; o Input vale para ambas
	prontas(t, m, x.ID, o.ID)
	orqPronta(t, m, st, o.ID, 160_000, handoverCompleto)
	esperaParada(t, m, o.ID)
	feito := make(chan error, 1)
	var naAntiga string
	m.aposNovaMae = func(ctx context.Context, nova string) {
		go func() { feito <- m.Input(context.Background(), o.ID, "mensagem-no-meio-da-troca") }()
		time.Sleep(300 * time.Millisecond)
		naAntiga = saida(t, m, o.ID)
	}
	res, err := m.Rotacionar(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-feito:
		if err != nil {
			t.Fatalf("Input à antiga durante a troca: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Input não terminou")
	}
	if strings.Contains(naAntiga, "mensagem-no-meio-da-troca") {
		t.Errorf("o texto entrou na sessão antiga: %q", naAntiga)
	}
	waitFor(t, "o texto chegar na nova", func() bool { return strings.Contains(saida(t, m, res.NewID), "mensagem-no-meio-da-troca") })
}

// Item 2: passado o backoff a tentativa volta; depois de maxTentativasTroca o daemon desiste e avisa o dono (uma vez na 1ª falha e
// uma vez ao desistir, nunca a cada tentativa).
func TestBackoffDaTrocaTentaDeNovoDepoisDaJanelaEDesisteAvisandoODono(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fl := &falhaDepoisLauncher{fakeLauncher: fakeLauncher{script: roteiroSemEco}}
	m, _, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.Launcher = fl })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	ch, stop := m.Events()
	defer stop()
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	prontaParaRotacionar(t, m, st, f.ID, 160_000)
	esperaParada(t, m, f.ID)
	waitFor(t, "a primeira tentativa falhar", func() bool { return contaEventos(t, st, f.ID, "rotacao_falhou") == 1 })
	for i := 2; i <= maxTentativasTroca+3; i++ {
		m.trocaMu.Lock()
		m.trocaFalhas[f.ID].proxima = time.Now().Add(-time.Second) // a janela de backoff passou
		m.trocaMu.Unlock()
		m.ScanRotacoes(ctx)
		want := i
		if want > maxTentativasTroca {
			want = maxTentativasTroca // desistiu: não tenta mais
		}
		waitFor(t, "a tentativa depois da janela", func() bool { return contaEventos(t, st, f.ID, "rotacao_falhou") == want })
	}
	time.Sleep(150 * time.Millisecond)
	if n := contaEventos(t, st, f.ID, "rotacao_falhou"); n != maxTentativasTroca {
		t.Errorf("tentativas = %d, quer %d (o teto)", n, maxTentativasTroca)
	}
	avisos := eventosDe(ch, api.EventSessionRotation)
	if len(avisos) != 2 {
		t.Fatalf("avisos ao dono = %d, quer 2 (1ª falha e desistência): %+v", len(avisos), avisos)
	}
	if msg := avisos[1].Data.(api.SessionRotationData).Message; !strings.Contains(msg, "parou de tentar") {
		t.Errorf("o 2º aviso devia dizer que desistiu: %q", msg)
	}
	// o dono repetindo (mensagem à sessão) ignora o backoff: a troca manual roda e zera o estado
	fl.mu.Lock()
	fl.chamadas = 0 // o launcher volta a abrir
	fl.mu.Unlock()
	if _, err := m.Rotacionar(ctx, f.ID); err != nil {
		t.Fatalf("a troca pedida pelo dono devia rodar apesar do backoff: %v", err)
	}
	if m.trocaAdiadaPorFalha(f.ID) {
		t.Error("o sucesso devia zerar o backoff")
	}
}

// Item 3 (reconferência): a antiga voltou a trabalhar enquanto a nova abria. Encerrar cortaria o turno: ela fica; repetida depois do
// turno, a troca reaproveita a mesma nova (chave rot:<id>) e só então encerra a antiga.
func TestAntigaQueVoltouATrabalharNaoEEncerradaNoMeioDoTurno(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	orqPronta(t, m, st, o.ID, 160_000, handoverCompleto)
	esperaParada(t, m, o.ID)
	m.aposNovaMae = func(ctx context.Context, nova string) { m.Apply(ctx, o.ID, status.Event{Kind: status.UserPrompt}) }
	_, err := m.Rotacionar(ctx, o.ID)
	var re *RotacaoError
	if !errors.As(err, &re) {
		t.Fatalf("devia ser 409 (voltou a trabalhar): %v", err)
	}
	if statusOf(m, o.ID) == api.StatusEncerrada {
		t.Fatal("a antiga foi encerrada no meio do turno")
	}
	nv := sucessoras(t, st, o.ID)
	if len(nv) != 1 {
		t.Fatalf("sucessoras = %d", len(nv))
	}
	m.aposNovaMae = nil
	m.Apply(ctx, o.ID, status.Event{Kind: status.Stop})
	esperaParada(t, m, o.ID)
	res, err := m.Rotacionar(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.NewID != nv[0].ID || len(sucessoras(t, st, o.ID)) != 1 {
		t.Errorf("devia reaproveitar a nova %s sem abrir outra: %+v", nv[0].ID, res)
	}
	if statusOf(m, o.ID) != api.StatusEncerrada {
		t.Errorf("a antiga devia sair agora: %s", statusOf(m, o.ID))
	}
}

// Nit 4: mensagem ao id antigo depois da troca (retry do app, tela velha) vai para a sucessora, não dá "sessão encerrada".
func TestMensagemAoIdAntigoDepoisDaTrocaVaiParaASucessora(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) {
		o.Launcher, o.ChatEnabled, o.ChatAsker = &chatLauncher{}, true, newFakeAsker()
	})
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	x, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontaParaRotacionar(t, m, st, x.ID, 160_000)
	m.Apply(ctx, x.ID, status.Event{Kind: status.Stop})
	waitFor(t, "a troca automática", func() bool { return len(sucessoras(t, st, x.ID)) == 1 && statusOf(m, x.ID) == api.StatusEncerrada })
	nv := sucessoras(t, st, x.ID)[0]
	res, err := m.ChatSend(ctx, x.ID, api.ChatMessageRequest{ClientID: "retry", Text: "chegou tarde"})
	if err != nil {
		t.Fatalf("mensagem ao id antigo: %v", err)
	}
	if res.RotatedTo != nv.ID {
		t.Errorf("rotated_to = %q, quer %q", res.RotatedTo, nv.ID)
	}
}

// Nit 6: repetir o aviso de rascunho a cada 30 s não acumula timers: um por sessão; apagar o texto o remove.
func TestAvisoDeRascunhoRepetidoMantemUmTimerPorSessao(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	x, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		if err := m.SetRascunho(ctx, x.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	m.rascMu.Lock()
	n := len(m.rascTimers)
	m.rascMu.Unlock()
	if n != 1 {
		t.Errorf("timers = %d, quer 1", n)
	}
	if err := m.SetRascunho(ctx, x.ID, false); err != nil {
		t.Fatal(err)
	}
	m.rascMu.Lock()
	n, r := len(m.rascTimers), len(m.rascunhos)
	m.rascMu.Unlock()
	if n != 0 || r != 0 {
		t.Errorf("sem texto: timers=%d rascunhos=%d, quer 0", n, r)
	}
}
