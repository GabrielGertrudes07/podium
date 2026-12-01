package conectores

// Plano 43: ícone de cada conector (GET /v1/sessions/{id}/connectors/{connId}/icon).
//
// Fonte, nesta ordem: (1) os `icons` do serverInfo que o próprio servidor MCP devolve no `initialize` (spec MCP 2025-11-25);
// (2) o favicon do domínio do PRÓPRIO serviço (<link rel=icon> da página inicial ou /favicon.ico), tentando o host do servidor e os
// domínios acima dele (mcp.hubspot.com → hubspot.com); (3) nada: o app mostra a inicial do nome do serviço.
//
// Privacidade e segurança: nunca usa serviço de favicon de terceiro (vazaria a lista de conectores do dono). Só https (inclusive nos
// redirecionamentos), recusa endereço de loopback, rede privada e link-local (SSRF), timeout curto por pedido e no total, uma nova
// tentativa só em falha temporária (rede, 429, 5xx), corpo limitado a MaxIcone e tipo validado pelos bytes (png, ico, webp, svg).
// O SVG nunca é embutido: o app o mostra como <img> (sem script) e a rota manda CSP `sandbox`. Resultado (inclusive "sem ícone")
// fica em cache no disco: 7 dias quando achou, 12 h quando não achou. A chave é o hash do alvo (Ref), nunca a URL.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// MaxIcone é o maior ícone aceito (e o maior HTML lido à procura do <link rel=icon>).
const MaxIcone = 256 << 10

// ErrSemIcone: nenhuma fonte deu um ícone válido (o app mostra a inicial).
var ErrSemIcone = errors.New("conector sem ícone")

// Icone é um ícone validado.
type Icone struct {
	Mime  string
	Bytes []byte
}

// Icones resolve e guarda em cache os ícones. Zero value não serve: Dir é obrigatório (use NovoIcones).
type Icones struct {
	Dir         string        // pasta do cache (criada sob demanda)
	Client      *http.Client  // padrão: NovoClienteIcones(nil)
	TTL         time.Duration // padrão 7 dias
	TTLSemIcone time.Duration // padrão 12 h
	Timeout     time.Duration // por pedido HTTP; padrão 4 s
	Total       time.Duration // teto da resolução inteira; padrão 12 s
	Recuo       time.Duration // espera antes da única nova tentativa; padrão 300 ms
	Agora       func() time.Time

	mu      sync.Mutex
	emCurso map[string]*resolucao
}

type resolucao struct {
	pronto chan struct{}
	ic     Icone
	err    error
}

// NovoIcones monta o resolvedor com o cliente seguro padrão.
func NovoIcones(dir string) *Icones { return &Icones{Dir: dir, Client: NovoClienteIcones(nil)} }

// NovoClienteIcones devolve um http.Client que só fala https, segue até 3 redirecionamentos (todos https) e recusa conectar em IP
// que não seja público. permitir troca a regra de IP (só testes: o servidor de teste ouve em 127.0.0.1); nil = só IP público.
func NovoClienteIcones(permitir func(net.IP) bool) *http.Client {
	if permitir == nil {
		permitir = IPPublico
	}
	d := &net.Dialer{
		Timeout: 4 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || !permitir(ip) {
				return fmt.Errorf("endereço recusado: %s", host)
			}
			return nil
		},
	}
	tr := &http.Transport{
		Proxy:                 nil, // nunca por proxy do ambiente: o IP checado é o do destino
		DialContext:           d.DialContext,
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: 4 * time.Second,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("redirecionamentos demais")
			}
			if req.URL.Scheme != "https" {
				return errors.New("redirecionamento para fora de https")
			}
			return nil
		},
	}
}

// IPPublico diz se ip é roteável na internet (nem loopback, nem rede privada, nem link-local, nem não especificado).
func IPPublico(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() ||
		ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() || isCGNAT(ip))
}

func isCGNAT(ip net.IP) bool {
	v4 := ip.To4()
	return v4 != nil && v4[0] == 100 && v4[1]&0xc0 == 64
}

