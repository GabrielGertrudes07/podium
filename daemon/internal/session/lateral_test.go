package session

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 153 (pergunta lateral): CLI falso na borda; nenhum teste gasta dinheiro.

// cliFalso grava os argumentos em args.txt, cria <session-id>.jsonl ao lado da origem (o que o claude real faria) e responde o
// que `corpo` mandar. corpo roda em sh com $DIR (pasta do transcript) e $FORK (id do fork).
func cliFalso(t *testing.T, dir, corpo string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "claude")
	sh := "#!/bin/sh\nDIR=" + dir + "\necho \"$@\" > $DIR/args.txt\ncat > $DIR/stdin.txt\n" +
		"while [ $# -gt 0 ]; do [ \"$1\" = --session-id ] && FORK=$2; shift; done\ntouch $DIR/$FORK.jsonl\n" + corpo + "\n"
	if err := os.WriteFile(p, []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func hashArq(t *testing.T, p string) ([32]byte, int64) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b), int64(len(b))
}

func nJsonl(t *testing.T, dir string) int {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	return len(m)
}

// montaLateral cria a sessão com a conversa gravada (arquivo com conteúdo) e o contexto dado.
func montaLateral(t *testing.T, bin func(dir string) string, ctxTokens int64, mut func(*Options)) (m *Manager, st *store.Store, id, tdir string, fl *fakeLauncher) {
	t.Helper()
	tdir = t.TempDir()
	tem := map[string]bool{}
	var dir string
	m, fl, st, dir = newMgr(t, "cat", func(o *Options) {
		comTranscript(tdir, tem)(o)
		o.LateralBin = func(store.Session) (string, []string, error) { return bin(tdir), nil, nil }
		if mut != nil {
			mut(o)
		}
	})
	s, _, err := m.Create(context.Background(), req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	tem[s.ID] = true
	if err := os.WriteFile(filepath.Join(tdir, s.ID+".jsonl"), []byte(`{"msg":"conversa da origem"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.ApplyCost(context.Background(), api.CostUpdatedData{SessionID: s.ID, CostUSD: 1}, ctxTokens); err != nil {
		t.Fatal(err)
	}
	return m, st, s.ID, tdir, fl
}

func TestPerguntaLateralRespondeSemTocarNaOrigem(t *testing.T) {
	t.Parallel()
	ok := `echo '{"type":"result","is_error":false,"result":"a resposta","total_cost_usd":0.0123}'`
	m, st, id, tdir, _ := montaLateral(t, func(d string) string { return cliFalso(t, d, ok) }, 50_000, nil)
	src := filepath.Join(tdir, id+".jsonl")
	h0, n0 := hashArq(t, src)
	antes, _ := st.GetSession(context.Background(), id)
	nSess := len(mustList(t, m))

	out, err := m.PerguntaLateral(context.Background(), id, api.PerguntaLateralRequest{Pergunta: "o que é isto?"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Resposta != "a resposta" || out.CustoUSD != 0.0123 || out.Model != "haiku" || out.EstimativaUSD <= 0 || out.TetoUSD != LateralMaxUSDPadrao {
		t.Fatalf("resposta = %+v", out)
	}
	// origem intacta por hash e tamanho; contexto/custo da sessão não mudaram (custo à parte)
	if h1, n1 := hashArq(t, src); h1 != h0 || n1 != n0 {
		t.Fatal("o arquivo de sessão da origem mudou")
	}
	depois, _ := st.GetSession(context.Background(), id)
	if depois.CostUSD != antes.CostUSD || depois.ContextTokens != antes.ContextTokens || depois.Status != antes.Status {
		t.Fatalf("a sessão mudou: antes %+v depois %+v", antes, depois)
	}
	// fork efêmero: nada sobrou além da origem, e não virou sessão
	if n := nJsonl(t, tdir); n != 1 {
		t.Fatalf("jsonl no projeto = %d, quer só o da origem", n)
	}
	if got := len(mustList(t, m)); got != nSess {
		t.Fatalf("sessões = %d, quer %d (o fork não é sessão)", got, nSess)
	}
	// argumentos: fork, plan, modelo menor, teto, sem persistência; pergunta pelo stdin
	args, _ := os.ReadFile(filepath.Join(tdir, "args.txt"))
	for _, w := range []string{"--fork-session", "--resume " + src, "--permission-mode plan", "--model claude-haiku-5-5", "--max-budget-usd 0.5000", "--no-session-persistence"} {
		if !strings.Contains(string(args), w) {
			t.Errorf("args sem %q: %s", w, args)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(tdir, "stdin.txt")); strings.TrimSpace(string(b)) != "o que é isto?" {
		t.Errorf("stdin = %q", b)
	}
	// custo registrado separado, como evento da origem
	evs, _ := st.Events(context.Background(), id)
	achou := false
	for _, e := range evs {
		if e.Type == "pergunta_lateral" && strings.Contains(e.Data, "0.0123") {
			achou = true
		}
	}
	if !achou {
		t.Error("faltou o evento pergunta_lateral com o custo")
	}
}

func TestPerguntaLateralNaoInterrompeOTurnoDaOrigem(t *testing.T) {
	t.Parallel()
	ok := `echo '{"result":"x","total_cost_usd":0}'`
	m, _, id, _, fl := montaLateral(t, func(d string) string { return cliFalso(t, d, ok) }, 1000, nil)
	antes := len(fl.specs)
	if _, err := m.PerguntaLateral(context.Background(), id, api.PerguntaLateralRequest{Pergunta: "oi"}); err != nil {
		t.Fatal(err)
	}
	s, _ := m.Get(context.Background(), id)
	if s.Status == api.StatusEncerrada || len(fl.specs) != antes {
		t.Fatalf("a origem foi mexida: status %s", s.Status)
	}
}

func TestPerguntaLateralRecusasEErros(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	casos := []struct {
		nome     string
		corpo    string
		ctxTok   int64
		req      api.PerguntaLateralRequest
		mut      func(*Options)
		quer     string // trecho do erro
		lateral  bool   // espera *LateralError (422)
		semFork  bool   // CLI não deve ter rodado
		jsonlOK  bool
		timeout  time.Duration
		wantArgs bool
	}{
		{nome: "acima do teto de estimativa", corpo: `echo '{"result":"x"}'`, ctxTok: 5_000_000, req: api.PerguntaLateralRequest{Pergunta: "q", Model: "sonnet"}, quer: "custaria", lateral: true, semFork: true},
		{nome: "pergunta vazia", corpo: `echo '{}'`, ctxTok: 1000, req: api.PerguntaLateralRequest{Pergunta: "  "}, quer: "vazia", semFork: true},
		{nome: "modelo inválido", corpo: `echo '{}'`, ctxTok: 1000, req: api.PerguntaLateralRequest{Pergunta: "q", Model: "opus"}, quer: "haiku", semFork: true},
		{nome: "erro do claude limpa o fork", corpo: `echo '{"is_error":true,"result":"estourou o orçamento","total_cost_usd":0.5}'; exit 1`, ctxTok: 1000, req: api.PerguntaLateralRequest{Pergunta: "q"}, quer: "estourou o orçamento"},
		{nome: "saída que não é json limpa o fork", corpo: `echo lixo`, ctxTok: 1000, req: api.PerguntaLateralRequest{Pergunta: "q"}, quer: "falhou"},
		{nome: "timeout encerra e limpa o fork", corpo: `sleep 30`, ctxTok: 1000, req: api.PerguntaLateralRequest{Pergunta: "q"}, quer: "tempo limite",
			mut: func(o *Options) { o.LateralTimeout = 2 * time.Second }},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			t.Parallel()
			m, _, id, tdir, _ := montaLateral(t, func(d string) string { return cliFalso(t, d, c.corpo) }, c.ctxTok, c.mut)
			src := filepath.Join(tdir, id+".jsonl")
			h0, n0 := hashArq(t, src)
			_, err := m.PerguntaLateral(ctx, id, c.req)
			if err == nil || !strings.Contains(err.Error(), c.quer) {
				t.Fatalf("erro = %v, quer conter %q", err, c.quer)
			}
			var le *LateralError
			if errors.As(err, &le) != c.lateral {
				t.Fatalf("LateralError = %v, quer %v (%v)", errors.As(err, &le), c.lateral, err)
			}
			if _, e := os.Stat(filepath.Join(tdir, "args.txt")); c.semFork == (e == nil) {
				t.Fatalf("CLI rodou = %v, semFork = %v", e == nil, c.semFork)
			}
			if n := nJsonl(t, tdir); n != 1 {
				t.Fatalf("jsonl sobrando: %d (quer só a origem)", n)
			}
			if h1, n1 := hashArq(t, src); h1 != h0 || n1 != n0 {
				t.Fatal("o arquivo da origem mudou")
			}
		})
	}
}

func TestPerguntaLateralCodexEEstimar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, id, tdir, _ := montaLateral(t, func(d string) string { return cliFalso(t, d, `echo '{}'`) }, 100_000, nil)
	out, err := m.PerguntaLateral(ctx, id, api.PerguntaLateralRequest{Estimar: true, Model: "sonnet"})
	if err != nil || out.EstimativaUSD <= 0 || out.Resposta != "" || out.Model != "sonnet" {
		t.Fatalf("estimar = %+v, %v", out, err)
	}
	if _, e := os.Stat(filepath.Join(tdir, "args.txt")); e == nil {
		t.Fatal("estimar não pode rodar o CLI")
	}
	// Codex: 400 com motivo
	cr := req(t.TempDir())
	cr.Agent, cr.Model = "codex", "gpt-6.2-astra"
	cx, _, err := m.Create(ctx, cr, "", "")
	if err != nil {
		t.Skipf("não criou sessão Codex no teste: %v", err)
	}
	_, err = m.PerguntaLateral(ctx, cx.ID, api.PerguntaLateralRequest{Pergunta: "q"})
	var inv *InvalidError
	if !errors.As(err, &inv) || !strings.Contains(err.Error(), "Codex") {
		t.Fatalf("codex = %v, quer InvalidError citando o Codex", err)
	}
}

// Plano 159: timeout e cancelamento também gravam o evento de custo (desconhecido quando o claude não imprimiu nada) e as
// mensagens os distinguem.
func TestPerguntaLateralTimeoutECancelamentoRegistramEvento(t *testing.T) {
	t.Parallel()
	casos := []struct {
		nome, motivo, quer string
		cancelar           bool
	}{
		{"timeout", "tempo_limite", "tempo limite", false},
		{"cancelamento do cliente", "cancelada", "cancelada", true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			t.Parallel()
			m, st, id, _, _ := montaLateral(t, func(d string) string { return cliFalso(t, d, "sleep 30") }, 1000,
				func(o *Options) { o.LateralTimeout = 2 * time.Second })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if c.cancelar {
				time.AfterFunc(300*time.Millisecond, cancel)
			}
			_, err := m.PerguntaLateral(ctx, id, api.PerguntaLateralRequest{Pergunta: "q"})
			if err == nil || !strings.Contains(err.Error(), c.quer) {
				t.Fatalf("erro = %v, quer conter %q", err, c.quer)
			}
			if !c.cancelar && strings.Contains(err.Error(), "cancelada") || c.cancelar && strings.Contains(err.Error(), "tempo limite") {
				t.Fatalf("mensagem confunde timeout e cancelamento: %v", err)
			}
			evs, _ := st.Events(context.Background(), id)
			achou := false
			for _, e := range evs {
				if e.Type == "pergunta_lateral" && strings.Contains(e.Data, `"custo_desconhecido":true`) && strings.Contains(e.Data, `"motivo":"`+c.motivo+`"`) {
					achou = true
				}
			}
			if !achou {
				t.Fatalf("faltou o evento pergunta_lateral (%s) com custo desconhecido: %+v", c.motivo, evs)
			}
		})
	}
}
