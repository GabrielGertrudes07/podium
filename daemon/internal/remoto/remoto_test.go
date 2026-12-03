package remoto

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

const mestre = "token-mestre-de-teste"

// abre um SQLite de verdade, em diretório temporário (nunca o mesa.db do dono), já migrado.
func novoBanco(t *testing.T) *sql.DB {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st.DB()
}

type relogio struct {
	mu sync.Mutex
	t  time.Time
}

func (r *relogio) Now() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *relogio) Add(d time.Duration) {
	r.mu.Lock()
	r.t = r.t.Add(d)
	r.mu.Unlock()
}

func novoServico(t *testing.T) (*Service, *sql.DB, *relogio) {
	t.Helper()
	db := novoBanco(t)
	s := NewService(db)
	rel := &relogio{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	s.now = rel.Now
	return s, db, rel
}

func parear(t *testing.T, s *Service) (token, id, codigo string) {
	t.Helper()
	d, code, _, err := s.Create(context.Background(), "Pixel")
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Pair(context.Background(), code)
	if err != nil {
		t.Fatal(err)
	}
	return res.Token, d.ID, code
}

func TestTokenECodigoNuncaFicamEmClaroNoBanco(t *testing.T) {
	s, db, _ := novoServico(t)
	tok, _, code := parear(t, s)
	if len(tok) != 64 {
		t.Fatalf("token com %d caracteres, quer 64 (32 bytes em hex)", len(tok))
	}
	for _, tabela := range []string{"device", "pair_code", "push_subscription"} {
		rows, err := db.Query(`SELECT * FROM ` + tabela)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			for i, v := range vals {
				txt := ""
				switch x := v.(type) {
				case string:
					txt = x
				case []byte:
					txt = string(x)
				}
				if strings.Contains(txt, tok) || strings.Contains(txt, code) {
					t.Errorf("%s.%s guarda token ou código em claro", tabela, cols[i])
				}
			}
		}
		rows.Close()
	}
	var h string
	if err := db.QueryRow(`SELECT token_hash FROM device`).Scan(&h); err != nil || h != hashHex(tok) {
		t.Errorf("token_hash = %q (err %v), quer o SHA-256 do token", h, err)
	}
}

func TestTokensSaoUnicos(t *testing.T) {
	s, _, _ := novoServico(t)
	vistos := map[string]bool{}
	for i := 0; i < 20; i++ {
		tok, _, code := parear(t, s)
		if vistos[tok] || vistos[code] {
			t.Fatal("token ou código repetido")
		}
		vistos[tok], vistos[code] = true, true
	}
}

func TestPareamento(t *testing.T) {
	ctx := context.Background()
	t.Run("código vale uma vez", func(t *testing.T) {
		s, _, _ := novoServico(t)
		_, _, code := parear(t, s)
		if _, err := s.Pair(ctx, code); err != ErrGone {
			t.Fatalf("2º uso: %v, quer ErrGone", err)
		}
	})
	t.Run("código vence em 5 minutos", func(t *testing.T) {
		s, _, rel := novoServico(t)
		_, code, _, _ := s.Create(ctx, "A")
		rel.Add(PairTTL + time.Second)
		if _, err := s.Pair(ctx, code); err != ErrGone {
			t.Fatalf("vencido: %v, quer ErrGone", err)
		}
	})
	t.Run("código ainda vale no último segundo", func(t *testing.T) {
		s, _, rel := novoServico(t)
		_, code, _, _ := s.Create(ctx, "A")
		rel.Add(PairTTL - time.Second)
		if _, err := s.Pair(ctx, code); err != nil {
			t.Fatalf("a 4m59s: %v", err)
		}
	})
	t.Run("lixo, vazio e enorme", func(t *testing.T) {
		s, _, _ := novoServico(t)
		for _, c := range []string{"", "   ", "nao-existe", strings.Repeat("a", 500)} {
			if _, err := s.Pair(ctx, c); err != ErrGone {
				t.Errorf("código %.10q: %v, quer ErrGone", c, err)
			}
		}
	})
	t.Run("dispositivo revogado antes de parear não pareia", func(t *testing.T) {
		s, _, _ := novoServico(t)
		d, code, _, _ := s.Create(ctx, "A")
		if err := s.Revoke(ctx, d.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Pair(ctx, code); err != ErrGone {
			t.Fatalf("revogado: %v, quer ErrGone", err)
		}
	})
	t.Run("concorrente: só um vence", func(t *testing.T) {
		s, _, _ := novoServico(t)
		_, code, _, _ := s.Create(ctx, "A")
		var wg sync.WaitGroup
		var mu sync.Mutex
		ok, gone := 0, 0
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := s.Pair(ctx, code)
				mu.Lock()
				defer mu.Unlock()
				switch err {
				case nil:
					ok++
				case ErrGone:
					gone++
				default:
					t.Errorf("erro inesperado: %v", err)
				}
			}()
		}
		wg.Wait()
		if ok != 1 || gone != 19 {
			t.Fatalf("ok=%d gone=%d, quer 1 e 19", ok, gone)
		}
	})
}

