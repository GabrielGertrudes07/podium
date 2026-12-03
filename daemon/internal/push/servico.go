package push

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/remoto"
)

// Options configura o serviço.
type Options struct {
	Subject       string              // claim "sub" do VAPID (mailto: ou https:); padrão mailto:podium@localhost
	Client        *http.Client        // nil = cliente próprio (timeout 10 s, sem destino privado)
	Sleep         func(time.Duration) // espera entre tentativas; nil = time.Sleep
	Backoff       []time.Duration     // padrão 1 s, 4 s, 16 s
	QueueSize     int                 // fila curta; cheia = descarta o aviso (padrão 32)
	AllowLoopback bool                // só testes: aceita endpoint em 127.0.0.1 e o cliente discar loopback
	Now           func() time.Time
}

// Service guarda as assinaturas e envia. O envio roda numa goroutine própria: falha ou lentidão do push nunca
// atrasa a fila de decisões nem a API.
type Service struct {
	db   *sql.DB
	keys *Keys
	opt  Options
	jobs chan job

	mu   sync.Mutex
	seen map[string]bool // chaves de evento já enviadas (não duplica o mesmo evento)
	ord  []string
	done sync.WaitGroup

	acoes acoesPush
}

type job struct {
	kind  Kind
	key   string
	plain []byte // corpo já pronto (aviso de item com ações); nil = texto fixo do Kind
}

// New cria o serviço (migration 0900 aplicada) e inicia o worker; Close espera ele esvaziar a fila.
func New(db *sql.DB, keys *Keys, opt Options) *Service {
	if opt.Subject == "" {
		opt.Subject = "mailto:podium@localhost"
	}
	if opt.Sleep == nil {
		opt.Sleep = time.Sleep
	}
	if opt.Backoff == nil {
		opt.Backoff = []time.Duration{time.Second, 4 * time.Second, 16 * time.Second}
	}
	if opt.QueueSize <= 0 {
		opt.QueueSize = 32
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Client == nil {
		opt.Client = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
			DialContext: (&net.Dialer{Timeout: 5 * time.Second, Control: semDestinoPrivado(opt.AllowLoopback)}).DialContext,
		}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	s := &Service{db: db, keys: keys, opt: opt, jobs: make(chan job, opt.QueueSize), seen: map[string]bool{}}
	s.done.Add(1)
	go s.worker()
	return s
}

// redesRecusadas: o que IsPrivate não cobre e a tailnet usa (CGNAT 100.64/10, onde ficam os nós e 100.100.100.100), NAT64 e benchmark.
var redesRecusadas = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{"100.64.0.0/10", "64:ff9b::/96", "198.18.0.0/15", "0.0.0.0/8"} {
		_, n, _ := net.ParseCIDR(c)
		out = append(out, n)
	}
	return out
}()

// semDestinoPrivado recusa, na hora de conectar, endereço de loopback, rede privada ou link-local: o endpoint vem do
// celular pareado, e o daemon não pode virar um cliente HTTP para a rede de dentro (SSRF), nem por DNS.
func semDestinoPrivado(allowLoopback bool) func(network, address string, c syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip := net.ParseIP(host)
		if ip == nil {
			return fmt.Errorf("destino sem IP")
		}
		if allowLoopback && ip.IsLoopback() {
			return nil
		}
		for _, n := range redesRecusadas {
			if n.Contains(ip) {
				return fmt.Errorf("destino privado recusado")
			}
		}
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return fmt.Errorf("destino privado recusado")
		}
		return nil
	}
}

// Close para de aceitar avisos e espera os que estão na fila.
func (s *Service) Close() {
	close(s.jobs)
	s.done.Wait()
}

// PublicKey implementa remoto.PushAPI.
func (s *Service) PublicKey() string { return s.keys.PublicKey() }

