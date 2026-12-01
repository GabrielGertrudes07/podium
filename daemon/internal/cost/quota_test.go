package cost

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func quotaServer(t *testing.T, status *atomic.Int32, calls *atomic.Int32, retryAfter string) *HTTPFetcher {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer tok-principal" {
			w.WriteHeader(401)
			return
		}
		if st := int(status.Load()); st != 200 {
			if st == 429 && retryAfter != "" {
				w.Header().Set("Retry-After", retryAfter)
			}
			w.WriteHeader(st)
			return
		}
		w.Write([]byte(`{"five_hour":{"utilization":42.4,"resets_at":"2026-11-28T20:00:00Z"},"seven_day":{"utilization":59,"resets_at":"2026-12-02T00:00:00Z"}}`))
	}))
	t.Cleanup(srv.Close)
	return &HTTPFetcher{URL: srv.URL, Token: func(_ context.Context, a string) (string, error) { return "tok-" + a, nil }}
}

// Cota: 5h e 7d por conta; cache respeita a validade; 429 devolve o último valor com aviso e não martela o provedor.
func TestCotaCacheEDegradacao(t *testing.T) {
	var status, calls atomic.Int32
	status.Store(200)
	f := quotaServer(t, &status, &calls, "600")
	ck := &clock{t: time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)}
	q := &QuotaCache{Store: newStore(t), Fetcher: f, TTL: 5 * time.Minute, Now: ck.now}
	ctx := context.Background()

	r, err := q.Get(ctx, "principal")
	if err != nil || !r.Known || r.Degraded || r.Usage.FiveHour.UsedPct != 42.4 || r.Usage.SevenDay.UsedPct != 59 {
		t.Fatalf("1ª leitura: %+v %v", r, err)
	}
	q.Get(ctx, "principal")
	if calls.Load() != 1 {
		t.Fatalf("dentro da validade não deve consultar: chamadas=%d", calls.Load())
	}
	// passou o TTL e o provedor dá 429: último valor, com aviso
	ck.t = ck.t.Add(6 * time.Minute)
	status.Store(429)
	r, _ = q.Get(ctx, "principal")
	if !r.Degraded || !r.Known || r.Usage.SevenDay.UsedPct != 59 || r.Error == "" {
		t.Fatalf("429 deveria devolver o cache degradado: %+v", r)
	}
	n := calls.Load()
	// durante o recuo (Retry-After 600 s) não consulta de novo
	ck.t = ck.t.Add(2 * time.Minute)
	r, _ = q.Get(ctx, "principal")
	if calls.Load() != n || !r.Degraded {
		t.Fatalf("em recuo: chamadas %d -> %d, degradada=%v", n, calls.Load(), r.Degraded)
	}
	// recuo acabou e o provedor voltou
	ck.t = ck.t.Add(10 * time.Minute)
	status.Store(200)
	r, _ = q.Get(ctx, "principal")
	if r.Degraded || calls.Load() != n+1 {
		t.Fatalf("recuperação: %+v chamadas=%d", r, calls.Load())
	}
}

// Conta que nunca teve leitura e o provedor falha: não derruba, volta "desconhecida" e degradada.
func TestCotaSemLeituraAnteriorNaoQuebra(t *testing.T) {
	var status, calls atomic.Int32
	status.Store(500)
	q := &QuotaCache{Store: newStore(t), Fetcher: quotaServer(t, &status, &calls, ""), Now: (&clock{t: time.Now()}).now}
	r, err := q.Get(context.Background(), "principal")
	if err != nil || r.Known || !r.Degraded {
		t.Fatalf("%+v %v", r, err)
	}
}

// Janela que já reiniciou: o % guardado não vale, mesmo dentro do TTL.
func TestCotaJanelaReiniciadaForcaNovaLeitura(t *testing.T) {
	var status, calls atomic.Int32
	status.Store(200)
	ck := &clock{t: time.Date(2026, 11, 28, 19, 58, 0, 0, time.UTC)}
	q := &QuotaCache{Store: newStore(t), Fetcher: quotaServer(t, &status, &calls, ""), TTL: time.Hour, Now: ck.now}
	q.Get(context.Background(), "principal") // resets_at 5h = 20:00
	ck.t = ck.t.Add(3 * time.Minute)         // 20:01, ainda dentro do TTL de 1 h
	q.Get(context.Background(), "principal")
	if calls.Load() != 2 {
		t.Fatalf("chamadas=%d, quero 2 (janela reiniciou)", calls.Load())
	}
}

func TestCotaCredencialInvalida(t *testing.T) {
	var status, calls atomic.Int32
	status.Store(200)
	f := quotaServer(t, &status, &calls, "")
	f.Token = func(context.Context, string) (string, error) { return "errado", nil }
	if _, err := f.Fetch(context.Background(), "principal"); err == nil || err.Error() == "" {
		t.Fatal("401 deveria virar erro")
	}
}

