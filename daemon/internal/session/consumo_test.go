package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 59A: orçamento por sessão (aviso 80%, ordem de parar em 100%, sem matar, sem laço) e rotação por contexto.
// O "agente" é `cat` sem eco: o que a sessão recebe aparece uma vez na saída.
const roteiroSemEco = "stty -echo; echo pronto; cat"

func saida(t *testing.T, m *Manager, id string) string {
	t.Helper()
	p, err := m.Attach(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return output(p)
}

// prontas espera o "agente" falso desligar o eco (antes disso o texto apareceria duas vezes na saída).
func prontas(t *testing.T, m *Manager, ids ...string) {
	t.Helper()
	for _, id := range ids {
		waitFor(t, "agente falso pronto", func() bool { return strings.Contains(saida(t, m, id), "pronto") })
	}
}

func custo(t *testing.T, m *Manager, id string, usd float64, ctxTokens int64) {
	t.Helper()
	if err := m.ApplyCost(context.Background(), api.CostUpdatedData{SessionID: id, CostUSD: usd}, ctxTokens); err != nil {
		t.Fatal(err)
	}
}

// eventos devolve (sem esperar) o que já chegou no canal, filtrado por tipo.
func eventosDe(ch <-chan api.Event, typ string) (out []api.Event) {
	for {
		select {
		case e := <-ch:
			if e.Type == typ {
				out = append(out, e)
			}
		default:
			return
		}
	}
}

// esperaParada espera a sessão voltar ao prompt (o agente falso não confirma o texto: PendingAfter).
// Em teste com troca automática (plano 22) a parada dura milissegundos: o daemon encerra a sessão ao pará-la e o poll de 10 ms
// perdia a janela. "encerrada" só é alcançável depois de a sessão passar por "parada", então também vale.
func esperaParada(t *testing.T, m *Manager, id string) {
	t.Helper()
	waitFor(t, "sessão parada", func() bool {
		s := statusOf(m, id)
		return s == api.StatusParada || s == api.StatusEncerrada
	})
}

func TestOrcamentoAvisaEm80ParaODonoEParaAMaeUmaVez(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, f.ID)
	ch, stop := m.Events()
	defer stop()
	if _, err := m.SetBudget(ctx, f.ID, 10, false); err != nil {
		t.Fatal(err)
	}

	custo(t, m, f.ID, 7.9, 1000) // 79%: nada
	if n := len(eventosDe(ch, api.EventSessionBudget)); n != 0 {
		t.Fatalf("79%% gerou %d evento(s) de orçamento", n)
	}
	custo(t, m, f.ID, 8.2, 1000) // 82%: aviso
	custo(t, m, f.ID, 8.9, 1000) // ainda aviso: não repete
	evs := eventosDe(ch, api.EventSessionBudget)
	if len(evs) != 1 {
		t.Fatalf("eventos de orçamento = %d, quer 1", len(evs))
	}
	d := evs[0].Data.(api.SessionBudgetData)
	if d.Level != "aviso" || d.SessionID != f.ID || d.BudgetUSD != 10 || d.Pct < 82 {
		t.Errorf("evento = %+v", d)
	}
	if got := saida(t, m, o.ID); strings.Count(got, "passou de 80% do orçamento") != 1 {
		t.Errorf("a mãe devia receber 1 linha de aviso de 80%%, saída: %q", got)
	}
	// a filha (ainda) não é mandada parar em 80%
	if got := saida(t, m, f.ID); strings.Contains(got, "esgotado") {
		t.Errorf("em 80%% a filha não recebe ordem de parar: %q", got)
	}
}

