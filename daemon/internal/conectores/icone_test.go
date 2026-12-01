package conectores

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	pngMin  = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 24)...)
	icoMin  = append([]byte{0, 0, 1, 0, 1, 0}, make([]byte, 16)...)
	webpMin = []byte("RIFF\x10\x00\x00\x00WEBPVP8 ")
	svgMin  = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"></svg>`)
)

// mundo é a "internet" de mentira: um único servidor TLS que atende vários hosts (o cliente resolve todos para 127.0.0.1).
type mundo struct {
	ts     *httptest.Server
	mu     sync.Mutex
	rotas  map[string]http.HandlerFunc // "host path" → handler
	chamas map[string]int
}

func novoMundo(t *testing.T) *mundo {
	m := &mundo{rotas: map[string]http.HandlerFunc{}, chamas: map[string]int{}}
	m.ts = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		k := host + " " + r.URL.Path
		m.mu.Lock()
		m.chamas[k]++
		h := m.rotas[k]
		m.mu.Unlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(m.ts.Close)
	return m
}

func (m *mundo) em(hostPath string, h http.HandlerFunc) {
	m.mu.Lock()
	m.rotas[hostPath] = h
	m.mu.Unlock()
}
func (m *mundo) vezes(hostPath string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.chamas[hostPath]
}

// porta do servidor de teste: todo host "x.test" vira 127.0.0.1:<porta>.
func (m *mundo) cliente() *http.Client {
	_, porta, _ := net.SplitHostPort(m.ts.Listener.Addr().String())
	cl := NovoClienteIcones(func(net.IP) bool { return true })
	tr := cl.Transport.(*http.Transport)
	tr.TLSClientConfig = m.ts.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.TLSClientConfig.ServerName = "example.com" // o certificado do httptest vale para example.com; o Host do pedido continua o de mentira
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, rede, _ string) (net.Conn, error) {
		return dial(ctx, rede, "127.0.0.1:"+porta)
	}
	return cl
}

func (m *mundo) url(host, path string) string {
	_, porta, _ := net.SplitHostPort(m.ts.Listener.Addr().String())
	return "https://" + host + ":" + porta + path
}

func bytesDe(tipo string, b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", tipo)
		_, _ = w.Write(b)
	}
}

func novoResolvedor(t *testing.T, m *mundo) *Icones {
	return &Icones{Dir: t.TempDir(), Client: m.cliente(), Timeout: 500 * time.Millisecond, Total: 3 * time.Second, Recuo: time.Millisecond}
}

func remoto(alvo string) Item { return Item{Nome: "claude.ai HubSpot", Tipo: TipoRemoto, Alvo: alvo} }

func TestTipoIcone(t *testing.T) {
	casos := []struct {
		nome string
		b    []byte
		mime string
	}{
		{"png", pngMin, "image/png"},
		{"ico", icoMin, "image/x-icon"},
		{"webp", webpMin, "image/webp"},
		{"svg", svgMin, "image/svg+xml"},
		{"svg com xml e bom", append([]byte("\xef\xbb\xbf<?xml version=\"1.0\"?>\n"), svgMin...), "image/svg+xml"},
		{"html", []byte("<!doctype html><html><svg></svg></html>"), ""},
		{"gif fora da lista", []byte("GIF89a......"), ""},
		{"vazio", nil, ""},
		{"ico sem imagem", []byte{0, 0, 1, 0, 0, 0}, ""},
		{"grande demais", append(append([]byte{}, pngMin...), make([]byte, MaxIcone)...), ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			mime, ok := TipoIcone(c.b)
			if mime != c.mime || ok != (c.mime != "") {
				t.Errorf("TipoIcone = %q, %v; quer %q", mime, ok, c.mime)
			}
		})
	}
}

