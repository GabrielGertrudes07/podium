package launcher

import (
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 60: a busca de ferramentas liga por papel de lançamento (chave tool_search_papeis), no lançamento novo e no resume.

func lancaPapel(t *testing.T, lista []string, id string, resume bool, ajusta func(*Launcher)) bool {
	t.Helper()
	papeis := map[string]string{"exec": api.PapelExecutar, "integ": api.PapelRevisar}
	l := &Launcher{
		Claude:           "/bin/claude",
		Papel:            func(id string) string { return papeis[id] },
		Revisora:         func(id string) bool { return id == "rev" },
		ToolSearchPapeis: func() []string { return lista },
	}
	if ajusta != nil {
		ajusta(l)
	}
	x := claudeSess(func(x *store.Session) { x.ID = id; x.Orchestrator = id == "orq" })
	c, err := l.Command(session.Spec{Session: x, Resume: resume})
	if err != nil {
		t.Fatal(err)
	}
	_, ok := envTem(c.Env, "ENABLE_TOOL_SEARCH=true")
	return ok
}

func TestPapelDeLancamento(t *testing.T) {
	for _, c := range []struct {
		ciclo    string
		rev, orq bool
		quer     string
	}{
		{api.PapelExecutar, false, false, "executora"},
		{api.PapelRevisar, false, false, "integradora"},
		{api.PapelPlanejar, false, false, "planejadora"},
		{api.PapelCortarOrcamento, false, false, "planejadora"},
		{api.PapelDecidir, false, false, "decisora"},
		{"", true, false, "revisora"},
		{"", false, true, "orquestradora"},
		{"", false, false, "comum"},
	} {
		if got := PapelDeLancamento(c.ciclo, c.rev, c.orq); got != c.quer {
			t.Errorf("PapelDeLancamento(%q,%v,%v) = %q, quer %q", c.ciclo, c.rev, c.orq, got, c.quer)
		}
	}
}

func TestLaunchToolSearchFase1(t *testing.T) {
	fase1 := session.ToolSearchPapeisPadrao
	for _, c := range []struct {
		id   string
		quer bool
	}{{"rev", true}, {"integ", true}, {"exec", false}, {"orq", false}, {"qualquer", false}} {
		for _, resume := range []bool{false, true} {
			if got := lancaPapel(t, fase1, c.id, resume, nil); got != c.quer {
				t.Errorf("fase 1, sessão %s (resume=%v): ENABLE_TOOL_SEARCH = %v, quer %v", c.id, resume, got, c.quer)
			}
		}
	}
}

func TestLaunchToolSearchSoExecutoraENenhum(t *testing.T) {
	if !lancaPapel(t, []string{"executora"}, "exec", false, nil) || !lancaPapel(t, []string{"executora"}, "exec", true, nil) {
		t.Error("executora configurada não ligou")
	}
	if lancaPapel(t, []string{"executora"}, "rev", false, nil) || lancaPapel(t, []string{"executora"}, "integ", false, nil) {
		t.Error("com só executora, revisora/integradora não podem ligar")
	}
	for _, id := range []string{"rev", "integ", "exec", "orq", "x"} {
		if lancaPapel(t, []string{}, id, false, nil) {
			t.Errorf("lista vazia (nenhum) ligou para %s", id)
		}
	}
}

func TestLaunchToolSearchLaboratorioContinuaLigando(t *testing.T) {
	if !lancaPapel(t, []string{}, "x", false, func(l *Launcher) {
		l.Lab = func(string) bool { return true }
		l.LabItens = LabItens{ToolSearch: true}
	}) {
		t.Error("laboratório ligado deixou de ligar o tool search")
	}
}

func TestLaunchToolSearchNaoDuplicaComLaboratorio(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude", Lab: func(string) bool { return true }, LabItens: LabItens{ToolSearch: true},
		ToolSearchPapeis: func() []string { return []string{"comum"} }}
	c, _ := l.Command(session.Spec{Session: claudeSess(nil)})
	n := 0
	for _, e := range c.Env {
		if e == "ENABLE_TOOL_SEARCH=true" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("ENABLE_TOOL_SEARCH apareceu %d vezes, quer 1", n)
	}
}
