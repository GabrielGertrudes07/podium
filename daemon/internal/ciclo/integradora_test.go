package ciclo

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// ---- D/P: a integradora ----

func (e *env) reportaPR(id, pr string) {
	e.t.Helper()
	ev := api.ChildEvent{Kind: store.ChildReport, ChildID: id, Report: &api.ChildReport{Etapa: "PR aberto", PR: pr}}
	b, _ := json.Marshal(ev)
	if _, _, err := e.st.AddChildEvent(context.Background(), e.mae, id, store.ChildReport, "report:"+id+":"+pr, store.Now(), string(b)); err != nil {
		e.t.Fatal(err)
	}
}

// revisado grava a revisão completa e sem grave do PR (plano 58): sem ela a integradora recusa o PR.
func (e *env) revisado(prs ...int) {
	e.t.Helper()
	for _, n := range prs {
		if err := e.st.GravarRevisaoPR(context.Background(), n, store.RevisaoPR{SHA: "sha" + fmt.Sprint(n), Completa: true, Lidos: 3, Total: 3}); err != nil {
			e.t.Fatal(err)
		}
	}
}

func prAberto(n int) *api.GitPR {
	return &api.GitPR{Number: n, State: api.PRAberto, HeadSHA: fmt.Sprintf("sha%d", n), URL: fmt.Sprintf("https://github.com/o/r/pull/%d", n)}
}

// rodadaCom abre as executoras de todos os planos (concluindo as dependências) e devolve plan_n → sessão.
func (e *env) rodadaCom(efID string, ordem ...int) map[int]string {
	e.t.Helper()
	for _, n := range ordem {
		if _, _, err := e.svc.opt.Abrir(context.Background(), api.CreateSessionRequest{ParentID: &e.mae, Papel: api.PapelExecutar, Ciclo: "demo", PlanN: n},
			fmt.Sprintf("t:%d", n), "h"); err != nil {
			e.t.Fatalf("abrir plano %d: %v", n, err)
		}
		e.conclui(e.planosAbertos()[n])
	}
	return e.planosAbertos()
}

func TestIntegradoraPlanoSemPRNaoGera(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2), plano(2, "baixo", 2))
	e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1, 2)
	e.reportaPR(ses[1], "#11") // o 2 não informou PR
	e.svc.opt.PR = func(_ context.Context, id string) (*api.GitPR, error) { return prAberto(11), nil }
	antes := len(e.abertas)
	_, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{})
	if code(err) == "" || !strings.Contains(err.Error(), "plano 2: a executora ainda não informou o PR") {
		t.Fatalf("plano sem PR devia dar conflito dizendo qual: %v", err)
	}
	if len(e.abertas) != antes {
		t.Fatal("abriu a integradora com plano sem PR")
	}
	dir, _ := PastaDoEsforco(e.pasta, "", "demo")
	ents, _ := filepath.Glob(filepath.Join(dir, "*-plano.md"))
	for _, f := range ents {
		if b, _ := os.ReadFile(f); strings.Contains(string(b), "Integrar a rodada") {
			t.Fatalf("gerou o plano da integradora sem a rodada pronta: %s", f)
		}
	}
	// o PR informado mas que o gh não confirma (número diferente) também não conta
	e.reportaPR(ses[2], "#22")
	if _, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{}); code(err) == "" || !strings.Contains(err.Error(), "o gh não confirmou") {
		t.Fatalf("PR não confirmado pelo gh: %v", err)
	}
}

func TestIntegradoraOrdemSegueDependsOnEPRFechadoNaoEntra(t *testing.T) {
	e := novoEnv(t)
	// o 2 depende do 3: a ordem tem de ser 1, 3, 2 (e não 1, 2, 3)
	ef := e.executando(plano(1, "baixo", 2), plano(2, "baixo", 2, 3), plano(3, "baixo", 2))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1, 3, 2)
	for n, pr := range map[int]int{1: 11, 2: 12, 3: 13} {
		e.reportaPR(ses[n], fmt.Sprintf("https://github.com/o/r/pull/%d", pr))
		prs[ses[n]] = prAberto(pr)
	}
	e.revisado(11, 12, 13)
	// PR fechado sem merge não entra: o plano fica sem PR e a rodada não está pronta
	prs[ses[2]] = &api.GitPR{Number: 12, State: api.PRFechado, URL: "https://github.com/o/r/pull/12"}
	if _, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{}); code(err) == "" || !strings.Contains(err.Error(), "plano 2: o PR #12 foi fechado") {
		t.Fatalf("PR fechado: %v", err)
	}
	prs[ses[2]] = prAberto(12)
	out, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{})
	if err != nil || out.SessionID == "" || out.Existia {
		t.Fatalf("integrar: %+v %v", out, err)
	}
	b, err := os.ReadFile(out.Plano)
	if err != nil {
		t.Fatal(err)
	}
	txt := string(b)
	i11, i13, i12 := strings.Index(txt, "PR #11"), strings.Index(txt, "PR #13"), strings.Index(txt, "PR #12")
	if i11 < 0 || !(i11 < i13 && i13 < i12) {
		t.Fatalf("ordem dos merges devia ser #11, #13, #12 (depends_on):\n%s", txt)
	}
	for _, quer := range []string{"scripts/preflight.sh", "scripts/smoke-pos-merge.sh", "integracao/demo", "NÃO faça merge de nenhum PR na main", "Modelo: sonnet"} {
		if !strings.Contains(txt, quer) {
			t.Fatalf("o plano da integradora perdeu %q:\n%s", quer, txt)
		}
	}
	req := e.abertas[len(e.abertas)-1]
	if req.Papel != api.PapelRevisar || req.PlanN != 0 || !strings.Contains(req.Prompt, out.Plano) {
		t.Fatalf("a integradora abre como revisar, sem plan_n: %+v", req)
	}
}

