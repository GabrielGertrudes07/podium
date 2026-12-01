package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 112: revisão automática do diff (gh falso; a sessão de revisão sobe no launcher falso).

func ghRevisao(comentarios *[]string) *ghCI {
	g := &ghCI{}
	g.resp = func(a []string) (string, error) {
		switch a[0] + " " + a[1] {
		case "pr view":
			return `{"state":"OPEN","headRefOid":"abc123def456"}`, nil
		case "pr comment":
			*comentarios = append(*comentarios, a[len(a)-1])
			return "", nil
		}
		return "", errors.New("inesperado")
	}
	return g
}

func optsRev(g *ghCI, a Automacao) func(*Options) {
	return func(o *Options) {
		o.GH = g
		o.Automacao = a
		o.RevisaoPoll = 10 * time.Millisecond
		o.ConcluirGrace = time.Hour
	}
}

func TestRevisaoDisparaUmaVezPorSha(t *testing.T) {
	t.Parallel()
	var com []string
	auto := &autoFalsa{dec: automacao.Executar}
	m, fl, _, dir := newMgr(t, "cat", optsRev(ghRevisao(&com), auto))
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	p := PRReportado{Sessao: f.ID, Mae: o.ID, Titulo: "x", Folder: dir, PR: 42}
	antes := len(fl.specs)
	m.revisarPR(p)
	m.revisarPR(p) // mesmo sha: não revisa de novo
	if n := len(fl.specs) - antes; n != 1 {
		t.Fatalf("abriu %d revisoras para o mesmo sha, quer 1", n)
	}
	s := fl.last().Session
	if s.Model != "sonnet" || !s.Lean || s.ParentID == nil || *s.ParentID != o.ID {
		t.Errorf("revisora fora do combinado: modelo=%q lean=%v", s.Model, s.Lean)
	}
}

func TestRevisaoDesligadaPorAutomacaoNaoDispara(t *testing.T) {
	t.Parallel()
	var com []string
	auto := &autoFalsa{dec: automacao.Nao}
	m, fl, _, dir := newMgr(t, "cat", optsRev(ghRevisao(&com), auto))
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	antes := len(fl.specs)
	m.revisarPR(PRReportado{Sessao: f.ID, Mae: o.ID, Folder: dir, PR: 42})
	if len(fl.specs) != antes {
		t.Fatal("abriu a revisora com a automação desligada")
	}
}

func TestRevisaoTetoEncerraESemPublicar(t *testing.T) {
	t.Parallel()
	hist := []api.ChatEvent{{Kind: "turn_end", TurnEnd: &api.ChatTurnEndEvent{OK: true, CostUSD: 0.92}}}
	custo, fechou, _ := avaliarHistoricoRevisao(hist)
	if !fechou || custo < revTetoSonnet {
		t.Fatalf("custo=%v fechou=%v", custo, fechou)
	}
	// fluxo completo: a revisora do teste (terminal, sem histórico de chat) termina sozinha e a sessão é encerrada
	var com []string
	auto := &autoFalsa{dec: automacao.Executar}
	m, fl, st, dir := newMgr(t, "cat", optsRev(ghRevisao(&com), auto))
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	m.revisarPR(PRReportado{Sessao: f.ID, Mae: o.ID, Folder: dir, PR: 7})
	if len(com) != 0 {
		t.Errorf("publicou comentário sem resposta: %v", com)
	}
	if x, _ := st.GetSession(context.Background(), fl.last().Session.ID); x.EndedAt == nil {
		t.Error("a sessão de revisão não se encerrou")
	}
}

