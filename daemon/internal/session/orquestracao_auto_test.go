package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 58: a própria sessão de primeiro nível vira orquestradora (tornar_orquestradora), sem reiniciar o processo.

func TestTornarOrquestradoraNaoReiniciaEGuardaOMotivo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, st, dir := newMgr(t, "cat", nil)
	id := ativaViva(t, m, dir)
	antes := nSpecs(fl)
	m.mu.Lock()
	procAntes := m.live[id].proc
	m.mu.Unlock()

	out, err := m.TornarOrquestradora(ctx, id, api.BecomeOrchestratorRequest{Motivo: "  2 frentes: backend e app  ", Titulo: "Pagamento - backend e app"})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Orchestrator || out.OrchestratorReason != "2 frentes: backend e app" {
		t.Errorf("orchestrator=%v reason=%q", out.Orchestrator, out.OrchestratorReason)
	}
	if out.OrchestratorPending {
		t.Error("o MCP já está carregado: não há nada pendente para reabrir")
	}
	if out.Title != "Pagamento - backend e app" {
		t.Errorf("título = %q, queria o assunto dado", out.Title)
	}
	if got := nSpecs(fl); got != antes {
		t.Errorf("o processo foi relançado (%d -> %d lançamentos)", antes, got)
	}
	m.mu.Lock()
	procDepois := m.live[id].proc
	m.mu.Unlock()
	if procDepois != procAntes || procAntes.Exited() {
		t.Error("o processo do turno em andamento foi trocado ou morto")
	}
	if st := statusOf(m, id); st != api.StatusAtiva {
		t.Errorf("status = %s, o turno segue ativo", st)
	}
	evs, _ := st.Events(ctx, id)
	achou := false
	for _, e := range evs {
		if e.Type == "orchestrator_auto" && strings.Contains(e.Data, "2 frentes") {
			achou = true
		}
	}
	if !achou {
		t.Errorf("sem o evento orchestrator_auto com o motivo: %+v", evs)
	}
}

func TestTornarOrquestradoraEhIdempotente(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	id := parada(t, m, dir)
	a, err := m.TornarOrquestradora(ctx, id, api.BecomeOrchestratorRequest{Motivo: "primeiro motivo"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.TornarOrquestradora(ctx, id, api.BecomeOrchestratorRequest{Motivo: "outro motivo", Titulo: "outro nome"})
	if err != nil {
		t.Fatalf("repetir = %v, queria devolver a sessão como está", err)
	}
	if b.OrchestratorReason != a.OrchestratorReason || b.Title != a.Title {
		t.Errorf("a repetição mudou a sessão: %q/%q -> %q/%q", a.OrchestratorReason, a.Title, b.OrchestratorReason, b.Title)
	}
}

func TestTornarOrquestradoraRecusas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	mae := novaOrq(t, m, dir)
	filha := novaFilha(t, m, dir, mae.ID)
	solta := parada(t, m, dir)

	casos := []struct {
		nome string
		id   string
		req  api.BecomeOrchestratorRequest
		tipo any
	}{
		{"executora não orquestra (profundidade 1)", filha.ID, api.BecomeOrchestratorRequest{Motivo: "x"}, &InvalidError{}},
		{"motivo vazio", solta, api.BecomeOrchestratorRequest{Motivo: "   "}, &InvalidError{}},
		{"motivo grande demais", solta, api.BecomeOrchestratorRequest{Motivo: strings.Repeat("a", 301)}, &InvalidError{}},
		{"título grande demais", solta, api.BecomeOrchestratorRequest{Motivo: "x", Titulo: strings.Repeat("a", 201)}, &InvalidError{}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			_, err := m.TornarOrquestradora(ctx, c.id, c.req)
			var inv *InvalidError
			if !errors.As(err, &inv) {
				t.Fatalf("erro = %v, queria InvalidError", err)
			}
		})
	}
	if x, _ := m.Get(ctx, filha.ID); x.Orchestrator {
		t.Error("a executora virou orquestradora apesar da recusa")
	}
	if x, _ := m.Get(ctx, solta); x.Orchestrator {
		t.Error("a sessão virou orquestradora apesar do pedido inválido")
	}
	if err := m.End(ctx, solta); err != nil {
		t.Fatal(err)
	}
	if _, err := m.TornarOrquestradora(ctx, solta, api.BecomeOrchestratorRequest{Motivo: "x"}); !errors.Is(err, ErrEnded) {
		t.Errorf("sessão encerrada: erro = %v, queria ErrEnded", err)
	}
}

