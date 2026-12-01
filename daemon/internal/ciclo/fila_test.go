package ciclo

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// autoFake é o motor das automações como o ciclo o vê: perguntar (padrão), sempre, nunca; guarda o que foi registrado.
type autoFake struct {
	mu        sync.Mutex
	pref      map[string]string
	perguntas []string
	registros []string
}

func (a *autoFake) Pref(_ context.Context, tipo string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if v := a.pref[tipo]; v != "" {
		return v, nil
	}
	return api.AutoPerguntar, nil
}

func (a *autoFake) Decidir(ctx context.Context, tipo, sessao, alvo, esforco, porque string) (string, error) {
	v, _ := a.Pref(ctx, tipo)
	switch v {
	case api.AutoSempre:
		return AutoExecutar, nil
	case api.AutoNunca:
		return AutoNao, nil
	}
	a.mu.Lock()
	a.perguntas = append(a.perguntas, tipo+":"+alvo)
	a.mu.Unlock()
	return AutoPerguntar, nil
}

// Plano 73: AutomatizadorLote do fake.
func (a *autoFake) Perguntar(_ context.Context, tipo, sessao, alvo, esforco, porque, preview string) error {
	a.mu.Lock()
	a.perguntas = append(a.perguntas, "unica:"+tipo+":"+alvo)
	a.mu.Unlock()
	return nil
}

func (a *autoFake) DefinirPref(_ context.Context, tipo, valor string) error {
	a.mu.Lock()
	a.pref[tipo] = valor
	a.mu.Unlock()
	return nil
}

func (a *autoFake) Registrar(_ context.Context, sessao, esforco, tipo, porque string) error {
	a.mu.Lock()
	a.registros = append(a.registros, tipo+"|"+porque)
	a.mu.Unlock()
	return nil
}

func (a *autoFake) registrosDe(tipo string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, r := range a.registros {
		if strings.HasPrefix(r, tipo+"|") {
			out = append(out, r)
		}
	}
	return out
}

// ligaAuto liga a fila ao env como o main liga (Manager.Create): Abrir faz Preparar + inserir + Vincular sob uma trava só (o
// lifeMu do Manager), repetir a Idempotency-Key devolve a sessão de antes, e a mãe tem máximo de vivas.
func (e *env) ligaAuto(pref map[string]string, max int) (*autoFake, map[string]*api.GitPR) {
	e.t.Helper()
	if pref == nil {
		pref = map[string]string{}
	}
	af := &autoFake{pref: pref}
	prs := map[string]*api.GitPR{}
	var prMu sync.Mutex
	var life sync.Mutex
	idems := map[string]api.Session{}
	e.svc.opt.Auto = af
	e.svc.opt.MaxVivas = max
	e.svc.opt.Vivas = func(ctx context.Context, mae string) (int, error) {
		all, err := e.st.ListAlive(ctx)
		if err != nil {
			return 0, err
		}
		n := 0
		for _, x := range all {
			if x.ParentID != nil && *x.ParentID == mae {
				n++
			}
		}
		return n, nil
	}
	e.svc.opt.PR = func(_ context.Context, id string) (*api.GitPR, error) {
		prMu.Lock()
		defer prMu.Unlock()
		return prs[id], nil
	}
	e.svc.opt.Abrir = func(ctx context.Context, req api.CreateSessionRequest, idem, _ string) (api.Session, bool, error) {
		life.Lock()
		defer life.Unlock()
		if s, ok := idems[idem]; ok {
			return s, true, nil
		}
		v, err := e.svc.Preparar(ctx, &req)
		if err != nil {
			return api.Session{}, false, err
		}
		if n, _ := e.svc.opt.Vivas(ctx, *req.ParentID); n >= e.svc.maxVivas() {
			return api.Session{}, false, fmt.Errorf("limite de %d executoras vivas atingido", e.svc.maxVivas())
		}
		id := e.sessao(*req.ParentID, false, 0)
		if err := e.svc.Vincular(ctx, id, *v); err != nil {
			return api.Session{}, false, err
		}
		s := api.Session{ID: id, Title: req.Title}
		idems[idem] = s
		e.mu.Lock()
		e.abertas = append(e.abertas, req)
		e.mu.Unlock()
		return s, false, nil
	}
	return af, prs
}

// executando leva "demo" até executando (aprovação + corte sem mudança de escopo).
func (e *env) executando(planos ...api.EffortPlan) api.Effort {
	e.t.Helper()
	e.aprovadoAteCorte(planos...)
	ef, err := e.corte(planos...)
	if err != nil || ef.State != api.EffortExecutando {
		e.t.Fatalf("corte: %v %v", err, ef.State)
	}
	return ef
}

