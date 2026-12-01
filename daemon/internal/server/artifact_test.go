package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/artifact"
)

// Rota de artifacts (plano 67d): o que o agente gravou só sai se estiver dentro da pasta da sessão.

func rotaArtifact(sid, path string, extra ...string) string {
	r := "/v1/sessions/" + sid + "/artifacts/" + artifact.ID(path) + "?path=" + url.QueryEscape(path)
	for _, x := range extra {
		r += "&" + x
	}
	return r
}

func gravar(t *testing.T, p, conteudo string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(conteudo), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestArtifactServeDentroDaPastaEEmbuteAsset(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	pasta, _ := filepath.EvalSymlinks(e.dir)
	gravar(t, filepath.Join(pasta, "tela.html"), `<h1>oi</h1><img src="logo.svg"><img src="nao-existe.png">`)
	gravar(t, filepath.Join(pasta, "logo.svg"), `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	code, h, b := e.do("GET", rotaArtifact(s.ID, filepath.Join(pasta, "tela.html")), "")
	if code != http.StatusOK {
		t.Fatalf("GET = %d %s", code, b)
	}
	if !strings.Contains(string(b), "data:image/svg+xml;base64,") || strings.Contains(string(b), `src="logo.svg"`) {
		t.Fatalf("logo.svg deveria vir embutido: %s", b)
	}
	if h.Get("X-Artifact-Assets-Omitidos") != "1" || h.Get("X-Artifact-Type") != "html" || !strings.HasPrefix(h.Get("Content-Type"), "text/html") {
		t.Fatalf("cabeçalhos: %v", h)
	}
	if !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Disposition") != "attachment" {
		t.Fatalf("a resposta precisa ser inerte se alguém abrir a URL direto: %v", h)
	}
}

// Defeito nomeado: o agente (ou um evento forjado) pede um arquivo do dono fora da pasta da sessão.
func TestArtifactRecusaCaminhoForaEForjado(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	pasta, _ := filepath.EvalSymlinks(e.dir)
	fora := t.TempDir()
	foraReal, _ := filepath.EvalSymlinks(fora)
	gravar(t, filepath.Join(foraReal, "segredo.html"), `<p>segredo</p>`)
	if err := os.Symlink(filepath.Join(foraReal, "segredo.html"), filepath.Join(pasta, "atalho.html")); err != nil {
		t.Fatal(err)
	}
	casos := []struct {
		nome, rota string
		code       int
	}{
		{"absoluto fora", rotaArtifact(s.ID, filepath.Join(foraReal, "segredo.html")), http.StatusForbidden},
		{"ponto-ponto", rotaArtifact(s.ID, filepath.Join(pasta, "..", filepath.Base(foraReal), "segredo.html")), http.StatusForbidden},
		{"symlink para fora", rotaArtifact(s.ID, filepath.Join(pasta, "atalho.html")), http.StatusForbidden},
		{"id que não é do caminho", "/v1/sessions/" + s.ID + "/artifacts/art_000000000000?path=" + url.QueryEscape(filepath.Join(pasta, "a.html")), http.StatusBadRequest},
		{"id malformado", "/v1/sessions/" + s.ID + "/artifacts/..%2F..?path=x", http.StatusBadRequest},
		{"sem path", "/v1/sessions/" + s.ID + "/artifacts/" + artifact.ID("x"), http.StatusBadRequest},
		{"sessão inexistente", rotaArtifact("nao-existe", filepath.Join(pasta, "a.html")), http.StatusNotFound},
		{"não existe", rotaArtifact(s.ID, filepath.Join(pasta, "sumiu.html")), http.StatusNotFound},
		{"versão que não está guardada", rotaArtifact(s.ID, filepath.Join(pasta, "a.html"), "v=3"), http.StatusNotFound},
		{"versão inválida", rotaArtifact(s.ID, filepath.Join(pasta, "a.html"), "v=0"), http.StatusBadRequest},
	}
	for _, c := range casos {
		code, _, b := e.do("GET", c.rota, "")
		if code != c.code {
			t.Errorf("%s: %d %s, quer %d", c.nome, code, b, c.code)
		}
		if strings.Contains(string(b), "segredo") {
			t.Errorf("%s vazou o conteúdo: %s", c.nome, b)
		}
	}
}

func TestArtifactExigeToken(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	resp, err := http.Get(e.ts.URL + rotaArtifact(s.ID, filepath.Join(e.dir, "a.html")))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("sem token = %d", resp.StatusCode)
	}
}

func TestArtifactTamanhoETipoPeloConteudo(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	pasta, _ := filepath.EvalSymlinks(e.dir)
	gravar(t, filepath.Join(pasta, "grande.md"), strings.Repeat("a", artifact.MaxBytes+1))
	gravar(t, filepath.Join(pasta, "falso.png"), "<script>x</script>")
	if code, _, b := e.do("GET", rotaArtifact(s.ID, filepath.Join(pasta, "grande.md")), ""); code != http.StatusRequestEntityTooLarge || errCode(b) != api.CodeTooLarge {
		t.Errorf("grande: %d %s", code, b)
	}
	if code, _, _ := e.do("GET", rotaArtifact(s.ID, filepath.Join(pasta, "falso.png")), ""); code != http.StatusUnsupportedMediaType {
		t.Errorf("png falso: %d", code)
	}
}