func (s *Icones) agora() time.Time {
	if s.Agora != nil {
		return s.Agora()
	}
	return time.Now()
}

func dur(v, padrao time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return padrao
}

// Do devolve o ícone do conector it. Stdio e alvo que não é https não têm de onde tirar ícone: ErrSemIcone sem rede nenhuma.
// Pedidos simultâneos do mesmo alvo esperam a mesma resolução.
func (s *Icones) Do(ctx context.Context, it Item) (Icone, error) {
	if it.Tipo != TipoRemoto || !strings.HasPrefix(it.Alvo, "https://") {
		return Icone{}, ErrSemIcone
	}
	chave := Ref(TipoRemoto, it.Alvo)
	if ic, ok, err := s.lerCache(chave); ok {
		return ic, err
	}
	s.mu.Lock()
	if s.emCurso == nil {
		s.emCurso = map[string]*resolucao{}
	}
	r := s.emCurso[chave]
	dono := r == nil
	if dono {
		r = &resolucao{pronto: make(chan struct{})}
		s.emCurso[chave] = r
	}
	s.mu.Unlock()
	if dono {
		// a resolução não morre com o pedido que a começou (outro pode estar esperando); tem seu próprio teto
		go func() {
			rctx, cancel := context.WithTimeout(context.Background(), dur(s.Total, 12*time.Second))
			defer cancel()
			r.ic, r.err = s.resolver(rctx, it.Alvo)
			if r.err == nil || errors.Is(r.err, ErrSemIcone) {
				s.gravarCache(chave, r.ic)
			}
			s.mu.Lock()
			delete(s.emCurso, chave)
			s.mu.Unlock()
			close(r.pronto)
		}()
	}
	select {
	case <-r.pronto:
		return r.ic, r.err
	case <-ctx.Done():
		return Icone{}, ctx.Err()
	}
}

// resolver tenta as fontes na ordem. Erro de rede vira ErrSemIcone (o app mostra a inicial; o cache curto evita martelar).
func (s *Icones) resolver(ctx context.Context, alvo string) (Icone, error) {
	if ic, err := s.doServidorMCP(ctx, alvo); err == nil {
		return ic, nil
	}
	u, err := neturl.Parse(alvo)
	if err != nil || u.Hostname() == "" {
		return Icone{}, ErrSemIcone
	}
	for _, host := range hostsDoServico(u.Hostname()) {
		if ctx.Err() != nil {
			break
		}
		if ic, err := s.doSite(ctx, host); err == nil {
			return ic, nil
		}
	}
	return Icone{}, ErrSemIcone
}

// hostsDoServico: o host do servidor e os domínios acima dele, até dois rótulos (mcp.api.hubspot.com → api.hubspot.com,
// hubspot.com). IP literal não sobe.
func hostsDoServico(host string) []string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if net.ParseIP(host) != nil {
		return []string{host}
	}
	out := []string{host}
	partes := strings.Split(host, ".")
	for i := 1; len(partes)-i >= 2 && len(out) < 3; i++ {
		out = append(out, strings.Join(partes[i:], "."))
	}
	return out
}

// doServidorMCP: `initialize` (JSON-RPC) no próprio servidor, sem credencial nenhuma; usa o primeiro ícone https que valide.
func (s *Icones) doServidorMCP(ctx context.Context, alvo string) (Icone, error) {
	corpo := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"podium-icones","version":"1"}}}`)
	b, tipo, err := s.buscar(ctx, http.MethodPost, alvo, corpo, map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json, text/event-stream",
	})
	if err != nil {
		return Icone{}, err
	}
	if strings.HasPrefix(tipo, "text/event-stream") {
		b = primeiroDadoSSE(b)
	}
	var resp struct {
		Result struct {
			ServerInfo struct {
				Icons []struct {
					Src string `json:"src"`
				} `json:"icons"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if json.Unmarshal(b, &resp) != nil {
		return Icone{}, ErrSemIcone
	}
	base, _ := neturl.Parse(alvo)
	for _, ic := range resp.Result.ServerInfo.Icons {
		if ic.Src == "" {
			continue
		}
		ref, err := base.Parse(ic.Src)
		if err != nil || ref.Scheme != "https" {
			continue // data:, http: e o resto ficam de fora
		}
		if out, err := s.baixarIcone(ctx, ref.String()); err == nil {
			return out, nil
		}
	}
	return Icone{}, ErrSemIcone
}

