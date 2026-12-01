package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 17: os avisos IMEDIATOS (concluída, permissão/pergunta, erro/limite) chegam à mãe ociosa em segundos, sem esperar a janela
// de 90 s do plano 104; os demais continuam agrupados. Estes testes usam os TEMPOS REAIS (janela 90 s, imediato 1 s): a janela só
// não é medida, é o que "sem esperar" precisa provar.

const tetoImediato = 3 * time.Second

func optsReais(o *Options) {
	o.PushMinGap = 10 * time.Minute
	o.AvisoDonoQuieto = 10 * time.Millisecond // as teclas do próprio daemon contam como "dono digitando"
	o.PushHint = func(mae string) string { return "podiumd filhas --config /x/" + mae + ".json" }
}

// Tabela da classificação: o que sai já e o que espera a janela.
func TestImediatoAvisoTabela(t *testing.T) {
	t.Parallel()
	casos := []struct {
		nome string
		it   itemAviso
		quer bool
	}{
		{"concluída", itemAviso{Estado: avConcluida}, true},
		{"permissão", itemAviso{Estado: avPermissao, Perm: "decide"}, true},
		{"pergunta", itemAviso{Estado: avPermissao, Perm: "responder"}, true},
		{"morta por sinal", itemAviso{Estado: avSinal}, true},
		{"parada por limite de retomadas", itemAviso{Estado: avParada, Motivo: StopLimiteRetomadas}, true},
		{"parada sem confirmação do agente", itemAviso{Estado: avParada, Motivo: StopSemConfirmacao}, true},
		{"parada por erro de API definitivo", itemAviso{Estado: avParada, Motivo: StopErroAPIDefinitivo}, true},
		{"parada por limite da conta", itemAviso{Estado: avParada, Motivo: StopLimiteConta}, true},
		{"parada por erro de API passageiro (retomada automática)", itemAviso{Estado: avParada, Motivo: StopErroAPI}, false},
		{"parada comum", itemAviso{Estado: avParada, Motivo: StopFimDoTurno}, false},
		{"parada longa", itemAviso{Estado: avStalled, Min: 12}, false},
		{"encerrada comum", itemAviso{Estado: avEncerrada, Motivo: StopConcluido}, false},
		{"esforço", itemAviso{Estado: avEsforco}, false},
		{"troca de mãe", itemAviso{Estado: avTroca}, false},
		{"informação", itemAviso{Estado: avInfo}, false},
	}
	for _, c := range casos {
		if got := imediatoAviso(c.it); got != c.quer {
			t.Errorf("%s: imediato = %v, quer %v", c.nome, got, c.quer)
		}
	}
}

