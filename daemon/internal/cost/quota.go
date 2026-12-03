package cost

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Janela é o uso de uma janela de cota (5 h ou 7 d).
type Janela struct {
	UsedPct  float64
	ResetsAt *time.Time
}

// Usage da cota de uma conta lida do provedor.
type QuotaUsage struct {
	FiveHour Janela
	SevenDay Janela
}

// QuotaFetcher lê a cota de uma conta no provedor.
type QuotaFetcher interface {
	Fetch(ctx context.Context, account string) (QuotaUsage, error)
}

// ErrRateLimited indica 429 do provedor; RetryAfter pode ser zero.
type ErrRateLimited struct{ RetryAfter time.Duration }

func (e ErrRateLimited) Error() string { return "provedor respondeu 429 (limite de consultas)" }

// ErrNotLoggedIn indica 401/403: a conta não está logada ou a credencial foi revogada.
var ErrNotLoggedIn = errors.New("conta sem login válido no provedor")

// ErrLoginVencido (plano 72): o token de acesso guardado já venceu (expiresAt no passado). Só o agente renova o token; o daemon nem
// consulta o provedor (seria 401 certo). Embrulha ErrNotLoggedIn: vale o recuo curto de login.
var ErrLoginVencido = fmt.Errorf("%w: o token de acesso venceu", ErrNotLoggedIn)

// ErrSemLogin (plano 72): não há credencial nenhuma na pasta da conta (item ausente no Keychain ou sem token).
var ErrSemLogin = fmt.Errorf("%w: não há login nesta pasta", ErrNotLoggedIn)

// ErrLoginIncompleto (plano 80): há item da conta no Keychain, mas nenhum traz a credencial de acesso (só credenciais de MCP, ou o
// login foi desfeito). Diferente de ErrSemLogin (nenhum item): o login "existe" e mesmo assim não há token para consultar.
var ErrLoginIncompleto = fmt.Errorf("%w: o item do Keychain não tem a credencial de acesso", ErrNotLoggedIn)

// Motivo da última falha da cota (Reading.Reason e api.Account.QuotaReason): código estável que a tela traduz em texto e ação.
const (
	ReasonLoginExpired    = "login_expired"    // token de acesso vencido
	ReasonLoginInvalid    = "login_invalid"    // o provedor recusou a credencial (401/403)
	ReasonNoLogin         = "no_login"         // não há login na pasta da conta
	ReasonLoginIncomplete = "login_incomplete" // há item no Keychain, mas sem a credencial de acesso (plano 80)
	ReasonRateLimited     = "rate_limited"     // 429 do provedor
	ReasonUnavailable     = "unavailable"      // rede, 5xx ou resposta ilegível
)

// reasonOf classifica o erro da consulta (do mais específico ao mais geral).
func reasonOf(err error) string {
	var rl ErrRateLimited
	switch {
	case errors.Is(err, ErrLoginVencido):
		return ReasonLoginExpired
	case errors.Is(err, ErrSemLogin):
		return ReasonNoLogin
	case errors.Is(err, ErrLoginIncompleto):
		return ReasonLoginIncomplete
	case errors.Is(err, ErrNotLoggedIn):
		return ReasonLoginInvalid
	case errors.As(err, &rl):
		return ReasonRateLimited
	}
	return ReasonUnavailable
}

// Reading é a cota de uma conta como o painel a mostra.
type Reading struct {
	Account   string
	Known     bool // false: nunca houve leitura boa
	Usage     QuotaUsage
	Degraded  bool // true: valor vem do cache porque o provedor deu 429/erro
	Error     string
	Reason    string    // plano 72: motivo da falha (Reason*); vazio quando a leitura é boa
	FetchedAt time.Time // última leitura boa
}

