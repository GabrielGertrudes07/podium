package session

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 108: a cota da conta acabou (StopFailure rate_limit) e a sessão continua sozinha em outra conta com folga.

type autoFake struct {
	mu         sync.Mutex
	dec        automacao.Decisao
	pedidos    []automacao.Pedido
	registrado int
}

func (a *autoFake) Decidir(_ context.Context, p automacao.Pedido) (automacao.Decisao, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pedidos = append(a.pedidos, p)
	return a.dec, nil
}
func (a *autoFake) Registrar(_ context.Context, _, _, _, _ string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.registrado++
	return nil
}
func (a *autoFake) n() (int, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.pedidos), a.registrado
}

// limiteDaConta faz o turno acabar por rate_limit: a sessão fica parada com limite_conta.
func limiteDaConta(t *testing.T, m *Manager, id string) {
	t.Helper()
	ctx := context.Background()
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, id, status.Event{Kind: status.Stop, Err: "rate_limit", ErrDetail: "You've hit your 5-hour limit"})
	waitFor(t, "parada por limite", func() bool {
		s, _ := m.Get(ctx, id)
		return s.Status == api.StatusParada && s.StoppedReason == StopLimiteConta
	})
}

func contaLivre(id string, ok bool, excluidas *[]string) ContaLivre {
	return func(_ context.Context, _, exclude string) (string, string, bool) {
		if excluidas != nil {
			*excluidas = append(*excluidas, exclude)
		}
		return id, "Conta " + id, ok
	}
}

func mgrCota(t *testing.T, a *autoFake, livre ContaLivre) (*Manager, string) {
	t.Helper()
	m, _, _, dir, _ := mgrMover(t, func(o *Options) { o.ContaLivre = livre })
	m.LigarAutomacao(a, nil)
	return m, dir
}

func TestCotaExecutoraComContaLivreMoveEContinuaUmaVez(t *testing.T) {
	t.Parallel()
	a := &autoFake{dec: automacao.Executar}
	m, dir := mgrCota(t, a, contaLivre("secundaria", true, nil))
	mae := parada(t, m, dir)
	if _, err := m.SetOrchestrator(context.Background(), mae, true); err != nil {
		t.Fatal(err)
	}
	f := novaFilha(t, m, dir, mae)
	limiteDaConta(t, m, f.ID)
	esperaNaConta(t, m, "secundaria", f.ID)
	if n := len(eventosDoTipo(t, m.st, f.ID, EventoTrocaCota)); n != 1 {
		t.Fatalf("eventos troca_cota = %d, quer 1", n)
	}
	waitFor(t, "o registro do porquê", func() bool { _, r := a.n(); return r == 1 })
	if p := a.pedidos[0]; p.Sessao != mae || p.Tipo != api.AutoTrocarConta {
		t.Errorf("pedido = %+v: o cartão da executora vai para a mãe", p)
	}
}

func TestCotaSemContaLivreNaoMove(t *testing.T) {
	t.Parallel()
	a := &autoFake{dec: automacao.Executar}
	m, dir := mgrCota(t, a, contaLivre("", false, nil))
	mae := parada(t, m, dir)
	m.SetOrchestrator(context.Background(), mae, true)
	f := novaFilha(t, m, dir, mae)
	conta := contaDe(m, f.ID)
	limiteDaConta(t, m, f.ID)
	time.Sleep(300 * time.Millisecond)
	if got := contaDe(m, f.ID); got != conta {
		t.Fatalf("conta = %q, quer %q (sem conta livre espera na mesma)", got, conta)
	}
	if n, _ := a.n(); n != 0 {
		t.Errorf("perguntou ao motor sem ter para onde ir (%d pedidos)", n)
	}
}

func TestCotaDoisStopFailureSeguidosNaoMovemDuasVezes(t *testing.T) {
	t.Parallel()
	a := &autoFake{dec: automacao.Executar}
	m, dir := mgrCota(t, a, contaLivre("secundaria", true, nil))
	mae := parada(t, m, dir)
	m.SetOrchestrator(context.Background(), mae, true)
	f := novaFilha(t, m, dir, mae)
	limiteDaConta(t, m, f.ID)
	esperaNaConta(t, m, "secundaria", f.ID)
	// de volta na janela: bate o limite de novo na conta nova
	limiteDaConta(t, m, f.ID)
	time.Sleep(300 * time.Millisecond)
	if n := len(eventosDoTipo(t, m.st, f.ID, EventoTrocaCota)); n != 1 {
		t.Fatalf("eventos troca_cota = %d, quer 1 (máx. 1 troca por janela)", n)
	}
	if got := contaDe(m, f.ID); got != "secundaria" {
		t.Fatalf("conta = %q: moveu uma segunda vez", got)
	}
}

