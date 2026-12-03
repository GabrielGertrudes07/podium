package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 195: conferência de entrega (determinística) antes de encerrar a executora que reportou concluida=true.

// cenarioEntrega é o mundo falso de git, gh e do comando rápido que a conferência enxerga.
type cenarioEntrega struct {
	mu          sync.Mutex
	ahead, sujo string // saída de "git rev-list --count base..HEAD" e de "git status --porcelain"
	headLocal   string
	headPR      string // saída do gh pr view (headRefOid)
	rapidoCod   int
	rapidoSaida string
	rapidoRodou int
	resultadoOK bool
	enviados    []string
}

func (c *cenarioEntrega) rodar(_ context.Context, _ string, argv []string) (string, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch cmd := strings.Join(argv, " "); {
	case strings.HasPrefix(cmd, "git symbolic-ref"):
		return "", 1, nil
	case cmd == "git rev-parse --verify --quiet origin/main":
		return "", 0, nil
	case strings.HasPrefix(cmd, "git rev-list --count"):
		return c.ahead, 0, nil
	case cmd == "git status --porcelain":
		return c.sujo, 0, nil
	case cmd == "git rev-parse HEAD":
		return c.headLocal + "\n", 0, nil
	case strings.HasPrefix(cmd, "gh pr view 42"):
		return c.headPR + "\n", 0, nil
	case cmd == "scripts/teste-afetado.sh":
		c.rapidoRodou++
		return c.rapidoSaida, c.rapidoCod, nil
	}
	return "comando inesperado: " + strings.Join(argv, " "), 99, nil
}

func (c *cenarioEntrega) enviar(_ context.Context, _ string, texto string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.enviados = append(c.enviados, texto)
	return nil
}

func (c *cenarioEntrega) msgs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.enviados...)
}

func entregaOk() *cenarioEntrega {
	return &cenarioEntrega{ahead: "3\n", headLocal: "abc1234567", headPR: "abc1234567", resultadoOK: true}
}

// mgrEntrega monta o Manager com a conferência ligada, uma mãe e uma filha que já reportou concluida=true e parou.
func mgrEntrega(t *testing.T, c *cenarioEntrega, toml string) (*Manager, api.Session, api.Session) {
	t.Helper()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		o.ConcluirGrace = 20 * time.Second
		o.ResultadoPlano = func(context.Context, string) (bool, bool) { return c.resultadoOK, true }
		o.EntregaRodar = c.rodar
		o.EntregaEnviar = c.enviar
	})
	if toml != "" {
		if err := os.MkdirAll(filepath.Join(dir, ".podium"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, worktreeConfigPath), []byte(toml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	m.Apply(context.Background(), f.ID, status.Event{Kind: status.UserPrompt})
	relatarConcluida(t, m, f.ID)
	m.Apply(context.Background(), f.ID, status.Event{Kind: status.Stop})
	return m, o, f
}

func encerrada(m *Manager, id string) bool {
	s, _ := m.Get(context.Background(), id)
	return s.Status == api.StatusEncerrada
}

func TestConferenciaDeEntregaTabela(t *testing.T) {
	t.Parallel()
	const rapido = "[verificacao]\nrapido = \"scripts/teste-afetado.sh\"\n"
	casos := []struct {
		nome     string
		toml     string
		mut      func(*cenarioEntrega)
		devolve  string // trecho que a devolução precisa trazer ("" = deve encerrar)
		rapidoEm int    // vezes que o comando rápido deve ter rodado
	}{
		{"diff vazio devolve", "", func(c *cenarioEntrega) { c.ahead = "0\n" }, "sem commit nem diff novo", 0},
		{"PR com head diferente devolve", "", func(c *cenarioEntrega) { c.headPR = "fff9999999" }, "o head do PR #42", 0},
		{"Resultado vazio devolve", "", func(c *cenarioEntrega) { c.resultadoOK = false }, `"Resultado" do plano não foi preenchida`, 0},
		{"comando rápido falhando devolve", rapido, func(c *cenarioEntrega) { c.rapidoCod = 2; c.rapidoSaida = "FAIL pacote x" }, "saiu com código 2: FAIL pacote x", 1},
		{"tudo ok encerra", rapido, func(*cenarioEntrega) {}, "", 1},
		{"desligado por projeto não confere", "[verificacao]\nconferir = false\nrapido = \"scripts/teste-afetado.sh\"\n",
			func(c *cenarioEntrega) { c.ahead = "0\n"; c.resultadoOK = false; c.rapidoCod = 1 }, "", 0},
	}
	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			t.Parallel()
			c := entregaOk()
			tc.mut(c)
			m, _, f := mgrEntrega(t, c, tc.toml)
			n, err := m.ScanConcluded(context.Background(), time.Now().Add(time.Minute))
			if err != nil {
				t.Fatal(err)
			}
			if tc.devolve == "" {
				if n != 1 || !encerrada(m, f.ID) || len(c.msgs()) != 0 {
					t.Fatalf("n=%d encerrada=%v devoluções=%v; quer encerrar sem devolver", n, encerrada(m, f.ID), c.msgs())
				}
			} else {
				waitFor(t, "devolução enviada", func() bool { return len(c.msgs()) == 1 })
				if n != 0 || encerrada(m, f.ID) {
					t.Fatalf("n=%d encerrada=%v; quer sessão viva", n, encerrada(m, f.ID))
				}
				if got := c.msgs()[0]; !strings.Contains(got, tc.devolve) || !strings.Contains(got, "devolução 1/2") {
					t.Fatalf("devolução = %q; quer trecho %q", got, tc.devolve)
				}
			}
			if c.rapidoRodou != tc.rapidoEm {
				t.Errorf("comando rápido rodou %d vez(es), quer %d", c.rapidoRodou, tc.rapidoEm)
			}
		})
	}
}

