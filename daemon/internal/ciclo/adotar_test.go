package ciclo

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 52: o banco é a fonte; a pasta do esforço é artefato e o daemon adota o esforço que só existe como pasta.

// pastaSo cria a pasta de um esforço que só existe como arquivo (<projeto>/.podium/esforcos/<slug>) com planos NN-*.md.
func (e *env) pastaSo(slug string, arquivos map[string]string) string {
	e.t.Helper()
	dir := filepath.Join(e.pasta, PastaPodium, "esforcos", slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	for nome, md := range arquivos {
		if err := os.WriteFile(filepath.Join(dir, nome), []byte(md), 0o644); err != nil {
			e.t.Fatal(err)
		}
	}
	return dir
}

const planoMD = "# Plano 01 — Primeira frente\n\n## Contexto\n\nalgo\n\n## Pronto quando\n\n- [cmd] go test ./...\n"

func (e *env) linhasDoSlug(slug string) []store.Effort {
	e.t.Helper()
	l, err := e.st.ListEffortsBySlug(context.Background(), slug)
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

// (a) pedido_novo num esforço que só existe como pasta adota a pasta e abre a decisora.
func TestPedidoNovoEmEsforcoSoPastaAbreADecisora(t *testing.T) {
	e := novoEnv(t)
	e.pastaSo("so-pasta", map[string]string{"01-primeira.md": planoMD})
	e.decisoras()
	if len(e.linhasDoSlug("so-pasta")) != 0 {
		t.Fatal("o esforço não devia existir no banco antes da adoção")
	}
	id, err := e.svc.PedidoNovo(context.Background(), e.mae, "so-pasta", "trocar o banco por Postgres")
	if err != nil || id == "" {
		t.Fatalf("PedidoNovo em esforço só-pasta = %q, %v", id, err)
	}
	ds := e.decisorasAbertas()
	if len(ds) != 1 || ds[0].Ciclo != "so-pasta" || !strings.Contains(ds[0].Prompt, "trocar o banco por Postgres") {
		t.Fatalf("decisoras abertas = %+v, queria 1 do esforço so-pasta com o pedido", ds)
	}
	l := e.linhasDoSlug("so-pasta")
	if len(l) != 1 || l[0].OrchestratorID != e.mae || l[0].State != api.EffortExecutando || l[0].Version != 0 {
		t.Fatalf("linha adotada = %+v", l)
	}
}

// (b) executora aberta com plano= (arquivo) que reporta concluida=true grava a verificação do "Pronto quando".
func TestConclusaoDeExecutoraDePlanoEmArquivoGravaVerificacao(t *testing.T) {
	e := novoEnv(t)
	roda := &rodaFake{}
	e.svc.opt.Rodar = roda.rodar
	e.pastaSo("so-pasta", map[string]string{"01-primeira.md": planoMD})
	e.ligaAuto(nil, 8)
	ctx := context.Background()
	s, _, err := e.svc.opt.Abrir(ctx, api.CreateSessionRequest{ParentID: &e.mae, Papel: api.PapelExecutar, Ciclo: "so-pasta", PlanN: 1, PlanoArquivo: true}, "t:1", "h")
	if err != nil {
		t.Fatalf("abrir executora de plano em arquivo: %v", err)
	}
	x, err := e.st.EffortSessionOf(ctx, s.ID)
	if err != nil || x.Papel != api.PapelExecutar || x.PlanN != 1 {
		t.Fatalf("vínculo da executora = %+v, %v", x, err)
	}
	e.conclui(s.ID)
	e.svc.AoConcluir(ctx, s.ID, api.ReportRequest{Etapa: "pronto", Concluida: true})
	e.svc.Esperar()
	v, err := e.st.UltimaVerificacaoDoPlano(ctx, x.EffortID, 1)
	if err != nil {
		t.Fatalf("nenhuma linha em verificacao_pronto: %v", err)
	}
	var vp api.VerificacaoPronto
	if err := json.Unmarshal([]byte(v.Data), &vp); err != nil || vp.Status != api.VerificacaoPassou {
		t.Fatalf("verificação = %+v (%v)", vp, err)
	}
	if len(roda.chams) != 1 || strings.Join(roda.chams[0][1:], " ") != "go test ./..." {
		t.Fatalf("o comando do Pronto quando devia rodar uma vez: %v", roda.chams)
	}
}

// (c) o esforço adotado lista os planos da pasta (o que o estado_esforco mostra), com o estado de quem os executa.
func TestEsforcoAdotadoListaSeusPlanos(t *testing.T) {
	e := novoEnv(t)
	e.pastaSo("so-pasta", map[string]string{
		"01-primeira.md": planoMD,
		"02-segunda.md":  "# Plano 02 — Segunda frente\n\n## Pronto quando\n\n- o PR está aberto\n",
		"README.md":      "# não é plano\n",
		"notas.txt":      "nada",
	})
	ctx := context.Background()
	ef, err := e.svc.DaMae(ctx, e.mae, "so-pasta") // o que o estado_esforco chama
	if err != nil {
		t.Fatal(err)
	}
	if ef.State != api.EffortExecutando || len(ef.Planos) != 2 {
		t.Fatalf("estado = %s, planos = %+v", ef.State, ef.Planos)
	}
	if p := ef.Planos[0]; p.N != 1 || p.Title != "Primeira frente" || !strings.HasSuffix(p.Path, "01-primeira.md") || p.State != "pendente" {
		t.Errorf("plano 1 = %+v", p)
	}
	if p := ef.Planos[1]; p.N != 2 || p.Title != "Segunda frente" {
		t.Errorf("plano 2 = %+v", p)
	}
	if ef.Proposal != nil && len(ef.Proposal.Plans) != 0 {
		t.Errorf("sem executora, nenhum plano entra na proposta derivada (a fila automática não pode agir): %+v", ef.Proposal)
	}
	// com executora no plano 2: ele passa a "rodando" e à proposta derivada
	e.ligaAuto(nil, 8)
	s, _, err := e.svc.opt.Abrir(ctx, api.CreateSessionRequest{ParentID: &e.mae, Papel: api.PapelExecutar, Ciclo: "so-pasta", PlanN: 2, PlanoArquivo: true}, "t:2", "h")
	if err != nil {
		t.Fatal(err)
	}
	ef, err = e.svc.DaMae(ctx, e.mae, "so-pasta")
	if err != nil {
		t.Fatal(err)
	}
	if ef.Planos[1].State != "rodando" || ef.Proposal == nil || len(ef.Proposal.Plans) != 1 || ef.Proposal.Plans[0].N != 2 {
		t.Fatalf("planos = %+v, proposta = %+v", ef.Planos, ef.Proposal)
	}
	// o mesmo plano não ganha uma 2ª executora viva
	if _, _, err := e.svc.opt.Abrir(ctx, api.CreateSessionRequest{ParentID: &e.mae, Papel: api.PapelExecutar, Ciclo: "so-pasta", PlanN: 2, PlanoArquivo: true}, "t:3", "h"); code(err) == "" {
		t.Fatalf("2ª executora viva do mesmo plano devia dar conflito: %v", err)
	}
	_ = s
}

// (d) várias adoções simultâneas (criar_plano em paralelo) geram uma linha só, e todas devolvem o mesmo id.
func TestAdocaoConcorrenteGeraUmaLinhaSo(t *testing.T) {
	e := novoEnv(t)
	e.pastaSo("so-pasta", map[string]string{"01-primeira.md": planoMD})
	ctx := context.Background()
	const n = 16
	ids := make([]string, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ef, err := e.svc.Adotar(ctx, e.mae, "so-pasta", true)
			if err != nil {
				t.Error(err)
				return
			}
			ids[i] = ef.ID
		}()
	}
	wg.Wait()
	if l := e.linhasDoSlug("so-pasta"); len(l) != 1 {
		t.Fatalf("%d linhas para o mesmo esforço, queria 1", len(l))
	}
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("adoções devolveram ids diferentes: %v", ids)
		}
	}
}