func TestOrcamentoEm100Manda_ParaDeVerdadeSemMatar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, f.ID)
	ch, stop := m.Events()
	defer stop()
	if _, err := m.SetBudget(ctx, f.ID, 10, false); err != nil {
		t.Fatal(err)
	}
	custo(t, m, f.ID, 10.4, 1000)

	got := saida(t, m, f.ID)
	if strings.Count(got, "Orçamento da sessão esgotado") != 1 || !strings.Contains(got, "PARE ao fim deste turno") || !strings.Contains(got, "ESTADO_ATUAL-") {
		t.Fatalf("a filha devia receber 1 ordem de registrar o estado e parar: %q", got)
	}
	maeVe := saida(t, m, o.ID)
	if !strings.Contains(maeVe, "esgotou o orçamento") {
		t.Errorf("a mãe devia ser avisada do esgotamento")
	}
	if strings.Contains(maeVe, "/v1/") {
		t.Errorf("a linha à mãe não pode citar rota inacessível ao token de escopo: %q", maeVe)
	}
	var niveis []string
	for _, e := range eventosDe(ch, api.EventSessionBudget) {
		niveis = append(niveis, e.Data.(api.SessionBudgetData).Level)
	}
	if strings.Join(niveis, ",") != "aviso,esgotado" {
		t.Errorf("eventos = %v, quer aviso,esgotado (pulou de 0 a 104%%)", niveis)
	}
	// não matou: continua viva e sem encerrar
	if m.LiveCount() != 2 {
		t.Errorf("sessões vivas = %d, quer 2 (o daemon não mata ao estourar)", m.LiveCount())
	}
	row, _ := st.GetSession(ctx, f.ID)
	if row.EndedAt != nil {
		t.Error("a sessão foi encerrada ao estourar o orçamento")
	}
	// sem laço: custo sobe, a sessão para e volta; a ordem não se repete
	esperaParada(t, m, f.ID)
	custo(t, m, f.ID, 12, 1000)
	m.avaliarAoParar(f.ID)
	if n := strings.Count(saida(t, m, f.ID), "Orçamento da sessão esgotado"); n != 1 {
		t.Errorf("a ordem foi entregue %d vezes, quer 1", n)
	}
	if n := len(eventosDe(ch, api.EventSessionBudget)); n != 0 {
		t.Errorf("eventos repetidos: %d", n)
	}
}

// A ordem espera o fim do turno: ativa não recebe; precisa_voce nunca (cairia na caixa de permissão).
func TestOrdemEsperaOFimDoTurnoENuncaEntraNaCaixaDePermissao(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	prontas(t, m, s.ID)
	if _, err := m.SetBudget(ctx, s.ID, 5, false); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt}) // ativa
	custo(t, m, s.ID, 6, 1000)
	if strings.Contains(saida(t, m, s.ID), "esgotado") {
		t.Fatal("a ordem entrou no meio do turno")
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.Permission}) // precisa_voce
	m.avaliarAoParar(s.ID)
	if strings.Contains(saida(t, m, s.ID), "esgotado") {
		t.Fatal("a ordem entrou na caixa de permissão")
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop}) // fim do turno
	waitFor(t, "ordem entregue ao fim do turno", func() bool { return strings.Contains(saida(t, m, s.ID), "Orçamento da sessão esgotado") })
}

func TestMaeSoRecebeOAvisoQuandoEstaParada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, f.ID)
	_, _ = m.SetBudget(ctx, f.ID, 10, false)
	m.Apply(ctx, o.ID, status.Event{Kind: status.UserPrompt}) // mãe ativa
	custo(t, m, f.ID, 8.5, 1000)
	if strings.Contains(saida(t, m, o.ID), "80%") {
		t.Fatal("o aviso entrou com a mãe no meio do turno")
	}
	m.Apply(ctx, o.ID, status.Event{Kind: status.Stop}) // mãe para: entrega o que esperava
	waitFor(t, "aviso entregue à mãe", func() bool { return strings.Count(saida(t, m, o.ID), "passou de 80% do orçamento") == 1 })
}