// A mesma parada (relógio e varredura chamam os dois) conta uma devolução só; ao fim da 2ª, a 3ª falha avisa a mãe e mantém a sessão viva.
func TestConferenciaDeEntregaTerceiraFalhaAvisaAMae(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := entregaOk()
	c.ahead = "0\n"
	m, o, f := mgrEntrega(t, c, "")
	for i := 1; i <= MaxDevolucoesEntrega; i++ {
		m.ScanConcluded(ctx, time.Now().Add(time.Minute))
		m.ScanConcluded(ctx, time.Now().Add(2*time.Minute)) // mesma parada: não conta de novo
		waitFor(t, "devolução enviada", func() bool { return len(c.msgs()) == i })
		if len(tipos(eventosDaMae(t, m, o.ID), "child_stalled")) != 0 {
			t.Fatalf("a mãe foi avisada já na devolução %d", i)
		}
		time.Sleep(1100 * time.Millisecond) // a parada seguinte tem outro StoppedAt (resolução de 1 s)
		m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
		m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	}
	if got := len(c.msgs()); got != MaxDevolucoesEntrega {
		t.Fatalf("%d devoluções, quer %d", got, MaxDevolucoesEntrega)
	}
	if n, _ := m.ScanConcluded(ctx, time.Now().Add(time.Minute)); n != 0 || encerrada(m, f.ID) {
		t.Fatalf("n=%d encerrada=%v; a 3ª falha não encerra", n, encerrada(m, f.ID))
	}
	m.ScanConcluded(ctx, time.Now().Add(2*time.Minute)) // idempotente
	st := tipos(eventosDaMae(t, m, o.ID), "child_stalled")
	if len(st) != 1 || st[0].ChildID != f.ID || !strings.Contains(st[0].StoppedReason, "conferência de entrega falhou 3 vezes") {
		t.Fatalf("avisos da mãe = %+v; quer um child_stalled da conferência", st)
	}
	if len(c.msgs()) != MaxDevolucoesEntrega {
		t.Errorf("devolveu de novo depois do limite: %v", c.msgs())
	}
}

// Corrigida a falta numa nova parada, a conferência passa e a executora se encerra.
func TestConferenciaDeEntregaCorrigidaEncerra(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c := entregaOk()
	c.resultadoOK = false
	m, _, f := mgrEntrega(t, c, "")
	m.ScanConcluded(ctx, time.Now().Add(time.Minute))
	waitFor(t, "devolução enviada", func() bool { return len(c.msgs()) == 1 })
	c.mu.Lock()
	c.resultadoOK = true
	c.mu.Unlock()
	time.Sleep(1100 * time.Millisecond)
	m.Apply(ctx, f.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	if n, _ := m.ScanConcluded(ctx, time.Now().Add(time.Minute)); n != 1 || !encerrada(m, f.ID) {
		t.Fatalf("n=%d encerrada=%v; corrigida, a executora devia se encerrar", n, encerrada(m, f.ID))
	}
}

func TestLerVerificacao(t *testing.T) {
	t.Parallel()
	casos := []struct {
		nome, toml string
		quer       VerificacaoConfig
	}{
		{"sem arquivo", "", VerificacaoConfig{Conferir: true}},
		{"sem seção", "preparar = \"x\"\n", VerificacaoConfig{Conferir: true}},
		{"rapido", "[verificacao]\nrapido = \"scripts/teste-afetado.sh\"\n", VerificacaoConfig{Conferir: true, Rapido: "scripts/teste-afetado.sh"}},
		{"desligado", "[verificacao]\nconferir = false\n", VerificacaoConfig{Conferir: false}},
		{"junto com run", "[run]\ncomando = \"pnpm dev\"\n\n[verificacao]\nrapido = 'make t'\n", VerificacaoConfig{Conferir: true, Rapido: "make t"}},
		{"arquivo inválido vale o padrão", "[verificacao]\nconferir = talvez\n", VerificacaoConfig{Conferir: true}},
	}
	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			dir := t.TempDir()
			if tc.toml != "" {
				_ = os.MkdirAll(filepath.Join(dir, ".podium"), 0o755)
				_ = os.WriteFile(filepath.Join(dir, worktreeConfigPath), []byte(tc.toml), 0o644)
			}
			if got := LerVerificacao(dir); got != tc.quer {
				t.Fatalf("LerVerificacao = %+v, quer %+v", got, tc.quer)
			}
		})
	}
}