func TestAutenticarERevogar(t *testing.T) {
	ctx := context.Background()
	s, db, _ := novoServico(t)
	tok, id, _ := parear(t, s)
	if got, ok := s.Authenticate(ctx, tok); !ok || got != id {
		t.Fatalf("Authenticate = %q,%v", got, ok)
	}
	for _, ruim := range []string{"", "x", tok + "0", strings.ToUpper(tok), strings.Repeat("a", 300), hashHex(tok)} {
		if _, ok := s.Authenticate(ctx, ruim); ok {
			t.Errorf("token %.12q não deveria valer (o hash também não vale como token)", ruim)
		}
	}
	// assinatura de push e WebSocket abertos caem junto
	if _, err := db.Exec(`INSERT INTO push_subscription(id,device_id,endpoint,p256dh,auth,created_at) VALUES ('s1',?,'https://x.test/1','a','b','2026-11-29T12:00:00Z')`, id); err != nil {
		t.Fatal(err)
	}
	wsCtx, solta := s.Track(ctx, id)
	defer solta()
	if err := s.Revoke(ctx, id); err != nil {
		t.Fatal(err)
	}
	select {
	case <-wsCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("WebSocket do dispositivo revogado não caiu")
	}
	if _, ok := s.Authenticate(ctx, tok); ok {
		t.Fatal("token revogado ainda vale")
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM push_subscription`).Scan(&n)
	if n != 0 {
		t.Errorf("revogar deveria apagar as assinaturas de push, sobraram %d", n)
	}
	// revogar de novo: idempotente, mesmo revoked_at
	d1, _ := s.Get(ctx, id)
	if err := s.Revoke(ctx, id); err != nil {
		t.Fatalf("revogar 2x: %v", err)
	}
	d2, _ := s.Get(ctx, id)
	if d1.RevokedAt == nil || d2.RevokedAt == nil || *d1.RevokedAt != *d2.RevokedAt {
		t.Errorf("revoked_at mudou: %v -> %v", d1.RevokedAt, d2.RevokedAt)
	}
	if err := s.Revoke(ctx, "nao-existe"); err != ErrNotFound {
		t.Errorf("revogar inexistente: %v, quer ErrNotFound", err)
	}
}

func TestLastSeenGravaNoMaximoUmaVezPorMinuto(t *testing.T) {
	ctx := context.Background()
	s, db, rel := novoServico(t)
	tok, id, _ := parear(t, s)
	lido := func() string {
		var v sql.NullString
		db.QueryRow(`SELECT last_seen_at FROM device WHERE id=?`, id).Scan(&v)
		return v.String
	}
	s.Authenticate(ctx, tok)
	primeiro := lido()
	if primeiro == "" {
		t.Fatal("last_seen_at vazio depois do primeiro uso")
	}
	rel.Add(30 * time.Second)
	s.Authenticate(ctx, tok)
	if lido() != primeiro {
		t.Error("gravou last_seen_at com menos de 1 minuto")
	}
	rel.Add(31 * time.Second)
	s.Authenticate(ctx, tok)
	if lido() == primeiro {
		t.Error("não atualizou last_seen_at depois de 1 minuto")
	}
}

func TestLimiter(t *testing.T) {
	rel := &relogio{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	l := NewLimiter(5, time.Minute, rel.Now)
	for i := 0; i < 5; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("tentativa %d negada", i+1)
		}
	}
	ok, wait := l.Allow("a")
	if ok || wait < 1 || wait > 61 {
		t.Fatalf("6ª tentativa: ok=%v wait=%d", ok, wait)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Error("outra origem não pode ser afetada")
	}
	rel.Add(61 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Error("depois da janela volta a permitir")
	}
}

// --- HTTP: borda, rotas e rotas fechadas ---

type pushDummy struct {
	subs map[string]string
}

func (p *pushDummy) PublicKey() string { return "chave-publica-de-teste" }
func (p *pushDummy) Subscribe(_ context.Context, id, ep, _, _ string) error {
	if !strings.HasPrefix(ep, "https://") {
		return &BadSubscription{Msg: "endpoint precisa ser https"}
	}
	p.subs[ep] = id
	return nil
}
func (p *pushDummy) Unsubscribe(_ context.Context, _, ep string) error {
	delete(p.subs, ep)
	return nil
}

type borda struct {
	ts  *httptest.Server
	rm  *Remote
	svc *Service
	log *bytes.Buffer
}

func novaBorda(t *testing.T, web http.Handler, hosts ...string) *borda {
	t.Helper()
	svc, _, _ := novoServico(t)
	rm := &Remote{Svc: svc, Master: mestre, Hosts: hosts, Bind: "127.0.0.1", Pair: NewLimiter(5, time.Minute, nil), Push: &pushDummy{subs: map[string]string{}}, Web: web, PublicURL: "https://mac.tail1234.ts.net"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"dispositivo": DeviceID(r)})
	})
	mux.HandleFunc("GET /v1/stream", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	// plano 65: ecos das rotas de funcionários (o corpo de POST …/estado tem de chegar intacto depois da conferência da borda)
	mux.HandleFunc("POST /v1/funcionarios/{id}/estado", func(w http.ResponseWriter, r *http.Request) { io.Copy(w, r.Body) })
	mux.HandleFunc("PATCH /v1/funcionarios/{id}", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "editou") })
	mux.HandleFunc("GET /v1/funcionarios", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "lista") })
	rm.Mount(mux)
	buf := &bytes.Buffer{}
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	ts := httptest.NewServer(rm.Edge(mux, api.RequireToken(mestre, mux)))
	t.Cleanup(ts.Close)
	return &borda{ts: ts, rm: rm, svc: svc, log: buf}
}

func (b *borda) req(t *testing.T, method, path, token, host string, body any) (int, string, http.Header) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		rd = bytes.NewReader(j)
	}
	r, _ := http.NewRequest(method, b.ts.URL+path, rd)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if host != "" {
		r.Host = host
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b2, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b2), resp.Header
}

func (b *borda) criarEParear(t *testing.T) (token, id string) {
	t.Helper()
	st, body, _ := b.req(t, "POST", "/v1/devices", mestre, "", api.CreateDeviceRequest{Name: "Pixel 9"})
	if st != 201 {
		t.Fatalf("criar dispositivo: %d %s", st, body)
	}
	var dp api.DevicePairing
	json.Unmarshal([]byte(body), &dp)
	st, body, _ = b.req(t, "POST", "/v1/pair", "", "", api.PairRequest{Code: dp.PairCode})
	if st != 200 {
		t.Fatalf("parear: %d %s", st, body)
	}
	var pr api.PairResult
	json.Unmarshal([]byte(body), &pr)
	return pr.Token, pr.Device.ID
}

func TestCriarDispositivoDevolveLinkComCodigoNoFragmento(t *testing.T) {
	b := novaBorda(t, nil)
	st, body, _ := b.req(t, "POST", "/v1/devices", mestre, "", api.CreateDeviceRequest{Name: "Pixel 9"})
	if st != 201 {
		t.Fatalf("%d %s", st, body)
	}
	var dp api.DevicePairing
	json.Unmarshal([]byte(body), &dp)
	if dp.PairURL != "https://mac.tail1234.ts.net/pair#"+dp.PairCode || len(dp.PairCode) != 32 {
		t.Errorf("pair_url = %q code = %q", dp.PairURL, dp.PairCode)
	}
	if strings.Contains(dp.PairURL, "?") {
		t.Error("o código não pode ir na query: proxies e logs enxergam a query, não o fragmento")
	}
	if dp.ExpiresAt != "2026-11-29T12:05:00Z" { // relógio do teste em 12:00 + 5 min
		t.Errorf("expires_at = %q, quer 5 minutos depois da criação", dp.ExpiresAt)
	}
	// nome inválido
	for _, n := range []string{"", "   ", strings.Repeat("x", 81)} {
		if st, _, _ := b.req(t, "POST", "/v1/devices", mestre, "", api.CreateDeviceRequest{Name: n}); st != 400 {
			t.Errorf("nome %.5q: %d, quer 400", n, st)
		}
	}
}

func TestDispositivoNaoAdministraDispositivos(t *testing.T) {
	b := novaBorda(t, nil)
	tok, id := b.criarEParear(t)
	for _, c := range [][2]string{{"POST", "/v1/devices"}, {"GET", "/v1/devices"}, {"DELETE", "/v1/devices/" + id}} {
		var body any
		if c[0] == "POST" {
			body = api.CreateDeviceRequest{Name: "outro"}
		}
		st, resp, _ := b.req(t, c[0], c[1], tok, "", body)
		if st != 403 || !strings.Contains(resp, api.CodeForbidden) {
			t.Errorf("%s %s com token de dispositivo: %d %s, quer 403", c[0], c[1], st, resp)
		}
	}
	// o token mestre continua listando e o dispositivo segue válido (o 403 não revogou nada)
	if st, body, _ := b.req(t, "GET", "/v1/devices", mestre, "", nil); st != 200 || !strings.Contains(body, id) {
		t.Errorf("listar com mestre: %d %s", st, body)
	}
	if st, _, _ := b.req(t, "GET", "/v1/sessions", tok, "", nil); st != 200 {
		t.Errorf("dispositivo perdeu acesso: %d", st)
	}
}

func TestAutenticacaoNaBorda(t *testing.T) {
	b := novaBorda(t, nil)
	tok, id := b.criarEParear(t)
	casos := []struct {
		nome, token string
		status      int
		quem        string
	}{
		{"sem token", "", 401, ""},
		{"token errado", "errado", 401, ""},
		{"token mestre", mestre, 200, ""},
		{"token de dispositivo", tok, 200, id},
		{"hash do token não vale", hashHex(tok), 401, ""},
	}
	for _, c := range casos {
		st, body, _ := b.req(t, "GET", "/v1/sessions", c.token, "", nil)
		if st != c.status {
			t.Errorf("%s: %d %s, quer %d", c.nome, st, body, c.status)
		}
		if c.status == 200 && !strings.Contains(body, `"dispositivo":"`+c.quem+`"`) {
			t.Errorf("%s: corpo %s", c.nome, body)
		}
	}
	// revogação: vale na hora, e o dispositivo revogado recebe 401
	if st, _, _ := b.req(t, "DELETE", "/v1/devices/"+id, mestre, "", nil); st != 204 {
		t.Fatalf("revogar: %d", st)
	}
	if st, _, _ := b.req(t, "GET", "/v1/sessions", tok, "", nil); st != 401 {
		t.Errorf("token revogado: %d, quer 401", st)
	}
	if st, _, _ := b.req(t, "DELETE", "/v1/devices/"+id, mestre, "", nil); st != 204 {
		t.Errorf("revogar 2x: %d, quer 204 (idempotente)", st)
	}
	if st, _, _ := b.req(t, "DELETE", "/v1/devices/inexistente", mestre, "", nil); st != 404 {
		t.Errorf("revogar inexistente: %d, quer 404", st)
	}
}

func TestRevogarDerrubaWebSocketAbertoDoDispositivo(t *testing.T) {
	b := novaBorda(t, nil)
	tok, id := b.criarEParear(t)
	r, _ := http.NewRequest("GET", b.ts.URL+"/v1/stream", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	r.Header.Set("Upgrade", "websocket")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	fim := make(chan struct{})
	go func() { io.Copy(io.Discard, resp.Body); close(fim) }()
	if st, _, _ := b.req(t, "DELETE", "/v1/devices/"+id, mestre, "", nil); st != 204 {
		t.Fatalf("revogar: %d", st)
	}
	select {
	case <-fim:
	case <-time.After(2 * time.Second):
		t.Fatal("a conexão aberta do dispositivo revogado continuou viva")
	}
}

func TestHostInvalidoRecebe421(t *testing.T) {
	b := novaBorda(t, nil, "mac.tail1234.ts.net")
	for _, host := range []string{"evil.example.com", "evil.example.com:7420", "127.0.0.1.evil.com", "0.0.0.0:7420", "mac.tail1234.ts.net:1;report-uri", "mac.tail1234.ts.net:abc", "mac.tail1234.ts.net;x"} {
		st, body, _ := b.req(t, "GET", "/v1/sessions", mestre, host, nil)
		if st != 421 || !strings.Contains(body, api.CodeMisdirected) {
			t.Errorf("Host %q: %d %s, quer 421", host, st, body)
		}
		// nem /healthz nem /v1/pair escapam da checagem de Host
		if st, _, _ := b.req(t, "GET", "/healthz", "", host, nil); st != 421 {
			t.Errorf("/healthz com Host %q: %d", host, st)
		}
		if st, _, _ := b.req(t, "POST", "/v1/pair", "", host, api.PairRequest{Code: "x"}); st != 421 {
			t.Errorf("/v1/pair com Host %q: %d", host, st)
		}
	}
	for _, host := range []string{"127.0.0.1:7420", "localhost:7420", "mac.tail1234.ts.net", "MAC.tail1234.ts.net:443"} {
		if st, body, _ := b.req(t, "GET", "/v1/sessions", mestre, host, nil); st != 200 {
			t.Errorf("Host %q: %d %s, quer 200", host, st, body)
		}
	}
}

func TestBindEmTodasAsInterfacesContinuaRecusado(t *testing.T) {
	for _, a := range []string{"0.0.0.0:7420", "[::]:7420", ":7420"} {
		if err := api.ValidateBind(a); err == nil {
			t.Errorf("ValidateBind(%q) aceitou", a)
		}
	}
	if err := api.ValidateBind("127.0.0.1:7420"); err != nil {
		t.Error(err)
	}
}

func TestSoHealthzEPairSaoPublicos(t *testing.T) {
	b := novaBorda(t, nil)
	if st, _, _ := b.req(t, "GET", "/healthz", "", "", nil); st != 200 {
		t.Errorf("/healthz: %d", st)
	}
	if st, _, _ := b.req(t, "POST", "/v1/pair", "", "", api.PairRequest{Code: "nao-existe"}); st != 410 {
		t.Errorf("/v1/pair com código ruim: %d, quer 410", st)
	}
	for _, c := range [][2]string{{"GET", "/v1/sessions"}, {"GET", "/v1/devices"}, {"POST", "/v1/devices"}, {"GET", "/v1/push/vapid-key"}, {"POST", "/v1/push/subscribe"}, {"DELETE", "/v1/push/subscribe"}, {"GET", "/v1/pair"}} {
		if st, _, _ := b.req(t, c[0], c[1], "", "", nil); st != 401 && st != 405 && st != 404 {
			t.Errorf("%s %s sem token: %d, quer 401", c[0], c[1], st)
		}
	}
	if st, _, _ := b.req(t, "GET", "/v1/devices", "", "", nil); st != 401 {
		t.Errorf("GET /v1/devices sem token: %d", st)
	}
}

func TestPareamentoLimitaA5PorMinuto(t *testing.T) {
	b := novaBorda(t, nil)
	for i := 1; i <= 5; i++ {
		if st, _, _ := b.req(t, "POST", "/v1/pair", "", "", api.PairRequest{Code: "x"}); st != 410 {
			t.Fatalf("tentativa %d: %d, quer 410", i, st)
		}
	}
	st, body, h := b.req(t, "POST", "/v1/pair", "", "", api.PairRequest{Code: "x"})
	if st != 429 || !strings.Contains(body, api.CodeRateLimited) || h.Get("Retry-After") == "" {
		t.Fatalf("6ª tentativa: %d %s (Retry-After %q)", st, body, h.Get("Retry-After"))
	}
	// mesmo com um código certo, a origem bloqueada não pareia
	_, body2, _ := b.req(t, "POST", "/v1/devices", mestre, "", api.CreateDeviceRequest{Name: "A"})
	var dp api.DevicePairing
	json.Unmarshal([]byte(body2), &dp)
	if st, _, _ := b.req(t, "POST", "/v1/pair", "", "", api.PairRequest{Code: dp.PairCode}); st != 429 {
		t.Errorf("origem bloqueada pareou: %d", st)
	}
}

func TestPareamentoHTTPUsoUnicoEVencimento(t *testing.T) {
	b := novaBorda(t, nil)
	_, body, _ := b.req(t, "POST", "/v1/devices", mestre, "", api.CreateDeviceRequest{Name: "A"})
	var dp api.DevicePairing
	json.Unmarshal([]byte(body), &dp)
	st, resp, h := b.req(t, "POST", "/v1/pair", "", "", api.PairRequest{Code: dp.PairCode})
	if st != 200 || h.Get("Cache-Control") != "no-store" {
		t.Fatalf("1º uso: %d %s (Cache-Control %q)", st, resp, h.Get("Cache-Control"))
	}
	if st, _, _ := b.req(t, "POST", "/v1/pair", "", "", api.PairRequest{Code: dp.PairCode}); st != 410 {
		t.Errorf("2º uso: %d, quer 410", st)
	}
	if st, _, _ := b.req(t, "POST", "/v1/pair", "", "", map[string]any{"code": "x", "extra": 1}); st != 400 {
		t.Errorf("campo desconhecido: %d, quer 400", st)
	}
}

func TestPushSoParaDispositivo(t *testing.T) {
	b := novaBorda(t, nil)
	tok, _ := b.criarEParear(t)
	sub := api.PushSubscribeRequest{Endpoint: "https://push.example/abc", Keys: api.PushKeys{P256dh: "a", Auth: "b"}}
	if st, _, _ := b.req(t, "POST", "/v1/push/subscribe", mestre, "", sub); st != 403 {
		t.Errorf("token mestre assinando push: %d, quer 403", st)
	}
	if st, _, _ := b.req(t, "POST", "/v1/push/subscribe", tok, "", sub); st != 204 {
		t.Errorf("dispositivo assinando: %d, quer 204", st)
	}
	if st, body, _ := b.req(t, "POST", "/v1/push/subscribe", tok, "", api.PushSubscribeRequest{Endpoint: "http://inseguro"}); st != 400 {
		t.Errorf("endpoint http: %d %s, quer 400", st, body)
	}
	if st, _, _ := b.req(t, "DELETE", "/v1/push/subscribe", tok, "", api.PushUnsubscribeRequest{Endpoint: sub.Endpoint}); st != 204 {
		t.Errorf("cancelar: %d", st)
	}
	if st, body, _ := b.req(t, "GET", "/v1/push/vapid-key", tok, "", nil); st != 200 || !strings.Contains(body, "chave-publica") {
		t.Errorf("vapid-key: %d %s", st, body)
	}
}

func TestLogNaoTemTokenNemCodigoNemHash(t *testing.T) {
	b := novaBorda(t, nil)
	_, body, _ := b.req(t, "POST", "/v1/devices", mestre, "", api.CreateDeviceRequest{Name: "A"})
	var dp api.DevicePairing
	json.Unmarshal([]byte(body), &dp)
	_, body, _ = b.req(t, "POST", "/v1/pair", "", "", api.PairRequest{Code: dp.PairCode})
	var pr api.PairResult
	json.Unmarshal([]byte(body), &pr)
	b.req(t, "GET", "/v1/sessions", pr.Token, "", nil)
	b.req(t, "POST", "/v1/pair", "", "", api.PairRequest{Code: dp.PairCode}) // 2º uso
	b.req(t, "DELETE", "/v1/devices/"+pr.Device.ID, mestre, "", nil)
	b.req(t, "GET", "/v1/sessions", pr.Token, "", nil)
	saida := b.log.String()
	for _, segredo := range []string{pr.Token, dp.PairCode, hashHex(pr.Token), hashHex(dp.PairCode), mestre} {
		if strings.Contains(saida, segredo) {
			t.Errorf("o log contém um segredo: %q", segredo)
		}
	}
}

func TestPWAEServicoDoCliente(t *testing.T) {
	dir := t.TempDir()
	escreve := func(rel, conteudo string) {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(conteudo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	escreve("index.html", `<meta http-equiv="Content-Security-Policy" content="connect-src 'self' http://127.0.0.1:* ws://127.0.0.1:* http://localhost:* ws://localhost:*"><div id=root></div>`)
	escreve("sw.js", "// sw")
	escreve("manifest.webmanifest", "{}")
	escreve("assets/app-abc123.js", "console.log(1)")
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir), "segredo-fora-da-raiz.txt"), []byte("SEGREDO"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(filepath.Join(filepath.Dir(dir), "segredo-fora-da-raiz.txt")) })
	b := novaBorda(t, WebHandler(dir), "mac.tail1234.ts.net")

	st, body, h := b.req(t, "GET", "/", "", "mac.tail1234.ts.net", nil)
	if st != 200 || !strings.Contains(body, "wss://mac.tail1234.ts.net") || strings.Contains(body, "127.0.0.1:*") {
		t.Errorf("index: %d %s", st, body)
	}
	if h.Get("Cache-Control") != "no-cache" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("cabeçalhos do index: %v", h)
	}
	if st, body, _ := b.req(t, "GET", "/pair", "", "", nil); st != 200 || !strings.Contains(body, "id=root") {
		t.Errorf("/pair deve cair no index.html (SPA): %d", st)
	}
	if _, _, h := b.req(t, "GET", "/sw.js", "", "", nil); h.Get("Cache-Control") != "no-cache" {
		t.Errorf("sw.js precisa de no-cache, veio %q", h.Get("Cache-Control"))
	}
	if _, _, h := b.req(t, "GET", "/assets/app-abc123.js", "", "", nil); !strings.Contains(h.Get("Cache-Control"), "immutable") {
		t.Errorf("assets com hash: %q", h.Get("Cache-Control"))
	}
	if st, _, _ := b.req(t, "GET", "/assets/nao-existe.js", "", "", nil); st != 404 {
		t.Errorf("arquivo inexistente com extensão: %d, quer 404 (nunca index.html no lugar de .js)", st)
	}
	for _, p := range []string{"/../segredo-fora-da-raiz.txt", "/%2e%2e/segredo-fora-da-raiz.txt", "/assets/../../segredo-fora-da-raiz.txt", "/..%2fsegredo-fora-da-raiz.txt"} {
		if _, body, _ := b.req(t, "GET", p, "", "", nil); strings.Contains(body, "SEGREDO") {
			t.Errorf("path traversal em %q vazou arquivo", p)
		}
	}
	if st, _, _ := b.req(t, "POST", "/index.html", "", "", nil); st == 200 {
		t.Errorf("POST no cliente web: %d", st)
	}
	// a API nunca cai no cliente web: sem token, 401 de API
	if st, body, _ := b.req(t, "GET", "/v1/sessions", "", "", nil); st != 401 || strings.Contains(body, "id=root") {
		t.Errorf("/v1 sem token: %d %s", st, body)
	}
	if st, body, _ := b.req(t, "GET", "/v1/nada", "", "", nil); st == 200 || strings.Contains(body, "id=root") {
		t.Errorf("/v1/nada caiu no cliente web: %d", st)
	}
}

// O celular só vê, aprova e conversa: tudo que dá poder além disso é 403 para token de dispositivo (e segue 200 para o do Mac).
func TestRotasDeDispositivoSaoUmaListaFechada(t *testing.T) {
	cases := []struct {
		m, p string
		ok   bool
	}{
		{"GET", "/v1/sessions", true}, {"GET", "/v1/sessions/abc", true}, {"GET", "/v1/sessions/abc/output", true},
		{"GET", "/v1/sessions/abc/stream", true}, {"GET", "/v1/events", true}, {"POST", "/v1/sessions/abc/input", true},
		{"GET", "/v1/queue", true}, {"POST", "/v1/queue/q1/decide", true}, {"GET", "/v1/cost/summary", true},
		{"GET", "/v1/push/vapid-key", true}, {"POST", "/v1/push/subscribe", true}, {"DELETE", "/v1/push/subscribe", true},
		{"GET", "/v1/efforts", true}, {"GET", "/v1/efforts/e1", true}, {"POST", "/v1/efforts/e1/approve", true},
		{"POST", "/v1/efforts/e1/adjust", true}, {"POST", "/v1/efforts/e1/reject", true}, {"POST", "/v1/efforts/e1/conclude", false},
		{"POST", "/v1/efforts", false}, {"DELETE", "/v1/efforts/e1", false}, {"GET", "/v1/sessions/abc/effort", false},
		{"POST", "/v1/sessions/abc/effort/deliver", false}, {"GET", "/v1/efforts/e1/approve", false},
		{"POST", "/v1/sessions", false}, {"DELETE", "/v1/sessions/abc", false}, {"POST", "/v1/sessions/abc/orchestrator", false},
		{"POST", "/v1/sessions/abc/report", false}, {"POST", "/v1/sessions/abc/fork", false}, {"POST", "/v1/sessions/abc/resume", false},
		{"POST", "/v1/sessions/abc/renew", false}, {"POST", "/v1/sessions/abc/worktree/remove", false}, {"POST", "/v1/sessions/abc/anexos", false},
		{"POST", "/v1/sessions/abc/rename", false}, {"GET", "/v1/sessions/abc/tree", false}, {"GET", "/v1/sessions/abc/child-events", false},
		{"POST", "/v1/queue/requests", false}, {"GET", "/v1/fs/complete", false}, {"PUT", "/v1/awake/display", false},
		{"PUT", "/v1/auto-resume", false}, {"GET", "/v1/history", false}, {"GET", "/v1/search", false}, {"GET", "/v1/accounts", false},
		{"POST", "/v1/accounts", false}, {"PATCH", "/v1/accounts/x", false}, {"DELETE", "/v1/accounts/x", false}, {"GET", "/v1/accounts/sugestoes", false}, {"GET", "/v1/setup", false},
		{"POST", "/v1/accounts/x/login", false}, {"GET", "/v1/accounts/x/login", false}, {"POST", "/v1/accounts/x/login/code", false}, {"DELETE", "/v1/accounts/x/login", false},
		{"POST", "/v1/devices", false}, {"GET", "/v1/devices", false}, {"DELETE", "/v1/devices/x", false},
		// plano 67E: o chat no celular (ler, mandar, parar, abrir prévia); trocar o modo continua só do Mac
		{"GET", "/v1/sessions/abc/chat", true}, {"GET", "/v1/sessions/abc/conversation", true}, {"GET", "/v1/sessions/abc/anteriores", true}, {"POST", "/v1/sessions/abc/anteriores", false}, {"POST", "/v1/sessions/abc/messages", true},
		{"POST", "/v1/sessions/abc/interrupt", true}, {"GET", "/v1/sessions/abc/artifacts/a1", true}, {"POST", "/v1/sessions/abc/mode", false},
		{"GET", "/v1/sessions/abc/messages", false}, {"POST", "/v1/sessions/abc/chat", false}, {"POST", "/v1/sessions/abc/artifacts/a1", false},
		{"GET", "/v1/sessions/abc/artifacts", false}, {"GET", "/v1/sessions/abc/artifacts/a1/x", false},
		{"GET", "/v1/sessions/abc/output/extra", false}, {"GET", "/v1/sessions/", false}, {"GET", "/v1/sessions//chat", false}, {"GET", "/v1/sessions/abc/chat/", false},
		{"GET", "/v1/sessions/../chat", false}, {"POST", "/v1/sessions//messages", false}, {"POST", "/v1/sessions/abc/messages/", false},
		{"GET", "/v1/sessions/abc/artifacts/..", false}, {"HEAD", "/v1/sessions/abc/chat", false}, {"OPTIONS", "/v1/sessions/abc/messages", false},
		{"DELETE", "/v1/sessions/abc/chat", false}, {"PUT", "/v1/sessions/abc/messages", false}, {"PATCH", "/v1/sessions/abc/interrupt", false},
		// plano 88: o celular troca modelo/esforço (PATCH da sessão) e lê o catálogo; nada além disso
		{"PATCH", "/v1/sessions/abc", true}, {"GET", "/v1/models", true}, {"PATCH", "/v1/sessions", false}, {"PATCH", "/v1/sessions//", false},
		{"PATCH", "/v1/sessions/abc/mode", false}, {"POST", "/v1/models", false}, {"DELETE", "/v1/sessions/abc", false}, {"PUT", "/v1/sessions/abc", false},
		{"GET", "/v1", false}, {"GET", "/outra", false},
		// plano 65 (C10): o celular lê os funcionários, executa e pausa; criar, editar, ativar, aposentar, teto, caderno e memória só no Mac
		{"GET", "/v1/funcionarios", true}, {"GET", "/v1/funcionarios/resumo", true}, {"GET", "/v1/funcionarios/f1", true},
		{"GET", "/v1/funcionarios/f1/execucoes", true}, {"GET", "/v1/funcionarios/execucoes/e1", true}, {"GET", "/v1/funcionarios/f1/caderno", true},
		{"POST", "/v1/funcionarios/f1/executar", true}, {"POST", "/v1/funcionarios/f1/estado", true},
		{"POST", "/v1/funcionarios", false}, {"PATCH", "/v1/funcionarios/f1", false}, {"PUT", "/v1/funcionarios/teto-global", false},
		{"PUT", "/v1/funcionarios/f1/notas", false}, {"DELETE", "/v1/funcionarios/f1/estado-memoria", false}, {"DELETE", "/v1/funcionarios/f1", false},
		{"POST", "/v1/funcionarios/execucoes/e1/cancelar", false}, {"POST", "/v1/funcionarios/execucoes/e1/conversa", false},
		{"POST", "/v1/funcionarios/execucoes/executar", false}, {"GET", "/v1/funcionarios//execucoes", false}, {"GET", "/v1/funcionarios/f1/x/y", false},
		// segredos no Podium: o celular não grava credencial nem pede em nome de sessão (só recusa, pelo decide da fila)
		{"POST", "/v1/credenciais", false}, {"POST", "/v1/sessions/abc/credencial", false}, {"GET", "/v1/sessions/abc/credencial/q1", false},
	}
	for _, c := range cases {
		if got := rotaDeDispositivo(c.m, c.p); got != c.ok {
			t.Errorf("rotaDeDispositivo(%s %s) = %v, quer %v", c.m, c.p, got, c.ok)
		}
	}
	b := novaBorda(t, nil)
	tok, _ := b.criarEParear(t)
	for _, p := range []string{"/v1/fs/complete", "/v1/history"} {
		if st, body, _ := b.req(t, "GET", p, tok, "", nil); st != 403 || !strings.Contains(body, api.CodeForbidden) {
			t.Errorf("GET %s com dispositivo: %d %s, quer 403", p, st, body)
		}
	}
	if st, _, _ := b.req(t, "POST", "/v1/sessions", tok, "", map[string]string{"x": "y"}); st != 403 {
		t.Errorf("criar sessão com dispositivo: %d, quer 403", st)
	}
	// plano 67E: pelo HTTP real, cada rota do chat que continua só do Mac devolve 403 com o token do aparelho
	for _, c := range []struct{ m, p string }{
		{"POST", "/v1/sessions/abc/mode"}, {"POST", "/v1/sessions/abc/anexos"}, {"DELETE", "/v1/sessions/abc/messages"},
		{"PUT", "/v1/sessions/abc/chat"}, {"PATCH", "/v1/sessions/abc/interrupt"}, {"POST", "/v1/sessions/abc/chat"},
		{"POST", "/v1/sessions/abc/artifacts/a1"}, {"GET", "/v1/sessions/abc/artifacts"}, {"GET", "/v1/sessions/abc/artifacts/a1/x"},
		{"POST", "/v1/sessions/abc/rename"}, {"DELETE", "/v1/sessions/abc"}, {"GET", "/v1/sessions/abc/tree"},
	} {
		if st, body, _ := b.req(t, c.m, c.p, tok, "", nil); st != 403 || !strings.Contains(body, api.CodeForbidden) {
			t.Errorf("%s %s com dispositivo: %d %s, quer 403", c.m, c.p, st, body)
		}
	}
}

func TestPairExigeJSON(t *testing.T) {
	b := novaBorda(t, nil)
	r, _ := http.NewRequest("POST", b.ts.URL+"/v1/pair", strings.NewReader(`{"code":"x"}`))
	r.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 415 {
		t.Errorf("pair com text/plain: %d, quer 415", resp.StatusCode)
	}
}

// Plano 48: Digital Asset Links do TWA. Rota pública (o Chrome do Android busca sem token), só leitura, 404 sem arquivo.
func TestAssetLinks(t *testing.T) {
	const doc = `[{"relation":["delegate_permission/common.handle_all_urls"],"target":{"namespace":"android_app","package_name":"com.podium.app","sha256_cert_fingerprints":["AA:BB"]}}]`
	dir := t.TempDir()
	arq := filepath.Join(dir, "assetlinks.json")
	web := t.TempDir()
	os.WriteFile(filepath.Join(web, "index.html"), []byte(`<div id=root></div>`), 0o644)

	casos := []struct {
		nome    string
		web     http.Handler
		arquivo func() string // devolve o caminho configurado
		host    string
		metodo  string
		status  int
		corpo   string
	}{
		{"com arquivo", nil, func() string { os.WriteFile(arq, []byte(doc), 0o600); return arq }, "mac.tail1234.ts.net", "GET", 200, doc},
		{"com arquivo e PWA ligada (não cai no index.html)", WebHandler(web), func() string { os.WriteFile(arq, []byte(doc), 0o600); return arq }, "mac.tail1234.ts.net", "GET", 200, doc},
		{"HEAD", nil, func() string { os.WriteFile(arq, []byte(doc), 0o600); return arq }, "mac.tail1234.ts.net", "HEAD", 200, ""},
		{"arquivo não existe", nil, func() string { return filepath.Join(dir, "nao-existe.json") }, "mac.tail1234.ts.net", "GET", 404, ""},
		{"sem caminho configurado", nil, func() string { return "" }, "mac.tail1234.ts.net", "GET", 404, ""},
		{"sem caminho e PWA ligada (404, não o index.html)", WebHandler(web), func() string { return "" }, "mac.tail1234.ts.net", "GET", 404, ""},
		{"Host fora da lista", nil, func() string { os.WriteFile(arq, []byte(doc), 0o600); return arq }, "evil.example.com", "GET", 421, ""},
		{"POST não é permitido", nil, func() string { os.WriteFile(arq, []byte(doc), 0o600); return arq }, "mac.tail1234.ts.net", "POST", 405, ""},
		{"JSON inválido no arquivo vira 404 (nunca serve lixo)", nil, func() string { os.WriteFile(arq, []byte("não é json"), 0o600); return arq }, "mac.tail1234.ts.net", "GET", 404, ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			b := novaBorda(t, c.web, "mac.tail1234.ts.net")
			b.rm.AssetLinksFile = c.arquivo()
			st, body, h := b.req(t, c.metodo, "/.well-known/assetlinks.json", "", c.host, nil) // sem token de propósito
			if st != c.status {
				t.Fatalf("status %d (%s), quer %d", st, body, c.status)
			}
			if c.corpo != "" && body != c.corpo {
				t.Errorf("corpo = %q", body)
			}
			if st == 200 && !strings.HasPrefix(h.Get("Content-Type"), "application/json") {
				t.Errorf("Content-Type = %q", h.Get("Content-Type"))
			}
		})
	}
}

// Plano 65 (C10): o celular recusa PATCH, aceita GET e só pausa (ativar e aposentar são do Mac); o corpo do pause chega intacto ao handler.
func TestBordaFuncionariosCelularSoPausa(t *testing.T) {
	b := novaBorda(t, nil)
	tok, _ := b.criarEParear(t)
	if st, body, _ := b.req(t, "GET", "/v1/funcionarios", tok, "", nil); st != 200 || body != "lista" {
		t.Errorf("GET lista: %d %q, quer 200 lista", st, body)
	}
	if st, _, _ := b.req(t, "PATCH", "/v1/funcionarios/f1", tok, "", map[string]any{"nome": "x"}); st != 403 {
		t.Errorf("PATCH no celular: %d, quer 403", st)
	}
	if st, _, _ := b.req(t, "PATCH", "/v1/funcionarios/f1", mestre, "", map[string]any{"nome": "x"}); st != 200 {
		t.Errorf("PATCH no Mac: %d, quer 200", st)
	}
	st, body, _ := b.req(t, "POST", "/v1/funcionarios/f1/estado", tok, "", map[string]string{"estado": "pausado"})
	if st != 200 || body != `{"estado":"pausado"}` {
		t.Errorf("pausar no celular: %d %q, quer 200 com o corpo intacto", st, body)
	}
	for _, e := range []string{"ativo", "aposentado", "rascunho", ""} {
		if st, _, _ := b.req(t, "POST", "/v1/funcionarios/f1/estado", tok, "", map[string]string{"estado": e}); st != 403 {
			t.Errorf("estado %q no celular: %d, quer 403", e, st)
		}
	}
	if st, _, _ := b.req(t, "POST", "/v1/funcionarios/f1/estado", tok, "", nil); st != 403 {
		t.Errorf("estado sem corpo no celular: %d, quer 403", st)
	}
	if st, _, _ := b.req(t, "POST", "/v1/funcionarios/f1/estado", mestre, "", map[string]string{"estado": "ativo"}); st != 200 {
		t.Errorf("ativar no Mac: %d, quer 200", st)
	}
}
