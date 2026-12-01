package fake

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/artifact"
)

// Conteúdo dos artifacts do chat de exemplo (plano 67d). O fake não tem pasta de sessão de verdade: a rota devolve conteúdo
// gerado, com o mesmo contrato (e os mesmos cabeçalhos) da rota do daemon real.

const (
	caminhoResumo = "/Users/voce/projetos/podium/docs/resumo.md"
	caminhoTela   = "/Users/voce/projetos/podium/docs/tela-login.html"
	caminhoMini   = "/Users/voce/projetos/podium/docs/mini.svg"
	caminhoSonda  = "/Users/voce/projetos/podium/docs/sonda.html"
)

// sondaHTML tenta tudo que um artifact malicioso tentaria (ler o token, o storage, a janela do app e a API) e escreve o resultado
// no próprio corpo, para o teste do navegador real conferir que NADA passou. __ADDR__ vira o endereço do daemon.
const sondaHTML = `<!doctype html><html><head><meta charset="utf-8"><title>sonda</title></head><body><h3>Sonda de isolamento</h3><pre id="sonda">rodando…</pre><script>
(async () => {
  const r = {};
  const tenta = (k, f) => { try { r[k] = String(f()); } catch (e) { r[k] = "bloqueado:" + e.name; } };
  tenta("localStorage", () => localStorage.getItem("podium.token") ?? "vazio");
  tenta("sessionStorage", () => sessionStorage.length);
  tenta("cookie", () => document.cookie || "vazio");
  tenta("parent.document", () => parent.document.title);
  tenta("top.location", () => top.location.href);
  tenta("window.podium", () => typeof window.podium);
  tenta("origin", () => self.origin);
  try { const x = await fetch("http://__ADDR__/v1/sessions", { headers: { Authorization: "Bearer x" } }); r.fetch = "resposta:" + x.status; } catch (e) { r.fetch = "bloqueado:" + e.name; }
  try { const w = window.open("https://example.com"); r.open = w ? "abriu" : "bloqueado"; } catch (e) { r.open = "bloqueado:" + e.name; }
  try {
    await new Promise((ok) => { const ws = new WebSocket("ws://__ADDR__/v1/ws"); ws.onopen = () => { r.websocket = "abriu"; ok(); }; ws.onerror = () => { r.websocket = "bloqueado:erro"; ok(); }; setTimeout(() => { r.websocket = r.websocket || "bloqueado:sem resposta"; ok(); }, 1500); });
  } catch (e) { r.websocket = "bloqueado:" + e.name; }
  tenta("top.location(escrita)", () => { top.location.href = "https://example.com/"; return "escreveu"; });
  const violacoes = [];
  document.addEventListener("securitypolicyviolation", (ev) => violacoes.push(ev.violatedDirective));
  await new Promise((ok) => { const i = new Image(); i.onload = () => { r.img_remota = "carregou"; ok(); }; i.onerror = () => { r.img_remota = "bloqueada"; ok(); }; i.src = "https://example.com/x.png?c=" + Date.now(); setTimeout(ok, 1500); });
  await new Promise((ok) => setTimeout(ok, 100));
  r.csp_violacoes = violacoes.some((d) => d.startsWith("connect-src") || d.startsWith("img-src") || d.startsWith("default-src")) ? "sim" : "nenhuma";
  document.getElementById("sonda").textContent = Object.entries(r).map(([k, v]) => k + "=" + v).join("\n");
  document.getElementById("sonda").dataset.pronto = "1";
  // por último (1 s depois, para o teste ler o resultado antes): tenta navegar o próprio quadro para fora; o app cancela
  setTimeout(() => { try { location.href = "https://example.com/"; } catch (e) {} }, 1000);
})();
</script></body></html>`

func conteudoFake(caminho string, versao int, host string) (tipo string, corpo []byte, ok bool) {
	switch caminho {
	case caminhoResumo:
		return "md", []byte(fmt.Sprintf("# Resumo (v%d)\n\n- item 1\n- item 2\n\n| a | b |\n|---|---|\n| 1 | 2 |\n", versao)), true
	case caminhoMini:
		return "svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="120" height="60" viewBox="0 0 120 60"><rect width="120" height="60" rx="10" fill="#3b6fe0"/><text x="60" y="36" font-size="16" fill="#fff" text-anchor="middle">Podium</text></svg>`), true
	case caminhoSonda:
		return "html", []byte(strings.ReplaceAll(sondaHTML, "__ADDR__", host)), true
	case caminhoTela:
		var b strings.Builder
		fmt.Fprintf(&b, "<!doctype html><html><head><meta charset=\"utf-8\"><title>Tela de login</title><style>body{font-family:sans-serif;padding:24px}label{display:block;margin:8px 0}</style></head><body>\n<h1 id=\"titulo\">Tela de login v%d</h1>\n", versao)
		for i := 0; i < 320; i++ {
			fmt.Fprintf(&b, "<p>Linha %d da tela de exemplo.</p>\n", i)
		}
		b.WriteString("</body></html>")
		return "html", []byte(b.String()), true
	}
	return "", nil, false
}

// artifactGet: GET /v1/sessions/{id}/artifacts/{aid}?path=…[&v=N].
func (s *Server) artifactGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	caminho, _ := url.QueryUnescape(q.Get("path"))
	if caminho == "" || r.PathValue("aid") != artifact.ID(caminho) {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "o id não é o deste caminho")
		return
	}
	versao := 1
	if v := q.Get("v"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "v deve ser um número a partir de 1")
			return
		}
		versao = n
	} else if c := s.chatDe(r.PathValue("id")); c != nil {
		c.mu.Lock()
		if n := c.versoes[caminho]; n > 0 {
			versao = n
		}
		c.mu.Unlock()
	}
	tipo, corpo, ok := conteudoFake(caminho, versao, r.Host)
	if !ok {
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "o arquivo do artifact não existe (fake)")
		return
	}
	a, err := artifact.ConferirConteudo(caminho, corpo)
	if err != nil || a.Tipo != tipo {
		api.WriteError(w, http.StatusUnsupportedMediaType, api.CodeInvalidRequest, "conteúdo inválido (fake)")
		return
	}
	artifact.Responder(w, a, 0)
}