// (e) esforço de outra orquestradora VIVA devolve erro que diz quem é a dona; dona encerrada não bloqueia a adoção.
func TestEsforcoDeOutraOrquestradoraVivaDizQuemEDona(t *testing.T) {
	e := novoEnv(t)
	e.pastaSo("so-pasta", map[string]string{"01-primeira.md": planoMD})
	ctx := context.Background()
	if _, err := e.svc.Adotar(ctx, e.mae, "so-pasta", true); err != nil {
		t.Fatal(err)
	}
	outra := e.sessao("", true, 0)
	_, err := e.svc.DaMae(ctx, outra, "so-pasta")
	var fe *ForbiddenError
	if !errors.As(err, &fe) || !strings.Contains(err.Error(), e.mae) || !strings.Contains(err.Error(), `"s"`) || !strings.Contains(err.Error(), "assumir_esforco") {
		t.Fatalf("erro = %v, queria ForbiddenError com título e id da dona (%s)", err, e.mae)
	}
	if l := e.linhasDoSlug("so-pasta"); len(l) != 1 || l[0].OrchestratorID != e.mae {
		t.Fatalf("a recusa não pode criar linha para a outra: %+v", l)
	}
	// a dona encerrou: a adoção deixa de ser bloqueada (o esforço dela não é tocado; a nova ganha o seu)
	e.encerra(e.mae)
	if _, err := e.svc.Adotar(ctx, outra, "so-pasta", true); err != nil {
		t.Fatalf("dona encerrada não devia bloquear: %v", err)
	}
	// sessão que não é orquestradora nunca adota
	comum := e.sessao("", false, 0)
	if _, err := e.svc.Adotar(ctx, comum, "nao-existe-ainda", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("sessão comum adotou esforço: %v", err)
	}
}

