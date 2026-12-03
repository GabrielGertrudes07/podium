package session

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 133: rotação é o padrão; /compact só nas exceções (estado ausente/velho, depuração longa) e só no Claude.
func TestDecidirTroca(t *testing.T) {
	t.Parallel()
	ok := EntradaTroca{Agente: api.AgentClaude, EstadoExiste: true, EstadoBytes: 100, EstadoIdade: time.Minute}
	com := func(f func(*EntradaTroca)) EntradaTroca { e := ok; f(&e); return e }
	casos := []struct {
		nome    string
		in      EntradaTroca
		caminho string
		motivo  string
	}{
		{"estado recente, sem depuração: rotação", ok, CaminhoRotacao, MotivoPadrao},
		{"estado ausente", com(func(e *EntradaTroca) { e.EstadoExiste = false }), CaminhoCompact, MotivoEstadoAusente},
		{"estado vazio", com(func(e *EntradaTroca) { e.EstadoBytes = 0 }), CaminhoCompact, MotivoEstadoAusente},
		{"estado velho", com(func(e *EntradaTroca) { e.EstadoIdade = IdadeMaxEstado + time.Second }), CaminhoCompact, MotivoEstadoVelho},
		{"estado no limite de idade ainda vale", com(func(e *EntradaTroca) { e.EstadoIdade = IdadeMaxEstado }), CaminhoRotacao, MotivoPadrao},
		{"depuração ligada", com(func(e *EntradaTroca) { e.Depuracao = true }), CaminhoCompact, MotivoDepuracao},
		{"depuração desligada", com(func(e *EntradaTroca) { e.Depuracao = false }), CaminhoRotacao, MotivoPadrao},
		{"ausente vence depuração (motivo)", com(func(e *EntradaTroca) { e.EstadoExiste, e.Depuracao = false, true }), CaminhoCompact, MotivoEstadoAusente},
		{"codex sem /compact: sempre rotação, mesmo sem estado", com(func(e *EntradaTroca) { e.Agente, e.EstadoExiste = api.AgentCodex, false }), CaminhoRotacao, MotivoPadrao},
		{"codex em depuração: rotação", com(func(e *EntradaTroca) { e.Agente, e.Depuracao = api.AgentCodex, true }), CaminhoRotacao, MotivoPadrao},
	}
	for _, c := range casos {
		cam, mot := DecidirTroca(c.in)
		if cam != c.caminho || mot != c.motivo {
			t.Errorf("%s: = %s/%s, quer %s/%s", c.nome, cam, mot, c.caminho, c.motivo)
		}
	}
}

// avisadaSemEstado deixa a sessão acima do teto, avisada, com o prazo do ESTADO vencido e sem arquivo: o caso do /compact.
func avisadaSemEstado(t *testing.T, m *Manager, st *store.Store, dir string) (store.Session, string) {
	t.Helper()
	ctx := context.Background()
	x, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, x.ID)
	custo(t, m, x.ID, 1, 160_000)
	waitFor(t, "a ordem de gravar o ESTADO ser entregue", func() bool {
		fl, err := st.Flags(ctx, x.ID)
		return err == nil && fl[flagRotSelf] != ""
	})
	esperaParada(t, m, x.ID)
	row, _ := st.GetSession(ctx, x.ID)
	path := m.estadoPath(ctx, row)
	_ = os.Remove(path)
	_ = st.ClearFlags(ctx, x.ID, flagRotSelf)
	_ = st.SetFlag(ctx, x.ID, flagRotSelf, time.Now().Add(-2*time.Hour).UTC().Format(time.RFC3339))
	return row, path
}

func eventoCaminho(t *testing.T, st *store.Store, id, caminho, motivo string) bool {
	t.Helper()
	evs, _ := st.Events(context.Background(), id)
	for _, e := range evs {
		if e.Type == "troca_caminho" && strings.Contains(e.Data, `"caminho":"`+caminho+`"`) && strings.Contains(e.Data, `"motivo":"`+motivo+`"`) {
			return true
		}
	}
	return false
}

func TestSemEstadoEnviaCompactEContextoQueCaiNaoRotaciona(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.PrazoHandover = time.Hour; o.PrazoCompact = time.Hour })
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	x, _ := avisadaSemEstado(t, m, st, dir)
	waitFor(t, "o /compact ser enviado", func() bool {
		m.rotacaoAoParar(ctx, x.ID)
		return strings.Contains(saida(t, m, x.ID), "/compact")
	})
	if !eventoCaminho(t, st, x.ID, CaminhoCompact, MotivoEstadoAusente) {
		t.Error("devia registrar troca_caminho compact/estado_ausente")
	}
	custo(t, m, x.ID, 1, 40_000) // o compact reduziu: a vigia rearma e não há troca
	esperaParada(t, m, x.ID)
	m.rotacaoAoParar(ctx, x.ID)
	if n := len(sucessoras(t, st, x.ID)); n != 0 {
		t.Errorf("o compact funcionou: não podia rotacionar (%d sucessoras)", n)
	}
}

// Fallback: o /compact não reduziu o contexto no prazo, a rotação assume (com o resumo do histórico) e o motivo fica registrado.
func TestCompactQueNaoReduzCaiNaRotacaoComMotivo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.PrazoHandover = time.Hour; o.PrazoCompact = 300 * time.Millisecond })
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	x, _ := avisadaSemEstado(t, m, st, dir)
	waitFor(t, "o /compact ser enviado", func() bool {
		m.rotacaoAoParar(ctx, x.ID)
		return eventoCaminho(t, st, x.ID, CaminhoCompact, MotivoEstadoAusente)
	})
	waitFor(t, "a rotação assume depois do prazo do compact", func() bool {
		m.rotacaoAoParar(ctx, x.ID)
		return len(sucessoras(t, st, x.ID)) == 1
	})
	if !eventoCaminho(t, st, x.ID, CaminhoRotacao, MotivoCompactFalhou) {
		t.Error("devia registrar troca_caminho rotacao/compact_falhou")
	}
}

// Depuração longa (reportar_status preferir_compact): com o ESTADO já gravado ainda assim vai /compact; sem o sinal, rotação.
func TestDepuracaoLongaPedeCompactESemSinalRotaciona(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, depura := range []bool{true, false} {
		m, _, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.PrazoCompact = time.Hour })
		m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
		o := novaOrq(t, m, dir)
		f := novaFilha(t, m, dir, o.ID)
		prontas(t, m, o.ID, f.ID)
		if err := m.ReportStatus(ctx, f.ID, api.ReportRequest{Etapa: "depurando", PreferirCompact: depura}); err != nil {
			t.Fatal(err)
		}
		prontaParaRotacionar(t, m, st, f.ID, 160_000)
		if depura {
			waitFor(t, "o /compact da depuração", func() bool {
				m.rotacaoAoParar(ctx, f.ID)
				return eventoCaminho(t, st, f.ID, CaminhoCompact, MotivoDepuracao)
			})
			if n := len(sucessoras(t, st, f.ID)); n != 0 {
				t.Errorf("em depuração não rotaciona (%d)", n)
			}
		} else {
			waitFor(t, "rotação padrão", func() bool { return len(sucessoras(t, st, f.ID)) == 1 })
			if !eventoCaminho(t, st, f.ID, CaminhoRotacao, MotivoPadrao) {
				t.Error("devia registrar troca_caminho rotacao/padrao")
			}
		}
	}
}