func TestHostsDoServico(t *testing.T) {
	casos := map[string]string{
		"mcp.hubspot.com":     "mcp.hubspot.com hubspot.com",
		"a.b.api.example.com": "a.b.api.example.com b.api.example.com api.example.com",
		"hubspot.com":         "hubspot.com",
		"MCP.Asana.com.":      "mcp.asana.com asana.com",
		"203.0.113.9":         "203.0.113.9",
		"localhost":           "localhost",
	}
	for in, quer := range casos {
		if got := strings.Join(hostsDoServico(in), " "); got != quer {
			t.Errorf("hostsDoServico(%q) = %q, quer %q", in, got, quer)
		}
	}
}

func TestIconesDoHTML(t *testing.T) {
	html := `<head><link rel="stylesheet" href="/a.css"><LINK REL='Shortcut Icon' href='/fav.png'>
<link href=/touch.png rel=apple-touch-icon><link rel="icon" type="image/svg+xml" href=" /i.svg "></head>`
	got := strings.Join(iconesDoHTML([]byte(html)), " ")
	if got != "/fav.png /touch.png /i.svg" {
		t.Errorf("iconesDoHTML = %q", got)
	}
}

// Ordem das fontes: serverInfo.icons do MCP > <link rel=icon> do site > /favicon.ico > domínio acima > nada.
func TestResolverOrdemDasFontes(t *testing.T) {
	initialize := func(src string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || !bytes.Contains(b, []byte(`"method":"initialize"`)) {
				http.Error(w, "x", 400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"serverInfo":{"name":"x","icons":[{"src":"`+src+`"}]}}}`)
		}
	}
	casos := []struct {
		nome  string
		monta func(m *mundo)
		quer  string // mime esperado; "" = sem ícone
	}{
		{"icons do serverInfo", func(m *mundo) {
			m.em("mcp.hubspot.test /mcp", initialize("/logo.png"))
			m.em("mcp.hubspot.test /logo.png", bytesDe("image/png", pngMin))
			m.em("hubspot.test /favicon.ico", bytesDe("image/x-icon", icoMin))
		}, "image/png"},
		{"icons do serverInfo por SSE", func(m *mundo) {
			m.em("mcp.hubspot.test /mcp", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "event: message\ndata: {\"result\":{\"serverInfo\":{\"icons\":[{\"src\":\"https://mcp.hubspot.test/i.svg\"}]}}}\n\n")
			})
			m.em("mcp.hubspot.test /i.svg", bytesDe("image/svg+xml", svgMin))
		}, "image/svg+xml"},
		{"icon http do serverInfo é ignorado e cai no favicon", func(m *mundo) {
			m.em("mcp.hubspot.test /mcp", initialize("http://mcp.hubspot.test/logo.png"))
			m.em("mcp.hubspot.test /logo.png", bytesDe("image/png", pngMin))
			m.em("hubspot.test /favicon.ico", bytesDe("image/x-icon", icoMin))
		}, "image/x-icon"},
		{"MCP pede login: link rel=icon do site", func(m *mundo) {
			m.em("mcp.hubspot.test /mcp", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "auth", 401) })
			m.em("mcp.hubspot.test /", bytesDe("text/html", []byte(`<link rel="icon" href="/static/i.webp">`)))
			m.em("mcp.hubspot.test /static/i.webp", bytesDe("image/webp", webpMin))
		}, "image/webp"},
		{"favicon do domínio acima", func(m *mundo) {
			m.em("hubspot.test /", bytesDe("text/html", []byte(`<html>sem ícone</html>`)))
			m.em("hubspot.test /favicon.ico", bytesDe("image/x-icon", icoMin))
		}, "image/x-icon"},
		{"tipo inválido é rejeitado", func(m *mundo) {
			m.em("mcp.hubspot.test /favicon.ico", bytesDe("image/x-icon", []byte("<html>não é ícone</html>")))
			m.em("hubspot.test /favicon.ico", bytesDe("image/png", []byte("GIF89a......")))
		}, ""},
		{"grande demais é rejeitado", func(m *mundo) {
			grande := append(append([]byte{}, pngMin...), make([]byte, MaxIcone)...)
			m.em("hubspot.test /favicon.ico", bytesDe("image/png", grande))
		}, ""},
		{"redirecionamento para http é recusado", func(m *mundo) {
			m.em("hubspot.test /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://hubspot.test/f.png", http.StatusFound)
			})
		}, ""},
		{"nada em lugar nenhum", func(*mundo) {}, ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			m := novoMundo(t)
			c.monta(m)
			s := novoResolvedor(t, m)
			ic, err := s.Do(context.Background(), remoto(m.url("mcp.hubspot.test", "/mcp")))
			if c.quer == "" {
				if !errors.Is(err, ErrSemIcone) {
					t.Fatalf("quer ErrSemIcone, veio %v (%s)", err, ic.Mime)
				}
				return
			}
			if err != nil || ic.Mime != c.quer {
				t.Fatalf("Do = %q, %v; quer %q", ic.Mime, err, c.quer)
			}
		})
	}
}

// Stdio e alvo http não têm ícone e não fazem pedido nenhum.
func TestResolverSemRede(t *testing.T) {
	s := &Icones{Dir: t.TempDir(), Client: &http.Client{Transport: roundTripperProibido{t}}}
	for _, it := range []Item{{Tipo: TipoStdio}, {Tipo: TipoRemoto, Alvo: "http://mcp.exemplo.com/mcp"}, {Tipo: TipoRemoto}} {
		if _, err := s.Do(context.Background(), it); !errors.Is(err, ErrSemIcone) {
			t.Errorf("%+v: %v", it, err)
		}
	}
}

type roundTripperProibido struct{ t *testing.T }

func (r roundTripperProibido) RoundTrip(req *http.Request) (*http.Response, error) {
	r.t.Errorf("pedido inesperado: %s", req.URL)
	return nil, errors.New("proibido")
}

// O cliente padrão recusa conectar em loopback (SSRF): o servidor de teste nunca é tocado.
func TestClientePadraoRecusaLoopback(t *testing.T) {
	m := novoMundo(t)
	m.em("127.0.0.1 /favicon.ico", bytesDe("image/png", pngMin))
	cl := NovoClienteIcones(nil)
	cl.Transport.(*http.Transport).TLSClientConfig = m.ts.Client().Transport.(*http.Transport).TLSClientConfig
	s := &Icones{Dir: t.TempDir(), Client: cl, Recuo: time.Millisecond}
	if _, err := s.Do(context.Background(), remoto(m.ts.URL+"/mcp")); !errors.Is(err, ErrSemIcone) {
		t.Fatalf("quer ErrSemIcone, veio %v", err)
	}
	if n := m.vezes("127.0.0.1 /favicon.ico"); n != 0 {
		t.Errorf("o servidor em loopback recebeu %d pedido(s)", n)
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.169.254", "::1", "fc00::1", "100.64.0.1", "0.0.0.0"} {
		if IPPublico(net.ParseIP(ip)) {
			t.Errorf("IPPublico(%s) = true", ip)
		}
	}
	if !IPPublico(net.ParseIP("8.8.8.8")) {
		t.Error("IPPublico(8.8.8.8) = false")
	}
}

// Cache: a segunda leitura não vai à rede; "sem ícone" também fica em cache, mas por menos tempo; expirado busca de novo.
func TestResolverCache(t *testing.T) {
	m := novoMundo(t)
	m.em("hubspot.test /favicon.ico", bytesDe("image/x-icon", icoMin))
	agora := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	s := novoResolvedor(t, m)
	s.Agora = func() time.Time { return agora }
	it := remoto(m.url("mcp.hubspot.test", "/mcp"))
	for i := 0; i < 3; i++ {
		if ic, err := s.Do(context.Background(), it); err != nil || ic.Mime != "image/x-icon" {
			t.Fatalf("leitura %d: %q %v", i, ic.Mime, err)
		}
	}
	if n := m.vezes("hubspot.test /favicon.ico"); n != 1 {
		t.Errorf("favicon baixado %d vezes, quer 1 (cache)", n)
	}
	// um resolvedor novo na mesma pasta lê o disco (o daemon reiniciado não baixa de novo)
	s2 := novoResolvedor(t, m)
	s2.Dir, s2.Agora = s.Dir, s.Agora
	if _, err := s2.Do(context.Background(), it); err != nil || m.vezes("hubspot.test /favicon.ico") != 1 {
		t.Errorf("cache em disco não valeu: %v, %d", err, m.vezes("hubspot.test /favicon.ico"))
	}
	agora = agora.Add(7*24*time.Hour + time.Second)
	if _, err := s.Do(context.Background(), it); err != nil || m.vezes("hubspot.test /favicon.ico") != 2 {
		t.Errorf("expirado não buscou de novo: %v, %d", err, m.vezes("hubspot.test /favicon.ico"))
	}

	// sem ícone: cache de 12 h
	vazio := remoto(m.url("mcp.asana.test", "/mcp"))
	for i := 0; i < 2; i++ {
		if _, err := s.Do(context.Background(), vazio); !errors.Is(err, ErrSemIcone) {
			t.Fatal(err)
		}
	}
	if n := m.vezes("asana.test /favicon.ico"); n != 1 {
		t.Errorf("sem ícone consultou %d vezes, quer 1", n)
	}
	agora = agora.Add(12*time.Hour + time.Second)
	_, _ = s.Do(context.Background(), vazio)
	if n := m.vezes("asana.test /favicon.ico"); n != 2 {
		t.Errorf("cache de sem ícone não expirou: %d", n)
	}
}

// Timeout: servidor que não responde não segura além do teto total, e a falha temporária tem uma única nova tentativa.
func TestResolverTimeoutERetry(t *testing.T) {
	m := novoMundo(t)
	bloqueio := make(chan struct{})
	t.Cleanup(func() { close(bloqueio) })
	m.em("mcp.lento.test /mcp", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-bloqueio:
		case <-r.Context().Done():
		}
	})
	s := novoResolvedor(t, m)
	s.Timeout, s.Total = 100*time.Millisecond, 400*time.Millisecond
	ini := time.Now()
	if _, err := s.Do(context.Background(), remoto(m.url("mcp.lento.test", "/mcp"))); !errors.Is(err, ErrSemIcone) {
		t.Fatalf("quer ErrSemIcone, veio %v", err)
	}
	if d := time.Since(ini); d > 2*time.Second {
		t.Errorf("demorou %v (o teto total é 400 ms)", d)
	}
	if n := m.vezes("mcp.lento.test /mcp"); n != 2 {
		t.Errorf("initialize tentado %d vezes, quer 2 (uma nova tentativa no timeout)", n)
	}

	// 503 na primeira, ícone na segunda; 404 não tenta de novo
	var n503 atomic.Int32
	m.em("instavel.test /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		if n503.Add(1) == 1 {
			http.Error(w, "x", http.StatusServiceUnavailable)
			return
		}
		bytesDe("image/png", pngMin)(w, r)
	})
	s = novoResolvedor(t, m)
	if ic, err := s.Do(context.Background(), remoto(m.url("instavel.test", "/mcp"))); err != nil || ic.Mime != "image/png" {
		t.Fatalf("depois do 503: %q %v", ic.Mime, err)
	}
	if n := m.vezes("instavel.test /mcp"); n != 1 {
		t.Errorf("404 do initialize tentado %d vezes, quer 1", n)
	}

	// o pedido que desiste (ctx) volta na hora; a resolução continua para os próximos
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	s = novoResolvedor(t, m)
	s.Timeout, s.Total = 100*time.Millisecond, 400*time.Millisecond
	ini = time.Now()
	if _, err := s.Do(ctx, remoto(m.url("mcp.lento.test", "/mcp"))); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("quer DeadlineExceeded, veio %v", err)
	}
	if d := time.Since(ini); d > 200*time.Millisecond {
		t.Errorf("o pedido cancelado esperou %v", d)
	}
}
