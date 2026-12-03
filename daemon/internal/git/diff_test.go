package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

const diffModificado = `diff --git a/src/a.go b/src/a.go
index 111..222 100644
--- a/src/a.go
+++ b/src/a.go
@@ -1,3 +1,3 @@ func main
 um
-dois
+DOIS
 tres
`

func TestParseDiffTabela(t *testing.T) {
	grande := "diff --git a/g.txt b/g.txt\nnew file mode 100644\n--- /dev/null\n+++ b/g.txt\n@@ -0,0 +1,3 @@\n+" + strings.Repeat("x", 50) + "\n+" + strings.Repeat("y", 50) + "\n+z\n"
	casos := []struct {
		nome, raw string
		maxArq    int
		maxTotal  int
		quero     func(t *testing.T, got []api.DiffArquivo)
	}{
		{"modificado com numeração de linhas", diffModificado, 1000, 1 << 20, func(t *testing.T, g []api.DiffArquivo) {
			if len(g) != 1 || g[0].Caminho != "src/a.go" || g[0].Status != "modificado" || g[0].Adicoes != 1 || g[0].Remocoes != 1 {
				t.Fatalf("got %+v", g)
			}
			l := g[0].Linhas // @@, ' um', '-dois', '+DOIS', ' tres'
			if len(l) != 5 || l[2].T != "-" || l[2].A != 2 || l[3].T != "+" || l[3].B != 2 || l[4].A != 3 || l[4].B != 3 {
				t.Fatalf("linhas %+v", l)
			}
		}},
		{"binário não guarda linhas e é marcado", "diff --git a/i.png b/i.png\nnew file mode 100644\nindex 0..1\nBinary files /dev/null and b/i.png differ\n", 1000, 1 << 20, func(t *testing.T, g []api.DiffArquivo) {
			if len(g) != 1 || !g[0].Binario || g[0].Status != "novo" || len(g[0].Linhas) != 0 {
				t.Fatalf("got %+v", g)
			}
		}},
		{"segredo .env é omitido sem conteúdo e conta as linhas", "diff --git a/.env.local b/.env.local\nnew file mode 100644\n--- /dev/null\n+++ b/.env.local\n@@ -0,0 +1,2 @@\n+TOKEN=abc\n+B=2\n", 1000, 1 << 20, func(t *testing.T, g []api.DiffArquivo) {
			if len(g) != 1 || g[0].Omitido != "segredo" || len(g[0].Linhas) != 0 || g[0].Adicoes != 2 {
				t.Fatalf("got %+v", g)
			}
		}},
		{"segredo em subpasta de chaves e por extensão", "diff --git a/deploy/server.pem b/deploy/server.pem\n--- a/deploy/server.pem\n+++ b/deploy/server.pem\n@@ -1 +1 @@\n-a\n+b\ndiff --git a/home/.ssh/config b/home/.ssh/config\n--- a/home/.ssh/config\n+++ b/home/.ssh/config\n@@ -1 +1 @@\n-a\n+b\n", 1000, 1 << 20, func(t *testing.T, g []api.DiffArquivo) {
			if len(g) != 2 || g[0].Omitido != "segredo" || g[1].Omitido != "segredo" {
				t.Fatalf("got %+v", g)
			}
		}},
		{"renomeado em segredo também é omitido", "diff --git a/x.txt b/.env.prod\nsimilarity index 90%\nrename from x.txt\nrename to .env.prod\n", 1000, 1 << 20, func(t *testing.T, g []api.DiffArquivo) {
			if len(g) != 1 || g[0].Status != "renomeado" || g[0].Omitido != "segredo" || g[0].Antigo != "x.txt" {
				t.Fatalf("got %+v", g)
			}
		}},
		{"arquivo acima do teto por arquivo vira grande", grande, 60, 1 << 20, func(t *testing.T, g []api.DiffArquivo) {
			if len(g) != 1 || g[0].Omitido != "grande" || len(g[0].Linhas) != 0 || g[0].Adicoes != 3 {
				t.Fatalf("got %+v", g)
			}
		}},
		{"acima do teto total os seguintes viram limite", diffModificado + grande, 1000, 70, func(t *testing.T, g []api.DiffArquivo) {
			if len(g) != 2 || g[0].Omitido != "" || g[1].Omitido != "limite" || len(g[1].Linhas) != 0 {
				t.Fatalf("got %+v", g)
			}
		}},
		{"linha de conteúdo que parece cabeçalho não some", "diff --git a/a.md b/a.md\n--- a/a.md\n+++ b/a.md\n@@ -1,2 +1,1 @@\n--- item\n+++ item\n", 1000, 1 << 20, func(t *testing.T, g []api.DiffArquivo) {
			if len(g) != 1 || g[0].Remocoes != 1 || g[0].Adicoes != 1 {
				t.Fatalf("got %+v", g)
			}
		}},
		{"vazio", "", 1000, 1 << 20, func(t *testing.T, g []api.DiffArquivo) {
			if len(g) != 0 {
				t.Fatalf("got %+v", g)
			}
		}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) { c.quero(t, ParseDiff(c.raw, c.maxArq, c.maxTotal)) })
	}
}

func TestCaminhoSecretoTabela(t *testing.T) {
	for p, quero := range map[string]bool{
		".env": true, "app/.env.production": true, "chave.PEM": true, "id_rsa": true, "a/.ssh/known_hosts": true,
		"src/env.go": false, "README.md": false, "docs/credenciais.md": false, "cmd/x/main.go": false,
	} {
		if got := caminhoSecreto(p); got != quero {
			t.Errorf("caminhoSecreto(%q) = %v, quero %v", p, got, quero)
		}
	}
}

