package remoto

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

type ctxKey struct{}

// DeviceID devolve o id do dispositivo dono da requisição ("" quando veio do token local ou de escopo).
func DeviceID(r *http.Request) string {
	id, _ := r.Context().Value(ctxKey{}).(string)
	return id
}

// Remote reúne o que fica na borda do servidor: Host, dispositivos, PWA e push.
type Remote struct {
	Svc         *Service
	Master      string       // token local
	Hosts       []string     // Hosts permitidos além de loopback e do endereço de escuta
	Bind        string       // host de PODIUM_ADDR
	PublicURL   string       // prefixo do pair_url
	Web         http.Handler // nil = sem PWA
	Pair        *Limiter     // 5 tentativas por minuto por origem
	Push        PushAPI      // nil = rotas de push respondem 404
	AddrForLink string       // host:porta de escuta, para o pair_url local
	// AssetLinksFile é o caminho do assetlinks.json (Digital Asset Links do APK/TWA, plano 48); vazio ou ausente = 404.
	AssetLinksFile string
}

func hostOnly(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	return strings.Trim(h, "[]")
}

// HostOK diz se o Host é um dos permitidos: loopback, o endereço de escuta e PODIUM_ALLOWED_HOSTS (defesa contra DNS rebinding).
func (rm *Remote) HostOK(host string) bool {
	h := hostOnly(host)
	if h == "" || !hostSeguro(host) {
		return false
	}
	switch h {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	if rm.Bind != "" && h == hostOnly(rm.Bind) {
		return true
	}
	for _, a := range rm.Hosts {
		if h == hostOnly(a) {
			return true
		}
	}
	return false
}

// hostSeguro recusa Host com caractere fora de nome DNS/IP e porta não numérica: o Host entra na CSP do index.html.
func hostSeguro(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if hh, port, err := net.SplitHostPort(h); err == nil {
		if port == "" {
			return false
		}
		for _, c := range port {
			if c < '0' || c > '9' {
				return false
			}
		}
		h = hh
	}
	for _, c := range strings.Trim(h, "[]") {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == ':') {
			return false
		}
	}
	return true
}

// rotaDeDispositivo diz se o token de dispositivo pode chamar a rota. O celular só vê, aprova e conversa: ver sessões e
// saída, acompanhar eventos, decidir a fila e os planos dos esforços (plano 59B), mandar prompt a uma sessão existente e cuidar do próprio push.
// Plano 67E (chat no celular): também lê a conversa (WS /chat e GET /conversation), manda mensagem e Parar numa sessão em chat e abre a
// prévia de um artifact (o daemon já valida caminho, pasta, tamanho e tipo). Criar, encerrar, bifurcar, trocar o modo, remover worktree,
// orquestradora, relato, disco, anexos (cópia de arquivo para o Mac), ajustes do Mac e dispositivos ficam só com o token do Mac.
func rotaDeDispositivo(method, p string) bool {
	if !strings.HasPrefix(p, "/") {
		return false
	}
	seg := strings.Split(p[1:], "/")
	for _, s := range seg { // segmento vazio, "." ou ".." (barra dupla ou final, id vazio) nunca casa com a lista
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	if len(seg) < 2 || seg[0] != "v1" {
		return false
	}
	seg = seg[1:]
	switch method {
	case http.MethodGet:
		switch {
		case len(seg) == 1 && (seg[0] == "sessions" || seg[0] == "events" || seg[0] == "queue" || seg[0] == "efforts"):
			return true
		case len(seg) == 2 && seg[0] == "efforts": // plano 59B: o celular vê o esforço e o plano a aprovar
			return true
		case len(seg) == 2 && seg[0] == "sessions", len(seg) == 2 && seg[0] == "cost" && seg[1] == "summary",
			len(seg) == 1 && seg[0] == "models", // plano 88: catálogo (só leitura) para o seletor do celular
			len(seg) == 2 && seg[0] == "push" && seg[1] == "vapid-key":
			return true
		case len(seg) == 3 && seg[0] == "sessions" && (seg[2] == "output" || seg[2] == "stream" || seg[2] == "chat" || seg[2] == "conversation" || seg[2] == "anteriores"):
			return true
		case len(seg) == 4 && seg[0] == "sessions" && seg[2] == "artifacts" && seg[3] != "": // plano 67E: prévia de artifact no celular
			return true
		case seg[0] == "funcionarios": // plano 65 (C10): só ler — lista, resumo, detalhe, execuções, entrega e caderno
			return len(seg) == 1 || len(seg) == 2 || len(seg) == 3 && (seg[2] == "execucoes" || seg[2] == "caderno" || seg[1] == "execucoes")
		}
	case http.MethodPost:
		switch {
		case len(seg) == 3 && seg[0] == "sessions" && (seg[2] == "input" || seg[2] == "messages" || seg[2] == "interrupt"), // 67E: mensagem e Parar do chat
			len(seg) == 3 && seg[0] == "queue" && seg[2] == "decide",
			len(seg) == 3 && seg[0] == "efforts" && (seg[2] == "approve" || seg[2] == "adjust" || seg[2] == "reject"), // plano 59B
			len(seg) == 2 && seg[0] == "push" && seg[1] == "subscribe",
			len(seg) == 3 && seg[0] == "funcionarios" && seg[1] != "execucoes" && (seg[2] == "executar" || seg[2] == "estado"): // plano 65 (C10); "estado" só com "pausado" (ver soPausa)
			return true
		}
	case http.MethodPatch:
		// plano 88: o celular troca modelo e esforço da sessão (a mesma mão que já manda mensagem e Parar do chat)
		return len(seg) == 2 && seg[0] == "sessions"
	case http.MethodDelete:
		return len(seg) == 2 && seg[0] == "push" && seg[1] == "subscribe" ||
			len(seg) == 4 && seg[0] == "sessions" && seg[2] == "messages" && seg[3] != "" // plano 92: o celular cancela mensagem na fila
	}
	return false
}

// ehEstadoFuncionario: POST /v1/funcionarios/{id}/estado (o celular só pausa: C10).
func ehEstadoFuncionario(r *http.Request) bool {
	p, ok := strings.CutPrefix(r.URL.Path, "/v1/funcionarios/")
	return ok && r.Method == http.MethodPost && strings.HasSuffix(p, "/estado") && strings.Count(p, "/") == 1
}

// soPausa confere o corpo de POST …/estado ({"estado":"pausado"}, até 1 KB) e o devolve intacto para o handler.
func soPausa(r *http.Request) bool {
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<10+1))
	r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(b), r.Body))
	var req struct {
		Estado string `json:"estado"`
	}
	return err == nil && len(b) <= 1<<10 && json.Unmarshal(b, &req) == nil && req.Estado == "pausado"
}

