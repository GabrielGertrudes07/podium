package cost

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Plano 258: em 03/12 09:21Z todas as contas ficaram "falha de rede ao consultar a cota" sem dizer por quê (o erro do http.Client era
// engolido). A causa real foi um hotspot móvel logo depois de o Mac acordar: o DNS (AAAA) levou 5 s e TCP+TLS mais ~6 s, estourando o
// prazo do cliente. A mensagem gravada precisa dizer a causa (tempo esgotado, nome não resolvido, conexão recusada), sem token nem
// cabeçalho, e continuar com o prefixo de sempre.
func TestCotaFalhaDeRedeDizACausaSemSegredo(t *testing.T) {
	lento := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	t.Cleanup(lento.Close)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	recusada := "http://" + ln.Addr().String() + "/uso"
	ln.Close() // porta fechada: conexão recusada

	tokenOK := func(_ context.Context, _ string) (string, error) { return "tok-segredo", nil }
	casos := []struct {
		nome  string
		f     *HTTPFetcher
		ctx   func() (context.Context, context.CancelFunc)
		causa string
	}{
		{"provedor não responde no prazo do cliente", &HTTPFetcher{URL: lento.URL, Token: tokenOK, Client: &http.Client{Timeout: 50 * time.Millisecond}},
			nil, "tempo esgotado"},
		{"leitura do token come o prazo e a requisição nem sai", &HTTPFetcher{URL: lento.URL, Client: &http.Client{Timeout: 5 * time.Second},
			Token: func(_ context.Context, _ string) (string, error) {
				time.Sleep(80 * time.Millisecond)
				return "tok-segredo", nil
			}},
			func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 40*time.Millisecond)
			},
			"tempo esgotado"},
		{"porta fechada", &HTTPFetcher{URL: recusada, Token: tokenOK, Client: &http.Client{Timeout: 2 * time.Second}}, nil, "conexão recusada"},
		{"nome não existe", &HTTPFetcher{URL: "http://cota-podium.invalid/uso", Token: tokenOK, Client: &http.Client{Timeout: 5 * time.Second}},
			nil, "nome do servidor não resolvido"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ctx, cancel := context.Background(), context.CancelFunc(func() {})
			if c.ctx != nil {
				ctx, cancel = c.ctx()
			}
			defer cancel()
			_, err := c.f.Fetch(ctx, "conta-a")
			if err == nil {
				t.Fatal("quer erro de rede, veio nil")
			}
			msg := err.Error()
			if !strings.HasPrefix(msg, "falha de rede ao consultar a cota") || !strings.Contains(msg, c.causa) {
				t.Fatalf("mensagem %q: quer o prefixo de sempre e a causa %q", msg, c.causa)
			}
			if strings.Contains(msg, "tok-segredo") || strings.Contains(msg, "Bearer") {
				t.Fatalf("mensagem vazou a credencial: %q", msg)
			}
			if reasonOf(err) != ReasonUnavailable {
				t.Fatalf("motivo %q, quer %q", reasonOf(err), ReasonUnavailable)
			}
		})
	}
}

// Plano 258: falha de rede é do lado de cá (a consulta nem chegou ao provedor), não carga no provedor. Com o recuo exponencial de até 1 h,
// uma hora sem rede deixava a cota "degradada" (e nenhuma conta livre para a troca automática, que exige cota ok) até 1 h DEPOIS de a rede
// voltar. Como no login vencido, o recuo de rede tem teto curto.
func TestCotaFalhaDeRedeRecuoCurto(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + ln.Addr().String() + "/uso"
	ln.Close()
	ck := &clock{t: time.Date(2026, 12, 3, 9, 21, 0, 0, time.UTC)}
	f := &HTTPFetcher{URL: url, Token: func(context.Context, string) (string, error) { return "tok", nil }, Client: &http.Client{Timeout: 2 * time.Second}}
	contador := &fetcherContado{f: f}
	q := &QuotaCache{Store: newStore(t), Fetcher: contador, Now: ck.now}
	for i := 0; i < 8; i++ { // 8 falhas seguidas: o exponencial já estaria em 64 min
		q.Get(context.Background(), "conta-a")
		ck.t = ck.t.Add(redeRecuoMax)
	}
	if contador.n != 8 {
		t.Fatalf("falha de rede deveria recuar no máximo %s: consultas=%d, quer 8", redeRecuoMax, contador.n)
	}
}

// 5xx continua com o recuo exponencial: é o provedor que está mal, e não se martela quem está mal.
func TestCota5xxMantemRecuoExponencial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	t.Cleanup(srv.Close)
	ck := &clock{t: time.Date(2026, 12, 3, 9, 21, 0, 0, time.UTC)}
	contador := &fetcherContado{f: &HTTPFetcher{URL: srv.URL, Token: func(context.Context, string) (string, error) { return "tok", nil }}}
	q := &QuotaCache{Store: newStore(t), Fetcher: contador, Now: ck.now}
	for i := 0; i < 8; i++ {
		q.Get(context.Background(), "conta-a")
		ck.t = ck.t.Add(redeRecuoMax)
	}
	if contador.n >= 8 {
		t.Fatalf("503 não pode ter o recuo curto da rede: consultas=%d", contador.n)
	}
}

type fetcherContado struct {
	f QuotaFetcher
	n int
}

func (c *fetcherContado) Fetch(ctx context.Context, a string) (QuotaUsage, error) {
	c.n++
	return c.f.Fetch(ctx, a)
}