func (s *Service) endpointOK(raw string) (*url.URL, error) {
	if len(raw) > 2048 {
		return nil, &remoto.BadSubscription{Msg: "endpoint grande demais"}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return nil, &remoto.BadSubscription{Msg: "endpoint inválido"}
	}
	if u.Scheme != "https" {
		return nil, &remoto.BadSubscription{Msg: "o endpoint do push precisa ser https"}
	}
	if p := u.Port(); !s.opt.AllowLoopback && p != "" && p != "443" {
		return nil, &remoto.BadSubscription{Msg: "o endpoint do push precisa usar a porta 443"}
	}
	h := strings.ToLower(u.Hostname())
	if !s.opt.AllowLoopback && (h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal")) {
		return nil, &remoto.BadSubscription{Msg: "endpoint de rede interna recusado"}
	}
	if ip := net.ParseIP(h); ip != nil && semDestinoPrivado(s.opt.AllowLoopback)("", net.JoinHostPort(h, "443"), nil) != nil {
		return nil, &remoto.BadSubscription{Msg: "endpoint de rede interna recusado"}
	}
	return u, nil
}

// Subscribe guarda (ou atualiza) a assinatura do dispositivo. Repetir o mesmo endpoint é idempotente; endpoint que era de
// outro dispositivo passa para este (o navegador reassinou).
func (s *Service) Subscribe(ctx context.Context, deviceID, endpoint, p256dh, auth string) error {
	if _, err := s.endpointOK(endpoint); err != nil {
		return err
	}
	pub, err := decodeB64(p256dh)
	if err != nil || len(pub) != 65 {
		return &remoto.BadSubscription{Msg: "chave p256dh inválida"}
	}
	if _, err := ecdhP256(pub); err != nil {
		return &remoto.BadSubscription{Msg: "chave p256dh inválida"}
	}
	au, err := decodeB64(auth)
	if err != nil || len(au) != 16 {
		return &remoto.BadSubscription{Msg: "segredo auth inválido"}
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO push_subscription(id,device_id,endpoint,p256dh,auth,created_at) VALUES (?,?,?,?,?,?)
		ON CONFLICT(endpoint) DO UPDATE SET device_id=excluded.device_id, p256dh=excluded.p256dh, auth=excluded.auth`,
		api.NewUUIDv7(), deviceID, endpoint, b64.EncodeToString(pub), b64.EncodeToString(au), s.opt.Now().UTC().Format(time.RFC3339))
	return err
}

// Unsubscribe apaga a assinatura do próprio dispositivo (idempotente).
func (s *Service) Unsubscribe(ctx context.Context, deviceID, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscription WHERE endpoint=? AND device_id=?`, endpoint, deviceID)
	return err
}

type sub struct{ id, endpoint, p256dh, auth string }