func TestCotaOrquestradoraGeraCartaoNaPropriaSessaoENaoMoveSemAprovar(t *testing.T) {
	t.Parallel()
	a := &autoFake{dec: automacao.Perguntar}
	m, dir := mgrCota(t, a, contaLivre("secundaria", true, nil))
	mae := parada(t, m, dir)
	m.SetOrchestrator(context.Background(), mae, true)
	limiteDaConta(t, m, mae)
	waitFor(t, "o cartão", func() bool { n, _ := a.n(); return n == 1 })
	p := a.pedidos[0]
	if p.Sessao != mae || p.Alvo != mae+"@secundaria" {
		t.Fatalf("pedido = %+v, quer cartão na própria orquestradora com alvo sessão@conta", p)
	}
	time.Sleep(200 * time.Millisecond)
	if got := contaDe(m, mae); got == "secundaria" {
		t.Fatal("moveu sem o dono aprovar")
	}
	// o dono aprova: o Executor move
	if err := m.TrocarContaPorAutomacao(context.Background(), p.Alvo); err != nil {
		t.Fatal(err)
	}
	esperaNaConta(t, m, "secundaria", mae)
}

func TestCotaContaNaoElegivelNuncaEEscolhidaSozinha(t *testing.T) {
	t.Parallel()
	// O filtro vive em accounts.Livre (testado lá); aqui, a conta que o filtro nega nunca chega ao Mover: ok=false não move nem pergunta.
	a := &autoFake{dec: automacao.Executar}
	m, dir := mgrCota(t, a, contaLivre("marcada", false, nil))
	mae := parada(t, m, dir)
	m.SetOrchestrator(context.Background(), mae, true)
	f := novaFilha(t, m, dir, mae)
	limiteDaConta(t, m, f.ID)
	time.Sleep(300 * time.Millisecond)
	if got := contaDe(m, f.ID); got == "marcada" {
		t.Fatal("foi para conta que o filtro negou")
	}
}

// Plano 256: em 03/12 a cota da conta x1 acabou e nenhuma sessão trocou de conta com três contas Anthropic livres. A causa: o
// gancho recebia s.Agent ("claude"), e accounts.Livre compara com o provedor da conta ("anthropic"): nenhuma conta casava nunca. O
// fake abaixo filtra pelo provedor como o accounts.Livre real; o contaLivre acima ignora o argumento e por isso não pegava o defeito.
func TestCotaPedeContaLivreDoProvedorDaSessaoENaoDoAgente(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var pedidos []string
	porProvedor := func(_ context.Context, provider, _ string) (string, string, bool) {
		mu.Lock()
		pedidos = append(pedidos, provider)
		mu.Unlock()
		if provider != api.ProviderAnthropic {
			return "", "", false
		}
		return "secundaria", "Conta secundaria", true
	}
	a := &autoFake{dec: automacao.Executar}
	m, dir := mgrCota(t, a, porProvedor)
	mae := parada(t, m, dir)
	if _, err := m.SetOrchestrator(context.Background(), mae, true); err != nil {
		t.Fatal(err)
	}
	f := novaFilha(t, m, dir, mae)
	if f.Agent != api.AgentClaude {
		t.Fatalf("agente da filha = %q, o teste supõe %q", f.Agent, api.AgentClaude)
	}
	limiteDaConta(t, m, f.ID)
	waitFor(t, "o pedido de conta livre", func() bool { mu.Lock(); defer mu.Unlock(); return len(pedidos) > 0 })
	mu.Lock()
	got := pedidos[0]
	mu.Unlock()
	if got != api.ProviderAnthropic {
		t.Fatalf("ContaLivre recebeu provedor %q, quer %q (sessão do agente %s)", got, api.ProviderAnthropic, f.Agent)
	}
	esperaNaConta(t, m, "secundaria", f.ID)
}

func TestProvedorDoAgente(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ agente, quer string }{
		{api.AgentClaude, api.ProviderAnthropic},
		{api.AgentCodex, api.ProviderOpenAI},
		{"", api.ProviderAnthropic},
	} {
		if got := provedorDoAgente(c.agente); got != c.quer {
			t.Errorf("provedorDoAgente(%q) = %q, quer %q", c.agente, got, c.quer)
		}
	}
}
