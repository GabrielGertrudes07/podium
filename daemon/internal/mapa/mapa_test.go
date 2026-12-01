package mapa

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRun responde por (dir, comando): o mapa é a borda de git/gh.
type fakeRun struct {
	resp map[string]string
	errs map[string]error
}

func (f fakeRun) Run(_ context.Context, dir, name string, args ...string) (string, error) {
	k := dir + "|" + name + " " + strings.Join(args, " ")
	if e, ok := f.errs[k]; ok {
		return "", e
	}
	if e, ok := f.errs[name]; ok {
		return "", e
	}
	if s, ok := f.resp[k]; ok {
		return s, nil
	}
	return "", nil
}

func repoTmp(t *testing.T, arqs ...string) string {
	d := t.TempDir()
	for _, a := range arqs {
		p := filepath.Join(d, a)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	return d
}

func base(top string) map[string]string {
	return map[string]string{
		top + "|git rev-parse --path-format=absolute --git-common-dir": "/repo/.git\n",
		top + "|git rev-parse --show-toplevel":                         top + "\n",
	}
}

func TestWorktreeDeOutraOrquestradoraDaMesmaPastaEDetectada(t *testing.T) {
	top := repoTmp(t, "daemon/internal/orchestrator/mcp.go")
	wt := "/repo/.claude/worktrees/plano-99"
	r := base(top)
	r[wt+"|git rev-parse --path-format=absolute --git-common-dir"] = "/repo/.git\n"
	r[wt+"|git branch --show-current"] = "podium/plano-99\n"
	r[wt+"|git diff --name-only origin/main...HEAD"] = "daemon/internal/orchestrator/mcp.go\nREADME.md\n"
	r[top+"|gh pr list --state open --limit 100 --json number,headRefName,files"] = "[]"
	m := New(fakeRun{resp: r}, 0)
	got := m.Sobreposicoes(context.Background(), Entrada{Pasta: top, Texto: "edita daemon/internal/orchestrator/mcp.go agora", Orchestrator: "orqA"},
		[]Viva{{SessionID: "s99", Title: "plano 99", Orchestrator: "orqB", Path: wt}})
	if got.Partial || len(got.Items) != 1 {
		t.Fatalf("esperava 1 sobreposição completa, veio %+v", got)
	}
	it := got.Items[0]
	if it.File != "daemon/internal/orchestrator/mcp.go" || it.Touchers[0].Orchestrator != "orqB" || !strings.Contains(it.Suggestion, "COORDENACAO") {
		t.Fatalf("item errado: %+v", it)
	}
}

func TestPastaDiferenteNaoConta(t *testing.T) {
	top := repoTmp(t, "a.go")
	wt := "/outro/wt"
	r := base(top)
	r[wt+"|git rev-parse --path-format=absolute --git-common-dir"] = "/outro/.git\n"
	r[wt+"|git diff --name-only origin/main...HEAD"] = "a.go\n"
	got := New(fakeRun{resp: r}, 0).Sobreposicoes(context.Background(), Entrada{Pasta: top, Arquivos: []string{"a.go"}}, []Viva{{SessionID: "x", Path: wt}})
	if len(got.Items) != 0 {
		t.Fatalf("repositório diferente não pode contar: %+v", got.Items)
	}
}

func TestGhForaDoArParcialSemErro(t *testing.T) {
	top := repoTmp(t, "a.go")
	f := fakeRun{resp: base(top), errs: map[string]error{"gh": errors.New("gh: exit 1: sem rede")}}
	got := New(f, 0).Sobreposicoes(context.Background(), Entrada{Pasta: top, Arquivos: []string{"a.go"}}, nil)
	if !got.Partial || !strings.Contains(got.Reason, "gh indisponível") || !strings.Contains(got.Reason, "sem rede") {
		t.Fatalf("esperava parcial com o motivo, veio %+v", got)
	}
}

func TestPRAbertoApareceComSugestaoEsperar(t *testing.T) {
	top := repoTmp(t, "a.go")
	r := base(top)
	r[top+"|gh pr list --state open --limit 100 --json number,headRefName,files"] = `[{"number":7,"headRefName":"podium/x","files":[{"path":"a.go"}]}]`
	got := New(fakeRun{resp: r}, 0).Sobreposicoes(context.Background(), Entrada{Pasta: top, Arquivos: []string{"a.go"}}, nil)
	if len(got.Items) != 1 || got.Items[0].Touchers[0].PR != 7 || !strings.Contains(got.Items[0].Suggestion, "esperar o PR #7") {
		t.Fatalf("PR não detectado: %+v", got)
	}
}

func TestCaminhoForaDoRepositorioEIgnorado(t *testing.T) {
	top := repoTmp(t, "a.go")
	f := fakeRun{resp: base(top)}
	got := New(f, 0).Sobreposicoes(context.Background(), Entrada{Pasta: top, Arquivos: []string{"../fora.go", "/etc/passwd", "a.go"}, Texto: "veja ../../x/y.go e /etc/hosts e inexistente/z.go"}, nil)
	if len(got.Files) != 1 || got.Files[0] != "a.go" {
		t.Fatalf("só a.go deveria ficar: %v", got.Files)
	}
}

func TestPrefixoDePastaCasaArquivosDentro(t *testing.T) {
	top := repoTmp(t, "d/x.go")
	r := base(top)
	r[top+"|gh pr list --state open --limit 100 --json number,headRefName,files"] = `[{"number":3,"headRefName":"b","files":[{"path":"d/x.go"}]}]`
	got := New(fakeRun{resp: r}, 0).Sobreposicoes(context.Background(), Entrada{Pasta: top, Arquivos: []string{"d/"}}, nil)
	if len(got.Items) != 1 {
		t.Fatalf("pasta deveria casar d/x.go: %+v", got)
	}
}
