package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 109: vigia de CI do PR reportado (gh falso na borda).

type ghCI struct {
	mu       sync.Mutex
	chamadas []string
	resp     func(args []string) (string, error)
}

func (g *ghCI) Run(ctx context.Context, _ string, _ string, args ...string) (string, error) {
	g.mu.Lock()
	g.chamadas = append(g.chamadas, strings.Join(args, " "))
	g.mu.Unlock()
	return g.resp(args)
}

func (g *ghCI) n(prefixo string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := 0
	for _, s := range g.chamadas {
		if strings.HasPrefix(s, prefixo) {
			c++
		}
	}
	return c
}

const tokenFalso = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"

func ghComChecks(bucket string) *ghCI {
	return &ghCI{resp: func(a []string) (string, error) {
		switch a[0] + " " + a[1] {
		case "pr view":
			return `{"state":"OPEN","headRefOid":"abc123def456"}`, nil
		case "pr checks":
			return `[{"name":"build","bucket":"` + bucket + `","link":"https://github.com/o/r/actions/runs/99/job/1"}]`, nil
		case "run view":
			return "linha antiga\nFAIL TestX\nGITHUB_TOKEN=" + tokenFalso + "\nexit 1\n", nil
		}
		return "", errors.New("inesperado")
	}}
}

func optsCI(g *ghCI, extra func(*Options)) func(*Options) {
	return func(o *Options) {
		o.PRVigias = true
		o.GH = g
		o.CIRecuos = []time.Duration{5 * time.Millisecond}
		o.CIPeriodo = 5 * time.Millisecond
		o.CITimeout = 200 * time.Millisecond
		o.ConcluirGrace = time.Hour
		if extra != nil {
			extra(o)
		}
	}
}

func TestCIFalhouAvisaAExecutoraVivaUmaVezSoESemSegredo(t *testing.T) {
	t.Parallel()
	g := ghComChecks("fail")
	m, _, _, dir := newMgr(t, "cat", optsCI(g, nil))
	o := novaOrq(t, m, dir)
	id := filhaComPRPronto(t, m, dir, o.ID)
	waitFor(t, "a mensagem de CI chegar", func() bool { return strings.Contains(saidaDaMae(t, m, id), "O CI do PR #42 falhou") })
	time.Sleep(150 * time.Millisecond) // várias rodadas depois: a mesma falha (PR+sha+check) não repete
	if n := g.n("run view"); n != 1 {
		t.Errorf("leu o log %d vezes, quer 1 (aviso duplicado)", n)
	}
	out := saidaDaMae(t, m, id)
	if !strings.Contains(out, `check "build"`) || !strings.Contains(out, "FAIL TestX") {
		t.Errorf("falta o nome do check ou o log: %q", out)
	}
	if strings.Contains(out, tokenFalso) {
		t.Error("o token vazou na mensagem")
	}
}

func TestCIVerdeSoRegistraENaoAvisa(t *testing.T) {
	t.Parallel()
	g := ghComChecks("pass")
	m, _, _, dir := newMgr(t, "cat", optsCI(g, nil))
	o := novaOrq(t, m, dir)
	id := filhaComPRPronto(t, m, dir, o.ID)
	waitFor(t, "o vigia acabar", func() bool {
		m.ciMu.Lock()
		defer m.ciMu.Unlock()
		return len(m.ciAtivos) == 0 && g.n("pr checks") > 0
	})
	if strings.Contains(saidaDaMae(t, m, id), "[Podium] O CI") {
		t.Error("avisou com o CI verde")
	}
	if g.n("run view") != 0 {
		t.Error("leu log de CI verde")
	}
	if l := m.ciLer(context.Background()); len(l) != 0 {
		t.Errorf("vigia verde continua gravado: %v", l)
	}
}

func TestCIFalhouComExecutoraEncerradaViraCartao(t *testing.T) {
	t.Parallel()
	g := ghComChecks("fail")
	var mu sync.Mutex
	var cartoes []string
	m, _, _, dir := newMgr(t, "cat", optsCI(g, func(o *Options) {
		o.CIRecuos = []time.Duration{300 * time.Millisecond}
		o.PedirReaberturaCI = func(_ context.Context, mae, cmd, chave string) (api.QueueItem, bool, error) {
			mu.Lock()
			cartoes = append(cartoes, mae+"|"+cmd)
			mu.Unlock()
			return api.QueueItem{ID: "q1"}, true, nil
		}
	}))
	o := novaOrq(t, m, dir)
	id := filhaComPRPronto(t, m, dir, o.ID)
	if err := m.End(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "o cartão", func() bool { mu.Lock(); defer mu.Unlock(); return len(cartoes) > 0 })
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(cartoes) != 1 || !strings.HasPrefix(cartoes[0], o.ID+"|CI falhou no PR #42 (build): reabrir a executora? [executora "+id+"]") {
		t.Fatalf("cartões = %q", cartoes)
	}
}

