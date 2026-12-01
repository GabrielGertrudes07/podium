package session

import (
	"context"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 37: lean/skills/chrome ficam registrados na sessão e o resume (e o relançamento após reinício) repete os modos.
func TestModosDaExecutoraFicamNaSessaoEORetomadaRepete(t *testing.T) {
	t.Parallel()
	m, fl, st, dir := newMgr(t, "cat", nil)
	no := false
	r := req(dir)
	r.Lean, r.Skills, r.Chrome = true, &no, true
	s, _, err := m.Create(context.Background(), r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !s.Lean || s.Skills || !s.Chrome {
		t.Fatalf("sessão criada = lean %v skills %v chrome %v, quer true/false/true", s.Lean, s.Skills, s.Chrome)
	}
	if sp := fl.last().Session; !sp.Lean || !sp.NoSkills || !sp.Chrome {
		t.Fatalf("o launcher recebeu %+v, quer lean, sem skills e chrome", sp)
	}
	if err := m.End(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sessão encerrada", func() bool { x, _ := st.GetSession(context.Background(), s.ID); return x.EndedAt != nil })
	if _, err := m.Resume(context.Background(), s.ID, ""); err != nil {
		t.Fatal(err)
	}
	if sp := fl.last(); !sp.Resume || !sp.Session.Lean || !sp.Session.NoSkills || !sp.Session.Chrome {
		t.Fatalf("o resume recebeu %+v, quer os mesmos modos da criação", sp)
	}
	got, err := m.Get(context.Background(), s.ID)
	if err != nil || !got.Lean || got.Skills || !got.Chrome {
		t.Fatalf("GET depois do resume = %+v (%v)", got, err)
	}
}

// Omitir os campos mantém o comportamento de antes: todos os MCP, skills ligadas, sem Chrome.
func TestSemOsCamposDaExecutoraNadaMuda(t *testing.T) {
	t.Parallel()
	m, fl, _, dir := newMgr(t, "cat", nil)
	s, _, err := m.Create(context.Background(), req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Lean || !s.Skills || s.Chrome {
		t.Fatalf("padrão = lean %v skills %v chrome %v, quer false/true/false", s.Lean, s.Skills, s.Chrome)
	}
	if sp := fl.last().Session; sp.Lean || sp.NoSkills || sp.Chrome {
		t.Fatalf("o launcher recebeu %+v, quer o padrão antigo", sp)
	}
	var _ api.Session = s
}