// QuotaCache guarda a última leitura por conta, com validade (TTL). Nunca derruba o painel:
// 429 ou falha devolvem o último valor com Degraded=true, e uma nova consulta só ocorre depois do
// recuo (Retry-After ou backoff exponencial limitado), sem martelar o provedor.
type QuotaCache struct {
	Store   *Store
	Fetcher QuotaFetcher
	TTL     time.Duration // validade de uma leitura boa (padrão 5 min)
	MaxBack time.Duration // teto do recuo após falha (padrão 1 h)
	Now     func() time.Time

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func (q *QuotaCache) now() time.Time {
	if q.Now != nil {
		return q.Now()
	}
	return time.Now()
}

func (q *QuotaCache) ttl() time.Duration {
	if q.TTL > 0 {
		return q.TTL
	}
	return 5 * time.Minute
}

func (q *QuotaCache) acctLock(a string) *sync.Mutex {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.locks == nil {
		q.locks = map[string]*sync.Mutex{}
	}
	l := q.locks[a]
	if l == nil {
		l = &sync.Mutex{}
		q.locks[a] = l
	}
	return l
}

type qrow struct {
	f5, f7           sql.NullFloat64
	r5, r7           sql.NullString
	fetched, attempt sql.NullString
	status           string
	errMsg           sql.NullString
	failures         int
	retryUntil       sql.NullString
	reason           sql.NullString
	exists           bool
}

func (q *QuotaCache) load(account string) (qrow, error) {
	var r qrow
	err := q.Store.DB.QueryRow(`SELECT five_hour_pct, seven_day_pct, five_hour_reset, seven_day_reset, fetched_at, attempted_at, status, error, failures, retry_until, reason
		FROM cost_quota WHERE account=?`, account).Scan(&r.f5, &r.f7, &r.r5, &r.r7, &r.fetched, &r.attempt, &r.status, &r.errMsg, &r.failures, &r.retryUntil, &r.reason)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	r.exists = err == nil
	return r, err
}

func parseT(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s.String)
	if err != nil {
		return nil
	}
	return &t
}

func fmtT(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

func (r qrow) reading(account string, degraded bool, errMsg string) Reading {
	rd := Reading{Account: account, Degraded: degraded, Error: errMsg}
	if degraded && r.status == "degradada" {
		rd.Reason = r.reason.String
	}
	if !r.exists || !r.fetched.Valid {
		return rd
	}
	rd.Known = true
	if t := parseT(r.fetched); t != nil {
		rd.FetchedAt = *t
	}
	rd.Usage = QuotaUsage{FiveHour: Janela{UsedPct: r.f5.Float64, ResetsAt: parseT(r.r5)}, SevenDay: Janela{UsedPct: r.f7.Float64, ResetsAt: parseT(r.r7)}}
	return rd
}

// Get devolve a cota da conta: do cache se válida; senão consulta o provedor.
func (q *QuotaCache) Get(ctx context.Context, account string) (Reading, error) {
	l := q.acctLock(account)
	l.Lock()
	defer l.Unlock()
	now := q.now()
	r, err := q.load(account)
	if err != nil {
		return Reading{}, err
	}
	if r.exists && r.fetched.Valid {
		fresh := now.Sub(*parseT(r.fetched)) < q.ttl()
		// janela que já reiniciou: o % guardado não vale mais, consulta mesmo dentro do TTL
		for _, w := range []*time.Time{parseT(r.r5), parseT(r.r7)} {
			if w != nil && !w.After(now) {
				fresh = false
			}
		}
		if fresh && r.status == "ok" {
			return r.reading(account, false, ""), nil
		}
	}
	if until := parseT(r.retryUntil); r.exists && until != nil && now.Before(*until) {
		return r.reading(account, true, r.errMsg.String), nil // em recuo: não consulta de novo
	}
	if q.Fetcher == nil {
		return r.reading(account, r.exists, "sem fonte de cota configurada"), nil
	}
	u, ferr := q.Fetcher.Fetch(ctx, account)
	if ferr == nil {
		_, err := q.Store.DB.Exec(`INSERT INTO cost_quota(account,five_hour_pct,seven_day_pct,five_hour_reset,seven_day_reset,fetched_at,attempted_at,status,error,failures,retry_until,reason)
			VALUES (?,?,?,?,?,?,?,'ok',NULL,0,NULL,NULL)
			ON CONFLICT(account) DO UPDATE SET five_hour_pct=excluded.five_hour_pct, seven_day_pct=excluded.seven_day_pct,
			 five_hour_reset=excluded.five_hour_reset, seven_day_reset=excluded.seven_day_reset, fetched_at=excluded.fetched_at,
			 attempted_at=excluded.attempted_at, status='ok', error=NULL, failures=0, retry_until=NULL, reason=NULL`,
			account, u.FiveHour.UsedPct, u.SevenDay.UsedPct, fmtT(u.FiveHour.ResetsAt), fmtT(u.SevenDay.ResetsAt),
			now.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339))
		if err != nil {
			return Reading{}, err
		}
		return Reading{Account: account, Known: true, Usage: u, FetchedAt: now}, nil
	}
	// falha: guarda o recuo e devolve o último valor com aviso
	back := q.backoff(r.failures+1, ferr)
	msg := ferr.Error()
	if len(msg) > 200 {
		msg = strings.ToValidUTF8(msg[:200], "")
	}
	if msg != r.errMsg.String { // plano 258: registra a causa quando ela muda (sem repetir a cada recuo); a mensagem nunca leva segredo
		log.Printf("podiumd: cota da conta %s: %s", account, msg)
	}
	_, err = q.Store.DB.Exec(`INSERT INTO cost_quota(account,attempted_at,status,error,failures,retry_until,reason) VALUES (?,?,'degradada',?,1,?,?)
		ON CONFLICT(account) DO UPDATE SET attempted_at=excluded.attempted_at, status='degradada', error=excluded.error,
		 failures=cost_quota.failures+1, retry_until=excluded.retry_until, reason=excluded.reason`,
		account, now.UTC().Format(time.RFC3339), msg, now.Add(back).UTC().Format(time.RFC3339), reasonOf(ferr))
	if err != nil {
		return Reading{}, err
	}
	r2, err := q.load(account)
	if err != nil {
		return Reading{}, err
	}
	return r2.reading(account, true, msg), nil
}

