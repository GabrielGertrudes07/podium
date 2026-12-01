package accounts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

var t0 = time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// fakeFetcher responde por conta; erro por conta e contagem de chamadas.
type fakeFetcher struct {
	mu    sync.Mutex
	errs  map[string]error
	pct   map[string]float64
	calls map[string]*atomic.Int32
}

func newFetcher() *fakeFetcher {
	return &fakeFetcher{errs: map[string]error{}, pct: map[string]float64{}, calls: map[string]*atomic.Int32{}}
}

func (f *fakeFetcher) n(a string) int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.calls[a]; c != nil {
		return c.Load()
	}
	return 0
}

func (f *fakeFetcher) Fetch(_ context.Context, a string) (cost.QuotaUsage, error) {
	f.mu.Lock()
	c := f.calls[a]
	if c == nil {
		c = &atomic.Int32{}
		f.calls[a] = c
	}
	err, p := f.errs[a], f.pct[a]
	f.mu.Unlock()
	c.Add(1)
	if err != nil {
		return cost.QuotaUsage{}, err
	}
	r5, r7 := t0.Add(2*time.Hour), t0.Add(48*time.Hour)
	return cost.QuotaUsage{FiveHour: cost.Janela{UsedPct: p, ResetsAt: &r5}, SevenDay: cost.Janela{UsedPct: p / 2, ResetsAt: &r7}}, nil
}

func newSvc(t *testing.T, f cost.QuotaFetcher, entries map[string]Entry) (*Service, *clock) {
	t.Helper()
	fakeSecurity(t)
	cs, err := cost.Open(filepath.Join(t.TempDir(), "mesa.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.Migrate(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	clk := &clock{t: t0}
	return &Service{Reg: NewMemory(entries),
		Quota: &cost.QuotaCache{Store: cs, Fetcher: f, Now: clk.now}}, clk
}

func tres() map[string]Entry {
	return map[string]Entry{
		"a": {Name: "A", Order: 0}, "b": {Name: "B", Order: 1}, "codex": {Name: "Codex", Provider: "openai", Order: 2, CodexHome: os.TempDir() + "/podium-sem-codex"},
	}
}

func byID(l []api.Account) map[string]api.Account {
	m := map[string]api.Account{}
	for _, a := range l {
		m[a.ID] = a
	}
	return m
}

func TestListaTrazTodasComJanelasEOrdem(t *testing.T) {
	f := newFetcher()
	f.pct["a"], f.pct["b"] = 40, 10
	s, _ := newSvc(t, f, tres())
	l := s.List(context.Background())
	if len(l) != 3 || l[0].ID != "a" || l[1].ID != "b" || l[2].ID != "codex" {
		t.Fatalf("ordem/itens: %+v", l)
	}
	a := l[0]
	if a.Window5h.UsedPct != 40 || a.Window7d.UsedPct != 20 || a.Quota != api.QuotaOK || (a.Window5h.ResetsAt == nil || *a.Window5h.ResetsAt != "2026-11-28T17:00:00Z") {
		t.Errorf("conta a: %+v", a)
	}
	if a.UpdatedAt != "2026-11-28T15:00:00Z" {
		t.Errorf("updated_at = %s", a.UpdatedAt)
	}
	// Codex não tem fonte de cota: aparece, degradada e sem leitura, sem derrubar nada
	c := l[2]
	if c.Quota != api.QuotaDegradada || c.UpdatedAt != SemLeitura || c.Provider != api.ProviderOpenAI {
		t.Errorf("codex: %+v", c)
	}
	if f.n("codex") != 0 {
		t.Error("não deve consultar cota de conta OpenAI")
	}
}

func TestDuasChamadasSeguidasNaoRepetemAConsultaAoProvedor(t *testing.T) {
	f := newFetcher()
	s, _ := newSvc(t, f, tres())
	for i := 0; i < 5; i++ {
		s.List(context.Background())
	}
	if f.n("a") != 1 || f.n("b") != 1 {
		t.Fatalf("consultas ao provedor a=%d b=%d, esperado 1 de cada (cache)", f.n("a"), f.n("b"))
	}
}

func TestProvedor429DegradaSoAquelaContaComValorEmCache(t *testing.T) {
	f := newFetcher()
	f.pct["a"], f.pct["b"] = 40, 10
	s, clk := newSvc(t, f, tres())
	s.List(context.Background()) // primeira leitura boa
	clk.add(6 * time.Minute)     // vence o TTL (5 min)
	f.errs["a"] = cost.ErrRateLimited{RetryAfter: 120 * time.Second}
	f.pct["b"] = 11
	m := byID(s.List(context.Background()))
	if m["a"].Quota != api.QuotaDegradada || m["a"].Window5h.UsedPct != 40 {
		t.Errorf("a deveria servir o cache degradado: %+v", m["a"])
	}
	if m["a"].UpdatedAt != "2026-11-28T15:00:00Z" {
		t.Errorf("updated_at deve ser o da leitura boa, veio %s", m["a"].UpdatedAt)
	}
	if m["b"].Quota != api.QuotaOK || m["b"].Window5h.UsedPct != 11 {
		t.Errorf("b não pode ser afetada: %+v", m["b"])
	}
	// em recuo (Retry-After 120 s): nova chamada não bate no provedor
	before := f.n("a")
	s.List(context.Background())
	if f.n("a") != before {
		t.Error("martelou o provedor durante o recuo")
	}
}

func TestTimeoutEErroGenericoDegradamSemDerrubarALista(t *testing.T) {
	f := newFetcher()
	f.errs["a"] = errors.New("falha de rede ao consultar a cota")
	f.errs["b"] = context.DeadlineExceeded
	s, _ := newSvc(t, f, tres())
	l := s.List(context.Background())
	if len(l) != 3 {
		t.Fatalf("lista caiu: %d", len(l))
	}
	for _, a := range l[:2] {
		if a.Quota != api.QuotaDegradada || a.UpdatedAt != SemLeitura {
			t.Errorf("%s: %+v", a.ID, a)
		}
	}
}

// Plano 40: a reserva de uso por arquivo externo saiu. A cota vem só da fonte do Podium (cost_quota); sem leitura a conta fica
// degradada com uso zerado, e um arquivo externo (mesmo com dados) não muda nada nem é necessário.
func TestCotaVemSoDaFonteDoPodium(t *testing.T) {
	f := newFetcher()
	f.pct["a"] = 50
	f.errs["b"] = errors.New("x")
	s, _ := newSvc(t, f, tres())
	m := byID(s.List(context.Background()))
	if m["a"].Quota != api.QuotaOK || m["a"].Window5h.UsedPct != 50 {
		t.Errorf("a deveria vir da fonte do Podium: %+v", m["a"])
	}
	if m["b"].Quota != api.QuotaDegradada || m["b"].Window5h.UsedPct != 0 || m["b"].UpdatedAt != SemLeitura {
		t.Errorf("b sem leitura deve ficar degradada, sem inventar uso: %+v", m["b"])
	}
}

func TestCheckRecusaDesconhecidaEProvedorErrado(t *testing.T) {
	s := &Service{Reg: NewMemory(tres())}
	var inv *session.InvalidError
	for _, c := range [][2]string{{"", "claude"}, {"zzz", "claude"}, {"codex", "claude"}, {"a", "codex"}} {
		if err := s.Check(c[0], c[1]); !errors.As(err, &inv) {
			t.Errorf("Check(%q,%q) = %v, esperado InvalidError", c[0], c[1], err)
		}
	}
	if err := s.Check("a", "claude"); err != nil {
		t.Errorf("a/claude: %v", err)
	}
	if err := s.Check("codex", "codex"); err != nil {
		t.Errorf("codex/codex: %v", err)
	}
}

func TestListaConcorrenteSemCorrida(t *testing.T) {
	f := newFetcher()
	s, _ := newSvc(t, f, tres())
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.List(context.Background()) }()
	}
	wg.Wait()
	if f.n("a") != 1 {
		t.Errorf("consultas simultâneas ao provedor = %d, esperado 1", f.n("a"))
	}
}

