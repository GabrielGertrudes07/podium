package ciclo

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// pronto deixa o PR n do plano pronto para lote: relato, gh aberto, revisão completa (o plano já foi concluído por rodadaCom).
func (e *env) pronto(ses map[int]string, prs map[string]*api.GitPR, plano, pr int) {
	e.t.Helper()
	e.reportaPR(ses[plano], "#"+itoa(pr))
	prs[ses[plano]] = prAberto(pr)
	e.revisado(pr)
}

func itoa(n int) string { return strconv.Itoa(n) }

func (e *env) lotes() []store.Lote {
	e.t.Helper()
	ls, err := e.st.ListarLotes(context.Background(), e.efId())
	if err != nil {
		e.t.Fatal(err)
	}
	return ls
}

func nsLote(l store.Lote) []int {
	var out []int
	for _, p := range prsDoLote(l) {
		out = append(out, p.N)
	}
	return out
}

func igual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (e *env) integradoraViva() string {
	for _, s := range e.svcEsforco(e.efId()).Sessions {
		if s.Papel == api.PapelRevisar && !s.Ended {
			return s.SessionID
		}
	}
	return ""
}

// 3 PRs prontos em horários diferentes → 2 lotes: o 1º com o que estava pronto, o 2º com os que ficaram prontos durante o 1º.
func TestLoteDinamicoTresPRsEmHorariosDiferentesFazemDoisLotes(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2), plano(2, "baixo", 2), plano(3, "baixo", 2))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1, 2, 3)
	e.pronto(ses, prs, 1, 11)
	e.svc.AoReportar(context.Background(), ses[1], true, "#11")
	e.svc.Esperar()
	ls := e.lotes()
	if len(ls) != 1 || ls[0].N != 1 || !igual(nsLote(ls[0]), []int{11}) || ls[0].SessaoID == "" {
		t.Fatalf("lote 1 devia abrir só com #11: %+v", ls)
	}
	// os outros dois ficam prontos com o lote 1 vivo: esperam
	e.pronto(ses, prs, 3, 13)
	e.svc.AoReportar(context.Background(), ses[3], true, "#13")
	e.pronto(ses, prs, 2, 12)
	e.svc.AoReportar(context.Background(), ses[2], true, "#12")
	e.svc.Esperar()
	if len(e.lotes()) != 1 {
		t.Fatalf("PR pronto durante o lote espera o próximo: %+v", e.lotes())
	}
	// o lote 1 termina (PR #11 mergeado no gh): o próximo abre sozinho com os dois, na ordem do plano
	prs[ses[1]] = &api.GitPR{Number: 11, State: api.PRMergeado, URL: prAberto(11).URL}
	viva := e.integradoraViva()
	e.encerra(viva)
	e.svc.AoEncerrar(context.Background(), viva)
	e.svc.Esperar()
	ls = e.lotes()
	if len(ls) != 2 || ls[1].Resultado != "mergeado" || ls[0].N != 2 || !igual(nsLote(ls[0]), []int{12, 13}) {
		t.Fatalf("lote 2 devia ter #12 e #13 e o 1 fechar mergeado: %+v", ls)
	}
	x, err := e.st.EffortSessionOf(context.Background(), ls[0].SessaoID)
	if err != nil || x.EffortID != ef.ID {
		t.Fatalf("a integradora do lote 2 não está vinculada ao esforço: %v", err)
	}
}

func TestLotePRSeguradoERevisaoParcialFicamFora(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2), plano(2, "baixo", 2), plano(3, "baixo", 2))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1, 2, 3)
	e.pronto(ses, prs, 1, 11)
	e.pronto(ses, prs, 2, 12)
	e.pronto(ses, prs, 3, 13)
	if err := e.st.GravarRevisaoPR(context.Background(), 13, store.RevisaoPR{SHA: "sha13", Completa: false, Lidos: 1, Total: 3}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SegurarPR(context.Background(), ef.ID, 12, true); err != nil {
		t.Fatal(err)
	}
	e.svc.avaliarIntegradoraAuto(context.Background(), ef.ID, false)
	ls := e.lotes()
	if len(ls) != 1 || !igual(nsLote(ls[0]), []int{11}) {
		t.Fatalf("segurado (#12) e revisão parcial (#13) ficam fora: %+v", ls)
	}
}

