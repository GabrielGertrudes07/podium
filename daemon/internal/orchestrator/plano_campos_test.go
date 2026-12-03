package orchestrator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
)

// Plano 190: criar_plano grava arquivos, recursos e depende_de no .md; o que o daemon lê de volta é o que a orquestradora declarou
// (omitido = não declarado = série; [] = declarado vazio).
func TestCriarPlanoGravaRecursosEDependenciasQueODaemonLeDeVolta(t *testing.T) {
	casos := []struct {
		nome         string
		extra        map[string]any
		serial       bool
		recursos     []string
		dependeDe    []int
		secaoRecurso string
	}{
		{"declarou tudo", map[string]any{"arquivos": []string{"daemon/a/"}, "recursos": []string{"porta 17421", "daemon de teste"}, "depende_de": []int{1, 3}}, false, []string{"porta 17421", "daemon de teste"}, []int{1, 3}, "- porta 17421"},
		{"listas vazias explícitas valem", map[string]any{"arquivos": []string{}, "recursos": []string{}}, false, nil, nil, "nenhum"},
		{"sem recursos vira série", map[string]any{"arquivos": []string{"x/"}}, true, nil, nil, "(não declarado)"},
		{"sem arquivos vira série", map[string]any{"recursos": []string{}}, true, nil, nil, "nenhum"},
	}
	for i, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			d := novoDaemonEsforco(t)
			args := map[string]any{"esforco": "campos", "titulo": "Frente", "contexto": "c", "itens": []string{"a"}, "pronto_quando": "go test verde"}
			for k, v := range c.extra {
				args[k] = v
			}
			b, _ := json.Marshal(args)
			if _, err := chamarAuto(t, d.mcp(), "criar_plano", string(b)); err != nil {
				t.Fatalf("caso %d: %v", i, err)
			}
			md, err := os.ReadFile(filepath.Join(d.pasta, ".podium", "esforcos", "campos", "01-plano.md"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(md), "## Recursos\n\n"+c.secaoRecurso) {
				t.Errorf("seção Recursos esperada com %q:\n%s", c.secaoRecurso, md)
			}
			got := ciclo.LerCampos(string(md))
			if !got.Campos || got.Serial() != c.serial || strings.Join(got.Recursos, "|") != strings.Join(c.recursos, "|") || len(got.DependeDe) != len(c.dependeDe) {
				t.Errorf("campos lidos de volta = %+v; série=%v recursos=%v depende=%v", got, c.serial, c.recursos, c.dependeDe)
			}
			for j, n := range c.dependeDe {
				if got.DependeDe[j] != n {
					t.Errorf("depende_de lido = %v, queria %v", got.DependeDe, c.dependeDe)
				}
			}
		})
	}
}

func TestCriarPlanoRecusaCamposInvalidos(t *testing.T) {
	for nome, extra := range map[string]map[string]any{
		"recurso com quebra de linha": {"recursos": []string{"a\nb"}},
		"recurso vazio":               {"recursos": []string{"  "}},
		"depende_de zero":             {"depende_de": []int{0}},
		"depende_de gigante":          {"depende_de": []int{1000}},
	} {
		t.Run(nome, func(t *testing.T) {
			d := novoDaemonEsforco(t)
			args := map[string]any{"esforco": "inv", "titulo": "F", "contexto": "c", "itens": []string{"a"}, "pronto_quando": "x"}
			for k, v := range extra {
				args[k] = v
			}
			b, _ := json.Marshal(args)
			if _, err := chamarAuto(t, d.mcp(), "criar_plano", string(b)); err == nil {
				t.Fatal("devia recusar")
			}
			if _, err := os.Stat(filepath.Join(d.pasta, ".podium", "esforcos", "inv", "01-plano.md")); err == nil {
				t.Fatal("gravou o plano inválido")
			}
		})
	}
}

func TestAvisoCamposDoPlano(t *testing.T) {
	dir := t.TempDir()
	cada := map[string]string{
		"antigo.md": "# Plano 01 — A\n\n## Contexto\n\nx\n",
		"serial.md": "# Plano 02 — B\n\n## Arquivos\n\nnenhum\n\n## Recursos\n\n(não declarado)\n\n## Depende de\n\nnenhum\n",
		"ok.md":     "# Plano 03 — C\n\n## Arquivos\n\n- a/\n\n## Recursos\n\nnenhum\n\n## Depende de\n\nnenhum\n",
	}
	quer := map[string]string{"antigo.md": "plano antigo", "serial.md": "em série", "ok.md": ""}
	for nome, md := range cada {
		p := filepath.Join(dir, nome)
		if err := os.WriteFile(p, []byte(md), 0o644); err != nil {
			t.Fatal(err)
		}
		got := avisoCamposDoPlano(p)
		if quer[nome] == "" && got != "" || !strings.Contains(got, quer[nome]) {
			t.Errorf("%s: aviso = %q, queria conter %q", nome, got, quer[nome])
		}
	}
}