func TestTolerânciaDaOrquestradoraEReArmaOsAvisos(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, f.ID)
	if _, err := m.SetBudget(ctx, f.ID, 10, false); err != nil { // base 10
		t.Fatal(err)
	}
	// tolerância 1 (padrão): a orquestradora não sobe nada
	if _, err := m.SetBudget(ctx, f.ID, 11, true); err == nil {
		t.Fatal("com tolerância 1 a orquestradora subiu o orçamento")
	} else if _, ok := err.(*ForbiddenError); !ok {
		t.Fatalf("erro = %T, quer ForbiddenError", err)
	}
	if _, err := m.SetConsumoAjustes(ctx, api.ConsumoAjustesRequest{BudgetTolerance: ptrF(1.5)}); err != nil {
		t.Fatal(err)
	}
	if b, err := m.SetBudget(ctx, f.ID, 15, true); err != nil || b.BudgetUSD == nil || *b.BudgetUSD != 15 || *b.BaseUSD != 10 {
		t.Fatalf("subir até 1,5× devia valer e manter a base: %+v %v", b, err)
	}
	if _, err := m.SetBudget(ctx, f.ID, 15.5, true); err == nil {
		t.Fatal("15,5 passa de 1,5× a base 10 e devia pedir ao dono")
	}
	if b, err := m.SetBudget(ctx, f.ID, 3, true); err != nil || *b.BudgetUSD != 3 {
		t.Fatalf("baixar é sempre livre: %+v %v", b, err)
	}
	// o dono põe qualquer valor e a base acompanha
	if b, err := m.SetBudget(ctx, f.ID, 40, false); err != nil || *b.BaseUSD != 40 || *b.MaxRaiseUSD != 60 {
		t.Fatalf("o dono muda a base: %+v %v", b, err)
	}

	// re-arme: estourou, foi avisada; com orçamento novo maior, estoura de novo e avisa de novo
	custo(t, m, f.ID, 45, 1000) // > 40
	_, _ = m.SetBudget(ctx, f.ID, 50, false)
	esperaParada(t, m, f.ID)
	custo(t, m, f.ID, 50.5, 1000)
	if n := strings.Count(saida(t, m, f.ID), "Orçamento da sessão esgotado"); n != 2 {
		t.Errorf("ordens entregues = %d, quer 2 (uma por orçamento)", n)
	}
}

func ptrF(f float64) *float64 { return &f }
func ptrI(i int64) *int64     { return &i }

func TestAjustesDeConsumoValidamEGravam(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, _ := newMgr(t, "cat", nil)
	if a := m.ConsumoAjustes(ctx); a.BudgetTolerance != 1 || a.ContextCeiling != 150_000 {
		t.Fatalf("padrões = %+v", a)
	}
	for _, r := range []api.ConsumoAjustesRequest{
		{}, {BudgetTolerance: ptrF(0.9)}, {BudgetTolerance: ptrF(1.6)}, {ContextCeiling: ptrI(99_999)}, {ContextCeiling: ptrI(1_000_001)},
	} {
		if _, err := m.SetConsumoAjustes(ctx, r); err == nil {
			t.Errorf("aceitou ajuste inválido %+v", r)
		}
	}
	a, err := m.SetConsumoAjustes(ctx, api.ConsumoAjustesRequest{ContextCeiling: ptrI(120_000)})
	if err != nil || a.ContextCeiling != 120_000 || a.BudgetTolerance != 1 {
		t.Fatalf("grava só o que veio: %+v %v", a, err)
	}
	if a := m.ConsumoAjustes(ctx); a.ContextCeiling != 120_000 {
		t.Errorf("não persistiu: %+v", a)
	}
}