// Concluída: do reportar_status(concluida=true) até a linha [Podium] na mãe ociosa, com a janela de 90 s do plano 104 e SEM a
// filha parar (a parada, ~10-20 s depois, era o que atrasava na main).
func TestConcluidaChegaEmAteTresSegundosComMaeOciosa(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", optsReais)
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	t0 := time.Now()
	if err := m.ReportStatus(ctx, f.ID, api.ReportRequest{Etapa: "tudo pronto", Concluida: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a concluída chegar na mãe", func() bool { return strings.Contains(saidaDaMae(t, m, o.ID), "[Podium]") })
	d := time.Since(t0)
	t.Logf("MEDIDA concluída: reportar_status → linha na mãe ociosa = %s", d.Round(time.Millisecond))
	if d > tetoImediato {
		t.Fatalf("concluída levou %s, quer ≤ %s", d, tetoImediato)
	}
	if out := saidaDaMae(t, m, o.ID); !strings.Contains(out, "concluída") {
		t.Errorf("a linha não diz concluída: %q", out)
	}
}

// Concluída + encerramento (a filha se fecha depois da graça) = UM aviso: o encerramento de quem já foi avisada como concluída não repete.
func TestConcluidaMaisEncerradaDaUmAvisoSo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", optsReais)
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	if err := m.ReportStatus(ctx, f.ID, api.ReportRequest{Etapa: "pronto", Concluida: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a concluída chegar", func() bool { return strings.Contains(saidaDaMae(t, m, o.ID), "[Podium]") })
	maeResponde(ctx, m, o.ID) // a mãe leu e voltou ao prompt
	m.avisarMae(ctx, f.ID, "fim", api.StatusParada, api.StatusEncerrada, StopConcluido)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop}) // a parada da filha concluída também não vira aviso
	time.Sleep(1800 * time.Millisecond)                 // mais que o prazo imediato: um segundo aviso já teria saído
	out := saidaDaMae(t, m, o.ID)
	if n := linhasDeAviso(out); n != 1 {
		t.Fatalf("%d avisos, quer 1 (concluída; o encerramento não repete): %q", n, out)
	}
	if strings.Contains(out, "concluída e encerrada") {
		t.Errorf("apareceu o segundo aviso (concluída e encerrada): %q", out)
	}
	if m.push.temPendente(o.ID) {
		t.Error("sobrou aviso na fila da mãe")
	}
}

// Encerramento sem concluída anterior segue avisando (agrupado, na janela): o descarte vale só para quem já foi avisada.
func TestEncerradaSemConcluidaContinuaAvisando(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", optsJanela)
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	m.avisarMae(ctx, f.ID, "fim", api.StatusParada, api.StatusEncerrada, StopConcluido)
	waitFor(t, "o encerramento chegar", func() bool { return strings.Contains(saidaDaMae(t, m, o.ID), "concluída e encerrada") })
}

// Pedido de permissão/pergunta da filha: ≤ 3 s com a janela real de 90 s.
func TestPrecisaVoceChegaEmAteTresSegundos(t *testing.T) {
	t.Parallel()
	m, _, _, dir := newMgr(t, "cat", optsReais)
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	t0 := time.Now()
	m.enfileirarAviso(context.Background(), o.ID, 1, api.ChildEvent{ChildID: f.ID, Title: "filha", Kind: store.ChildPermission,
		Permission: &api.ChildPermission{Policy: "dono"}}, false)
	waitFor(t, "o pedido chegar na mãe", func() bool { return strings.Contains(saidaDaMae(t, m, o.ID), "[Podium]") })
	if d := time.Since(t0); d > tetoImediato {
		t.Fatalf("pedido levou %s, quer ≤ %s", d, tetoImediato)
	}
}

// Parada comum continua na janela: nada chega em 3 s (o que o 104 junta não vira avalanche de linhas).
func TestParadaComumEsperaAJanela(t *testing.T) {
	t.Parallel()
	m, _, _, dir := newMgr(t, "cat", optsReais)
	o := novaOrq(t, m, dir)
	avisoParada(m, o.ID, "a", 1)
	time.Sleep(tetoImediato + 500*time.Millisecond)
	if temLinha(m, o.ID) {
		t.Fatal("parada comum saiu antes da janela de 90 s")
	}
	if !m.push.temPendente(o.ID) {
		t.Fatal("a parada comum deveria seguir na fila, esperando a janela")
	}
}

// Um imediato leva o lote que já esperava (a mãe lê tudo de uma vez) e saem numa entrega só.
func TestImediatoLevaOLoteQueEsperava(t *testing.T) {
	t.Parallel()
	m, _, _, dir := newMgr(t, "cat", optsReais)
	o := novaOrq(t, m, dir)
	avisoParada(m, o.ID, "a", 1)
	avisoParada(m, o.ID, "b", 2)
	m.enfileirarAviso(context.Background(), o.ID, 3, api.ChildEvent{ChildID: "c", Title: "filha-c", Kind: store.ChildReport,
		Report: &api.ChildReport{Concluida: true}}, true)
	waitFor(t, "o lote sair", func() bool { return temLinha(m, o.ID) })
	time.Sleep(500 * time.Millisecond)
	out := saidaDaMae(t, m, o.ID)
	if n := linhasDeAviso(out); n != 1 {
		t.Fatalf("%d entregas, quer 1: %q", n, out)
	}
	for _, f := range []string{"filha-a", "filha-b", "filha-c"} {
		if !strings.Contains(out, f) {
			t.Errorf("faltou %s: %q", f, out)
		}
	}
}

// Dois imediatos seguidos: o segundo, que chega com a entrega do primeiro em andamento, sai em segundos e não na janela de 90 s.
func TestSegundoImediatoNaoEsperaAJanela(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", optsReais)
	o := novaOrq(t, m, dir)
	conc := func(id int64, filha string) {
		m.enfileirarAviso(ctx, o.ID, id, api.ChildEvent{ChildID: filha, Title: "filha-" + filha, Kind: store.ChildReport,
			Report: &api.ChildReport{Concluida: true}}, true)
	}
	conc(1, "a")
	waitFor(t, "a primeira chegar", func() bool { return strings.Contains(saidaDaMae(t, m, o.ID), "filha-a") })
	maeResponde(ctx, m, o.ID)
	t0 := time.Now()
	conc(2, "b")
	waitFor(t, "a segunda chegar", func() bool { return strings.Contains(saidaDaMae(t, m, o.ID), "filha-b") })
	if d := time.Since(t0); d > tetoImediato {
		t.Fatalf("a segunda levou %s, quer ≤ %s", d, tetoImediato)
	}
}

// Mãe em modo chat no MEIO do turno: o imediato entra pela fila do próprio claude (Send) sem esperar o turno acabar; o agrupado não.
func TestImediatoEntraNoMeioDoTurnoDaMaeEmChat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, optsReais)
	r := chatReq(dir)
	r.Orchestrator = true
	o, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ChatSend(ctx, o.ID, api.ChatMessageRequest{ClientID: "c1", Text: "lento"}); err != nil { // turno que não acaba
		t.Fatal(err)
	}
	waitFor(t, "a mãe ficar ativa", func() bool { s, _ := m.Get(ctx, o.ID); return s.Status == api.StatusAtiva })
	avisoParada(m, o.ID, "a", 1) // agrupado: não interrompe o turno
	time.Sleep(tetoImediato)
	if chatHistoricoTem(t, m, o.ID, userDizContendo("[Podium]")) {
		t.Fatal("aviso agrupado entrou no meio do turno")
	}
	t0 := time.Now()
	m.enfileirarAviso(ctx, o.ID, 2, api.ChildEvent{ChildID: "b", Title: "filha-b", Kind: store.ChildReport,
		Report: &api.ChildReport{Concluida: true}}, true)
	waitFor(t, "o imediato entrar no turno", func() bool { return chatHistoricoTem(t, m, o.ID, userDizContendo("filha-b")) })
	if d := time.Since(t0); d > tetoImediato {
		t.Fatalf("imediato no meio do turno levou %s, quer ≤ %s", d, tetoImediato)
	}
	if !chatHistoricoTem(t, m, o.ID, userDizContendo("filha-a")) {
		t.Error("o imediato deveria levar o lote que esperava")
	}
}