func (e *env) avalia(id string) {
	e.t.Helper()
	e.svc.avaliarFila(context.Background(), id, false)
}

func (e *env) planosAbertos() map[int]string { // plan_n → id da sessão (executoras vinculadas)
	e.t.Helper()
	ef, err := e.svc.DaMae(context.Background(), e.mae, "demo")
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[int]string{}
	for _, s := range ef.Sessions {
		if s.Papel == api.PapelExecutar {
			out[s.PlanN] = s.SessionID
		}
	}
	return out
}

func (e *env) conclui(id string) {
	e.t.Helper()
	if err := e.st.SetConcluded(context.Background(), id, true); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) encerra(id string) {
	e.t.Helper()
	if _, err := e.st.MarkEnded(context.Background(), id, "teste", store.Now()); err != nil {
		e.t.Fatal(err)
	}
}

func ns(m map[int]string) []int {
	var out []int
	for n := 1; n < 10; n++ {
		if _, ok := m[n]; ok {
			out = append(out, n)
		}
	}
	return out
}

func eq(a, b []int) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

func TestFilaAbreSoOQueEstaElegivelEGeraOPlanoEmDisco(t *testing.T) {
	e := novoEnv(t)
	p1, p2, p3 := plano(1, "baixo", 4), plano(2, "baixo", 4, 1), plano(3, "baixo", 4)
	p3.NoParallelWith = []int{1}
	ef := e.executando(p1, p2, p3)
	af, _ := e.ligaAuto(map[string]string{api.AutoAbrirPlanos: api.AutoSempre}, 8)
	e.avalia(ef.ID)
	// 2 depende do 1 (pendente) e 3 não roda em paralelo com o 1: só o 1 abre
	if got := ns(e.planosAbertos()); !eq(got, []int{1}) {
		t.Fatalf("abertos = %v, queria só o plano 1", got)
	}
	req := e.abertas[0]
	if req.Papel != api.PapelExecutar || req.PlanN != 1 || req.Ciclo != "demo" || req.ParentID == nil || *req.ParentID != e.mae {
		t.Fatalf("pedido de abertura: %+v", req)
	}
	if req.Model != "sonnet" || req.BudgetUSD == nil || *req.BudgetUSD != 4 || !req.Lean || req.Skills == nil || *req.Skills {
		t.Fatalf("padrões do papel, enxuta e sem skills como o criar_sessao: %+v", req)
	}
	arq := ""
	for _, w := range strings.Fields(req.Prompt) {
		if w = strings.TrimSuffix(w, "."); strings.HasSuffix(w, "-plano.md") {
			arq = w
		}
	}
	b, err := os.ReadFile(arq)
	if err != nil || !strings.Contains(string(b), "# Plano 01 — Plano A") || !strings.Contains(string(b), "## Pronto quando") {
		t.Fatalf("o plano gerado (%q) não está no formato do criar_plano: %v\n%s", arq, err, b)
	}
	if !strings.Contains(req.Prompt, "Você é executora autônoma do plano em ") {
		t.Fatalf("prompt: %s", req.Prompt)
	}
	if r := af.registrosDe(api.AutoAbrirPlanos); len(r) != 1 || !strings.Contains(r[0], "plano 1") {
		t.Fatalf("registro do porquê: %v", r)
	}
	// concluir o 1 libera o 2 e o 3 (em paralelo, o 1 já não roda)
	e.conclui(e.planosAbertos()[1])
	e.avalia(ef.ID)
	if got := ns(e.planosAbertos()); !eq(got, []int{1, 2, 3}) {
		t.Fatalf("depois de concluir o 1: abertos = %v", got)
	}
	// avaliar de novo não abre nada (nem reabre)
	e.avalia(ef.ID)
	if len(e.abertas) != 3 {
		t.Fatalf("reavaliar abriu a mais: %d", len(e.abertas))
	}
}

func TestFilaParaleloProibidoNosDoisSentidos(t *testing.T) {
	e := novoEnv(t)
	p1, p2 := plano(1, "baixo", 3), plano(2, "baixo", 3)
	p1.NoParallelWith = []int{2} // declarado só no 1; vale também para o 2 abrir com o 1 rodando
	ef := e.executando(p1, p2)
	e.ligaAuto(map[string]string{api.AutoAbrirPlanos: api.AutoSempre}, 8)
	// sentido direto: o 1 abre; o 2 (proibido com o 1) não
	e.avalia(ef.ID)
	if got := ns(e.planosAbertos()); !eq(got, []int{1}) {
		t.Fatalf("abertos = %v, queria só o 1", got)
	}
	// sentido inverso: com o 2 rodando (aberto à mão), o 1 não abre
	e2 := novoEnv(t)
	ef2 := e2.executando(p1, p2)
	e2.ligaAuto(map[string]string{api.AutoAbrirPlanos: api.AutoSempre}, 8)
	if _, _, err := e2.abre(api.PapelExecutar, "demo", 2); err != nil {
		t.Fatal(err)
	}
	e2.avalia(ef2.ID)
	if got := ns(e2.planosAbertos()); !eq(got, []int{2}) {
		t.Fatalf("com o 2 rodando o 1 não podia abrir: %v", got)
	}
}