// Diff num repositório de verdade: commit na branch, mudança não commitada, segredo e binário; nada de .env vaza.
func TestServiceDiffRepoReal(t *testing.T) {
	repo := newRepo(t)
	run(t, repo, "git", "checkout", "-b", "podium/x")
	w := func(n, c string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, n)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("a.txt", "a\nmuda\n")
	w(".env", "SEGREDO=hunter2\n")
	w("bin.dat", "a\x00b\x00")
	run(t, repo, "git", "add", "-f", "a.txt", ".env", "bin.dat")
	run(t, repo, "git", "commit", "-m", "x")
	w("a.txt", "a\nmuda\nmais\n") // não commitada
	w("solto.txt", "novo\n")      // não rastreada

	s := semGH()
	lista, err := s.Diff(context.Background(), repo, "")
	if err != nil {
		t.Fatal(err)
	}
	if lista.Base != "origin/main" || lista.Total != 3 || lista.NaoRastreados != 1 || lista.Truncado {
		t.Fatalf("lista = %+v", lista)
	}
	for _, a := range lista.Arquivos {
		if len(a.Linhas) != 0 {
			t.Fatalf("a lista não traz linhas: %+v", a)
		}
	}
	um, err := s.Diff(context.Background(), repo, "a.txt")
	if err != nil || len(um.Arquivos) != 1 || um.Arquivos[0].Adicoes != 2 || len(um.Arquivos[0].Linhas) == 0 {
		t.Fatalf("um = %+v err=%v", um, err)
	}
	env, _ := s.Diff(context.Background(), repo, ".env")
	if len(env.Arquivos) != 1 || env.Arquivos[0].Omitido != "segredo" || len(env.Arquivos[0].Linhas) != 0 {
		t.Fatalf("env = %+v", env)
	}
	bin, _ := s.Diff(context.Background(), repo, "bin.dat")
	if len(bin.Arquivos) != 1 || !bin.Arquivos[0].Binario {
		t.Fatalf("bin = %+v", bin)
	}
}

func TestServiceDiffForaDeRepositorio(t *testing.T) {
	if _, err := semGH().Diff(context.Background(), t.TempDir(), ""); err == nil {
		t.Fatal("pasta fora de git devia falhar")
	}
}

// Cabeçalho `diff --git` com caminho citado pelo git (acento/espaço com core.quotePath): o segredo não pode vazar.
func TestParseDiffSegredoCaminhoCitado(t *testing.T) {
	corpo := "index 1..2 100644\n--- /dev/null\n+++ b/x\n@@ -0,0 +1 @@\n+SEGREDO=hunter2\n"
	for nome, cab := range map[string]string{
		"pem acento citado":      `diff --git "a/caf\303\251/x.pem" "b/caf\303\251/x.pem"`,
		"credentials espaco":     `diff --git "a/minha pasta/credentials.json" "b/minha pasta/credentials.json"`,
		"env acento citado":      `diff --git "a/caf\303\251/.env" "b/caf\303\251/.env"`,
		"env so b citado":        `diff --git a/x/.env "b/x/.env"`,
		"pem sem aspas c/espaco": `diff --git a/minha pasta/x.pem b/minha pasta/x.pem`,
		"env aspa residual":      `diff --git "a/x/.env b/x/.env"`,
	} {
		arqs := ParseDiff(cab+"\n"+corpo, MaxBytesArquivo, MaxBytesTotalDiff)
		if len(arqs) != 1 || arqs[0].Omitido != "segredo" || len(arqs[0].Linhas) != 0 {
			t.Errorf("%s: segredo exposto: %+v", nome, arqs)
		}
	}
	arqs := ParseDiff(`diff --git "a/caf\303\251/ok.txt" "b/caf\303\251/ok.txt"`+"\n"+corpo, MaxBytesArquivo, MaxBytesTotalDiff)
	if len(arqs) != 1 || arqs[0].Caminho != "café/ok.txt" || arqs[0].Omitido != "" {
		t.Errorf("caminho citado comum: %+v", arqs)
	}
}

// Repo real: arquivos secretos com acento e espaço no nome não expõem conteúdo.
func TestServiceDiffRepoRealSegredoAcentoEspaco(t *testing.T) {
	repo := newRepo(t)
	run(t, repo, "git", "checkout", "-b", "podium/y")
	nomes := []string{"café/x.pem", "minha pasta/credentials.json", "açaí/.env", "ok café.txt"}
	for _, n := range nomes {
		p := filepath.Join(repo, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("SEGREDO=hunter2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(t, repo, "git", "add", "-f", ".")
	run(t, repo, "git", "commit", "-m", "y")
	s := semGH()
	for _, n := range nomes {
		d, err := s.Diff(context.Background(), repo, n)
		if err != nil || len(d.Arquivos) != 1 {
			t.Fatalf("%s: %+v err=%v", n, d, err)
		}
		a := d.Arquivos[0]
		if n == "ok café.txt" {
			if a.Omitido != "" || len(a.Linhas) == 0 || a.Caminho != n {
				t.Errorf("%s: %+v", n, a)
			}
			continue
		}
		if a.Omitido != "segredo" || len(a.Linhas) != 0 {
			t.Errorf("%s: segredo exposto: %+v", n, a)
		}
	}
	// lista geral também não traz linhas nem segredo
	l, _ := s.Diff(context.Background(), repo, "")
	for _, a := range l.Arquivos {
		if len(a.Linhas) != 0 {
			t.Errorf("lista com linhas: %+v", a)
		}
	}
}