// Liberar encerra o recuo da conta (plano 72): o login acabou de ser renovado ou refeito, então a próxima leitura consulta o provedor na
// hora em vez de esperar o retry_until. Conta sem linha: nada a fazer.
func (q *QuotaCache) Liberar(account string) error {
	l := q.acctLock(account)
	l.Lock()
	defer l.Unlock()
	_, err := q.Store.DB.Exec(`UPDATE cost_quota SET retry_until=NULL WHERE account=?`, account)
	return err
}

// semLoginRecuoMax é o teto do recuo quando a falha é de login (ver backoff).
const semLoginRecuoMax = 2 * time.Minute

func (q *QuotaCache) backoff(failures int, err error) time.Duration {
	max := q.MaxBack
	if max <= 0 {
		max = time.Hour
	}
	var rl ErrRateLimited
	if errors.As(err, &rl) && rl.RetryAfter > 0 {
		if rl.RetryAfter > max {
			return max
		}
		return rl.RetryAfter
	}
	d := time.Duration(float64(time.Minute) * math.Pow(2, float64(failures-1))) // 1, 2, 4, 8 min...
	if d > max {
		d = max
	}
	// Plano 64: sem login válido (401/403, token vencido ou item ausente no Keychain) não é limite de taxa: o dono pode refazer o login a
	// qualquer momento, e esperar até 1 h para a cota aparecer deixava a conta "sem dado". Recuo curto e fixo para este caso.
	if errors.Is(err, ErrNotLoggedIn) && d > semLoginRecuoMax {
		d = semLoginRecuoMax
	}
	// Plano 258: falha de rede é do lado de cá (nem chegou ao provedor), não carga nele. Com o exponencial, uma hora sem rede deixava a cota
	// degradada (e nenhuma conta livre para a troca automática) até 1 h depois de a rede voltar.
	if errors.Is(err, ErrRede) && d > redeRecuoMax {
		d = redeRecuoMax
	}
	return d
}

// ErrRede (plano 258): a consulta não teve resposta do provedor (nome, conexão, TLS ou prazo esgotado). Antes o erro do http.Client era
// engolido e a causa nunca aparecia; agora a mensagem diz a causa, a fase e os tempos, sem URL, cabeçalho nem credencial.
var ErrRede = errors.New("falha de rede ao consultar a cota")

// redeRecuoMax é o teto do recuo quando a consulta nem chegou ao provedor (ver backoff).
const redeRecuoMax = 2 * time.Minute

// faseDaConsulta guarda até onde a requisição chegou (httptrace). Os ganchos podem rodar depois do fim do Do (a discagem segue em segundo
// plano), por isso o mutex.
type faseDaConsulta struct {
	mu   sync.Mutex
	nome string
}

func (f *faseDaConsulta) set(n string) {
	f.mu.Lock()
	f.nome = n
	f.mu.Unlock()
}

func (f *faseDaConsulta) atual() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.nome
}