func TestLoteSoltarPRSeguradoDisparaOProximoLote(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1)
	e.pronto(ses, prs, 1, 11)
	_ = e.svc.SegurarPR(context.Background(), ef.ID, 11, true)
	e.svc.avaliarIntegradoraAuto(context.Background(), ef.ID, false)
	if len(e.lotes()) != 0 {
		t.Fatal("PR segurado não abre lote")
	}
	_ = e.svc.SegurarPR(context.Background(), ef.ID, 11, false)
	e.svc.Esperar()
	if ls := e.lotes(); len(ls) != 1 || !igual(nsLote(ls[0]), []int{11}) {
		t.Fatalf("soltar devia abrir o lote: %+v", ls)
	}
}

func TestLotePRComDependenciaForaDoLoteEspera(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2), plano(2, "baixo", 2, 1))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1, 2)
	e.pronto(ses, prs, 2, 12) // o plano 1 (do qual o 2 depende) ainda não tem PR
	e.svc.avaliarIntegradoraAuto(context.Background(), ef.ID, false)
	if len(e.lotes()) != 0 {
		t.Fatalf("o PR do plano 2 espera o do 1: %+v", e.lotes())
	}
	e.pronto(ses, prs, 1, 11)
	e.svc.avaliarIntegradoraAuto(context.Background(), ef.ID, false)
	if ls := e.lotes(); len(ls) != 1 || !igual(nsLote(ls[0]), []int{11, 12}) {
		t.Fatalf("com o 1 pronto os dois entram, na ordem das dependências: %+v", ls)
	}
}

func TestLoteChamadasSimultaneasNaoAbremDuasIntegradoras(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2), plano(2, "baixo", 2))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1, 2)
	e.pronto(ses, prs, 1, 11)
	e.pronto(ses, prs, 2, 12)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.svc.avaliarIntegradoraAuto(context.Background(), ef.ID, false)
		}()
	}
	wg.Wait()
	vivas := 0
	for _, s := range e.svcEsforco(ef.ID).Sessions {
		if s.Papel == api.PapelRevisar {
			vivas++
		}
	}
	if ls := e.lotes(); vivas != 1 || len(ls) != 1 || ls[0].N != 1 {
		t.Fatalf("queria 1 integradora e 1 lote, veio %d / %+v", vivas, ls)
	}
}

// montaLoteComPreflight abre o lote 1 (preferência sempre da integradora) e devolve a sessão dela e o que o fake do daemon escreveu nela.
func (e *env) loteAbertoComPreflight(planos []api.EffortPlan, pf PreflightLote, pref map[string]string) (efID, sess string, af *autoFake, enviados *[]string) {
	e.t.Helper()
	ef := e.executando(planos...)
	af, prs := e.ligaAuto(pref, 8)
	var ns []int
	for _, p := range planos {
		ns = append(ns, p.N)
	}
	ses := e.rodadaCom(ef.ID, ns...)
	for _, n := range ns {
		e.pronto(ses, prs, n, 10+n)
	}
	e.svc.avaliarIntegradoraAuto(context.Background(), ef.ID, false)
	sess = e.integradoraViva()
	if sess == "" {
		e.t.Fatal("o lote não abriu")
	}
	env := []string{}
	enviados = &env
	e.svc.opt.Preflight = func(context.Context, string) (PreflightLote, error) { return pf, nil }
	e.svc.opt.Enviar = func(_ context.Context, id, txt string) error {
		if id != sess {
			e.t.Errorf("mensagem para a sessão errada: %s", id)
		}
		*enviados = append(*enviados, txt)
		return nil
	}
	return ef.ID, sess, af, enviados
}

func TestLotePreflightParcialOuShaDiferenteNaoPerguntaMerge(t *testing.T) {
	for nome, pf := range map[string]PreflightLote{
		"parcial":       {Resultado: "parcial", SHA: "abc", Head: "abc"},
		"falhou":        {Resultado: "falhou", SHA: "abc", Head: "abc"},
		"sha diferente": {Resultado: "completo", SHA: "abc", Head: "def"},
	} {
		t.Run(nome, func(t *testing.T) {
			e := novoEnv(t)
			_, sess, af, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre, api.AutoMergearLote: api.AutoSempre})
			e.svc.avaliarMergeLote(context.Background(), sess)
			if len(*env) != 0 || len(af.perguntas) != 0 {
				t.Fatalf("%s: não pergunta nem libera (enviados %v, perguntas %v)", nome, *env, af.perguntas)
			}
		})
	}
}

