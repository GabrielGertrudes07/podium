package accounts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

// cofreFalso troca o `security` por um script que imprime o JSON do arquivo devolvido (o "Keychain" do teste). Escrever no arquivo
// muda o que o daemon lê na próxima consulta, como quando o claude grava o token renovado.
func cofreFalso(t *testing.T) (escrever func(token string, expira time.Time)) {
	t.Helper()
	d := t.TempDir()
	arq := filepath.Join(d, "cred.json")
	script := "#!/bin/sh\ncase \"$*\" in *-w*) cat " + arq + " ;; *) exit 0 ;; esac\n"
	p := filepath.Join(d, "security")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := securityBin
	securityBin = p
	t.Cleanup(func() { securityBin = old })
	return func(token string, expira time.Time) {
		j := fmt.Sprintf(`{"claudeAiOauth":{"accessToken":%q,"refreshToken":"rt-nunca-usado-pelo-daemon","expiresAt":%d}}`, token, expira.UnixMilli())
		if err := os.WriteFile(arq, []byte(j), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// fetcherDeToken lê o token pela função do Service (o caminho real do HTTPFetcher) e só aceita o token "bom".
type fetcherDeToken struct {
	tok   func(context.Context, string) (string, error)
	calls atomic.Int32
}

func (f *fetcherDeToken) Fetch(ctx context.Context, a string) (cost.QuotaUsage, error) {
	tok, err := f.tok(ctx, a)
	if err != nil {
		return cost.QuotaUsage{}, err
	}
	f.calls.Add(1)
	if tok != "bom" {
		return cost.QuotaUsage{}, fmt.Errorf("%w (401)", cost.ErrNotLoggedIn)
	}
	r5, r7 := t0.Add(2*time.Hour), t0.Add(48*time.Hour)
	return cost.QuotaUsage{FiveHour: cost.Janela{UsedPct: 30, ResetsAt: &r5}, SevenDay: cost.Janela{UsedPct: 60, ResetsAt: &r7}}, nil
}

// svcComRenovador monta o Service com o cofre falso, o fetcher que passa pelo KeychainToken e um Renovador cujo "claude" é run.
func svcComRenovador(t *testing.T, run func(ctx context.Context, dir string) error) (*Service, *clock, func(string, time.Time), *fetcherDeToken) {
	t.Helper()
	cs, err := cost.Open(filepath.Join(t.TempDir(), "mesa.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.Migrate(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	escrever := cofreFalso(t)
	clk := &clock{t: t0}
	f := &fetcherDeToken{}
	s := &Service{Reg: NewMemory(map[string]Entry{"conta-a": {Name: "conta-a", ClaudeConfigDir: "/contas/conta-a"}}), Now: clk.now}
	s.Quota = &cost.QuotaCache{Store: cs, Fetcher: f, Now: clk.now}
	s.Renovador = &Renovador{Run: run, Now: clk.now}
	f.tok = s.KeychainToken()
	return s, clk, escrever, f
}

// Plano 72 (B): conta-a e conta-c estavam logados, mas o token de acesso tinha vencido havia 19 h (ninguém usou a conta, e só o claude
// renova). O daemon consultava com o token vencido, levava 401 e mostrava a cota de ontem. Agora: token vencido não vai ao provedor, o
// daemon pede ao próprio claude da conta para renovar (uma vez, mesmo com várias leituras ao mesmo tempo), e a leitura seguinte vem boa.
func TestTokenVencidoRenovaPeloClaudeUmaVezEACotaVolta(t *testing.T) {
	var rodou atomic.Int32
	var dirVisto atomic.Value
	var escrever func(string, time.Time)
	liberar := make(chan struct{})
	s, clk, esc, f := svcComRenovador(t, func(_ context.Context, dir string) error {
		rodou.Add(1)
		dirVisto.Store(dir)
		<-liberar
		escrever("bom", t0.Add(8*time.Hour)) // o claude grava o token novo no Keychain
		return nil
	})
	escrever = esc
	escrever("vencido", t0.Add(-19*time.Hour))

	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.List(ctx()) }()
	}
	wg.Wait()
	a := byID(s.List(ctx()))["conta-a"]
	if a.QuotaReason != api.QuotaReasonRenewing || a.Quota != api.QuotaDegradada {
		t.Fatalf("durante a renovação: motivo=%q cota=%q; quer %q", a.QuotaReason, a.Quota, api.QuotaReasonRenewing)
	}
	if f.calls.Load() != 0 {
		t.Fatalf("token vencido não pode ir ao provedor: %d consultas", f.calls.Load())
	}
	close(liberar)
	s.Renovador.Esperar()
	if rodou.Load() != 1 || dirVisto.Load() != "/contas/conta-a" {
		t.Fatalf("renovação: rodou %d vezes na pasta %v; quer 1 vez em /contas/conta-a", rodou.Load(), dirVisto.Load())
	}
	clk.add(time.Second) // bem antes do fim do recuo: a renovação liberou a consulta
	a = byID(s.List(ctx()))["conta-a"]
	if a.Quota != api.QuotaOK || a.QuotaReason != "" || a.Window5h.UsedPct != 30 {
		t.Fatalf("depois da renovação: %+v", a)
	}
}

// Se o claude não conseguiu renovar (refresh token vencido ou revogado), a tela precisa pedir login de novo, e o daemon não fica
// chamando o claude a cada leitura: no máximo uma tentativa por Intervalo.
func TestRenovacaoQueFalhaPedeLoginENaoRepeteAntesDoIntervalo(t *testing.T) {
	var rodou atomic.Int32
	s, clk, escrever, _ := svcComRenovador(t, func(context.Context, string) error {
		rodou.Add(1)
		return errors.New("Invalid API key · Please run /login")
	})
	escrever("vencido", t0.Add(-time.Hour))
	s.List(ctx())
	s.Renovador.Esperar()
	for i := 0; i < 3; i++ {
		clk.add(2*time.Hour - time.Minute) // passa o recuo de login a cada volta (5 h 57 min no total, dentro do intervalo)
		a := byID(s.List(ctx()))["conta-a"]
		s.Renovador.Esperar()
		if a.QuotaReason != api.QuotaReasonLoginExpired {
			t.Fatalf("volta %d: motivo=%q; quer %q (pedir login de novo)", i, a.QuotaReason, api.QuotaReasonLoginExpired)
		}
	}
	if rodou.Load() != 1 {
		t.Fatalf("o claude rodou %d vezes em 5 h 57 min; quer 1 (trava do dono: no máximo 1 vez por conta a cada 6 h)", rodou.Load())
	}
	if renovarIntervaloPadrao != 6*time.Hour {
		t.Fatalf("intervalo padrão = %s; a trava do dono é 6 h", renovarIntervaloPadrao)
	}
	clk.add(3 * time.Minute) // passou das 6 h desde a primeira tentativa
	s.List(ctx())
	s.Renovador.Esperar()
	if rodou.Load() != 2 {
		t.Fatalf("passado o intervalo, tenta de novo: rodou %d", rodou.Load())
	}
}

// Token ainda válido: nada de chamar o claude; o token é usado como está. O erro de token vencido nunca carrega o segredo.
func TestTokenValidoNaoRenovaEErroNaoVazaSegredo(t *testing.T) {
	var rodou atomic.Int32
	s, _, escrever, _ := svcComRenovador(t, func(context.Context, string) error { rodou.Add(1); return nil })
	escrever("bom", t0.Add(time.Hour))
	if a := byID(s.List(ctx()))["conta-a"]; a.Quota != api.QuotaOK {
		t.Fatalf("token válido: %+v", a)
	}
	escrever("SEGREDO-VENCIDO", t0.Add(-time.Minute))
	_, err := s.KeychainToken()(ctx(), "conta-a")
	if !errors.Is(err, cost.ErrLoginVencido) || strings.Contains(err.Error(), "SEGREDO") {
		t.Fatalf("token vencido: %v", err)
	}
	s.Renovador.Esperar()
	if rodou.Load() != 1 {
		t.Fatalf("só o token vencido renova: rodou %d", rodou.Load())
	}
}

// Sem Renovador (CLI, testes antigos): token vencido dá "login vencido" e nada roda.
func TestTokenVencidoSemRenovadorSoInforma(t *testing.T) {
	s, _, escrever, _ := svcComRenovador(t, nil)
	s.Renovador = nil
	escrever("vencido", t0.Add(-time.Hour))
	a := byID(s.List(ctx()))["conta-a"]
	if a.QuotaReason != api.QuotaReasonLoginExpired {
		t.Fatalf("motivo=%q", a.QuotaReason)
	}
}

// O ambiente do claude que renova: sem CLAUDE_*/PODIUM_*/ANTHROPIC_* herdados do daemon (outra conta, chave de API) e com a pasta da conta;
// a conta da pasta padrão roda sem CLAUDE_CONFIG_DIR (o claude acha o login do padrão só sem a variável).
func TestAmbienteDoAgente(t *testing.T) {
	base := []string{"PATH=/bin", "CLAUDE_CONFIG_DIR=/outra", "PODIUM_SESSION_ID=x", "ANTHROPIC_API_KEY=sk-x", "CODEX_HOME=/c", "OPENAI_API_KEY=o", "HOME=/h"}
	got := strings.Join(ambienteDoAgente(base, api.ProviderAnthropic, "/contas/conta-a"), " ")
	if got != "PATH=/bin HOME=/h CLAUDE_CONFIG_DIR=/contas/conta-a" {
		t.Fatalf("claude: %q", got)
	}
	if got := strings.Join(ambienteDoAgente(base, api.ProviderAnthropic, ""), " "); got != "PATH=/bin HOME=/h" {
		t.Fatalf("claude padrão: %q", got)
	}
	if got := strings.Join(ambienteDoAgente(base, api.ProviderOpenAI, "/contas/cx"), " "); got != "PATH=/bin HOME=/h CODEX_HOME=/contas/cx" {
		t.Fatalf("codex: %q", got)
	}
}
