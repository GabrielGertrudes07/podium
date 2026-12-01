package artifact

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// png1x1 é um PNG válido mínimo.
var png1x1 = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89}

func escrever(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func raiz(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// Defeito nomeado: ".." e caminho absoluto de fora da pasta da sessão não podem sair pela rota.
func TestAbrirRecusaCaminhoForaDaPasta(t *testing.T) {
	base := raiz(t)
	pasta := filepath.Join(base, "sessao")
	segredo := filepath.Join(base, "segredo.html")
	escrever(t, segredo, []byte("<p>token</p>"))
	escrever(t, filepath.Join(pasta, "ok.html"), []byte("<p>ok</p>"))
	casos := []struct {
		nome, path string
		quer       error
	}{
		{"dentro", filepath.Join(pasta, "ok.html"), nil},
		{"ponto-ponto", filepath.Join(pasta, "..", "segredo.html"), ErrFora},
		{"absoluto de fora", segredo, ErrFora},
		{"prefixo parecido", filepath.Join(base, "sessao2", "x.html"), ErrFora},
		{"relativo", "ok.html", ErrFora},
		{"vazio", "", ErrNaoPrevia},
		{"sem extensão de prévia", filepath.Join(pasta, "ok.txt"), ErrNaoPrevia},
		{"não existe dentro da pasta", filepath.Join(pasta, "sumiu.html"), ErrNaoEncontrou},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			_, err := Abrir(pasta, c.path)
			if !errors.Is(err, c.quer) && !(c.quer == nil && err == nil) {
				t.Fatalf("Abrir(%q) = %v, quer %v", c.path, err, c.quer)
			}
		})
	}
}