func TestRevisaoAchadoGraveChegaAExecutoraVivaEViraComentario(t *testing.T) {
	t.Parallel()
	var com []string
	auto := &autoFalsa{dec: automacao.Executar}
	m, _, _, dir := newMgr(t, "cat", optsRev(ghRevisao(&com), auto))
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	txt := "```json\n{\"resumo\":\"ok\",\"achados\":[{\"arquivo\":\"a.go\",\"linha\":10,\"gravidade\":\"grave\",\"texto\":\"apaga dado\"},{\"arquivo\":\"b.go\",\"linha\":3,\"gravidade\":\"baixa\",\"texto\":\"nome\"}]}\n```"
	r, ok := lerResultadoRevisao(txt)
	if !ok || len(r.Achados) != 2 {
		t.Fatalf("não li o JSON: %v %+v", ok, r)
	}
	m.publicarRevisao(context.Background(), PRReportado{Sessao: f.ID, Mae: o.ID, Folder: dir, PR: 42}, "abc123def456", r)
	if len(com) != 1 || !strings.Contains(com[0], "a.go:10") || !strings.Contains(com[0], "b.go:3") {
		t.Fatalf("comentário = %q", com)
	}
	if !strings.Contains(saidaDaMae(t, m, f.ID), "apaga dado") {
		t.Error("o achado grave não chegou à executora")
	}
	if auto.nRegistros() != 1 || !strings.Contains(auto.registros[0], "1 grave") {
		t.Errorf("COORDENACAO: %v", auto.registros)
	}
}

func TestRevisaoSoComAchadoBaixoNaoIncomodaAExecutora(t *testing.T) {
	t.Parallel()
	var com []string
	auto := &autoFalsa{dec: automacao.Executar}
	m, _, _, dir := newMgr(t, "cat", optsRev(ghRevisao(&com), auto))
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	m.publicarRevisao(context.Background(), PRReportado{Sessao: f.ID, Mae: o.ID, Folder: dir, PR: 42}, "abc123def456",
		ResultadoRevisao{Resumo: "ok", Achados: []Achado{{Arquivo: "b.go", Linha: 3, Gravidade: "baixa", Texto: "nome"}}})
	if strings.Contains(saidaDaMae(t, m, f.ID), "[Podium]") {
		t.Error("avisou a executora de achado que não é grave")
	}
}

// ---- Plano 58: revisão por risco e com cobertura declarada ----

// ghComDiff é o gh/git falso de um PR com `arquivos` e um diff de `bytes` bytes.
func ghComDiff(com *[]string, arquivos []string, bytes int) *ghCI {
	g := ghRevisao(com)
	base := g.resp
	g.resp = func(a []string) (string, error) {
		switch {
		case a[0] == "fetch":
			return "", nil
		case a[0] == "diff" && a[1] == "--name-only":
			return strings.Join(arquivos, "\n") + "\n", nil
		case a[0] == "diff":
			return strings.Repeat("x", bytes), nil
		}
		return base(a)
	}
	return g
}

func nomes(n int) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, fmt.Sprintf("internal/pacote/arq%02d.go", i))
	}
	return out
}