func TestIntegradoraChamarDuasVezesNaoAbreDuas(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1)
	e.reportaPR(ses[1], "#7")
	prs[ses[1]] = prAberto(7)
	e.revisado(7)
	var wg sync.WaitGroup
	res := make([]Integrada, 4)
	for i := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i], _ = e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{})
		}()
	}
	wg.Wait()
	novas, ids := 0, map[string]bool{}
	for _, r := range res {
		if r.SessionID == "" {
			t.Fatalf("chamada sem sessão: %+v", res)
		}
		ids[r.SessionID] = true
		if !r.Existia {
			novas++
		}
	}
	if novas != 1 || len(ids) != 1 {
		t.Fatalf("4 chamadas: %d novas, %d sessões distintas (queria 1 e 1)", novas, len(ids))
	}
	// o gancho automático depois também não abre outra
	e.svc.avaliarIntegradoraAuto(context.Background(), ef.ID, false)
	revisoras := 0
	for _, s := range e.svcEsforco(ef.ID).Sessions {
		if s.Papel == api.PapelRevisar {
			revisoras++
		}
	}
	if revisoras != 1 {
		t.Fatalf("integradoras abertas = %d", revisoras)
	}
}

func TestIntegradoraOUltimoPRReportadoDisparaPeloMotor(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2), plano(2, "baixo", 2))
	af, prs := e.ligaAuto(nil, 8) // 1ª vez: pergunta
	e.revisado(1, 2)
	ses := e.rodadaCom(ef.ID, 1, 2)
	e.reportaPR(ses[1], "#1")
	prs[ses[1]] = prAberto(1)
	e.svc.AoReportar(context.Background(), ses[1], false, "#1")
	e.svc.Esperar()
	// plano 73: lote dinâmico, 1 PR pronto já basta (o 2 ainda não informou PR): 1ª vez pergunta ao dono e não abre
	if len(af.perguntas) != 1 || len(e.abertas) != 2 {
		t.Fatalf("com o PR do 1 pronto a 1ª vez pergunta (perguntas %v, abertas %d)", af.perguntas, len(e.abertas))
	}
	e.reportaPR(ses[2], "#2")
	prs[ses[2]] = prAberto(2)
	e.svc.AoReportar(context.Background(), ses[2], false, "#2")
	e.svc.Esperar()
	if len(af.perguntas) < 1 || !strings.HasPrefix(af.perguntas[0], api.AutoIntegradora) || len(e.abertas) != 2 {
		t.Fatalf("1ª vez pergunta ao dono e não abre: %v / abertas %d", af.perguntas, len(e.abertas))
	}
	af.pref[api.AutoIntegradora] = api.AutoSempre
	e.svc.AoReportar(context.Background(), ses[2], false, "#2")
	e.svc.Esperar()
	if len(e.abertas) != 3 || e.abertas[2].Papel != api.PapelRevisar {
		t.Fatalf("com sempre, o último PR abre a integradora: abertas %d", len(e.abertas))
	}
	if r := af.registrosDe(api.AutoIntegradora); len(r) != 1 || !strings.Contains(r[0], "#1") || !strings.Contains(r[0], "#2") {
		t.Fatalf("registro: %v", r)
	}
	// repetir o evento não abre outra
	e.svc.AoReportar(context.Background(), ses[2], false, "#2")
	e.svc.Esperar()
	if len(e.abertas) != 3 {
		t.Fatalf("abriu duas integradoras: %d", len(e.abertas))
	}
}

func TestOrdemTopologicaEPRConfere(t *testing.T) {
	pls := []api.EffortPlan{{N: 1}, {N: 2, DependsOn: []int{4}}, {N: 3, DependsOn: []int{2}}, {N: 4}}
	var got []int
	for _, p := range ordemTopologica(pls) {
		got = append(got, p.N)
	}
	if !eq(got, []int{1, 4, 2, 3}) {
		t.Fatalf("ordem = %v", got)
	}
	pr := &api.GitPR{Number: 114, URL: "https://github.com/o/r/pull/114"}
	for _, ok := range []string{"#114", "114", "PR 114 aberto", "https://github.com/o/r/pull/114", "PR #114"} {
		if !prConfere(ok, pr) {
			t.Errorf("%q devia conferir com o PR 114", ok)
		}
	}
	for _, no := range []string{"", "#115", "commit 114abc", "https://github.com/o/r/pull/1144"} {
		if prConfere(no, pr) {
			t.Errorf("%q não devia conferir", no)
		}
	}
	_ = time.Second
}