// Defeito nomeado: link simbólico dentro da pasta que aponta para fora vazaria arquivo do dono (ex.: ~/.ssh).
func TestAbrirRecusaSymlinkParaFora(t *testing.T) {
	base := raiz(t)
	pasta := filepath.Join(base, "sessao")
	fora := filepath.Join(base, "fora")
	escrever(t, filepath.Join(fora, "segredo.html"), []byte("<p>segredo</p>"))
	escrever(t, filepath.Join(pasta, "ok.html"), []byte("<p>ok</p>"))
	if err := os.Symlink(filepath.Join(fora, "segredo.html"), filepath.Join(pasta, "atalho.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fora, filepath.Join(pasta, "pastafora")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(pasta, "ok.html"), filepath.Join(pasta, "interno.html")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(pasta, "atalho.html"), filepath.Join(pasta, "pastafora", "segredo.html")} {
		if _, err := Abrir(pasta, p); !errors.Is(err, ErrFora) {
			t.Fatalf("Abrir(%s) = %v, quer ErrFora", p, err)
		}
	}
	// link para outro arquivo da própria pasta é legítimo
	if a, err := Abrir(pasta, filepath.Join(pasta, "interno.html")); err != nil || string(a.Dados) != "<p>ok</p>" {
		t.Fatalf("link interno deveria abrir: %v", err)
	}
}

func TestAbrirTamanhoETipo(t *testing.T) {
	pasta := raiz(t)
	escrever(t, filepath.Join(pasta, "grande.html"), bytes.Repeat([]byte("a"), MaxBytes+1))
	escrever(t, filepath.Join(pasta, "limite.md"), bytes.Repeat([]byte("a"), MaxBytes))
	escrever(t, filepath.Join(pasta, "falso.png"), []byte("<script>alert(1)</script>"))
	escrever(t, filepath.Join(pasta, "ok.png"), png1x1)
	escrever(t, filepath.Join(pasta, "binario.html"), append([]byte("<p>"), 0, 1, 2))
	escrever(t, filepath.Join(pasta, "nao-svg.svg"), []byte("<p>oi</p>"))
	escrever(t, filepath.Join(pasta, "ok.svg"), []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`))
	escrever(t, filepath.Join(pasta, "png-como-jpg.jpg"), png1x1)
	casos := []struct {
		nome string
		quer error
	}{
		{"grande.html", ErrGrande}, {"limite.md", nil}, {"falso.png", ErrTipo}, {"ok.png", nil}, {"binario.html", ErrTipo},
		{"nao-svg.svg", ErrTipo}, {"ok.svg", nil}, {"png-como-jpg.jpg", ErrTipo},
	}
	for _, c := range casos {
		_, err := Abrir(pasta, filepath.Join(pasta, c.nome))
		if !errors.Is(err, c.quer) && !(c.quer == nil && err == nil) {
			t.Errorf("%s: %v, quer %v", c.nome, err, c.quer)
		}
	}
	a, _ := Abrir(pasta, filepath.Join(pasta, "ok.png"))
	if a.Mime != "image/png" || a.Tipo != "image" {
		t.Fatalf("png: %+v", a)
	}
}

func TestIDEstavel(t *testing.T) {
	if ID("/a/b.html") != ID("/a/b.html") || ID("/a/b.html") == ID("/a/c.html") || !strings.HasPrefix(ID("/a"), "art_") || len(ID("/a")) != 16 {
		t.Fatal("id deveria ser estável por caminho")
	}
}

func TestVersoesLimites(t *testing.T) {
	v := NovasVersoes(2, 100)
	for n := 1; n <= 4; n++ {
		v.Guardar("s", "a", n, "/p/a.html", []byte{byte(n)})
	}
	if _, _, ok := v.Obter("s", "a", 1); ok {
		t.Fatal("v1 deveria ter saído (limite de 2 por artifact)")
	}
	if _, d, ok := v.Obter("s", "a", 4); !ok || d[0] != 4 {
		t.Fatal("v4 deveria estar guardada")
	}
	v.Guardar("s", "b", 1, "/p/b.html", bytes.Repeat([]byte("x"), 99))
	if _, _, ok := v.Obter("s", "a", 3); ok {
		t.Fatal("teto global deveria expulsar as mais antigas")
	}
	v.Esquecer("s")
	if _, _, ok := v.Obter("s", "b", 1); ok {
		t.Fatal("Esquecer deveria apagar a sessão")
	}
}

// semDiferenciarCaixa pula o teste em disco que diferencia maiúsculas de minúsculas (o defeito só existe onde "A" e "a" são a mesma pasta, como o APFS do Mac).
func semDiferenciarCaixa(t *testing.T, base string) {
	t.Helper()
	escrever(t, filepath.Join(base, "CaixaProva", "x"), []byte("x"))
	if _, err := os.Stat(filepath.Join(base, "caixaprova")); err != nil {
		t.Skip("sistema de arquivos diferencia maiúsculas de minúsculas")
	}
}

// Defeito nomeado (plano 89): a pasta da sessão ficou registrada em minúsculas (".../projetos/exemplo/teste") e o agente gravou
// com a caixa real do disco (".../Projetos/Exemplo/teste"); comparar texto dizia "fora da pasta" e nenhum artifact aparecia.
func TestAbrirAceitaPastaComCaixaDiferenteDoDisco(t *testing.T) {
	base := raiz(t)
	semDiferenciarCaixa(t, base)
	real := filepath.Join(base, "Projetos", "Pessoal", "teste")
	registrada := filepath.Join(base, "projetos", "pessoal", "teste")
	escrever(t, filepath.Join(real, "fluxo.html"), []byte("<p>ok</p>"))
	escrever(t, filepath.Join(real, "sub", "n.md"), []byte("# n"))
	for _, p := range []string{filepath.Join(real, "fluxo.html"), filepath.Join(registrada, "fluxo.html"), filepath.Join(real, "sub", "n.md")} {
		a, err := Abrir(registrada, p)
		if err != nil || a == nil {
			t.Fatalf("Abrir(%q, %q) = %v, quer abrir", registrada, p, err)
		}
		if !DentroDe(registrada, p) {
			t.Fatalf("DentroDe(%q, %q) = false", registrada, p)
		}
	}
}

// A tolerância à caixa não pode afrouxar a pasta: irmã de nome parecido, ".." e link para fora continuam recusados.
func TestCaixaDiferenteContinuaRecusandoFora(t *testing.T) {
	base := raiz(t)
	semDiferenciarCaixa(t, base)
	real := filepath.Join(base, "Projetos", "teste")
	registrada := filepath.Join(base, "projetos", "teste")
	fora := filepath.Join(base, "Projetos", "outra")
	escrever(t, filepath.Join(real, "ok.html"), []byte("<p>ok</p>"))
	escrever(t, filepath.Join(fora, "segredo.html"), []byte("<p>segredo</p>"))
	escrever(t, filepath.Join(base, "Projetos", "teste2", "x.html"), []byte("<p>x</p>"))
	if err := os.Symlink(filepath.Join(fora, "segredo.html"), filepath.Join(real, "atalho.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fora, filepath.Join(real, "pastafora")); err != nil {
		t.Fatal(err)
	}
	proibidos := []string{
		filepath.Join(fora, "segredo.html"),
		filepath.Join(base, "Projetos", "teste2", "x.html"),
		filepath.Join(real, "..", "outra", "segredo.html"),
		filepath.Join(real, "atalho.html"),
		filepath.Join(real, "pastafora", "segredo.html"),
		filepath.Join(registrada, "pastafora", "segredo.html"),
	}
	for _, p := range proibidos {
		if _, err := Abrir(registrada, p); !errors.Is(err, ErrFora) {
			t.Errorf("Abrir(%q) = %v, quer ErrFora", p, err)
		}
		if DentroDe(registrada, p) {
			t.Errorf("DentroDe(%q) deveria ser false", p)
		}
	}
}