func TestTornarOrquestradoraComAChaveDesligadaRecusa(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	id := parada(t, m, dir)
	if err := m.SetOrquestracaoAutomatica(ctx, api.OrchAutoDesligada); err != nil {
		t.Fatal(err)
	}
	_, err := m.TornarOrquestradora(ctx, id, api.BecomeOrchestratorRequest{Motivo: "x"})
	var c *ConflictError
	if !errors.As(err, &c) {
		t.Fatalf("erro = %v, queria ConflictError (a chave global vale também em sessão já aberta)", err)
	}
	if x, _ := m.Get(ctx, id); x.Orchestrator {
		t.Error("virou orquestradora com a chave desligada")
	}
	// ligada de novo: passa
	_ = m.SetOrquestracaoAutomatica(ctx, api.OrchAutoPerguntar)
	if _, err := m.TornarOrquestradora(ctx, id, api.BecomeOrchestratorRequest{Motivo: "x"}); err != nil {
		t.Fatalf("modo perguntar: o daemon aceita (a pergunta ao dono é da instrução): %v", err)
	}
}

func TestOrquestracaoAutomaticaPadraoELimites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, _ := newMgr(t, "cat", nil)
	if got := m.OrquestracaoAutomatica(ctx); got != api.OrchAutoLigada {
		t.Errorf("padrão = %q, queria ligada", got)
	}
	var inv *InvalidError
	if err := m.SetOrquestracaoAutomatica(ctx, "talvez"); !errors.As(err, &inv) {
		t.Errorf("modo inválido: erro = %v", err)
	}
	_ = st.SetMeta(ctx, metaOrquestracaoAuto, "lixo")
	if got := m.OrquestracaoAutomatica(ctx); got != api.OrchAutoLigada {
		t.Errorf("valor desconhecido no banco = %q, queria o padrão ligada", got)
	}
	for _, modo := range []string{api.OrchAutoPerguntar, api.OrchAutoDesligada, api.OrchAutoLigada} {
		if err := m.SetOrquestracaoAutomatica(ctx, modo); err != nil {
			t.Fatal(err)
		}
		if got := m.OrquestracaoAutomatica(ctx); got != modo {
			t.Errorf("gravou %q, leu %q", modo, got)
		}
	}
}

// Desmarcar (decisão do dono) uma sessão que se marcou sozinha: limpa o motivo, revoga o token (o MCP carregado passa a receber 401,
// como antes do plano 58) e a sessão NÃO se marca de novo por conta própria: a decisão do dono vale mais que a triagem do modelo.
func TestDesmarcarSessaoAutomaticaRevogaELimpaEBloqueiaRemarcarSozinha(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var mu sync.Mutex
	var revogadas []string
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		o.OnRevoke = func(id string) { mu.Lock(); revogadas = append(revogadas, id); mu.Unlock() }
	})
	id := parada(t, m, dir)
	if _, err := m.TornarOrquestradora(ctx, id, api.BecomeOrchestratorRequest{Motivo: "duas frentes"}); err != nil {
		t.Fatal(err)
	}
	out, err := m.SetOrchestrator(ctx, id, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Orchestrator || out.OrchestratorReason != "" {
		t.Errorf("depois de desmarcar: orchestrator=%v reason=%q", out.Orchestrator, out.OrchestratorReason)
	}
	mu.Lock()
	n := len(revogadas)
	mu.Unlock()
	if n != 1 {
		t.Errorf("revogações = %d, queria 1", n)
	}
	var c *ConflictError
	if _, err := m.TornarOrquestradora(ctx, id, api.BecomeOrchestratorRequest{Motivo: "de novo"}); !errors.As(err, &c) {
		t.Fatalf("remarcar sozinha depois do dono desmarcar = %v, queria ConflictError", err)
	}
	if x, _ := m.Get(ctx, id); x.Orchestrator {
		t.Error("a sessão se remarcou contra a decisão do dono")
	}
	// o dono pode marcar à mão de novo
	if x, err := m.SetOrchestrator(ctx, id, true); err != nil || !x.Orchestrator {
		t.Fatalf("o dono marcar à mão = %v %v", x.Orchestrator, err)
	}
}

// Marcar à mão (dono) zera o motivo de uma marca anterior da própria sessão.
func TestMarcarAMaoNaoCarregaMotivo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	id := parada(t, m, dir)
	out, err := m.SetOrchestrator(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	if out.OrchestratorReason != "" {
		t.Errorf("marca manual não tem motivo, veio %q", out.OrchestratorReason)
	}
}

// Falha ao ler o ajuste (banco ocupado ou com erro de I/O) NÃO liga a orquestração: o dono pode tê-la desligado, e só "nunca
// ajustado" vale o padrão ligada (achado da revisão do plano 58).
func TestFalhaDeLeituraDoAjusteNaoLigaAOrquestracao(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	id := parada(t, m, dir)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if got := m.OrquestracaoAutomatica(ctx); got != api.OrchAutoDesligada {
		t.Errorf("com o banco indisponível = %q, queria desligada", got)
	}
	if _, err := m.TornarOrquestradora(ctx, id, api.BecomeOrchestratorRequest{Motivo: "x"}); err == nil {
		t.Error("marcou a sessão sem conseguir ler o banco")
	}
}