func TestFilaCriticoNaoAbreSozinhoMasVaAPedido(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "critico", 3), plano(2, "baixo", 3))
	e.ligaAuto(map[string]string{api.AutoAbrirPlanos: api.AutoSempre}, 8)
	e.avalia(ef.ID)
	if got := ns(e.planosAbertos()); !eq(got, []int{2}) {
		t.Fatalf("abertos = %v: o Crítico (1) não abre sozinho, o 2 sim", got)
	}
	// a pedido (criar_sessao da orquestradora, com o dono tendo confirmado ao aprovar) continua valendo
	if _, _, err := e.abre(api.PapelExecutar, "demo", 1); err != nil {
		t.Fatalf("Crítico a pedido: %v", err)
	}
}

func TestFilaRespeitaMaximoDeVivasEOrcamento(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2), plano(2, "baixo", 2), plano(3, "baixo", 2))
	e.ligaAuto(map[string]string{api.AutoAbrirPlanos: api.AutoSempre}, 4) // a planejadora e a cortadora do helper seguem vivas: 2 vagas
	e.avalia(ef.ID)
	if got := ns(e.planosAbertos()); !eq(got, []int{1, 2}) {
		t.Fatalf("máximo de vivas: abertos = %v", got)
	}
	// uma encerra: a vaga abre o 3 (a execução reavalia pelo evento)
	e.encerra(e.planosAbertos()[1])
	e.avalia(ef.ID)
	if got := ns(e.planosAbertos()); !eq(got, []int{1, 2, 3}) {
		t.Fatalf("com vaga: abertos = %v", got)
	}
	// orçamento: o comprometido (planos já abertos) mais o do candidato não passa do aprovado
	e3 := novoEnv(t)
	efa := e3.executando(plano(1, "baixo", 4), plano(2, "baixo", 4))
	cur, _ := e3.st.GetEffort(context.Background(), efa.ID)
	cheio, _ := e3.svc.Get(context.Background(), efa.ID)
	cheio.BudgetUSD = 5 // o aprovado só cobre um dos dois
	got := e3.svc.elegiveis(context.Background(), cur, cheio, nil)
	if len(got) != 1 || got[0].N != 1 {
		t.Fatalf("com orçamento de US$ 5: elegíveis = %v", got)
	}
	cheio.Proposal.Plans[0].State = "rodando" // o 1 já está aberto: US$ 4 comprometidos, o 2 (US$ 4) estoura
	if got := e3.svc.elegiveis(context.Background(), cur, cheio, nil); len(got) != 0 {
		t.Fatalf("orçamento estourado devia travar: %v", got)
	}
}

func TestFilaPreferenciaPerguntarENuncaNaoAbrem(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2))
	af, _ := e.ligaAuto(nil, 8) // padrão: perguntar
	e.avalia(ef.ID)
	if len(e.abertas) != 0 || len(af.perguntas) != 1 {
		t.Fatalf("1ª vez pergunta e não abre: abertas=%d perguntas=%v", len(e.abertas), af.perguntas)
	}
	af.pref[api.AutoAbrirPlanos] = api.AutoNunca
	e.avalia(ef.ID)
	if len(e.abertas) != 0 || len(af.registros) != 0 {
		t.Fatalf("nunca: nada abre nem registra: %d %v", len(e.abertas), af.registros)
	}
	// o dono aprovou a pergunta: o executor do motor chama AbrirAprovado com a preferência já em sempre
	af.pref[api.AutoAbrirPlanos] = api.AutoSempre
	if err := e.svc.AbrirAprovado(context.Background(), ef.ID); err != nil {
		t.Fatal(err)
	}
	if len(e.abertas) != 1 {
		t.Fatalf("aprovado deve abrir: %d", len(e.abertas))
	}
	if len(af.registrosDe(api.AutoAbrirPlanos)) != 0 {
		t.Fatalf("o registro do aprovado é do motor, não do ciclo: %v", af.registros)
	}
}