// Plano 64 (B): a conta conta-d ficou "sem dado" por mais de uma hora depois de o dono refazer o login. Um 401 (token vencido, sem
// ninguém usando a conta para renová-lo) acumulava falhas e o recuo dobrava até 1 h; quando o login voltava, o daemon seguia esperando.
// 401 não é limite de taxa: o recuo dele é curto, e o login refeito aparece na leitura seguinte.
func TestCotaDepoisDeRefazerOLoginNaoEsperaOReuoLongoDoToken401(t *testing.T) {
	var status, calls atomic.Int32
	status.Store(200)
	f := quotaServer(t, &status, &calls, "")
	var token atomic.Value
	token.Store("vencido")
	f.Token = func(context.Context, string) (string, error) { return token.Load().(string), nil }
	ck := &clock{t: time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)}
	q := &QuotaCache{Store: newStore(t), Fetcher: f, TTL: 5 * time.Minute, Now: ck.now}
	ctx := context.Background()

	for i := 0; i < 8; i++ { // oito leituras seguidas com o token vencido (cada uma depois do recuo da anterior)
		if i > 0 {
			ck.t = ck.t.Add(time.Hour)
		}
		if r, _ := q.Get(ctx, "principal"); r.Known {
			t.Fatalf("token vencido não pode ter valor: %+v", r)
		}
	}
	token.Store("tok-principal") // o dono refez o login logo depois da última falha: o Keychain tem um token válido
	n := calls.Load()
	ck.t = ck.t.Add(3 * time.Minute)
	r, err := q.Get(ctx, "principal")
	if err != nil || !r.Known || r.Degraded || r.Usage.FiveHour.UsedPct != 42.4 {
		t.Fatalf("3 min depois do login refeito a cota deveria vir: %+v %v (chamadas %d -> %d)", r, err, n, calls.Load())
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		in   string
		want time.Duration
	}{
		{"120", 120 * time.Second},
		{"", 0},
		{"-5", 0},
		{"lixo", 0},
		{"Sat, 28 Nov 2026 12:10:00 GMT", 10 * time.Minute},
		{"Sat, 28 Nov 2026 11:00:00 GMT", 0}, // data no passado
	} {
		if got := parseRetryAfter(c.in, now); got != c.want {
			t.Errorf("%q: %v, quero %v", c.in, got, c.want)
		}
	}
}