func primeiroDadoSSE(b []byte) []byte {
	for _, ln := range bytes.Split(b, []byte("\n")) {
		ln = bytes.TrimRight(ln, "\r")
		if d, ok := bytes.CutPrefix(ln, []byte("data:")); ok {
			return bytes.TrimSpace(d)
		}
	}
	return nil
}

var (
	reLink = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	reAttr = regexp.MustCompile(`(?is)\b(rel|href)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

// iconesDoHTML devolve os href dos <link rel="icon"> (inclusive "shortcut icon" e "apple-touch-icon"), na ordem da página.
func iconesDoHTML(html []byte) []string {
	var out []string
	for _, tag := range reLink.FindAll(html, -1) {
		var rel, href string
		for _, m := range reAttr.FindAllSubmatch(tag, -1) {
			v := string(m[2]) + string(m[3]) + string(m[4])
			if strings.EqualFold(string(m[1]), "rel") {
				rel = strings.ToLower(v)
			} else {
				href = strings.TrimSpace(v)
			}
		}
		if href == "" {
			continue
		}
		for _, r := range strings.Fields(rel) {
			if r == "icon" || r == "apple-touch-icon" {
				out = append(out, href)
				break
			}
		}
	}
	return out
}

// doSite: <link rel=icon> da página inicial do host e, se nada valer, /favicon.ico.
func (s *Icones) doSite(ctx context.Context, host string) (Icone, error) {
	base := &neturl.URL{Scheme: "https", Host: host, Path: "/"}
	if html, _, err := s.buscar(ctx, http.MethodGet, base.String(), nil, map[string]string{"Accept": "text/html"}); err == nil {
		for _, href := range iconesDoHTML(html) {
			ref, err := base.Parse(href)
			if err != nil || ref.Scheme != "https" {
				continue
			}
			if ic, err := s.baixarIcone(ctx, ref.String()); err == nil {
				return ic, nil
			}
		}
	}
	return s.baixarIcone(ctx, base.JoinPath("favicon.ico").String())
}

func (s *Icones) baixarIcone(ctx context.Context, u string) (Icone, error) {
	b, _, err := s.buscar(ctx, http.MethodGet, u, nil, map[string]string{"Accept": "image/*"})
	if err != nil {
		return Icone{}, err
	}
	mime, ok := TipoIcone(b)
	if !ok {
		return Icone{}, ErrSemIcone
	}
	return Icone{Mime: mime, Bytes: b}, nil
}

var errTemporario = errors.New("falha temporária")

// buscar faz um pedido https com timeout curto e no máximo uma nova tentativa (rede, 429 ou 5xx). Corpo acima de MaxIcone é erro.
func (s *Icones) buscar(ctx context.Context, metodo, u string, corpo []byte, cab map[string]string) ([]byte, string, error) {
	if !strings.HasPrefix(u, "https://") {
		return nil, "", errors.New("só https")
	}
	var err error
	for tentativa := 0; tentativa < 2; tentativa++ {
		if tentativa > 0 {
			select {
			case <-time.After(dur(s.Recuo, 300*time.Millisecond)):
			case <-ctx.Done():
				return nil, "", ctx.Err()
			}
		}
		var b []byte
		var tipo string
		b, tipo, err = s.umPedido(ctx, metodo, u, corpo, cab)
		if err == nil {
			return b, tipo, nil
		}
		if !errors.Is(err, errTemporario) || ctx.Err() != nil {
			return nil, "", err
		}
	}
	return nil, "", err
}

func (s *Icones) umPedido(ctx context.Context, metodo, u string, corpo []byte, cab map[string]string) ([]byte, string, error) {
	pctx, cancel := context.WithTimeout(ctx, dur(s.Timeout, 4*time.Second))
	defer cancel()
	var rd io.Reader
	if corpo != nil {
		rd = bytes.NewReader(corpo)
	}
	req, err := http.NewRequestWithContext(pctx, metodo, u, rd)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Podium")
	for k, v := range cab {
		req.Header.Set(k, v)
	}
	cl := s.Client
	if cl == nil {
		cl = NovoClienteIcones(nil)
	}
	resp, err := cl.Do(req)
	if err != nil {
		var ue *neturl.Error
		if errors.As(err, &ue) && strings.Contains(ue.Err.Error(), "redirec") {
			return nil, "", err // redirecionamento recusado não melhora tentando de novo
		}
		return nil, "", fmt.Errorf("%w: %v", errTemporario, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, "", fmt.Errorf("%w: HTTP %d", errTemporario, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > MaxIcone {
		return nil, "", errors.New("grande demais")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxIcone+1))
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", errTemporario, err)
	}
	if len(b) > MaxIcone {
		return nil, "", errors.New("grande demais")
	}
	return b, strings.ToLower(resp.Header.Get("Content-Type")), nil
}

// TipoIcone valida pelos bytes (nunca pelo Content-Type do servidor) e devolve o MIME: png, ico, webp ou svg.
func TipoIcone(b []byte) (string, bool) {
	switch {
	case len(b) == 0 || len(b) > MaxIcone:
		return "", false
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png", true
	case len(b) >= 6 && bytes.HasPrefix(b, []byte{0, 0, 1, 0}) && (b[4] != 0 || b[5] != 0):
		return "image/x-icon", true
	case len(b) >= 12 && bytes.HasPrefix(b, []byte("RIFF")) && string(b[8:12]) == "WEBP":
		return "image/webp", true
	}
	ini := bytes.ToLower(bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	if (bytes.HasPrefix(ini, []byte("<svg")) || bytes.HasPrefix(ini, []byte("<?xml"))) && bytes.Contains(ini, []byte("<svg")) {
		return "image/svg+xml", true
	}
	return "", false
}

// cache em disco: <Dir>/<ref>.json com {mime, em, vazio} e <Dir>/<ref>.img com os bytes.
type metaCache struct {
	Mime  string    `json:"mime,omitempty"`
	Em    time.Time `json:"em"`
	Vazio bool      `json:"vazio,omitempty"`
}

func (s *Icones) lerCache(chave string) (Icone, bool, error) {
	b, err := os.ReadFile(filepath.Join(s.Dir, chave+".json"))
	if err != nil {
		return Icone{}, false, nil
	}
	var m metaCache
	if json.Unmarshal(b, &m) != nil {
		return Icone{}, false, nil
	}
	ttl := dur(s.TTL, 7*24*time.Hour)
	if m.Vazio {
		ttl = dur(s.TTLSemIcone, 12*time.Hour)
	}
	if s.agora().Sub(m.Em) >= ttl {
		return Icone{}, false, nil
	}
	if m.Vazio {
		return Icone{}, true, ErrSemIcone
	}
	img, err := os.ReadFile(filepath.Join(s.Dir, chave+".img"))
	if err != nil {
		return Icone{}, false, nil
	}
	mime, ok := TipoIcone(img)
	if !ok || mime != m.Mime {
		return Icone{}, false, nil
	}
	return Icone{Mime: mime, Bytes: img}, true, nil
}

func (s *Icones) gravarCache(chave string, ic Icone) {
	if s.Dir == "" || os.MkdirAll(s.Dir, 0o700) != nil {
		return
	}
	m := metaCache{Mime: ic.Mime, Em: s.agora().UTC(), Vazio: len(ic.Bytes) == 0}
	if !m.Vazio && gravarAtomico(filepath.Join(s.Dir, chave+".img"), ic.Bytes) != nil {
		return
	}
	b, _ := json.Marshal(m)
	_ = gravarAtomico(filepath.Join(s.Dir, chave+".json"), b)
}

func gravarAtomico(dst string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(dst), ".icone-*")
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(f.Name())
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return err
	}
	return os.Rename(f.Name(), dst)
}