// ---- Plano 58: a integradora exige revisão completa ----

func TestIntegradoraRecusaPRSemRevisaoCompletaEForcarRegistra(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2), plano(2, "baixo", 2), plano(3, "baixo", 2), plano(4, "baixo", 2))
	af, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1, 2, 3, 4)
	for n := 1; n <= 4; n++ {
		e.reportaPR(ses[n], fmt.Sprintf("#%d", 20+n))
		prs[ses[n]] = prAberto(20 + n)
	}
	prs[ses[4]].HeadSHA = "novo99999999"
	// #21 sem revisão nenhuma; #22 parcial (leu 15 de 40); #23 completa mas com grave aberto; #24 completa de um commit antigo.
	// #22 e #23 revisam o commit atual do PR (prAberto usa sha<N>); com outro SHA a recusa por commit antigo vem antes da checada de cobertura/grave.
	_ = e.st.GravarRevisaoPR(context.Background(), 22, store.RevisaoPR{SHA: "sha22", Completa: false, Lidos: 15, Total: 40})
	_ = e.st.GravarRevisaoPR(context.Background(), 23, store.RevisaoPR{SHA: "sha23", Completa: true, Graves: 1, Lidos: 3, Total: 3})
	_ = e.st.GravarRevisaoPR(context.Background(), 24, store.RevisaoPR{SHA: "velho1111111", Completa: true, Lidos: 3, Total: 3})
	antes := len(e.abertas)
	_, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{})
	if code(err) == "" {
		t.Fatalf("devia recusar (conflito): %v", err)
	}
	for _, quer := range []string{"PR #21 sem revisão completa (nenhuma revisão terminou)", "PR #22 sem revisão completa (leu 15 de 40", "PR #23 com 1 achado(s) grave(s) aberto(s)", "PR #24 sem revisão completa do commit atual"} {
		if !strings.Contains(err.Error(), quer) {
			t.Errorf("a recusa devia dizer %q: %v", quer, err)
		}
	}
	if len(e.abertas) != antes {
		t.Fatal("abriu a integradora com PR sem revisão completa")
	}
	// o gancho automático também não abre
	e.svc.avaliarIntegradoraAuto(context.Background(), ef.ID, false)
	if len(e.abertas) != antes {
		t.Fatal("o gancho automático abriu a integradora com PR sem revisão completa")
	}
	// forcar=true aceita e grava o motivo no COORDENACAO/evento (Registrar)
	out, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{Forcar: true, Motivo: "dono aceitou o risco"})
	if err != nil || out.SessionID == "" {
		t.Fatalf("forcar: %+v %v", out, err)
	}
	r := af.registrosDe(api.AutoIntegradora)
	if len(r) != 1 || !strings.Contains(r[0], "forcar=true") || !strings.Contains(r[0], "PR #21") || !strings.Contains(r[0], "dono aceitou o risco") {
		t.Fatalf("registro do forçar: %v", r)
	}
	// repetir forçado não abre outra nem registra de novo
	out2, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{Forcar: true})
	if err != nil || !out2.Existia || len(af.registrosDe(api.AutoIntegradora)) != 1 {
		t.Fatalf("repetição: %+v %v %v", out2, err, af.registrosDe(api.AutoIntegradora))
	}
}

func TestIntegradoraPRMergeadoNaoPrecisaDeRevisao(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2), plano(2, "baixo", 2))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1, 2)
	e.reportaPR(ses[1], "#31")
	e.reportaPR(ses[2], "#32")
	prs[ses[1]] = &api.GitPR{Number: 31, State: api.PRMergeado, URL: "https://github.com/o/r/pull/31"}
	prs[ses[2]] = prAberto(32)
	e.revisado(32)
	if _, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{}); err != nil {
		t.Fatalf("PR já mergeado não pede revisão: %v", err)
	}
}

func TestIntegradoraPlanoExigePreflightCompletoComShaDoMerge(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1)
	e.reportaPR(ses[1], "#5")
	prs[ses[1]] = prAberto(5)
	e.revisado(5)
	out, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out.Plano)
	for _, quer := range []string{".podium/preflight.json", "`resultado` é `completo`", "`sha` é IGUAL ao `git rev-parse HEAD`", "não abra o PR nem peça o merge sem essa prova"} {
		if !strings.Contains(string(b), quer) {
			t.Errorf("o plano da integradora perdeu %q:\n%s", quer, b)
		}
	}
}