// revisaDe abre a revisora de um PR e devolve o modelo e o teto com que ela abriu.
func revisaDe(t *testing.T, arquivos []string, bytes int, plano string) (modelo string, teto float64) {
	t.Helper()
	var com []string
	auto := &autoFalsa{dec: automacao.Executar}
	m, fl, st, dir := newMgr(t, "cat", optsRev(ghComDiff(&com, arquivos, bytes), auto))
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	if plano != "" {
		now := store.Now()
		if _, _, err := st.InsertEffort(context.Background(), store.Effort{ID: "ef1", OrchestratorID: o.ID, Slug: "rodada", Title: "R", State: "executando", Version: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := st.LinkEffortSession(context.Background(), store.EffortSession{SessionID: f.ID, EffortID: "ef1", Papel: "executora", PlanN: 1, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		pasta := filepath.Join(dir, ".podium", "esforcos", "rodada")
		if err := os.MkdirAll(pasta, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pasta, "01-plano.md"), []byte(plano), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	antes := len(fl.specs)
	m.revisarPR(PRReportado{Sessao: f.ID, Mae: o.ID, Folder: dir, PR: 58})
	if len(fl.specs)-antes != 1 {
		t.Fatalf("abriu %d revisoras, quer exatamente 1 (nunca Sonnet e Opus no mesmo PR)", len(fl.specs)-antes)
	}
	s := fl.last().Session
	b, err := st.GetBudget(context.Background(), s.ID)
	if err != nil {
		t.Fatalf("revisora sem teto: %v", err)
	}
	return s.Model, b.BudgetUSD
}

func TestRevisaoModeloPorRisco(t *testing.T) {
	t.Parallel()
	planoAlto := "# Plano 58 — x\n\nLote: 1 · Depende de: nada · Modelo: sonnet · Esforço: high · Orçamento: US$ 15 · Risco: Alto · Tipo: funcionalidade\n\n## Contexto\n"
	planoMedio := strings.Replace(planoAlto, "Risco: Alto", "Risco: Médio", 1)
	casos := []struct {
		nome     string
		arquivos []string
		bytes    int
		plano    string
		modelo   string
		teto     float64
	}{
		{"plano Risco Alto", []string{"docs/a.md"}, 2 << 10, planoAlto, "opus", revTetoOpus},
		{"diff de 70 KB", nomes(3), 70 << 10, "", "opus", revTetoOpus},
		{"só docs de 5 KB", []string{"docs/API.md", "docs/STACK.md"}, 5 << 10, "", "sonnet", revTetoSonnet},
		{"plano Risco Médio e diff pequeno", nomes(2), 8 << 10, planoMedio, "sonnet", revTetoSonnet},
		{"migration pequena", []string{"daemon/internal/store/migrations/0042_x.up.sql"}, 1 << 10, "", "opus", revTetoOpus},
		{"guarda", []string{"daemon/internal/pacote/guard_test.go"}, 1 << 10, "", "opus", revTetoOpus},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			modelo, teto := revisaDe(t, c.arquivos, c.bytes, c.plano)
			if modelo != c.modelo || teto != c.teto {
				t.Fatalf("modelo=%q teto=%v, quer %q e %v", modelo, teto, c.modelo, c.teto)
			}
		})
	}
}

func TestCaminhoSensivel(t *testing.T) {
	t.Parallel()
	sim := []string{"daemon/internal/remoto/x.go", "internal/credencial/a.go", "daemon/cmd/podiumd/instancia_lock.go", "daemon/internal/store/migrate.go",
		"daemon/internal/store/migrations/001.sql", "daemon/internal/x/guardrail.go", "daemon/internal/server/auth.go", "app/src/auth/Login.tsx", "daemon/internal/x/oauth_token.go"}
	nao := []string{"docs/API.md", "daemon/internal/session/revisao.go", "docs/AUTHORS.md", "daemon/internal/x/author.go", "app/src/Chat.tsx"}
	for _, c := range sim {
		if !caminhoSensivel(c) {
			t.Errorf("%q devia ser sensível", c)
		}
	}
	for _, c := range nao {
		if caminhoSensivel(c) {
			t.Errorf("%q não devia ser sensível", c)
		}
	}
}

// PR falso de 200 KB (40 arquivos) em que a revisora leu só 15: não conta como revisado e vira achado.
func TestRevisaoParcialDe200KBNaoContaComoRevisada(t *testing.T) {
	t.Parallel()
	var com []string
	auto := &autoFalsa{dec: automacao.Executar}
	arquivos := nomes(40)
	m, _, st, dir := newMgr(t, "cat", optsRev(ghComDiff(&com, arquivos, 200<<10), auto))
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	p := PRReportado{Sessao: f.ID, Mae: o.ID, Folder: dir, PR: 58}
	esc := m.escopoRevisao(context.Background(), p)
	if !esc.Verificavel || len(esc.Arquivos) != 40 || esc.Bytes != 200<<10 || esc.Modelo != "opus" {
		t.Fatalf("escopo = %+v", esc)
	}
	res := ResultadoRevisao{Resumo: "li o começo", ArquivosLidos: arquivos[:15], ArquivosTotal: 40, BytesLidos: 52 << 10, BytesTotal: 200 << 10}
	m.finalizarRevisao(context.Background(), p, "abc123def456", esc, res)
	r, ok := st.RevisaoDoPR(context.Background(), 58)
	if !ok || r.Completa || r.Lidos != 15 || r.Total != 40 || r.SHA != "abc123def456" {
		t.Fatalf("registro = %+v ok=%v (parcial não pode ser completa)", r, ok)
	}
	if len(com) != 1 || !strings.Contains(com[0], "cobertura parcial: 15 de 40 arquivos") {
		t.Fatalf("o comentário devia trazer o achado de cobertura parcial: %q", com)
	}
	if auto.nRegistros() != 1 || !strings.Contains(auto.registros[0], "1 achado") {
		t.Errorf("COORDENACAO: %v", auto.registros)
	}
}

func TestRevisaoCompletaEConferidaContraOGit(t *testing.T) {
	t.Parallel()
	arquivos := nomes(4)
	esc := escopoRevisao{Arquivos: arquivos, Verificavel: true, Bytes: 9000}
	// a revisora declara total errado e caminhos com "./": o daemon confia no git
	r, ok := conferirCobertura(ResultadoRevisao{ArquivosLidos: []string{"./" + arquivos[0], arquivos[1], arquivos[2], arquivos[3]}, ArquivosTotal: 1}, esc)
	if !ok || r.ArquivosTotal != 4 || r.BytesTotal != 9000 || len(r.Achados) != 0 {
		t.Fatalf("completa: ok=%v %+v", ok, r)
	}
	// lista de lidos com o mesmo arquivo repetido não completa o PR
	r, ok = conferirCobertura(ResultadoRevisao{ArquivosLidos: []string{arquivos[0], arquivos[0], arquivos[0], arquivos[0]}}, esc)
	if ok || len(r.Achados) != 1 || !strings.Contains(r.Achados[0].Texto, "cobertura parcial: 1 de 4 arquivos") {
		t.Fatalf("repetido: ok=%v %+v", ok, r.Achados)
	}
	// git sem resposta: não dá para conferir, não conta
	if _, ok := conferirCobertura(ResultadoRevisao{ArquivosLidos: arquivos}, escopoRevisao{}); ok {
		t.Fatal("sem git a cobertura não pode ser completa")
	}
}

func TestRevisaoCompletaGravaRegistroEGravesFicamAbertos(t *testing.T) {
	t.Parallel()
	var com []string
	auto := &autoFalsa{dec: automacao.Executar}
	arquivos := nomes(2)
	m, _, st, dir := newMgr(t, "cat", optsRev(ghComDiff(&com, arquivos, 3000), auto))
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	p := PRReportado{Sessao: f.ID, Mae: o.ID, Folder: dir, PR: 59}
	esc := m.escopoRevisao(context.Background(), p)
	m.finalizarRevisao(context.Background(), p, "sha1sha1sha1", esc, ResultadoRevisao{ArquivosLidos: arquivos,
		Achados: []Achado{{Arquivo: arquivos[0], Linha: 1, Gravidade: "grave", Texto: "apaga dado"}}})
	r, ok := st.RevisaoDoPR(context.Background(), 59)
	if !ok || !r.Completa || r.Graves != 1 || r.Modelo != "sonnet" {
		t.Fatalf("registro = %+v", r)
	}
}

func TestRiscoAltoNoPlano(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	grava := func(nome, txt string) string {
		f := filepath.Join(dir, nome)
		if err := os.WriteFile(f, []byte(txt), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	if !riscoAltoNoPlano(grava("a.md", "# P\n\nLote: 1 · Risco: Alto · Tipo: x\n")) {
		t.Error("linha Risco: Alto não foi vista")
	}
	if !riscoAltoNoPlano(grava("b.md", "# P\n\n## Contexto\nx\n\n## Risco\n\ncrítico: mexe em dinheiro\n")) {
		t.Error("seção Risco crítico (formato do daemon) não foi vista")
	}
	if riscoAltoNoPlano(grava("c.md", "# P\n\nLote: 1 · Risco: Médio · Tipo: x\n\n## Contexto\nO risco: alto de perder dado foi descartado\n")) {
		t.Error("Risco Médio no cabeçalho não pode virar Alto por texto no corpo")
	}
	if riscoAltoNoPlano(filepath.Join(dir, "nao-existe.md")) {
		t.Error("sem plano vale Médio")
	}
}