func TestLotePreflightCompletoPerguntaOuLiberaSegundoAPreferencia(t *testing.T) {
	pf := PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc", Duracao: "9m0s"}
	// perguntar (padrão): pergunta avulsa ao dono e não manda nada
	e := novoEnv(t)
	_, sess, af, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2), plano(2, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre})
	e.svc.avaliarMergeLote(context.Background(), sess)
	if len(*env) != 0 || len(af.perguntas) != 1 || !strings.HasPrefix(af.perguntas[0], "unica:"+api.AutoMergearLote+":") {
		t.Fatalf("perguntar: devia haver 1 pergunta avulsa e nenhuma mensagem (%v / %v)", af.perguntas, *env)
	}
	// aprovado: o daemon manda a integradora mergear na ordem; aprovar duas vezes não manda duas
	alvo := e.efId() + ":1:abc"
	if err := e.svc.MergearAprovado(context.Background(), alvo); err != nil {
		t.Fatal(err)
	}
	_ = e.svc.MergearAprovado(context.Background(), alvo)
	if len(*env) != 1 || !strings.Contains((*env)[0], "Lote 1 liberado") || strings.Index((*env)[0], "#11") > strings.Index((*env)[0], "#12") {
		t.Fatalf("mensagem de liberação: %v", *env)
	}
	if ls := e.lotes(); ls[0].SHAFinal != "abc" || ls[0].MergePedidoEm == "" {
		t.Fatalf("o lote devia guardar o sha final e o pedido: %+v", ls[0])
	}
	// sempre, sem plano de risco: segue sem perguntar
	e2 := novoEnv(t)
	_, sess2, af2, env2 := e2.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre, api.AutoMergearLote: api.AutoSempre})
	e2.svc.avaliarMergeLote(context.Background(), sess2)
	if len(*env2) != 1 || len(af2.perguntas) != 0 {
		t.Fatalf("sempre: libera direto (%v / %v)", af2.perguntas, *env2)
	}
}

func TestLoteComRiscoAltoPerguntaMesmoComSempre(t *testing.T) {
	pf := PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc"}
	e := novoEnv(t)
	_, sess, af, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2), plano(2, "alto", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre, api.AutoMergearLote: api.AutoSempre})
	e.svc.avaliarMergeLote(context.Background(), sess)
	if len(*env) != 0 || len(af.perguntas) != 1 {
		t.Fatalf("risco alto pergunta sempre (%v / %v)", af.perguntas, *env)
	}
}

func TestLoteFuncionalidadeCredencialEReinicioPerguntamSempre(t *testing.T) {
	for _, k := range []string{"funcionalidade", "credencial", "reinício"} {
		p := plano(1, "baixo", 2)
		p.Objective = "Tipo: " + k + " nova"
		exige, _ := loteExigeDono(api.Effort{Proposal: &api.EffortProposal{Plans: []api.EffortPlan{p}}}, []prLoteJSON{{N: 11, Plano: 1}})
		if !exige {
			t.Errorf("%q devia exigir o dono", k)
		}
	}
	p := plano(1, "baixo", 2)
	if exige, _ := loteExigeDono(api.Effort{Proposal: &api.EffortProposal{Plans: []api.EffortPlan{p}}}, []prLoteJSON{{N: 11, Plano: 1}}); exige {
		t.Error("plano baixo e comum não exige o dono")
	}
}

// fechaLotes grava lotes já fechados com os resultados dados (do mais antigo ao mais novo).
func (e *env) fechaLotes(resultados ...string) {
	e.t.Helper()
	for _, r := range resultados {
		n, err := e.st.AbrirLote(context.Background(), e.efId(), "[]", store.Now())
		if err != nil {
			e.t.Fatal(err)
		}
		if err := e.st.FecharLote(context.Background(), e.efId(), n, r, store.Now()); err != nil {
			e.t.Fatal(err)
		}
	}
}