func isWS(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

// Edge embrulha o servidor: checa o Host (421), serve a PWA sem token, deixa /healthz e POST /v1/pair públicos e manda o
// token de dispositivo direto para as rotas (o Guard das orquestradoras só conhece o token local e os de escopo).
// Qualquer outro token (local, de escopo, inválido) segue para `guarded`, que já decide 200/401/403.
func (rm *Remote) Edge(mux, guarded http.Handler) http.Handler {
	master := []byte(rm.Master)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rm.HostOK(r.Host) {
			api.WriteError(w, http.StatusMisdirectedRequest, api.CodeMisdirected, "Host não permitido: acesse pelo endereço do Tailscale configurado ou por 127.0.0.1")
			return
		}
		p := r.URL.Path
		if p == assetLinksPath {
			rm.serveAssetLinks(w, r)
			return
		}
		if p == "/healthz" || (p == "/v1/pair" && r.Method == http.MethodPost) || ehAcaoPush(r) {
			mux.ServeHTTP(w, r)
			return
		}
		if rm.Web != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) && p != "/v1" && !strings.HasPrefix(p, "/v1/") && !isWS(r) {
			rm.Web.ServeHTTP(w, r)
			return
		}
		tok := api.TokenFromRequest(r)
		if tok == "" || subtle.ConstantTimeCompare([]byte(tok), master) == 1 {
			guarded.ServeHTTP(w, r)
			return
		}
		id, ok := rm.Svc.Authenticate(r.Context(), tok)
		if !ok {
			guarded.ServeHTTP(w, r)
			return
		}
		if !rotaDeDispositivo(r.Method, p) {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "este dispositivo só pode ver, aprovar e conversar; use o app do Mac para o resto")
			return
		}
		if ehEstadoFuncionario(r) && !soPausa(r) {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "este dispositivo só pode pausar um agente; ativar e aposentar são do app do Mac")
			return
		}
		ctx := r.Context()
		if isWS(r) {
			var release func()
			ctx, release = rm.Svc.Track(ctx, id)
			defer release()
			if _, still := rm.Svc.Authenticate(ctx, tok); !still { // revogado entre a checagem e o registro
				api.WriteError(w, http.StatusUnauthorized, api.CodeUnauthorized, "token inválido")
				return
			}
		}
		mux.ServeHTTP(w, r.WithContext(withDevice(ctx, id)))
	})
}

func withDevice(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

const assetLinksPath = "/.well-known/assetlinks.json"

// serveAssetLinks serve o assetlinks.json sem token: o Chrome do Android o busca para tirar a barra de endereço do TWA.
// Só GET/HEAD; o arquivo só leva o pacote e o SHA-256 do certificado (público por natureza). Sem arquivo (ou sem JSON
// válido) é 404, nunca o index.html da PWA.
func (rm *Remote) serveAssetLinks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		api.WriteError(w, http.StatusMethodNotAllowed, api.CodeInvalidRequest, "método não permitido")
		return
	}
	var b []byte
	var err error
	if rm.AssetLinksFile != "" {
		b, err = os.ReadFile(rm.AssetLinksFile)
	}
	if rm.AssetLinksFile == "" || err != nil || len(b) > 1<<16 || !json.Valid(b) {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

// ehAcaoPush: POST /v1/queue/{id}/push-action (plano 105). O service worker não tem credencial; a rota se autoriza sozinha
// com o token de ação de uso único do aviso (ver queue.RegisterPushActionRoutes).
func ehAcaoPush(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	p, ok := strings.CutPrefix(r.URL.Path, "/v1/queue/")
	if !ok {
		return false
	}
	id, ok := strings.CutSuffix(p, "/push-action")
	return ok && id != "" && !strings.Contains(id, "/")
}