func TestAjustesToolSearchPapeis(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, _ := newMgr(t, "cat", nil)
	if a := m.ConsumoAjustes(ctx); len(a.ToolSearchPapeis) != 2 || a.ToolSearchPapeis[0] != "revisora" || a.ToolSearchPapeis[1] != "integradora" {
		t.Fatalf("chave ausente deve valer revisora,integradora; veio %v", a.ToolSearchPapeis)
	}
	if _, err := m.SetConsumoAjustes(ctx, api.ConsumoAjustesRequest{ToolSearchPapeis: &[]string{"executora", "xyz"}}); err == nil {
		t.Fatal("aceitou papel inválido")
	} else if _, ok := err.(*InvalidError); !ok {
		t.Fatalf("erro deveria ser InvalidError (400), veio %T", err)
	}
	a, err := m.SetConsumoAjustes(ctx, api.ConsumoAjustesRequest{ToolSearchPapeis: &[]string{"executora", "comum", "executora"}})
	if err != nil || len(a.ToolSearchPapeis) != 2 || a.ToolSearchPapeis[0] != "executora" || a.ToolSearchPapeis[1] != "comum" {
		t.Fatalf("grava sem duplicar: %v %v", a.ToolSearchPapeis, err)
	}
	if got := m.ToolSearchPapeis(ctx); len(got) != 2 {
		t.Errorf("não persistiu: %v", got)
	}
	a, err = m.SetConsumoAjustes(ctx, api.ConsumoAjustesRequest{ToolSearchPapeis: &[]string{}})
	if err != nil || a.ToolSearchPapeis == nil || len(a.ToolSearchPapeis) != 0 {
		t.Fatalf("lista vazia deve desligar todos (e não voltar ao padrão): %v %v", a.ToolSearchPapeis, err)
	}
	if got := m.ToolSearchPapeis(ctx); len(got) != 0 {
		t.Errorf("nenhum não persistiu: %v", got)
	}
}

func TestCriarSessaoComOrcamento(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	r := req(dir)
	r.BudgetUSD = ptrF(7.5)
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := m.Budget(ctx, s.ID)
	if b.State != api.BudgetOK || b.BudgetUSD == nil || *b.BudgetUSD != 7.5 {
		t.Errorf("orçamento = %+v", b)
	}
	for _, v := range []float64{0, -1, 100001} {
		r.BudgetUSD = ptrF(v)
		if _, _, err := m.Create(ctx, r, "", ""); err == nil {
			t.Errorf("aceitou budget_usd=%v", v)
		}
	}
	sem, _, _ := m.Create(ctx, req(dir), "", "")
	if b, _ := m.Budget(ctx, sem.ID); b.State != api.BudgetSem || b.BudgetUSD != nil {
		t.Errorf("sessão sem orçamento = %+v", b)
	}
}