func TestLoteTresLimposSeguidosViramSempreEUmaFalhaZera(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2))
	af, _ := e.ligaAuto(nil, 8)
	ctx := context.Background()
	ee, _ := e.st.GetEffort(ctx, ef.ID)
	// 2 limpos, 1 falha, 2 limpos: a falha zerou a contagem, não vira
	e.fechaLotes("mergeado", "mergeado", "falhou", "mergeado", "mergeado")
	e.svc.talvezVirarSempre(ctx, ee, ef)
	if af.pref[api.AutoMergearLote] == api.AutoSempre {
		t.Fatal("2 limpos depois de 1 falha não bastam")
	}
	e.fechaLotes("mergeado")
	e.svc.talvezVirarSempre(ctx, ee, ef)
	if af.pref[api.AutoMergearLote] != api.AutoSempre {
		t.Fatal("3 limpos seguidos devem virar sempre")
	}
	if r := af.registrosDe(api.AutoMergearLote); len(r) != 1 || !strings.Contains(r[0], "Preferências") {
		t.Fatalf("o aviso (com como voltar) devia ir ao registro: %v", r)
	}
}

func TestLoteFechaComoMergeadoOuFalhouSegundoOGh(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1)
	e.pronto(ses, prs, 1, 11)
	e.svc.avaliarIntegradoraAuto(context.Background(), ef.ID, false)
	viva := e.integradoraViva()
	e.encerra(viva) // acabou sem mergear o PR
	e.svc.avaliarIntegradoraAuto(context.Background(), ef.ID, false)
	ls := e.lotes()
	if ls[len(ls)-1].Resultado != "falhou" {
		t.Fatalf("integradora encerrada com PR aberto = falhou: %+v", ls)
	}
	// o PR de um lote que falhou não volta sozinho com o mesmo commit: sem lote 2
	if len(ls) != 1 {
		t.Fatalf("não reabre o mesmo PR sem commit novo: %+v", ls)
	}
}

// Plano 73b, achado alta: gh pr merge sem --match-head-commit levava à main um push feito depois do preflight.
func TestLoteMergeExigeMatchHeadCommitDeCadaPR(t *testing.T) {
	pf := PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc"}
	e := novoEnv(t)
	_, sess, _, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2), plano(2, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre, api.AutoMergearLote: api.AutoSempre})
	e.svc.avaliarMergeLote(context.Background(), sess)
	if len(*env) != 1 || !strings.Contains((*env)[0], "--match-head-commit sha11") || !strings.Contains((*env)[0], "--match-head-commit sha12") {
		t.Fatalf("a mensagem de liberação devia mandar --match-head-commit com o sha de cada PR: %v", *env)
	}
	ef, _ := e.svc.montar(context.Background(), mustEffort(t, e))
	prs, _, err := e.svc.prsDaRodada(context.Background(), ef)
	if err != nil {
		t.Fatal(err)
	}
	var txt string
	for _, it := range planoIntegradora(ef, prs, 1).Itens {
		txt += it + "\n"
	}
	if !strings.Contains(txt, "--match-head-commit") {
		t.Fatalf("o plano da integradora devia citar --match-head-commit: %s", txt)
	}
}

func mustEffort(t *testing.T, e *env) store.Effort {
	t.Helper()
	x, err := e.st.GetEffort(context.Background(), e.efId())
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// Plano 73b, achado alta: cartão aprovado depois de o preflight vencer (commit novo) ou falhar não pode liberar o merge.
func TestLoteMergearAprovadoReleOPreflight(t *testing.T) {
	for nome, pf2 := range map[string]PreflightLote{
		"commit depois do preflight": {Resultado: "completo", SHA: "abc", Head: "def"},
		"falhou":                     {Resultado: "falhou", SHA: "abc", Head: "abc"},
		"parcial":                    {Resultado: "parcial", SHA: "abc", Head: "abc"},
		"sha de outro commit":        {Resultado: "completo", SHA: "zzz", Head: "zzz"},
	} {
		t.Run(nome, func(t *testing.T) {
			e := novoEnv(t)
			_, sess, _, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc"}, map[string]string{api.AutoIntegradora: api.AutoSempre})
			e.svc.avaliarMergeLote(context.Background(), sess) // pergunta; grava o sha abc
			e.svc.opt.Preflight = func(context.Context, string) (PreflightLote, error) { return pf2, nil }
			if err := e.svc.MergearAprovado(context.Background(), e.efId()+":1:abc"); err == nil {
				t.Fatal("aprovar com preflight vencido devia falhar")
			}
			if len(*env) != 0 || e.lotes()[0].MergePedidoEm != "" {
				t.Fatalf("não podia liberar: %v / %+v", *env, e.lotes()[0])
			}
		})
	}
}

// Plano 73b, achado média: sempre não pode liberar PR segurado nem com revisão que piorou depois de o lote abrir.
func TestLoteSempreRefazSeguradoERevisaoAntesDeLiberar(t *testing.T) {
	pf := PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc"}
	for nome, mexe := range map[string]func(e *env){
		"segurado": func(e *env) { _ = e.svc.SegurarPR(context.Background(), e.efId(), 11, true) },
		"grave": func(e *env) {
			_ = e.st.GravarRevisaoPR(context.Background(), 11, store.RevisaoPR{SHA: "sha11", Completa: true, Lidos: 3, Total: 3, Graves: 1})
		},
	} {
		t.Run(nome, func(t *testing.T) {
			e := novoEnv(t)
			_, sess, af, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre, api.AutoMergearLote: api.AutoSempre})
			mexe(e)
			e.svc.avaliarMergeLote(context.Background(), sess)
			if len(*env) != 0 || len(af.perguntas) != 1 {
				t.Fatalf("%s: devia perguntar ao dono em vez de liberar (enviados %v, perguntas %v)", nome, *env, af.perguntas)
			}
		})
	}
}