// Segredo: o token lido do Keychain nunca aparece em log, erro nem resposta, nem no 429 do provedor.
func TestTokenNuncaVazaEmLogRespostaOuErro(t *testing.T) {
	const secret = "sk-ant-oat01-SEGREDO-NAO-VAZAR"
	var visto atomic.Int32
	prov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer "+secret {
			visto.Add(1)
		}
		w.Header().Set("Retry-After", "60")
		http.Error(w, "limite "+secret, http.StatusTooManyRequests) // até se o provedor ecoar o token
	}))
	defer prov.Close()
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)

	s, _ := newSvc(t, nil, map[string]Entry{"a": {Name: "A"}})
	s.Quota.Fetcher = &cost.HTTPFetcher{URL: prov.URL, Token: func(context.Context, string) (string, error) { return secret, nil }}
	mux := http.NewServeMux()
	RegisterRoutes(mux, s)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/accounts", nil))
	if visto.Load() != 1 {
		t.Fatal("o fetcher deveria ter autenticado no provedor (teste inválido)")
	}
	var out api.AccountList
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Items) != 1 || out.Items[0].Quota != api.QuotaDegradada {
		t.Fatalf("resposta: %v %s", err, rec.Body.String())
	}
	var dbErr string
	_ = s.Quota.Store.DB.QueryRow(`SELECT COALESCE(error,'') FROM cost_quota WHERE account='a'`).Scan(&dbErr)
	for nome, txt := range map[string]string{"resposta": rec.Body.String(), "log": logs.String(), "erro gravado": dbErr} {
		if strings.Contains(txt, secret) || strings.Contains(txt, "sk-ant-") {
			t.Errorf("segredo vazou em %s: %q", nome, txt)
		}
	}
}