func TestFilaDuplaAberturaSimultaneaAbreUmaSo(t *testing.T) {
	for i := 0; i < 5; i++ {
		e := novoEnv(t)
		ef := e.executando(plano(1, "baixo", 2))
		e.ligaAuto(map[string]string{api.AutoAbrirPlanos: api.AutoSempre}, 8)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); e.avalia(ef.ID) }()
		go func() { // a orquestradora abrindo o mesmo plano pelo criar_sessao (outra chave de idempotência)
			defer wg.Done()
			_, _, _ = e.svc.opt.Abrir(context.Background(), api.CreateSessionRequest{ParentID: &e.mae, Papel: api.PapelExecutar, Ciclo: "demo", PlanN: 1},
				"mcp:orquestradora:x", "h")
		}()
		wg.Wait()
		n := 0
		for _, s := range e.svcEsforco(ef.ID).Sessions {
			if s.Papel == api.PapelExecutar && s.PlanN == 1 {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("rodada %d: %d executoras do plano 1, queria 1", i, n)
		}
	}
}

func (e *env) svcEsforco(id string) api.Effort {
	ef, err := e.svc.Get(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return ef
}

func TestFilaMaeEncerradaNaoAbreERegistra(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 2))
	af, _ := e.ligaAuto(map[string]string{api.AutoAbrirPlanos: api.AutoSempre}, 8)
	e.encerra(e.mae)
	e.avalia(ef.ID)
	if len(e.abertas) != 0 {
		t.Fatalf("com a mãe encerrada nada abre: %d", len(e.abertas))
	}
	if r := af.registrosDe(api.AutoAbrirPlanos); len(r) != 1 || !strings.Contains(r[0], "encerrada") {
		t.Fatalf("devia registrar por que não abriu: %v", af.registros)
	}
}

func TestFilaGanchosPorEventoSemPolling(t *testing.T) {
	e := novoEnv(t)
	p1, p2 := plano(1, "baixo", 3), plano(2, "baixo", 3, 1)
	e.aprovadoAteCorte(p1, p2)
	e.ligaAuto(map[string]string{api.AutoAbrirPlanos: api.AutoSempre}, 8)
	// entrar em executando (corte aplicado sozinho) avalia a fila
	if _, err := e.corte(p1, p2); err != nil {
		t.Fatal(err)
	}
	e.svc.Esperar()
	if got := ns(e.planosAbertos()); !eq(got, []int{1}) {
		t.Fatalf("ao entrar em executando: %v", got)
	}
	// executora concluída avisa pelo reportar_status: libera o 2
	ex1 := e.planosAbertos()[1]
	e.conclui(ex1)
	e.svc.AoReportar(context.Background(), ex1, true, "")
	e.svc.Esperar()
	if got := ns(e.planosAbertos()); !eq(got, []int{1, 2}) {
		t.Fatalf("ao concluir: %v", got)
	}
	// executora encerrada reavalia (sem plano novo, não abre nada, mas não quebra)
	e.encerra(ex1)
	e.svc.AoEncerrar(context.Background(), ex1)
	e.svc.Esperar()
	if len(e.abertas) != 2 {
		t.Fatalf("abertas = %d", len(e.abertas))
	}
}

// Plano 91.8: a abertura automática chama o mesmo mapa de arquivos (recebe o caminho do plano gerado), registra o aviso e abre
// do mesmo jeito (o aviso nunca bloqueia). Os arquivos do plano (Files) vão para o arquivo do plano.
func TestFilaAbreMesmoComSobreposicaoERegistraOAviso(t *testing.T) {
	e := novoEnv(t)
	p1 := plano(1, "baixo", 4)
	p1.Files = []string{"daemon/internal/mapa/", "api/types.go"}
	ef := e.executando(p1)
	af, _ := e.ligaAuto(map[string]string{api.AutoAbrirPlanos: api.AutoSempre}, 8)
	var recebido string
	e.svc.opt.Sobreposicao = func(_ context.Context, mae, pasta, plano string) string {
		recebido = plano
		return "aviso de sobreposição: api/types.go tocado pelo PR #9"
	}
	e.avalia(ef.ID)
	if got := ns(e.planosAbertos()); !eq(got, []int{1}) {
		t.Fatalf("a sobreposição não pode bloquear a abertura: abertos = %v", got)
	}
	if !strings.HasSuffix(recebido, "-plano.md") {
		t.Fatalf("o mapa deveria receber o caminho do plano gerado, recebeu %q", recebido)
	}
	b, _ := os.ReadFile(recebido)
	if !strings.Contains(string(b), "Arquivos: daemon/internal/mapa/, api/types.go") {
		t.Fatalf("o plano gerado não lista os arquivos:\n%s", b)
	}
	if r := af.registrosDe(api.AutoAbrirPlanos); len(r) != 1 || !strings.Contains(r[0], "PR #9") {
		t.Fatalf("o aviso deveria entrar no registro: %v", r)
	}
}