func TestCIFalhouAprovarOCartaoReabreAExecutora(t *testing.T) {
	t.Parallel()
	m, _, st, dir := newMgr(t, "cat", nil)
	o := novaOrq(t, m, dir)
	id := filhaComPRPronto(t, m, dir, o.ID)
	if err := m.End(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	cmd := "CI falhou no PR #42 (build): reabrir a executora? [executora " + id + "]"
	m.CIFalhouDecidida(api.QueueItem{Kind: api.QueueAutomacao, Command: cmd, Status: api.QueueNegado, DecidedBy: "dono"})
	m.CIFalhouDecidida(api.QueueItem{Kind: api.QueueAutomacao, Command: cmd, Status: api.QueueAprovado, DecidedBy: "automatico"})
	time.Sleep(100 * time.Millisecond)
	if x, _ := st.GetSession(context.Background(), id); x.EndedAt == nil {
		t.Fatal("reabriu sem decisão de aprovar do dono")
	}
	m.CIFalhouDecidida(api.QueueItem{Kind: api.QueueAutomacao, Command: cmd, Status: api.QueueAprovado, DecidedBy: "dono"})
	waitFor(t, "reabrir", func() bool { x, _ := st.GetSession(context.Background(), id); return x.EndedAt == nil })
}

func TestCITimeoutDoGHNaoDerrubaOVigia(t *testing.T) {
	t.Parallel()
	base := ghComChecks("fail")
	var primeira sync.Once
	g := &ghCI{resp: base.resp}
	travado := &ghTravaUmaVez{ghCI: g, once: &primeira}
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		optsCI(g, nil)(o)
		o.GH = travado
		o.CITimeout = 30 * time.Millisecond
	})
	o := novaOrq(t, m, dir)
	id := filhaComPRPronto(t, m, dir, o.ID)
	waitFor(t, "o aviso depois do timeout", func() bool { return strings.Contains(saidaDaMae(t, m, id), "O CI do PR #42 falhou") })
}

type ghTravaUmaVez struct {
	*ghCI
	once *sync.Once
}

func (g *ghTravaUmaVez) Run(ctx context.Context, dir, name string, args ...string) (string, error) {
	travou := false
	g.once.Do(func() { travou = true })
	if travou {
		<-ctx.Done() // o gh não responde: só o prazo da chamada o solta
		return "", ctx.Err()
	}
	return g.ghCI.Run(ctx, dir, name, args...)
}

func TestCISemCIOuGHAusenteNaoAvisaNemTrava(t *testing.T) {
	t.Parallel()
	g := &ghCI{resp: func(a []string) (string, error) {
		if a[1] == "view" {
			return `{"state":"OPEN","headRefOid":"abc"}`, nil
		}
		return "", errors.New(`gh: executable file not found`) // gh ausente
	}}
	m, _, _, dir := newMgr(t, "cat", optsCI(g, nil))
	o := novaOrq(t, m, dir)
	id := filhaComPRPronto(t, m, dir, o.ID)
	waitFor(t, "várias rodadas", func() bool { return g.n("pr checks") >= 3 })
	if strings.Contains(saidaDaMae(t, m, id), "[Podium] O CI") {
		t.Error("avisou sem saber do CI")
	}
}

func TestCIReinicioDoDaemonRetomaVigiasPendentes(t *testing.T) {
	t.Parallel()
	g := ghComChecks("pending")
	m, _, st, dir := newMgr(t, "cat", optsCI(g, nil))
	o := novaOrq(t, m, dir)
	filhaComPRPronto(t, m, dir, o.ID)
	waitFor(t, "o vigia gravado", func() bool { return len(m.ciLer(context.Background())) == 1 })
	m.Shutdown() // "reinício": os vigias param, mas ficam gravados
	g2 := ghComChecks("pending")
	m2 := New(st, Options{Launcher: &fakeLauncher{script: "cat"}, GH: g2, CIRecuos: []time.Duration{5 * time.Millisecond}, CIPeriodo: 5 * time.Millisecond})
	t.Cleanup(m2.Shutdown)
	if n := m2.RetomarVigiasCI(context.Background()); n != 1 {
		t.Fatalf("retomou %d vigias, quer 1", n)
	}
	waitFor(t, "o vigia retomado consultar o gh", func() bool { return g2.n("pr checks 42") > 0 })
}
