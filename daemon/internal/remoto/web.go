package remoto

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// connectLocal é o trecho do CSP de index.html que vale para o Electron e o Vite (127.0.0.1); o daemon o troca,
// ao servir a página, pelo host da requisição (já validado contra a lista de Hosts permitidos).
const connectLocal = "http://127.0.0.1:* ws://127.0.0.1:* http://localhost:* ws://localhost:*"

// WebHandler serve o cliente web (cópia de app/dist). Só GET/HEAD; nunca sai de dir; caminho sem extensão cai no index.html
// (o /pair e as telas do app). Arquivo estático não leva dado: a API continua pedindo token.
func WebHandler(dir string) http.Handler {
	root, err := filepath.Abs(dir)
	if err != nil {
		root = dir
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		clean := path.Clean("/" + r.URL.Path) // ".." não sobe acima da raiz
		rel := strings.TrimPrefix(clean, "/")
		if rel == "" {
			rel = "index.html"
		}
		file := filepath.Join(root, filepath.FromSlash(rel))
		fi, err := os.Stat(file)
		if err != nil || fi.IsDir() || !fi.Mode().IsRegular() {
			if path.Ext(clean) != "" { // arquivo que não existe: 404 de verdade (nada de index.html no lugar de um .js)
				http.NotFound(w, r)
				return
			}
			rel, file = "index.html", filepath.Join(root, "index.html")
			if fi, err = os.Stat(file); err != nil || !fi.Mode().IsRegular() {
				http.NotFound(w, r)
				return
			}
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		switch {
		case rel == "index.html":
			b, err := os.ReadFile(file)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			host := hostOnly(r.Host)
			conn := "ws://" + r.Host + " wss://" + r.Host
			if host == "" {
				conn = "'self'"
			}
			h.Set("Content-Type", "text/html; charset=utf-8")
			h.Set("Cache-Control", "no-cache")
			_, _ = w.Write([]byte(strings.Replace(string(b), connectLocal, conn, 1)))
		case rel == "sw.js" || rel == "manifest.webmanifest":
			h.Set("Cache-Control", "no-cache") // o navegador precisa ver a versão nova do casco na hora
			http.ServeFile(w, r, file)
		case strings.HasPrefix(rel, "assets/"):
			h.Set("Cache-Control", "public, max-age=31536000, immutable") // nomes com hash do conteúdo
			http.ServeFile(w, r, file)
		default:
			h.Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, file)
		}
	})
}