// Plano 73b, achado média: se Enviar falha, o pedido não pode ficar gravado (o lote travaria sem nunca repetir).
func TestLoteFalhaAoAvisarIntegradoraPermiteRepetir(t *testing.T) {
	pf := PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc"}
	e := novoEnv(t)
	_, sess, _, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre, api.AutoMergearLote: api.AutoSempre})
	e.svc.opt.Enviar = func(context.Context, string, string) error { return context.DeadlineExceeded }
	e.svc.avaliarMergeLote(context.Background(), sess)
	if e.lotes()[0].MergePedidoEm != "" {
		t.Fatalf("o envio falhou: o pedido não devia ficar gravado: %+v", e.lotes()[0])
	}
	e.svc.opt.Enviar = func(_ context.Context, _, txt string) error { *env = append(*env, txt); return nil }
	e.svc.avaliarMergeLote(context.Background(), sess)
	if len(*env) != 1 {
		t.Fatalf("a repetição devia enviar a liberação uma vez: %v", *env)
	}
}

// Plano 73b, achado média: Integrar com lote aberto de integradora já encerrada deixava o lote N órfão.
func TestIntegrarFechaLoteEncerradoAntesDeAbrirOProximo(t *testing.T) {
	e := novoEnv(t)
	_, sess, _, _ := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, PreflightLote{}, map[string]string{api.AutoIntegradora: api.AutoSempre})
	e.encerra(sess)
	if _, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{}); err != nil {
		t.Fatal(err)
	}
	ls := e.lotes() // do mais novo ao mais antigo
	if len(ls) != 2 || ls[1].Resultado != "falhou" || ls[0].FechadoEm != "" {
		t.Fatalf("o lote 1 devia fechar como falhou e o 2 abrir: %+v", ls)
	}
}

// Plano 73c, achado média: PR do lote sem sha não pode sair como "#N" puro (sem --match-head-commit): recusa a liberação.
func TestLoteLiberarMergeRecusaPRSemSHA(t *testing.T) {
	pf := PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc"}
	limpaSHA := func(e *env) {
		if _, err := e.st.DB().Exec(`UPDATE integracao_lote SET prs=REPLACE(prs, '"sha":"sha11"', '"sha":""')`); err != nil {
			t.Fatal(err)
		}
		if ls := e.lotes(); strings.Contains(ls[0].PRs, "sha11") {
			t.Fatalf("o teste não limpou o sha: %s", ls[0].PRs)
		}
	}
	t.Run("aprovado pelo dono", func(t *testing.T) {
		e := novoEnv(t)
		_, sess, _, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre})
		e.svc.avaliarMergeLote(context.Background(), sess)
		limpaSHA(e)
		if err := e.svc.MergearAprovado(context.Background(), e.efId()+":1:abc"); err == nil {
			t.Fatal("PR sem sha: aprovar devia devolver erro")
		}
		if len(*env) != 0 || e.lotes()[0].MergePedidoEm != "" {
			t.Fatalf("não podia liberar: %v / %+v", *env, e.lotes()[0])
		}
	})
	t.Run("preferência sempre", func(t *testing.T) {
		e := novoEnv(t)
		_, sess, _, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre, api.AutoMergearLote: api.AutoSempre})
		limpaSHA(e)
		e.svc.avaliarMergeLote(context.Background(), sess)
		if len(*env) != 0 || e.lotes()[0].MergePedidoEm != "" {
			t.Fatalf("não podia liberar: %v / %+v", *env, e.lotes()[0])
		}
	})
}

