package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 177: o cartão "Agora" (GET /v1/sessions/{id}/agora).

func TestItensDoPlano(t *testing.T) {
	t.Parallel()
	cases := []struct {
		nome         string
		md           string
		feitos, tota int
	}{
		{"sem seção", "# Plano\n- [x] solto\n", 0, 0},
		{"misto", "## Itens\n\n- [x] a\n- [ ] b\n- [X] c\n\n## Pronto quando\n- [ ] fora\n", 2, 3},
		{"marcador asterisco e recuo", "## Itens\n  * [x] a\n  * [ ] b\n", 1, 2},
		{"linha sem caixa não conta", "## Itens\n- a\n- [] b\n- [ ] c\n", 0, 1},
		{"CRLF", "## Itens\r\n- [x] a\r\n- [ ] b\r\n", 1, 2},
		{"seção Itens termina no próximo ##", "## Itens\n- [x] a\n## Risco\n- [x] b\n", 1, 1},
	}
	for _, c := range cases {
		f, n := itensDoPlano(c.md)
		if f != c.feitos || n != c.tota {
			t.Errorf("%s: %d/%d, quer %d/%d", c.nome, f, n, c.feitos, c.tota)
		}
	}
}

func TestEstimarDuracao(t *testing.T) {
	t.Parallel()
	cases := []struct {
		nome string
		in   []int64
		want *api.AgoraEstimativa
	}{
		{"histórico vazio: sem número", nil, nil},
		{"base curta (2): sem número", []int64{600, 900}, nil},
		{"3 amostras", []int64{900, 300, 600}, &api.AgoraEstimativa{MedianaSeg: 600, FaixaMinSeg: 300, FaixaMaxSeg: 900, Base: 3}},
		{"4 amostras: mediana é a média do meio", []int64{100, 200, 300, 400}, &api.AgoraEstimativa{MedianaSeg: 250, FaixaMinSeg: 100, FaixaMaxSeg: 300, Base: 4}},
	}
	for _, c := range cases {
		got := estimarDuracao(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, quer %+v", c.nome, got, c.want)
		}
	}
}