func (s *Service) subs(ctx context.Context) ([]sub, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id, s.endpoint, s.p256dh, s.auth FROM push_subscription s
		JOIN device d ON d.id=s.device_id WHERE d.revoked_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sub
	for rows.Next() {
		var x sub
		if err := rows.Scan(&x.id, &x.endpoint, &x.p256dh, &x.auth); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Notify enfileira um aviso e volta na hora: nunca bloqueia. `key` identifica o evento (pedido da fila, sessão+transição):
// o mesmo evento não sai duas vezes. Fila cheia descarta (o aviso é melhor-esforço; a fila de decisões é a fonte de verdade).
func (s *Service) Notify(kind Kind, key string) {
	if _, ok := kind.payload(); !ok {
		return
	}
	s.mu.Lock()
	k := strconv.Itoa(int(kind)) + "|" + key
	if key != "" {
		if s.seen[k] {
			s.mu.Unlock()
			return
		}
		s.seen[k] = true
		s.ord = append(s.ord, k)
		if len(s.ord) > 512 {
			delete(s.seen, s.ord[0])
			s.ord = s.ord[1:]
		}
	}
	s.mu.Unlock()
	s.enqueue(job{kind: kind, key: key})
}

// NotifySessao é o Notify cujo clique abre a sessão (deep link /#sessao=<id>).
func (s *Service) NotifySessao(kind Kind, key, sessaoID string) {
	m, ok := Mensagens[kind]
	if !ok {
		return
	}
	m.URL = urlDaSessao(sessaoID)
	b, _ := json.Marshal(m)
	s.mu.Lock()
	k := strconv.Itoa(int(kind)) + "|" + key
	if key != "" {
		if s.seen[k] {
			s.mu.Unlock()
			return
		}
		s.seen[k] = true
		s.ord = append(s.ord, k)
		if len(s.ord) > 512 {
			delete(s.seen, s.ord[0])
			s.ord = s.ord[1:]
		}
	}
	s.mu.Unlock()
	s.enqueue(job{kind: kind, key: key, plain: b})
}

func (s *Service) enqueue(j job) {
	defer func() { _ = recover() }() // depois de Close: ignora
	select {
	case s.jobs <- j:
	default:
		log.Printf("podiumd: push: fila cheia, aviso descartado")
	}
}

func (s *Service) worker() {
	defer s.done.Done()
	for j := range s.jobs {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		subs, err := s.subs(ctx)
		if err != nil {
			log.Printf("podiumd: push: não li as assinaturas: %v", err)
			cancel()
			continue
		}
		body := j.plain
		if body == nil {
			body, _ = j.kind.payload()
		}
		for _, x := range subs {
			s.enviar(ctx, x, body)
		}
		cancel()
	}
}

var errTemporario = errors.New("falha temporária do serviço de push")

// enviar tenta com recuo (429, 5xx, timeout); 404/410 apaga a assinatura; outro 4xx desiste sem apagar.
func (s *Service) enviar(ctx context.Context, x sub, plain []byte) {
	host := "?"
	if u, err := url.Parse(x.endpoint); err == nil {
		host = u.Host // o endpoint inteiro é segredo do aparelho: só o host vai ao log
	}
	var wait time.Duration
	for i := 0; ; i++ {
		code, retry, err := s.uma(ctx, x, plain)
		switch {
		case err == nil && code >= 200 && code < 300:
			return
		case err == nil && (code == http.StatusNotFound || code == http.StatusGone):
			_, _ = s.db.ExecContext(ctx, `DELETE FROM push_subscription WHERE id=?`, x.id)
			return
		case err == nil && code != http.StatusTooManyRequests && code < 500:
			log.Printf("podiumd: push: %s recusou o aviso (HTTP %d)", host, code)
			return
		}
		if i >= len(s.opt.Backoff) {
			log.Printf("podiumd: push: desisti de %s depois de %d tentativas", host, i+1)
			return
		}
		wait = s.opt.Backoff[i]
		if retry > wait && retry <= 30*time.Second {
			wait = retry
		}
		s.opt.Sleep(wait)
		if ctx.Err() != nil {
			return
		}
	}
}

// uma faz uma tentativa. retry vem do Retry-After (segundos) quando o serviço manda.
func (s *Service) uma(ctx context.Context, x sub, plain []byte) (code int, retry time.Duration, err error) {
	pub, err1 := decodeB64(x.p256dh)
	au, err2 := decodeB64(x.auth)
	if err1 != nil || err2 != nil {
		return 0, 0, errors.New("assinatura corrompida")
	}
	body, err := encrypt(plain, pub, au, nil, nil)
	if err != nil {
		return 0, 0, err
	}
	u, err := url.Parse(x.endpoint)
	if err != nil {
		return 0, 0, err
	}
	authz, err := s.keys.authorization(u.Scheme+"://"+u.Host, s.opt.Subject, s.opt.Now())
	if err != nil {
		return 0, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, x.endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("Authorization", authz)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "3600")
	req.Header.Set("Urgency", "high")
	resp, err := s.opt.Client.Do(req)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %v", errTemporario, errSemURL(err))
	}
	defer resp.Body.Close()
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
		retry = time.Duration(n) * time.Second
	}
	return resp.StatusCode, retry, nil
}

// errSemURL tira a URL (segredo do aparelho) do erro do net/http antes de ir ao log.
func errSemURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