// Sem a pasta, "não encontrado" continua sendo "não encontrado" (nada é criado por leitura).
func TestEsforcoSemPastaContinuaNaoEncontrado(t *testing.T) {
	e := novoEnv(t)
	if _, err := e.svc.DaMae(context.Background(), e.mae, "nao-existe"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DaMae sem pasta: %v", err)
	}
	if l := e.linhasDoSlug("nao-existe"); len(l) != 0 {
		t.Fatalf("leitura criou linha: %+v", l)
	}
}

// (f) os esforços que já existem mantêm id, estado, versão e dono quando o daemon novo os lê, adota a pasta ou abre executora por arquivo.
func TestEsforcosExistentesMantemIdEstadoEDono(t *testing.T) {
	e := novoEnv(t)
	ef := e.executando(plano(1, "baixo", 4)) // "demo", com proposta aprovada
	antes, err := e.st.GetEffort(context.Background(), ef.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.pastaSo("demo", map[string]string{"01-outra.md": planoMD}) // a pasta de "demo" também tem um arquivo de plano
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		got, err := e.svc.Adotar(ctx, e.mae, "demo", true)
		if err != nil || got.ID != ef.ID {
			t.Fatalf("Adotar devolveu %q, %v; queria o id %s", got.ID, err, ef.ID)
		}
	}
	if _, err := e.svc.DaMae(ctx, e.mae, "demo"); err != nil {
		t.Fatal(err)
	}
	depois, err := e.st.GetEffort(ctx, ef.ID)
	if err != nil {
		t.Fatal(err)
	}
	if depois.ID != antes.ID || depois.State != antes.State || depois.Version != antes.Version || depois.OrchestratorID != antes.OrchestratorID || depois.Title != antes.Title {
		t.Fatalf("esforço existente mudou: antes %+v, depois %+v", antes, depois)
	}
	if l := e.linhasDoSlug("demo"); len(l) != 1 {
		t.Fatalf("%d linhas de demo, queria 1", len(l))
	}
	// plano em arquivo num esforço com proposta: recusado (não mistura os dois mundos)
	e.ligaAuto(nil, 8)
	if _, _, err := e.svc.opt.Abrir(ctx, api.CreateSessionRequest{ParentID: &e.mae, Papel: api.PapelExecutar, Ciclo: "demo", PlanN: 1, PlanoArquivo: true}, "t:x", "h"); code(err) == "" {
		t.Fatalf("plano em arquivo num esforço com proposta devia dar conflito: %v", err)
	}
	// nenhuma executora antiga é vinculada retroativamente
	ses, err := e.st.EffortSessions(ctx, ef.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range ses {
		if s.Papel == api.PapelExecutar {
			t.Fatalf("a adoção vinculou uma executora: %+v", s)
		}
	}
}

// ---- assumir_esforco ----

type perguntaFake struct {
	mu     sync.Mutex
	textos []string
	n      int
}

func (p *perguntaFake) pedir(_ context.Context, sid, texto string) (api.QueueItem, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n++
	p.textos = append(p.textos, texto)
	return api.QueueItem{ID: "item-" + string(rune('0'+p.n)), SessionID: sid, Status: api.QueuePendente}, true, nil
}

func TestAssumirEsforcoAprovadoTransfereONegadoNao(t *testing.T) {
	e := novoEnv(t)
	e.pastaSo("so-pasta", map[string]string{"01-primeira.md": planoMD})
	ctx := context.Background()
	orig, err := e.svc.Adotar(ctx, e.mae, "so-pasta", true)
	if err != nil {
		t.Fatal(err)
	}
	nova := e.sessao("", true, 0)
	// desligado: conflito claro
	if _, err := e.svc.PedirAssumir(ctx, nova, "so-pasta"); code(err) == "" {
		t.Fatalf("sem a fila ligada devia dar conflito: %v", err)
	}
	pf := &perguntaFake{}
	e.svc.LigarAssumir(pf.pedir)
	// quem já é dona não pede
	if _, err := e.svc.PedirAssumir(ctx, e.mae, "so-pasta"); code(err) == "" {
		t.Fatalf("a dona pediu o próprio esforço: %v", err)
	}
	it, err := e.svc.PedirAssumir(ctx, nova, "so-pasta")
	if err != nil || it.ID == "" {
		t.Fatalf("PedirAssumir = %+v, %v", it, err)
	}
	if len(pf.textos) != 1 || !strings.Contains(pf.textos[0], e.mae) || !strings.Contains(pf.textos[0], nova) {
		t.Fatalf("o pedido ao dono devia nomear as duas orquestradoras: %v", pf.textos)
	}
	// negado: nada muda
	neg := it
	neg.Status = api.QueueNegado
	e.svc.AssumirDecidido(neg)
	if l := e.linhasDoSlug("so-pasta"); len(l) != 1 || l[0].OrchestratorID != e.mae {
		t.Fatalf("negar mudou a dona: %+v", l)
	}
	// o pedido foi consumido: aprovar o mesmo item depois não faz nada
	apr := it
	apr.Status = api.QueueAprovado
	e.svc.AssumirDecidido(apr)
	if l := e.linhasDoSlug("so-pasta"); l[0].OrchestratorID != e.mae {
		t.Fatalf("item já decidido voltou a valer: %+v", l)
	}
	// aprovado: transfere, mantendo id e slug
	it2, err := e.svc.PedirAssumir(ctx, nova, "so-pasta")
	if err != nil {
		t.Fatal(err)
	}
	it2.Status = api.QueueAprovado
	e.svc.AssumirDecidido(it2)
	l := e.linhasDoSlug("so-pasta")
	if len(l) != 1 || l[0].OrchestratorID != nova || l[0].ID != orig.ID || l[0].Slug != "so-pasta" {
		t.Fatalf("depois de aprovar: %+v (id original %s)", l, orig.ID)
	}
	if _, err := e.svc.DaMae(ctx, nova, "so-pasta"); err != nil {
		t.Fatalf("a nova dona devia enxergar o esforço: %v", err)
	}
	// item de outra coisa na fila não faz nada
	e.svc.AssumirDecidido(api.QueueItem{ID: "qualquer", Status: api.QueueAprovado})
}

// Assumir com casca da nova orquestradora (esforço vazio com o mesmo slug): a casca some e o slug da pasta é mantido.
func TestTransferenciaSubstituiCascaVaziaMantendoOSlug(t *testing.T) {
	e := novoEnv(t)
	e.pastaSo("so-pasta", map[string]string{"01-primeira.md": planoMD})
	ctx := context.Background()
	orig, err := e.svc.Adotar(ctx, e.mae, "so-pasta", true)
	if err != nil {
		t.Fatal(err)
	}
	nova := e.sessao("", true, 0)
	agora := store.Now()
	casca, _, err := e.st.InsertEffort(ctx, store.Effort{ID: api.NewUUIDv7(), OrchestratorID: nova, Slug: "so-pasta", Title: "so-pasta", State: api.EffortExecutando, CreatedAt: agora, UpdatedAt: agora})
	if err != nil {
		t.Fatal(err)
	}
	got, movido, err := e.st.TransferEffort(ctx, orig.ID, nova, agora)
	if err != nil || !movido {
		t.Fatalf("TransferEffort = %+v, %v, %v", got, movido, err)
	}
	if got.ID != orig.ID || got.Slug != "so-pasta" || got.OrchestratorID != nova {
		t.Fatalf("esforço transferido = %+v (slug e id da pasta têm de ficar)", got)
	}
	if l := e.linhasDoSlug("so-pasta"); len(l) != 1 || l[0].ID == casca.ID {
		t.Fatalf("a casca devia ter sido apagada: %+v", l)
	}
	if ps, err := e.st.EffortPlanos(ctx, orig.ID); err != nil || len(ps) != 1 {
		t.Fatalf("planos do transferido = %+v, %v", ps, err)
	}
}

// Plano 115: a linha "Status (plano 112...)" do .md vale só sem executora; banco vence arquivo.
func TestStatusPlanoArqTabela(t *testing.T) {
	for nome, c := range map[string]struct{ md, want string }{
		"concluido":     {"# P\n\nStatus (plano 112, 01/12): concluído — PR #8\n", "concluido"},
		"arquivado":     {"# P\n\nStatus (plano 112, 01/12): arquivado — sem execução\n", "arquivado"},
		"sem linha":     {planoMD, ""},
		"a última vale": {"Status (plano 112, 01/12): arquivado — x\nStatus (plano 115, 02/12): concluído — y\n", "concluido"},
	} {
		if got := statusPlanoArq(c.md); got != c.want {
			t.Errorf("%s: got %q want %q", nome, got, c.want)
		}
	}
}

func TestEstadoEsforcoLeStatusDoArquivoEBancoVence(t *testing.T) {
	e := novoEnv(t)
	e.pastaSo("so-status", map[string]string{
		"01-a.md": planoMD + "\nStatus (plano 112, 01/12): concluído — PR #8\n",
		"02-b.md": "# Plano 02 — B\n\n## Pronto quando\n\n- x\n\nStatus (plano 112, 01/12): arquivado — decisão do dono\n",
		"03-c.md": "# Plano 03 — C\n\n## Pronto quando\n\n- x\n",
	})
	ctx := context.Background()
	ef, err := e.svc.DaMae(ctx, e.mae, "so-status")
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]string{1: "concluido", 2: "arquivado", 3: "pendente"}
	for _, p := range ef.Planos {
		if p.State != want[p.N] {
			t.Errorf("plano %d: %s, esperado %s", p.N, p.State, want[p.N])
		}
	}
	// plano arquivado não abre executora
	e.ligaAuto(nil, 8)
	if _, _, err := e.svc.opt.Abrir(ctx, api.CreateSessionRequest{ParentID: &e.mae, Papel: api.PapelExecutar, Ciclo: "so-status", PlanN: 2, PlanoArquivo: true}, "t:2", "h"); code(err) == "" {
		t.Fatalf("plano arquivado devia recusar executora: %v", err)
	}
	// o pendente abre; e o concluído-no-arquivo com executora no banco segue o banco
	if _, _, err := e.svc.opt.Abrir(ctx, api.CreateSessionRequest{ParentID: &e.mae, Papel: api.PapelExecutar, Ciclo: "so-status", PlanN: 3, PlanoArquivo: true}, "t:3", "h"); err != nil {
		t.Fatal(err)
	}
	ef, _ = e.svc.DaMae(ctx, e.mae, "so-status")
	for _, p := range ef.Planos {
		if p.N == 3 && p.State != "rodando" {
			t.Errorf("plano 3 com executora: %s", p.State)
		}
	}
}