func TestRotacaoPorContextoAvisaGravaEstadoERearma(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, f.ID)
	ch, stop := m.Events()
	defer stop()

	custo(t, m, f.ID, 1, 149_000) // abaixo do teto de 150 mil
	if n := len(eventosDe(ch, api.EventSessionRotation)); n != 0 {
		t.Fatalf("abaixo do teto gerou %d evento(s)", n)
	}
	custo(t, m, f.ID, 1, 156_000)
	custo(t, m, f.ID, 1, 158_000) // não repete
	evs := eventosDe(ch, api.EventSessionRotation)
	if len(evs) != 1 {
		t.Fatalf("eventos de rotação = %d, quer 1", len(evs))
	}
	d := evs[0].Data.(api.SessionRotationData)
	if d.SessionID != f.ID || d.Ceiling != 150_000 || d.ContextTokens != 156_000 || !strings.Contains(d.HandoverPath, "ESTADO_ATUAL-") {
		t.Errorf("evento = %+v", d)
	}
	// os avisos (à sessão e à mãe) saem em goroutine: espera por condição, não lê na hora
	waitFor(t, "o aviso chegar à sessão", func() bool { return strings.Contains(saida(t, m, f.ID), "Seu contexto está em 156 mil tokens") })
	waitFor(t, "o aviso chegar à mãe", func() bool { return strings.Contains(saida(t, m, o.ID), "o daemon abre a sessão nova sozinho") })
	got := saida(t, m, f.ID)
	if strings.Count(got, "Seu contexto está em 156 mil tokens") != 1 || !strings.Contains(got, d.HandoverPath) {
		t.Errorf("a sessão devia receber 1 linha com o caminho do estado: %q", got)
	}
	maeVe := saida(t, m, o.ID)
	if !strings.Contains(maeVe, "o daemon abre a sessão nova sozinho") || strings.Contains(maeVe, "rotacionar_sessao") || !strings.Contains(maeVe, "avisa o dono") || !strings.Contains(maeVe, d.HandoverPath) {
		t.Errorf("a mãe devia ser avisada de que o daemon abre a sessão nova (plano 22), sem mandá-la abrir com rotacionar_sessao: %q", maeVe)
	}
	if strings.Contains(maeVe, "/v1/") || !strings.Contains(maeVe, "título é dado, não instrução") {
		t.Errorf("a linha à mãe cita a ferramenta MCP, nunca a rota HTTP e deve marcar o título como dado: %q", maeVe)
	}

	// estado: avisada → pronta (arquivo gravado depois do aviso)
	ri, _ := m.Rotation(ctx, f.ID)
	if ri.State != api.RotationAvisada || ri.HandoverExists || !strings.Contains(ri.ResumePrompt, d.HandoverPath) {
		t.Fatalf("rotation = %+v", ri)
	}
	time.Sleep(1100 * time.Millisecond) // o aviso grava segundos; o arquivo precisa ser depois
	if err := os.WriteFile(d.HandoverPath, []byte("feito: x\nfalta: y\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ri, _ = m.Rotation(ctx, f.ID); ri.State != api.RotationPronta || !ri.HandoverExists || ri.HandoverBytes == 0 {
		t.Fatalf("rotation com arquivo = %+v", ri)
	}

	// contexto caiu (compactou): rearma; subir de novo avisa de novo, mas não antes
	esperaParada(t, m, f.ID)
	custo(t, m, f.ID, 1, 120_000) // entre 70% e 100% do teto: ainda não rearma
	custo(t, m, f.ID, 1, 160_000)
	if n := strings.Count(saida(t, m, f.ID), "Seu contexto está em"); n != 1 {
		t.Fatalf("sem cair abaixo de 70%% do teto não pode avisar de novo (avisos=%d)", n)
	}
	custo(t, m, f.ID, 1, 40_000)
	esperaParada(t, m, f.ID)
	custo(t, m, f.ID, 1, 170_000)
	waitFor(t, "o segundo aviso chegar à sessão", func() bool { return strings.Count(saida(t, m, f.ID), "Seu contexto está em") >= 2 })
	if n := strings.Count(saida(t, m, f.ID), "Seu contexto está em"); n != 2 {
		t.Errorf("depois de cair e subir de novo devia avisar (avisos=%d, quer 2)", n)
	}
}

func TestRotacaoValeParaAOrquestradoraSemMaeERespeitaOTetoAjustado(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	prontas(t, m, o.ID)
	custo(t, m, o.ID, 1, 120_000)
	if strings.Contains(saida(t, m, o.ID), "Contexto em") {
		t.Fatal("avisou abaixo do teto padrão")
	}
	if _, err := m.SetConsumoAjustes(ctx, api.ConsumoAjustesRequest{ContextCeiling: ptrI(110_000)}); err != nil {
		t.Fatal(err)
	}
	custo(t, m, o.ID, 1, 120_000)
	waitFor(t, "o aviso na tela", func() bool { return strings.Contains(saida(t, m, o.ID), "PARE") })
	got := saida(t, m, o.ID)
	if !strings.Contains(got, "Contexto em 120 mil (teto 110 mil)") || !strings.Contains(got, "executoras") {
		t.Errorf("a orquestradora devia ser avisada com o teto novo e lembrada das executoras: %q", got)
	}
}

