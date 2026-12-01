package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 91.2: A (a executora com PR aberto reportado se encerra sozinha) e E (aviso sem decisão não acorda a mãe).

type autoFalsa struct {
	mu        sync.Mutex
	dec       automacao.Decisao
	pedidos   []automacao.Pedido
	registros []string
}

func (a *autoFalsa) Decidir(_ context.Context, p automacao.Pedido) (automacao.Decisao, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pedidos = append(a.pedidos, p)
	return a.dec, nil
}

func (a *autoFalsa) Registrar(_ context.Context, sessao, esforco, tipo, porque string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.registros = append(a.registros, tipo+"|"+sessao+"|"+porque)
	return nil
}

func (a *autoFalsa) nRegistros() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.registros)
}

// filhaComPRPronto leva uma filha até: trabalhando, relato "PR aberto" com o PR, parada.
func filhaComPRPronto(t *testing.T, m *Manager, dir, mae string) string {
	t.Helper()
	ctx := context.Background()
	f := novaFilha(t, m, dir, mae)
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	if err := m.ReportStatus(ctx, f.ID, api.ReportRequest{Etapa: "PR aberto, pronto para integração", PR: "#42"}); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	return f.ID
}

func optsPR(a Automacao, pr func(context.Context, string) (*git.PRInfo, error)) func(*Options) {
	return func(o *Options) {
		o.ConcluirGrace = time.Hour // só o concluirSeCabe manual age
		o.Automacao = a
		o.PRState = pr
		o.PRTimeout = 100 * time.Millisecond
	}
}

func prFixo(state string, n int) func(context.Context, string) (*git.PRInfo, error) {
	return func(context.Context, string) (*git.PRInfo, error) { return &git.PRInfo{Number: n, State: state}, nil }
}

func TestEncerraPorPRSoComPRAbertoOuMergeado(t *testing.T) {
	t.Parallel()
	casos := []struct {
		nome   string
		pr     func(context.Context, string) (*git.PRInfo, error)
		encerr bool
	}{
		{"OPEN", prFixo("aberto", 42), true},
		{"MERGED", prFixo("mergeado", 42), true},
		{"CLOSED", prFixo("fechado", 42), false},
		{"outro PR na branch", prFixo("aberto", 7), false},
		{"sem PR", func(context.Context, string) (*git.PRInfo, error) { return nil, nil }, false},
		{"gh com erro", func(context.Context, string) (*git.PRInfo, error) { return nil, errors.New("gh falhou") }, false},
		{"gh que não responde (timeout)", func(ctx context.Context, _ string) (*git.PRInfo, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ctx := context.Background()
			auto := &autoFalsa{dec: automacao.Executar}
			m, _, st, dir := newMgr(t, "cat", optsPR(auto, c.pr))
			o := novaOrq(t, m, dir)
			id := filhaComPRPronto(t, m, dir, o.ID)
			got := m.concluirSeCabe(ctx, id, time.Now().Add(2*time.Hour))
			row, _ := st.GetSession(ctx, id)
			if got != c.encerr || (row.EndedAt != nil) != c.encerr {
				t.Fatalf("encerrou=%v ended=%v, quer %v", got, row.EndedAt != nil, c.encerr)
			}
			if c.encerr && (auto.nRegistros() != 1 || !strings.Contains(auto.registros[0], "#42") || !strings.Contains(auto.registros[0], "gh confirma")) {
				t.Errorf("o porquê (relato e PR) não foi registrado: %v", auto.registros)
			}
			if !c.encerr && auto.nRegistros() != 0 {
				t.Errorf("registrou um encerramento que não houve: %v", auto.registros)
			}
		})
	}
}

func TestPRProntoDentroDaGracaNaoEncerra(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	auto := &autoFalsa{dec: automacao.Executar}
	m, _, _, dir := newMgr(t, "cat", optsPR(auto, prFixo("aberto", 42)))
	o := novaOrq(t, m, dir)
	id := filhaComPRPronto(t, m, dir, o.ID)
	if m.concluirSeCabe(ctx, id, time.Now().Add(5*time.Second)) {
		t.Fatal("encerrou dentro da graça")
	}
}

func TestFilhaQueVoltouATrabalharNaGracaNaoEEncerrada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	auto := &autoFalsa{dec: automacao.Executar}
	m, _, _, dir := newMgr(t, "cat", optsPR(auto, prFixo("aberto", 42)))
	o := novaOrq(t, m, dir)
	id := filhaComPRPronto(t, m, dir, o.ID)
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt}) // a mãe mandou mais trabalho
	if m.concluirSeCabe(ctx, id, time.Now().Add(2*time.Hour)) {
		t.Fatal("encerrou a filha que está trabalhando")
	}
	m.Apply(ctx, id, status.Event{Kind: status.Stop}) // parou de novo, sem novo relato de PR pronto
	if m.concluirSeCabe(ctx, id, time.Now().Add(2*time.Hour)) {
		t.Fatal("o relato de PR pronto anterior ao novo trabalho ainda valeu")
	}
}

