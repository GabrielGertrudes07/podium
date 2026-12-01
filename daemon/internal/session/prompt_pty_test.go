package session

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 57 (G): o prompt inicial vai pelo PTY depois do SessionStart, nunca pelo argv.

func TestPromptInicialSoChegaDepoisDoSessionStart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		o.PromptReady = 10 * time.Second // o prazo não pode ser o que entrega neste teste
		o.PromptSettle = 20 * time.Millisecond
	})
	r := req(dir)
	r.Prompt = "rode scripts/preflight.sh"
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := m.Attach(ctx, s.ID)
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(output(p), "preflight") {
		t.Fatal("o prompt foi colado antes de o agente avisar que está pronto (SessionStart)")
	}
	if got := statusOf(m, s.ID); got != "ativa" {
		t.Errorf("status enquanto espera o agente = %q, quer ativa (o turno já foi pedido)", got)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.SessionStart})
	waitFor(t, "prompt colado no PTY depois do SessionStart", func() bool { return strings.Contains(output(p), "rode scripts/preflight.sh") })
}

func TestPromptInicialEntregaNoPrazoSeOAgenteNuncaAvisa(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.PromptReady = 150 * time.Millisecond })
	r := req(dir)
	r.Prompt = "oi do prazo"
	s, _, _ := m.Create(ctx, r, "", "")
	p, _ := m.Attach(ctx, s.ID)
	waitFor(t, "entrega pelo prazo", func() bool { return strings.Contains(output(p), "oi do prazo") })
}

func TestPromptDeVariasLinhasVaiComoColagem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) { o.PromptReady = 50 * time.Millisecond })
	r := req(dir)
	r.Prompt = "linha 1\nlinha 2"
	s, _, _ := m.Create(ctx, r, "", "")
	p, _ := m.Attach(ctx, s.ID)
	waitFor(t, "colagem entregue", func() bool {
		o := output(p)
		return strings.Contains(o, "linha 2") && strings.Contains(o, "[201~")
	})
	if !strings.Contains(output(p), "[200~linha 1") {
		t.Errorf("várias linhas têm de ir entre as marcas de colagem: %q", output(p))
	}
}

func TestProcessoRealNaoTemOPromptNoArgv(t *testing.T) {
	t.Parallel()
	// O argv que o `ps`/`pkill -f` enxergam é o do Command do launcher; o Manager não pode devolvê-lo ao argv.
	ctx := context.Background()
	m, fl, _, dir := newMgr(t, "cat", func(o *Options) { o.PromptReady = 50 * time.Millisecond })
	r := req(dir)
	r.Prompt = "pkill -f scripts/preflight.sh"
	s, _, _ := m.Create(ctx, r, "", "")
	m.mu.Lock()
	l := m.live[s.ID]
	m.mu.Unlock()
	if l == nil {
		t.Fatal("sem processo vivo")
	}
	argv := l.proc.(*PTYRunner).cmd.Args
	for _, a := range argv {
		if strings.Contains(a, "preflight") {
			t.Fatalf("o prompt apareceu no argv do processo: %q", argv)
		}
	}
	if fl.last().Prompt != r.Prompt {
		t.Errorf("o Spec ainda carrega o prompt para o Manager entregar: %q", fl.last().Prompt)
	}
}

// Com o claude real o prompt colado logo depois do SessionStart às vezes se perdia (campo vazio, sem hook de confirmação).
// A entrega confere por evento: sem UserPromptSubmit reforça com o Enter e, se ainda assim nada, cola de novo.
func mgrPromptCru(t *testing.T, mut func(*Options)) (*Manager, string, string) {
	t.Helper()
	dir := t.TempDir()
	recebido := filepath.Join(dir, "recebido.bin")
	m, _, _, _ := newMgr(t, "stty raw -echo; cat >> "+recebido, func(o *Options) {
		o.PromptReady = 30 * time.Millisecond
		o.PromptRetry = 150 * time.Millisecond
		if mut != nil {
			mut(o)
		}
	})
	return m, dir, recebido
}

func TestPromptSemConfirmacaoReforcaComEnterEDepoisColaDeNovo(t *testing.T) {
	t.Parallel()
	m, dir, recebido := mgrPromptCru(t, nil)
	r := req(dir)
	r.Prompt = "faça X"
	if _, _, err := m.Create(context.Background(), r, "", ""); err != nil {
		t.Fatal(err)
	}
	// 1ª tentativa: texto + Enter; 2ª: só o Enter; 3ª: texto + Enter de novo (nenhum hook confirmou)
	waitFor(t, "as três entregas", func() bool {
		return strings.Count(recebeu(recebido), "faça X") == 2 && strings.Count(recebeu(recebido), "\r") == 3
	})
	if got := recebeu(recebido); got != "faça X\r"+"\r"+"faça X\r" {
		t.Fatalf("sequência recebida = %q, quer texto+Enter, Enter, texto+Enter", got)
	}
	time.Sleep(400 * time.Millisecond)
	if n := strings.Count(recebeu(recebido), "faça X"); n != 2 {
		t.Fatalf("depois das tentativas nada mais pode ser enviado (texto apareceu %d vezes)", n)
	}
}

func TestPromptConfirmadoNaoRecebeReforco(t *testing.T) {
	t.Parallel()
	m, dir, recebido := mgrPromptCru(t, nil)
	r := req(dir)
	r.Prompt = "faça Y"
	s, _, err := m.Create(context.Background(), r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "o prompt", func() bool { return strings.Contains(recebeu(recebido), "faça Y\r") })
	m.Apply(context.Background(), s.ID, status.Event{Kind: status.UserPrompt}) // o hook UserPromptSubmit chegou
	time.Sleep(500 * time.Millisecond)
	if got := recebeu(recebido); got != "faça Y\r" {
		t.Fatalf("com o turno confirmado nada mais pode ser enviado: %q", got)
	}
}