// agoraEsforco liga a filha ao esforço (papel executar, plano n) e grava um plano em arquivo com o markdown dado.
func agoraEsforco(t *testing.T, st *store.Store, orq, filha string, n int, md string) {
	t.Helper()
	ctx := context.Background()
	now := store.Now()
	ef := "ef-" + orq
	if _, _, err := st.InsertEffort(ctx, store.Effort{ID: ef, OrchestratorID: orq, Slug: "agora", Title: "Agora", State: "executando", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), fmt.Sprintf("%d-plano.md", n))
	if err := os.WriteFile(path, []byte(md), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertEffortPlano(ctx, store.EffortPlano{EffortID: ef, N: n, Title: "T", Path: path, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkEffortSession(ctx, store.EffortSession{SessionID: filha, EffortID: ef, Papel: api.PapelExecutar, PlanN: n, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
}

// agoraHistorico grava n planos concluídos e encerrados do modelo "m", cada um com a duração dada (segundos).
func agoraHistorico(t *testing.T, st *store.Store, orq string, durs ...int64) {
	t.Helper()
	ctx := context.Background()
	base := time.Now().Add(-48 * time.Hour).UTC()
	for i, d := range durs {
		id := fmt.Sprintf("hist-%d", i)
		ini := base.Add(time.Duration(i) * time.Hour)
		fim := ini.Add(time.Duration(d) * time.Second).Format(time.RFC3339)
		x := store.Session{ID: id, Title: id, Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: "/tmp",
			Status: "parada", ParentID: &orq, CreatedAt: ini.Format(time.RFC3339), UpdatedAt: fim, EndedAt: &fim, EndReason: "concluida", Concluded: true}
		if _, _, err := st.InsertSession(ctx, x, "", ""); err != nil {
			t.Fatal(err)
		}
		if err := st.LinkEffortSession(ctx, store.EffortSession{SessionID: id, EffortID: "ef-" + orq, Papel: api.PapelExecutar, PlanN: 90 + i, CreatedAt: x.CreatedAt}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAgoraTabela(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const plano = "# Plano 9\n\n## Itens\n\n- [x] a\n- [x] b\n- [ ] c\n- [ ] d\n"

	t.Run("sessão sem filhas devolve lista vazia, não nula", func(t *testing.T) {
		m, _, _, dir := newMgr(t, "cat", nil)
		o := novaOrq(t, m, dir)
		got, err := m.cartaoAgora(ctx, o.ID, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if got.Filhas == nil || len(got.Filhas) != 0 {
			t.Fatalf("filhas = %#v, quer vazio não nulo", got.Filhas)
		}
	})

	t.Run("sessão inexistente", func(t *testing.T) {
		m, _, _, _ := newMgr(t, "cat", nil)
		if _, err := m.cartaoAgora(ctx, "nao-existe", time.Now()); err == nil {
			t.Fatal("quer erro")
		}
	})

	t.Run("filha com relato, plano 2/4, PR com CI verde e parada há 10 min; sem histórico, sem estimativa", func(t *testing.T) {
		m, _, st, dir := newMgr(t, "cat", nil)
		o := novaOrq(t, m, dir)
		f := novaFilha(t, m, dir, o.ID)
		agoraEsforco(t, st, o.ID, f.ID, 9, plano)
		if err := m.ReportStatus(ctx, f.ID, api.ReportRequest{Etapa: "PR aberto", PR: "https://github.com/x/y/pull/42"}); err != nil {
			t.Fatal(err)
		}
		if err := st.AddEvent(ctx, f.ID, "ci_verde", `{"pr":42,"sha":"abc"}`, store.Now()); err != nil {
			t.Fatal(err)
		}
		agora := time.Now().Add(10 * time.Minute)
		got, err := m.cartaoAgora(ctx, o.ID, agora)
		if err != nil || len(got.Filhas) != 1 {
			t.Fatalf("err=%v filhas=%+v", err, got.Filhas)
		}
		g := got.Filhas[0]
		if g.ID != f.ID || g.Etapa != "PR aberto" || g.PlanN != 9 || g.ItensFeitos != 2 || g.ItensTotal != 4 || g.CI != api.AgoraCIVerde {
			t.Errorf("filha errada: %+v", g)
		}
		if g.ParadaHaSeg < 590 || g.ParadaHaSeg > 610 {
			t.Errorf("parada_ha_s = %d, quer ~600", g.ParadaHaSeg)
		}
		if g.Estimativa != nil {
			t.Errorf("sem histórico não pode haver estimativa: %+v", g.Estimativa)
		}
	})

	t.Run("CI falhou, e o veredito de outro PR é ignorado", func(t *testing.T) {
		m, _, st, dir := newMgr(t, "cat", nil)
		o := novaOrq(t, m, dir)
		f := novaFilha(t, m, dir, o.ID)
		if err := m.ReportStatus(ctx, f.ID, api.ReportRequest{Etapa: "PR", PR: "#7"}); err != nil {
			t.Fatal(err)
		}
		_ = st.AddEvent(ctx, f.ID, "ci_verde", `{"pr":6}`, store.Now())
		got, _ := m.cartaoAgora(ctx, o.ID, time.Now())
		if got.Filhas[0].CI != "" {
			t.Fatalf("CI de outro PR vazou: %q", got.Filhas[0].CI)
		}
		_ = st.AddEvent(ctx, f.ID, "ci_falhou", `{"pr":7}`, store.Now())
		got, _ = m.cartaoAgora(ctx, o.ID, time.Now())
		if got.Filhas[0].CI != api.AgoraCIFalhou {
			t.Fatalf("CI = %q, quer falhou", got.Filhas[0].CI)
		}
	})

	t.Run("com histórico de 3 planos: faixa, base e restante", func(t *testing.T) {
		m, _, st, dir := newMgr(t, "cat", nil)
		o := novaOrq(t, m, dir)
		f := novaFilha(t, m, dir, o.ID)
		agoraEsforco(t, st, o.ID, f.ID, 9, plano)
		agoraHistorico(t, st, o.ID, 1800, 3600, 5400)
		agora := time.Now().Add(20 * time.Minute) // a filha roda há ~20 min
		got, err := m.cartaoAgora(ctx, o.ID, agora)
		if err != nil || len(got.Filhas) != 1 {
			t.Fatalf("err=%v filhas=%+v", err, got.Filhas)
		}
		e := got.Filhas[0].Estimativa
		if e == nil || e.Base != 3 || e.MedianaSeg != 3600 || e.FaixaMinSeg != 1800 || e.FaixaMaxSeg != 5400 {
			t.Fatalf("estimativa = %+v", e)
		}
		if e.RestanteSeg == nil || *e.RestanteSeg < 2390 || *e.RestanteSeg > 2410 {
			t.Fatalf("restante = %v, quer ~2400", e.RestanteSeg)
		}
		// já passou da faixa: sem número de restante, mas a faixa continua à vista
		got, _ = m.cartaoAgora(ctx, o.ID, time.Now().Add(3*time.Hour))
		e = got.Filhas[0].Estimativa
		if e == nil || e.RestanteSeg != nil {
			t.Fatalf("passou da faixa: %+v", e)
		}
	})

	t.Run("histórico curto (2) não gera estimativa", func(t *testing.T) {
		m, _, st, dir := newMgr(t, "cat", nil)
		o := novaOrq(t, m, dir)
		_ = novaFilha(t, m, dir, o.ID)
		agoraEsforco(t, st, o.ID, mustFilha(t, m, o.ID), 9, plano)
		agoraHistorico(t, st, o.ID, 1800, 3600)
		got, _ := m.cartaoAgora(ctx, o.ID, time.Now())
		if got.Filhas[0].Estimativa != nil {
			t.Fatalf("estimativa com base 2: %+v", got.Filhas[0].Estimativa)
		}
	})

	t.Run("filha encerrada e concluída há pouco aparece; a antiga e a não concluída não", func(t *testing.T) {
		m, _, st, dir := newMgr(t, "cat", nil)
		o := novaOrq(t, m, dir)
		agoraHistorico(t, st, o.ID, 600) // encerrada há ~47 h: fora da janela
		got, _ := m.cartaoAgora(ctx, o.ID, time.Now())
		if len(got.Filhas) != 0 {
			t.Fatalf("filha antiga apareceu: %+v", got.Filhas)
		}
		got, _ = m.cartaoAgora(ctx, o.ID, time.Now().Add(-47*time.Hour+time.Hour))
		if len(got.Filhas) != 1 || !got.Filhas[0].Concluida || !got.Filhas[0].Encerrada || got.Filhas[0].Estimativa != nil {
			t.Fatalf("filha concluída recente: %+v", got.Filhas)
		}
	})
}

func mustFilha(t *testing.T, m *Manager, orq string) string {
	t.Helper()
	all, err := m.st.ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range all {
		if x.ParentID != nil && *x.ParentID == orq && x.EndedAt == nil {
			return x.ID
		}
	}
	t.Fatal("sem filha viva")
	return ""
}