// Plano 73c, achado baixa: falha ao avisar a integradora na aprovação do dono volta como erro (o cartão não fica resolvido).
func TestLoteMergearAprovadoDevolveErroSeEnvioFalha(t *testing.T) {
	pf := PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc"}
	e := novoEnv(t)
	_, sess, _, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre})
	e.svc.avaliarMergeLote(context.Background(), sess)
	e.svc.opt.Enviar = func(context.Context, string, string) error { return context.DeadlineExceeded }
	if err := e.svc.MergearAprovado(context.Background(), e.efId()+":1:abc"); err == nil {
		t.Fatal("envio falhou: a aprovação devia devolver erro")
	}
	if e.lotes()[0].MergePedidoEm != "" {
		t.Fatalf("o pedido devia ser desfeito: %+v", e.lotes()[0])
	}
	e.svc.opt.Enviar = func(_ context.Context, _, txt string) error { *env = append(*env, txt); return nil }
	if err := e.svc.MergearAprovado(context.Background(), e.efId()+":1:abc"); err != nil || len(*env) != 1 {
		t.Fatalf("a nova aprovação devia enviar: err=%v env=%v", err, *env)
	}
}

// rotaciona simula a rotação: a sucessora nasce com renewed_from, a antiga encerra com o motivo da rotação (como session.Rotacionar).
func (e *env) rotaciona(antiga string) string {
	e.t.Helper()
	x, err := e.st.GetSession(context.Background(), antiga)
	if err != nil {
		e.t.Fatal(err)
	}
	nova := api.NewUUIDv7()
	now := store.Now()
	y := store.Session{ID: nova, Title: "s", Area: "pessoal", Agent: "claude", Model: "sonnet", Effort: "high", Account: "a", Folder: e.pasta,
		Status: api.StatusParada, ParentID: x.ParentID, RenewedFrom: &antiga, CreatedAt: now, UpdatedAt: now}
	if _, _, err := e.st.InsertSession(context.Background(), y, "", ""); err != nil {
		e.t.Fatal(err)
	}
	return nova
}

// Plano 73d, achado média-alta: lote aberto pela integradora A; A rotaciona para A'; o lote segue aberto e vinculado a A'; A' reporta
// concluída e o cartão de merge chega; o merge manda a mensagem à A'.
func TestLoteIntegradoraRotacionadaMantemOLoteEOCartaoChega(t *testing.T) {
	pf := PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc"}
	e := novoEnv(t)
	_, a, af, _ := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre})
	ap := e.rotaciona(a)
	e.encerra(a) // a antiga sai depois de a nova estar de pé; o vínculo NÃO foi passado (cai na cadeia de sucessão)
	var enviados []string
	e.svc.opt.Enviar = func(_ context.Context, id, txt string) error {
		if id != ap {
			t.Errorf("mensagem para %s, devia ser a sucessora %s", id, ap)
		}
		enviados = append(enviados, txt)
		return nil
	}
	ef0 := mustEffort(t, e)
	efa, _ := e.svc.montar(context.Background(), ef0)
	if !e.svc.fecharLoteEncerrado(context.Background(), ef0, efa) {
		t.Fatal("com sucessora viva o lote segue vivo")
	}
	ls := e.lotes()
	if len(ls) != 1 || ls[0].FechadoEm != "" || ls[0].SessaoID != ap {
		t.Fatalf("o lote devia seguir aberto e vinculado à sucessora %s: %+v", ap, ls)
	}
	e.svc.avaliarMergeLote(context.Background(), ap)
	if len(af.perguntas) != 1 {
		t.Fatalf("o cartão de merge devia chegar pela sucessora: %v", af.perguntas)
	}
	if err := e.svc.MergearAprovado(context.Background(), e.efId()+":1:abc"); err != nil {
		t.Fatal(err)
	}
	if len(enviados) != 1 {
		t.Fatalf("a liberação devia ir à sucessora: %v", enviados)
	}
}

// Encerramento de verdade (sem sucessora) segue fechando como falhou.
func TestLoteIntegradoraEncerradaSemSucessoraFechaComoFalhou(t *testing.T) {
	e := novoEnv(t)
	_, a, _, _ := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, PreflightLote{}, map[string]string{api.AutoIntegradora: api.AutoSempre})
	e.encerra(a)
	if _, err := e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{}); err != nil {
		t.Fatal(err)
	}
	if ls := e.lotes(); ls[len(ls)-1].Resultado != "falhou" {
		t.Fatalf("sem sucessora devia fechar como falhou: %+v", ls)
	}
}