func TestKeychainServiceMesmoNomeDoClaudeCode(t *testing.T) {
	if KeychainService("") != "Claude Code-credentials" {
		t.Error("padrão sem sufixo")
	}
	got := KeychainService("/Users/x/.config/outro/accounts/a1b2c3d4")
	if !strings.HasPrefix(got, "Claude Code-credentials-") || len(got) != len("Claude Code-credentials-")+8 {
		t.Errorf("sufixo de 8 hex esperado: %s", got)
	}
}

func TestLoadValidaEArquivoAusente(t *testing.T) {
	d := t.TempDir()
	m, err := Load(filepath.Join(d, "nao-existe.json"))
	if err != nil || len(m) != 0 {
		t.Fatalf("ausente: %v %v", m, err)
	}
	p := filepath.Join(d, "a.json")
	os.WriteFile(p, []byte(`{"x":{"provider":"google"}}`), 0o600)
	if _, err := Load(p); err == nil {
		t.Error("provider inválido deveria falhar")
	}
	// formato do launcher (sem name/provider) continua válido: provedor padrão anthropic
	os.WriteFile(p, []byte(`{"x":{"claude_config_dir":"/tmp/x"}}`), 0o600)
	m, err = Load(p)
	if err != nil || m["x"].provider() != api.ProviderAnthropic {
		t.Fatalf("compat launcher: %v %v", m, err)
	}
}

// Plano 34: a estimativa "% do plano" saiu. A conta mostra só a cota real (window_5h/window_7d); a volta de
// podium_pct/plan_pct ao JSON da conta deve falhar aqui.
func TestContaNaoTemEstimativaDePlano(t *testing.T) {
	f := newFetcher()
	f.pct["a"] = 40
	s, _ := newSvc(t, f, tres())

	l := s.List(context.Background())
	raw, _ := json.Marshal(l[0])
	for _, proibido := range []string{"podium_pct", "plan_pct", "calibrando"} {
		if strings.Contains(string(raw), proibido) {
			t.Fatalf("a conta não pode trazer %q: %s", proibido, raw)
		}
	}
	if !strings.Contains(string(raw), `"window_5h"`) || !strings.Contains(string(raw), `"window_7d"`) {
		t.Fatalf("a cota real (window_5h/window_7d) deve continuar: %s", raw)
	}
}

// Conta openai: a cota vem do rate_limits gravado pelo Codex no CODEX_HOME da conta (sem rede).
func TestContaCodexLeCotaDosRollouts(t *testing.T) {
	home := t.TempDir()
	d := filepath.Join(home, "sessions", "2026", "11", "28")
	os.MkdirAll(d, 0o755)
	f5, f7 := t0.Add(2*time.Hour).Unix(), t0.Add(48*time.Hour).Unix()
	linha := `{"timestamp":"2026-11-28T14:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":24.0,"window_minutes":300,"resets_at":` +
		strconv.FormatInt(f5, 10) + `},"secondary":{"used_percent":40.0,"window_minutes":10080,"resets_at":` + strconv.FormatInt(f7, 10) + `}}}}` + "\n"
	os.WriteFile(filepath.Join(d, "rollout-x.jsonl"), []byte(linha), 0o644)
	s := &Service{Now: func() time.Time { return t0 }, Reg: NewMemory(map[string]Entry{
		"codex": {Name: "Codex", Provider: "openai", CodexHome: home},
		"vazio": {Name: "Sem rollout", Provider: "openai", CodexHome: t.TempDir()},
	})}
	got := map[string]api.Account{}
	for _, a := range s.List(context.Background()) {
		got[a.ID] = a
	}
	c := got["codex"]
	if c.Window5h.UsedPct != 24 || c.Window7d.UsedPct != 40 || c.Quota != api.QuotaOK || c.UpdatedAt != "2026-11-28T14:00:00Z" ||
		(c.Window5h.ResetsAt == nil || *c.Window5h.ResetsAt != time.Unix(f5, 0).UTC().Format(time.RFC3339)) {
		t.Fatalf("conta codex: %+v", c)
	}
	if v := got["vazio"]; v.Quota != api.QuotaDegradada || v.UpdatedAt != SemLeitura {
		t.Fatalf("sem rollout deve continuar sem leitura: %+v", v)
	}
	s.Now = func() time.Time { return t0.Add(3 * time.Hour) } // 5 h já renovou
	for _, a := range s.List(context.Background()) {
		if a.ID == "codex" && (a.Window5h.UsedPct != 0 || a.Quota != api.QuotaDegradada || a.Window7d.UsedPct != 40) {
			t.Fatalf("janela renovada: %+v", a)
		}
	}
}