func (f *faseDaConsulta) trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		DNSStart:          func(httptrace.DNSStartInfo) { f.set("resolvendo o nome") },
		ConnectStart:      func(string, string) { f.set("conectando") },
		TLSHandshakeStart: func() { f.set("negociando TLS") },
		GotConn: func(i httptrace.GotConnInfo) {
			if i.Reused {
				f.set("enviando (conexão reaproveitada)")
			} else {
				f.set("enviando")
			}
		},
		WroteRequest: func(httptrace.WroteRequestInfo) { f.set("esperando a resposta") },
	}
}

// erroDeRede embrulha a falha do http.Client em ErrRede com a causa legível. Só usa tipos de erro e tempos: nada da URL nem da credencial.
func erroDeRede(err error, fase string, token, total time.Duration) error {
	r := func(d time.Duration) time.Duration { return d.Round(10 * time.Millisecond) }
	return fmt.Errorf("%w: %s (fase: %s; token %s, total %s)", ErrRede, causaDeRede(err), fase, r(token), r(total))
}

func causaDeRede(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var ne net.Error
	switch {
	case errors.As(err, &dns):
		if dns.IsTimeout {
			return "tempo esgotado ao resolver o nome do servidor"
		}
		return "nome do servidor não resolvido"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "conexão recusada"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.EADDRNOTAVAIL):
		return "rede inalcançável"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "conexão derrubada"
	case errors.As(err, &cert):
		return "certificado TLS recusado"
	case errors.Is(err, context.Canceled):
		return "consulta cancelada por quem pediu"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "tempo esgotado"
	}
	return "falha de conexão"
}

// HTTPFetcher lê o uso 5 h/7 d no endpoint do provedor (contrato do endpoint de uso do provedor).
// A credencial vem de Token (plano 03 liga ao cofre/keychain); este pacote nunca lê nem guarda segredo.
type HTTPFetcher struct {
	URL    string // padrão https://api.anthropic.com/api/oauth/usage
	Token  func(ctx context.Context, account string) (string, error)
	Client *http.Client
}

const defaultUsageURL = "https://api.anthropic.com/api/oauth/usage"

func (h *HTTPFetcher) Fetch(ctx context.Context, account string) (QuotaUsage, error) {
	if h.Token == nil {
		return QuotaUsage{}, errors.New("sem fonte de credencial para a conta")
	}
	inicio := time.Now()
	tok, err := h.Token(ctx, account)
	if err != nil {
		return QuotaUsage{}, err
	}
	durToken := time.Since(inicio)
	url := h.URL
	if url == "" {
		url = defaultUsageURL
	}
	cl := h.Client
	if cl == nil {
		cl = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return QuotaUsage{}, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("User-Agent", "podiumd")
	fase := &faseDaConsulta{nome: "antes de conectar"}
	req = req.WithContext(httptrace.WithClientTrace(ctx, fase.trace()))
	resp, err := cl.Do(req)
	if err != nil {
		return QuotaUsage{}, erroDeRede(err, fase.atual(), durToken, time.Since(inicio))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		e := ErrRateLimited{}
		e.RetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		return QuotaUsage{}, e
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return QuotaUsage{}, fmt.Errorf("%w (%d)", ErrNotLoggedIn, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return QuotaUsage{}, fmt.Errorf("provedor respondeu %d", resp.StatusCode)
	}
	var raw struct {
		FiveHour struct {
			Utilization float64 `json:"utilization"`
			ResetsAt    string  `json:"resets_at"`
		} `json:"five_hour"`
		SevenDay struct {
			Utilization float64 `json:"utilization"`
			ResetsAt    string  `json:"resets_at"`
		} `json:"seven_day"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return QuotaUsage{}, errors.New("resposta de cota ilegível")
	}
	rt := func(s string) *time.Time {
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return nil
		}
		return &t
	}
	return QuotaUsage{
		FiveHour: Janela{UsedPct: raw.FiveHour.Utilization, ResetsAt: rt(raw.FiveHour.ResetsAt)},
		SevenDay: Janela{UsedPct: raw.SevenDay.Utilization, ResetsAt: rt(raw.SevenDay.ResetsAt)},
	}, nil
}

// parseRetryAfter aceita segundos ("120") ou data HTTP ("Wed, 21 Oct 2026 07:28:00 GMT"); 0 se ausente ou inválido.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if s, err := strconv.Atoi(v); err == nil {
		if s > 0 {
			return time.Duration(s) * time.Second
		}
		return 0
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}