func TestPreferenciaNaoEPerguntarNaoEncerram(t *testing.T) {
	t.Parallel()
	for _, dec := range []automacao.Decisao{automacao.Nao, automacao.Perguntar} {
		ctx := context.Background()
		auto := &autoFalsa{dec: dec}
		m, _, st, dir := newMgr(t, "cat", optsPR(auto, prFixo("aberto", 42)))
		o := novaOrq(t, m, dir)
		id := filhaComPRPronto(t, m, dir, o.ID)
		if m.concluirSeCabe(ctx, id, time.Now().Add(2*time.Hour)) {
			t.Fatalf("%s: encerrou", dec)
		}
		if row, _ := st.GetSession(ctx, id); row.EndedAt != nil || auto.nRegistros() != 0 {
			t.Fatalf("%s: a sessão foi encerrada ou registrada", dec)
		}
		if len(auto.pedidos) != 1 || auto.pedidos[0].Tipo != api.AutoEncerrarConcluida || auto.pedidos[0].Sessao != o.ID || auto.pedidos[0].Alvo != id {
			t.Fatalf("%s: o pedido ao motor veio errado: %+v", dec, auto.pedidos)
		}
	}
}

func TestExecutorDoDonoEncerraSoSeAindaParada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", optsPR(&autoFalsa{dec: automacao.Perguntar}, prFixo("aberto", 42)))
	o := novaOrq(t, m, dir)
	id := filhaComPRPronto(t, m, dir, o.ID)
	if err := m.EncerrarPorAutomacao(ctx, id); err != nil {
		t.Fatal(err)
	}
	if row, _ := st.GetSession(ctx, id); row.EndedAt == nil {
		t.Fatal("o dono aprovou e a sessão não foi encerrada")
	}
	if err := m.EncerrarPorAutomacao(ctx, id); err == nil {
		t.Fatal("encerrar de novo devia avisar que não há nada a fazer")
	}
}

func TestRelatoDePRClassifica(t *testing.T) {
	t.Parallel()
	tab := []struct {
		pr, etapa string
		ok        bool
	}{
		{"#42", "PR aberto, pronto para integração", true},
		{"https://github.com/o/r/pull/42", "pull request criado", true},
		{"#42", "integração: aguardando a integradora", true},
		{"", "aguardando a integradora", true}, // serve ao aviso, não ao encerramento
		{"#42", "implementei o item 2", false},
		{"", "PR aberto", false}, // etapa de PR sem PR relatado não vale
	}
	for _, c := range tab {
		_, ok := relatoDePR(c.pr, c.etapa)
		if ok != c.ok {
			t.Errorf("relatoDePR(%q,%q) = %v, quer %v", c.pr, c.etapa, ok, c.ok)
		}
	}
	for s, n := range map[string]int{"42": 42, "#42": 42, "https://github.com/o/r/pull/117": 117, "sem número": 0} {
		if got := numeroPR(s); got != n {
			t.Errorf("numeroPR(%q) = %d, quer %d", s, got, n)
		}
	}
}

func TestClassificarAviso(t *testing.T) {
	t.Parallel()
	tab := []struct {
		estado string
		pronto bool
		want   destinoAviso
	}{
		{avParada, true, soRegistrar},
		{avStalled, true, soRegistrar},
		{avParada, false, acordar}, // parada sem relato acorda
		{avStalled, false, acordar},
		{avConcluida, true, acordar},
		{avEncerrada, true, acordar},
		{avSinal, true, acordar},
		{avPermissao, true, acordar}, // precisa_voce/bloqueio nunca é silenciado
		{avEsforco, true, acordar},
	}
	for _, c := range tab {
		if got := classificarAviso(c.estado, c.pronto); got != c.want {
			t.Errorf("classificarAviso(%s, %v) = %v, quer %v", c.estado, c.pronto, got, c.want)
		}
	}
}

func TestParadaComPRProntoNaoAcordaAMaeMasFicaNoCOORDENACAO(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var mu sync.Mutex
	var linhas []string
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		optsPush(o)
		o.ConcluirGrace = time.Hour
		o.Coordenar = func(_ context.Context, _, _, linha string) error {
			mu.Lock()
			linhas = append(linhas, linha)
			mu.Unlock()
			return nil
		}
	})
	o := novaOrq(t, m, dir)
	id := filhaComPRPronto(t, m, dir, o.ID)
	waitFor(t, "a linha no COORDENACAO", func() bool { mu.Lock(); defer mu.Unlock(); return len(linhas) > 0 })
	time.Sleep(300 * time.Millisecond) // passa do debounce: se fosse acordar, já teria escrito
	if strings.Contains(saidaDaMae(t, m, o.ID), "[Podium]") {
		t.Fatal("acordou a mãe por uma parada que não pede decisão")
	}
	mu.Lock()
	if !strings.Contains(linhas[0], "PR #42") || !strings.Contains(linhas[0], "não foi acordada") {
		t.Errorf("linha do COORDENACAO sem o porquê: %q", linhas[0])
	}
	mu.Unlock()
	evs, _, err := m.ChildEvents(ctx, o.ID, ChildEventsOpts{Peek: true})
	if err != nil {
		t.Fatal(err)
	}
	var viu bool
	for _, e := range evs {
		if e.Kind == "child_state" && e.ChildID == id && e.To == api.StatusParada {
			viu = true
		}
	}
	if !viu {
		t.Errorf("a parada sumiu do child-events: %+v", evs)
	}
}
