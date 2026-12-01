package artifact

import (
	"net/http"
	"strconv"
)

// Responder escreve o artifact na resposta HTTP. O corpo é o conteúdo (HTML já com os assets embutidos); a metadata vai em
// cabeçalhos. Mesmo que alguém abra a URL direto, o navegador não executa nada: CSP com sandbox, sem sniffing e como download.
func Responder(w http.ResponseWriter, a *Arquivo, omitidos int) {
	h := w.Header()
	h.Set("Content-Type", a.Mime)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	h.Set("Content-Disposition", "attachment")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Artifact-Type", a.Tipo)
	h.Set("X-Artifact-Assets-Omitidos", strconv.Itoa(omitidos))
	h.Set("Access-Control-Expose-Headers", "X-Artifact-Type, X-Artifact-Assets-Omitidos")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(a.Dados)
}

// Preparar embute os assets relativos quando é HTML (dirHTML = pasta do arquivo, raiz = pasta da sessão).
func Preparar(a *Arquivo, dirHTML, raiz string) (omitidos int) {
	if a.Tipo != "html" {
		return 0
	}
	a.Dados, omitidos = Embutir(a.Dados, dirHTML, raiz)
	return omitidos
}