// Plano 34: a calibração do "% do plano" saiu. Ler a cota real continua gravando cost_quota, mas NÃO grava mais
// amostras de calibração. Plano 44: a tabela cost_calib_sample (migration 2200) foi apagada pela 4400; se o código
// voltasse a gravar nela, o INSERT falharia. Pega a volta do recurso.
func TestLeituraDaCotaNaoGravaAmostraDeCalibracao(t *testing.T) {
	var status, calls atomic.Int32
	status.Store(200)
	f := quotaServer(t, &status, &calls, "")
	ck := &clock{t: time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)}
	st := newStore(t)
	q := &QuotaCache{Store: st, Fetcher: f, TTL: time.Minute, Now: ck.now}
	for i := 0; i < 3; i++ {
		if _, err := q.Get(context.Background(), "principal"); err != nil {
			t.Fatal(err)
		}
		ck.t = ck.t.Add(2 * time.Minute)
	}
	var cota int
	if hasTable(st.DB, "cost_calib_sample") {
		t.Fatal("cost_calib_sample ainda existe: a migration 4400 deveria apagá-la")
	}
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM cost_quota WHERE account='principal' AND status='ok'`).Scan(&cota); err != nil {
		t.Fatal(err)
	}
	if cota != 1 {
		t.Fatalf("cota gravada=%d (esperado 1)", cota)
	}
}

// fetcherDeErro devolve sempre o mesmo erro (ou a cota, se err for nil) e conta as chamadas.
type fetcherDeErro struct {
	err   error
	calls atomic.Int32
}

func (f *fetcherDeErro) Fetch(context.Context, string) (QuotaUsage, error) {
	f.calls.Add(1)
	if f.err != nil {
		return QuotaUsage{}, f.err
	}
	return QuotaUsage{FiveHour: Janela{UsedPct: 10}, SevenDay: Janela{UsedPct: 20}}, nil
}

// Plano 72 (B): conta-a e conta-c apareciam com a cota de ontem e o texto genérico "degradada", sem dizer que o login venceu. A leitura
// precisa dizer POR QUE falhou (login vencido, login recusado, limite de consultas, provedor fora), também durante o recuo, quando o
// provedor nem é consultado.
func TestCotaDizOMotivoDaFalhaInclusiveNoRecuo(t *testing.T) {
	casos := []struct {
		nome string
		err  error
		quer string
	}{
		{"token vencido", ErrLoginVencido, ReasonLoginExpired},
		{"401 do provedor", fmt.Errorf("%w (401)", ErrNotLoggedIn), ReasonLoginInvalid},
		{"sem item no Keychain", ErrSemLogin, ReasonNoLogin},
		{"429", ErrRateLimited{}, ReasonRateLimited},
		{"rede", errors.New("falha de rede ao consultar a cota"), ReasonUnavailable},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ck := &clock{t: time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC)}
			f := &fetcherDeErro{err: c.err}
			q := &QuotaCache{Store: newStore(t), Fetcher: f, Now: ck.now}
			r, err := q.Get(context.Background(), "conta-a")
			if err != nil || !r.Degraded || r.Reason != c.quer {
				t.Fatalf("1ª leitura: %+v %v; quer motivo %q", r, err, c.quer)
			}
			ck.t = ck.t.Add(20 * time.Second) // ainda no recuo: não consulta, mas o motivo continua
			r, _ = q.Get(context.Background(), "conta-a")
			if f.calls.Load() != 1 || r.Reason != c.quer {
				t.Fatalf("no recuo: chamadas=%d motivo=%q; quer 1 e %q", f.calls.Load(), r.Reason, c.quer)
			}
		})
	}
}

// Login vencido não é limite de taxa: entra no recuo curto do plano 64, e a leitura boa seguinte apaga o motivo.
func TestCotaLoginVencidoRecuoCurtoEMotivoSomeNaLeituraBoa(t *testing.T) {
	ck := &clock{t: time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC)}
	f := &fetcherDeErro{err: ErrLoginVencido}
	q := &QuotaCache{Store: newStore(t), Fetcher: f, Now: ck.now}
	for i := 0; i < 6; i++ {
		q.Get(context.Background(), "conta-a")
		ck.t = ck.t.Add(semLoginRecuoMax)
	}
	if f.calls.Load() != 6 {
		t.Fatalf("login vencido deveria recuar no máximo %s: chamadas=%d", semLoginRecuoMax, f.calls.Load())
	}
	f.err = nil
	r, _ := q.Get(context.Background(), "conta-a")
	if r.Degraded || r.Reason != "" || r.Usage.FiveHour.UsedPct != 10 {
		t.Fatalf("leitura boa: %+v", r)
	}
}

// Plano 72 (B): quando o login é renovado (pelo daemon ou pelo dono), a cota não espera o fim do recuo: Liberar faz a próxima leitura
// consultar o provedor na hora.
func TestCotaLiberarConsultaNaHoraDepoisDaRenovacao(t *testing.T) {
	ck := &clock{t: time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC)}
	f := &fetcherDeErro{err: ErrLoginVencido}
	q := &QuotaCache{Store: newStore(t), Fetcher: f, Now: ck.now}
	q.Get(context.Background(), "conta-a")
	f.err = nil
	if err := q.Liberar("conta-a"); err != nil {
		t.Fatal(err)
	}
	ck.t = ck.t.Add(time.Second)
	r, _ := q.Get(context.Background(), "conta-a")
	if f.calls.Load() != 2 || r.Degraded || r.Reason != "" {
		t.Fatalf("depois de Liberar: chamadas=%d %+v", f.calls.Load(), r)
	}
	if err := q.Liberar("sem-linha"); err != nil {
		t.Fatalf("Liberar conta sem leitura: %v", err)
	}
}

// Plano 72: a 7200 só acrescenta cost_quota.reason; o down tira a coluna sem perder a cota guardada, e o up a recria.
func TestMigration7200ReverteEReaplica(t *testing.T) {
	s := newStore(t)
	if !hasColumn(t, s, "cost_quota", "reason") {
		t.Fatal("a 7200 deveria criar cost_quota.reason")
	}
	if _, err := s.DB.Exec(`INSERT INTO cost_quota(account,five_hour_pct,status) VALUES ('ti',65,'ok')`); err != nil {
		t.Fatal(err)
	}
	if err := s.MigrateDown(); err != nil {
		t.Fatal(err)
	}
	if hasColumn(t, s, "cost_quota", "reason") || !hasColumn(t, s, "cost_message", "src") {
		t.Fatal("o down da 7200 tira só cost_quota.reason")
	}
	var pct float64
	if err := s.DB.QueryRow(`SELECT five_hour_pct FROM cost_quota WHERE account='ti'`).Scan(&pct); err != nil || pct != 65 {
		t.Fatalf("o down perdeu a cota guardada: %v %v", pct, err)
	}
	if err := s.Migrate(); err != nil || !hasColumn(t, s, "cost_quota", "reason") {
		t.Fatalf("up depois do down: %v", err)
	}
}