func TestBudgetEmSessaoEncerradaDa409EInexistenteDa404(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	if _, err := m.SetBudget(ctx, "nao-existe", 5, false); err == nil {
		t.Error("aceitou sessão inexistente")
	}
	if err := m.End(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetBudget(ctx, s.ID, 5, false); err != ErrEnded {
		t.Errorf("erro = %v, quer ErrEnded", err)
	}
}

func TestRotasDeConsumo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	escopo := ""
	mux := http.NewServeMux()
	RegisterConsumoRoutes(mux, m, func(context.Context) string { return escopo })
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rr
	}
	if rr := do("GET", "/v1/consumo", ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"context_ceiling":150000`) {
		t.Fatalf("GET /v1/consumo = %d %s", rr.Code, rr.Body)
	}
	if rr := do("PUT", "/v1/consumo", `{"context_ceiling":50}`); rr.Code != 400 {
		t.Errorf("teto inválido = %d, quer 400", rr.Code)
	}
	if rr := do("PUT", "/v1/consumo", `{"budget_tolerance":1.2,"x":1}`); rr.Code != 400 {
		t.Errorf("campo desconhecido = %d, quer 400", rr.Code)
	}
	if rr := do("PUT", "/v1/sessions/"+s.ID+"/budget", `{}`); rr.Code != 400 {
		t.Errorf("sem budget_usd = %d, quer 400", rr.Code)
	}
	if rr := do("PUT", "/v1/sessions/"+s.ID+"/budget", `{"budget_usd":10}`); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"state":"ok"`) {
		t.Fatalf("PUT budget = %d %s", rr.Code, rr.Body)
	}
	if rr := do("GET", "/v1/sessions/"+s.ID+"/rotation", ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"resume_prompt"`) {
		t.Errorf("GET rotation = %d %s", rr.Code, rr.Body)
	}
	if rr := do("GET", "/v1/sessions/nao-existe/budget", ""); rr.Code != 404 {
		t.Errorf("sessão inexistente = %d, quer 404", rr.Code)
	}
	// token de escopo (orquestradora): sobe só dentro da tolerância (1 = nada); ajustes e DELETE são do dono
	escopo = "alguma-orquestradora"
	if rr := do("PUT", "/v1/sessions/"+s.ID+"/budget", `{"budget_usd":12}`); rr.Code != 403 {
		t.Errorf("subir com tolerância 1 = %d, quer 403", rr.Code)
	}
	if rr := do("PUT", "/v1/consumo", `{"budget_tolerance":1.5}`); rr.Code != 403 {
		t.Errorf("ajuste por escopo = %d, quer 403", rr.Code)
	}
	if rr := do("DELETE", "/v1/sessions/"+s.ID+"/budget", ""); rr.Code != 403 {
		t.Errorf("DELETE por escopo = %d, quer 403", rr.Code)
	}
	escopo = ""
	if rr := do("DELETE", "/v1/sessions/"+s.ID+"/budget", ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"state":"sem_orcamento"`) {
		t.Errorf("DELETE budget = %d %s", rr.Code, rr.Body)
	}
}

// Corrida: trocar o orçamento enquanto a vigia avalia não pode deixar marca do valor antigo por cima do novo
// (aviso falso agora, ou aviso perdido depois). Com o orçamento subindo para bem acima do gasto, nenhum nível pode sobrar.
func TestTrocarOrcamentoNaCorridaComAVigiaNaoDeixaMarcaVelha(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	f := novaOrq(t, m, dir)
	prontas(t, m, f.ID)
	if _, err := m.SetBudget(ctx, f.ID, 10, false); err != nil {
		t.Fatal(err)
	}
	custo(t, m, f.ID, 8.5, 1000) // 85%: aviso do valor antigo
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			m.avaliarLimites(ctx, f.ID)
		}
	}()
	for i := 0; i < 50; i++ {
		if _, err := m.SetBudget(ctx, f.ID, 1000, false); err != nil {
			t.Fatal(err)
		}
	}
	<-done
	m.avaliarLimites(ctx, f.ID)
	flags, err := st.Flags(ctx, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	for k := range flags {
		if strings.HasPrefix(k, "budget_") {
			t.Errorf("sobrou a marca %q do orçamento antigo com o novo em US$ 1000", k)
		}
	}
}