// Plano 73f, médio 1: falha passageira ao abrir a integradora não pode queimar o PR (o lote "cancelado" não conta como falhou).
func TestLoteFalhaAoAbrirIntegradoraNaoQueimaOPR(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2))
	_, prs := e.ligaAuto(map[string]string{api.AutoIntegradora: api.AutoSempre}, 8)
	ses := e.rodadaCom(ef.ID, 1)
	e.pronto(ses, prs, 1, 11)
	abrir := e.svc.opt.Abrir
	e.svc.opt.Abrir = func(context.Context, api.CreateSessionRequest, string, string) (api.Session, bool, error) {
		return api.Session{}, false, context.DeadlineExceeded
	}
	_, _ = e.svc.Integrar(context.Background(), e.mae, "demo", ForcaIntegrar{})
	if ls := e.lotes(); len(ls) != 1 || ls[0].Resultado != "cancelado" {
		t.Fatalf("o lote devia fechar como cancelado: %+v", ls)
	}
	e.svc.opt.Abrir = abrir
	pr, err := e.svc.prsProntos(context.Background(), e.svcEsforco(ef.ID))
	if err != nil || len(pr) != 1 || pr[0].Number != 11 {
		t.Fatalf("o PR #11 devia continuar pronto depois de a abertura falhar: %v / %v", pr, err)
	}
}

// Plano 73f, médio 2: o cartão vale só para o sha que o dono viu; sha novo = alvo novo, e o cartão antigo é recusado.
func TestLoteCartaoAntigoNaoAprovaShaNovo(t *testing.T) {
	e := novoEnv(t)
	pf := PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc"}
	_, sess, af, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre})
	e.svc.avaliarMergeLote(context.Background(), sess)
	cartaoAntigo := e.efId() + ":1:abc"
	pf2 := PreflightLote{Resultado: "completo", SHA: "def", Head: "def"}
	e.svc.opt.Preflight = func(context.Context, string) (PreflightLote, error) { return pf2, nil }
	e.svc.avaliarMergeLote(context.Background(), sess) // novo preflight: novo cartão
	if len(af.perguntas) != 2 {
		t.Fatalf("sha novo devia gerar pergunta nova: %v", af.perguntas)
	}
	if err := e.svc.MergearAprovado(context.Background(), cartaoAntigo); err == nil {
		t.Fatal("o cartão do sha abc não pode aprovar o sha def")
	}
	if len(*env) != 0 || e.lotes()[0].MergePedidoEm != "" {
		t.Fatalf("não podia liberar: %v", *env)
	}
	if err := e.svc.MergearAprovado(context.Background(), e.efId()+":1:def"); err != nil {
		t.Fatal(err)
	}
}

// Plano 73f, médio 3: PR segurado ou achado grave depois do cartão barra a aprovação.
func TestLoteMergearAprovadoRefazPendencias(t *testing.T) {
	pf := PreflightLote{Resultado: "completo", SHA: "abc", Head: "abc"}
	for nome, mexe := range map[string]func(e *env){
		"segurado": func(e *env) { _ = e.svc.SegurarPR(context.Background(), e.efId(), 11, true) },
		"grave": func(e *env) {
			_ = e.st.GravarRevisaoPR(context.Background(), 11, store.RevisaoPR{SHA: "sha11", Completa: true, Lidos: 3, Total: 3, Graves: 1})
		},
	} {
		t.Run(nome, func(t *testing.T) {
			e := novoEnv(t)
			_, sess, _, env := e.loteAbertoComPreflight([]api.EffortPlan{plano(1, "baixo", 2)}, pf, map[string]string{api.AutoIntegradora: api.AutoSempre})
			e.svc.avaliarMergeLote(context.Background(), sess)
			mexe(e)
			if err := e.svc.MergearAprovado(context.Background(), e.efId()+":1:abc"); err == nil {
				t.Fatal("aprovar com pendência nova devia falhar")
			}
			if len(*env) != 0 || e.lotes()[0].MergePedidoEm != "" {
				t.Fatalf("não podia liberar: %v", *env)
			}
		})
	}
}
