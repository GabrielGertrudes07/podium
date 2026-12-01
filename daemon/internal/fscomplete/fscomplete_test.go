package fscomplete

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// casa monta um "home" de teste:
//
//	Projetos/{podium,pedidos,Podcast}/  Projetos/arquivo.txt  Projetos/.oculta/  vazio/  fora (symlink para fora do home)
func casa(t *testing.T) (home, fora string) {
	t.Helper()
	// EvalSymlinks: no macOS o TempDir passa por /var -> /private/var
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home = filepath.Join(base, "home")
	fora = filepath.Join(base, "fora")
	for _, d := range []string{"Projetos/podium", "Projetos/pedidos", "Projetos/Podcast", "Projetos/.oculta", "vazio"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(fora, "segredo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "Projetos", "arquivo.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fora, filepath.Join(home, "Projetos", "atalho-fora")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "Projetos", "podium"), filepath.Join(home, "Projetos", "atalho-dentro")); err != nil {
		t.Fatal(err)
	}
	return home, fora
}

func nomes(r Result) []string {
	out := []string{}
	for _, i := range r.Items {
		out = append(out, i.Name)
	}
	return out
}

func TestComplete(t *testing.T) {
	home, _ := casa(t)
	c := &Completer{Home: home}
	casos := []struct {
		nome     string
		path     string
		hidden   bool
		limit    int
		want     []string
		valid    bool
		resolved string
	}{
		{"til sozinho lista o home", "~", false, 0, []string{"Projetos", "vazio"}, true, home},
		{"til barra lista o home", "~/", false, 0, []string{"Projetos", "vazio"}, true, home},
		{"prefixo filtra e ignora maiúsculas", "~/Projetos/po", false, 0, []string{"Podcast", "podium"}, false, ""},
		{"só diretórios (arquivo não entra) e atalho para dentro entra", "~/Projetos/", false, 0, []string{"atalho-dentro", "pedidos", "Podcast", "podium"}, true, filepath.Join(home, "Projetos")},
		{"oculta fica de fora por padrão", "~/Projetos/.", false, 0, []string{}, false, ""},
		{"oculta aparece quando pedida", "~/Projetos/", true, 0, []string{".oculta", "atalho-dentro", "pedidos", "Podcast", "podium"}, true, filepath.Join(home, "Projetos")},
		{"prefixo com ponto mostra ocultas", "~/Projetos/.o", true, 0, []string{".oculta"}, false, ""},
		{"caminho exato é válido", "~/Projetos/podium", false, 0, []string{"podium"}, true, filepath.Join(home, "Projetos", "podium")},
		{"caminho absoluto dentro do home", filepath.Join(home, "Projetos", "ped"), false, 0, []string{"pedidos"}, false, ""},
		{"pasta que não existe: lista vazia, sem erro", "~/Projetos/zzz", false, 0, []string{}, false, ""},
		{"diretório pai inexistente: lista vazia, sem erro", "~/nada/aqui/", false, 0, []string{}, false, ""},
		{"arquivo não é pasta válida", "~/Projetos/arquivo.txt", false, 0, []string{}, false, ""},
		{"limite corta e marca truncated", "~/Projetos/", false, 2, []string{"atalho-dentro", "pedidos"}, true, filepath.Join(home, "Projetos")},
		{"barra dupla e ponto são normalizados", "~//Projetos/./pod", false, 0, []string{"Podcast", "podium"}, false, ""},
	}
	for _, c0 := range casos {
		t.Run(c0.nome, func(t *testing.T) {
			r, err := c.Complete(c0.path, c0.hidden, c0.limit)
			if err != nil {
				t.Fatal(err)
			}
			if got := nomes(r); !reflect.DeepEqual(got, c0.want) {
				t.Errorf("nomes = %v, quero %v", got, c0.want)
			}
			if r.Valid != c0.valid || r.Resolved != c0.resolved {
				t.Errorf("valid=%v resolved=%q, quero %v %q", r.Valid, r.Resolved, c0.valid, c0.resolved)
			}
			if c0.limit == 2 && !r.Truncated {
				t.Error("truncated deveria ser true")
			}
		})
	}
}

func TestCompleteItemTemCaminhoAbsoluto(t *testing.T) {
	home, _ := casa(t)
	r, err := (&Completer{Home: home}).Complete("~/Projetos/pod", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Items) != 2 || r.Items[1].Path != filepath.Join(home, "Projetos", "podium") {
		t.Fatalf("%+v", r.Items)
	}
}

// Defeito nomeado: sair do home por "..", por caminho absoluto ou por symlink.
func TestCompleteRecusaForaDoHome(t *testing.T) {
	home, fora := casa(t)
	c := &Completer{Home: home}
	for _, p := range []string{
		"~/..",
		"~/../",
		"~/../fora/",
		"~/Projetos/../../fora/seg",
		"/",
		"/etc/",
		"/Users",
		fora + "/",
		"~/Projetos/atalho-fora/",   // symlink que aponta para fora
		"~/Projetos/atalho-fora/se", // idem, com prefixo
	} {
		t.Run(p, func(t *testing.T) {
			r, err := c.Complete(p, true, 0)
			if !errors.Is(err, ErrForaDoHome) {
				t.Fatalf("err = %v, resultado = %+v; quero ErrForaDoHome", err, r)
			}
		})
	}
}

// O atalho que aponta para fora não aparece nas sugestões (nem revela que existe um alvo fora do home).
func TestCompleteNaoSugereSymlinkParaFora(t *testing.T) {
	home, _ := casa(t)
	r, err := (&Completer{Home: home}).Complete("~/Projetos/ata", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := nomes(r); !reflect.DeepEqual(got, []string{"atalho-dentro"}) {
		t.Fatalf("nomes = %v", got)
	}
}

func TestCompleteCaminhoInvalido(t *testing.T) {
	c := &Completer{Home: t.TempDir()}
	for _, p := range []string{"", "projetos/x", "~outro/x", "relativo", "~/a\x00b"} {
		if _, err := c.Complete(p, false, 0); !errors.Is(err, ErrCaminhoInvalido) {
			t.Errorf("%q: err = %v, quero ErrCaminhoInvalido", p, err)
		}
	}
}
