package session

// Plano 07: Renovar (preview + renew), Histórico, busca e linha do tempo da orquestradora.
// O agente de resumo é falso (a borda); o resto é o Manager e o SQLite de verdade, em pasta temporária.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

type resumidorFalso struct {
	calls  atomic.Int32
	fn     func(input string) (string, float64, error)
	vistos []string
	mu     sync.Mutex
}

func (r *resumidorFalso) Summarize(_ context.Context, input string) (string, float64, error) {
	r.calls.Add(1)
	r.mu.Lock()
	r.vistos = append(r.vistos, input)
	r.mu.Unlock()
	return r.fn(input)
}

func agenteOK() *resumidorFalso {
	return &resumidorFalso{fn: func(string) (string, float64, error) { return "Objetivo: continuar o plano 07.", 0.0042, nil }}
}

func gravaConversa(t *testing.T, path string, pedidos ...string) {
	t.Helper()
	var b strings.Builder
	for _, p := range pedidos {
		fmt.Fprintf(&b, `{"type":"user","message":{"content":%q}}`+"\n", p)
		fmt.Fprintf(&b, `{"type":"assistant","message":{"content":[{"type":"text","text":"feito: %s"}]}}`+"\n", p)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// mgrRenovar devolve um Manager com resumidor falso e a conversa em um arquivo que o teste controla.
func mgrRenovar(t *testing.T, ag Summarizer, mut func(*Options)) (*Manager, *store.Store, string, string) {
	t.Helper()
	conv := filepath.Join(t.TempDir(), "conversa.jsonl")
	gravaConversa(t, conv, "faça a migration 0700", "agora os testes")
	m, _, st, dir := newMgr(t, "cat", func(o *Options) {
		o.Summarizer = ag
		o.Transcript = func(store.Session) string { return conv }
		if mut != nil {
			mut(o)
		}
	})
	return m, st, dir, conv
}

func criaParada(t *testing.T, m *Manager, dir, titulo string, orq bool) api.Session {
	t.Helper()
	r := req(dir)
	r.Title, r.Orchestrator = titulo, orq
	s, _, err := m.Create(context.Background(), r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "parada", func() bool { return statusOf(m, s.ID) == "parada" })
	return s
}

func TestPreviewFicaEmCacheEOutraConversaGastaDeNovo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ag := agenteOK()
	m, _, dir, conv := mgrRenovar(t, ag, nil)
	s := criaParada(t, m, dir, "Plano 07", false)
	p1, err := m.RenewPreview(ctx, s.ID)
	if err != nil || p1.Source != api.SummaryAgent || p1.Cached || p1.CostUSD != 0.0042 || !strings.HasPrefix(p1.Summary, "Objetivo") {
		t.Fatalf("1º preview = %+v, %v", p1, err)
	}
	p2, err := m.RenewPreview(ctx, s.ID)
	if err != nil || !p2.Cached || p2.Summary != p1.Summary || ag.calls.Load() != 1 {
		t.Fatalf("2º preview = %+v, %v; agente chamado %d vez(es), queria 1", p2, err, ag.calls.Load())
	}
	// a conversa mudou: o resumo guardado não vale mais
	gravaConversa(t, conv, "faça a migration 0700", "agora os testes", "e o app")
	if p3, _ := m.RenewPreview(ctx, s.ID); p3.Cached || ag.calls.Load() != 2 {
		t.Fatalf("conversa nova deveria gerar resumo novo: %+v, chamadas=%d", p3, ag.calls.Load())
	}
	// o agente recebeu a conversa, o título e o primeiro pedido, não a tela
	if in := ag.vistos[0]; !strings.Contains(in, "Plano 07") || !strings.Contains(in, "Pedido: faça a migration 0700") {
		t.Errorf("entrada do agente incompleta:\n%s", in)
	}
}

func TestPreviewConcorrenteSoChamaOAgenteUmaVez(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ag := &resumidorFalso{fn: func(string) (string, float64, error) {
		time.Sleep(150 * time.Millisecond)
		return "resumo", 0.01, nil
	}}
	m, _, dir, _ := mgrRenovar(t, ag, nil)
	s := criaParada(t, m, dir, "Dois cliques", false)
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.RenewPreview(ctx, s.ID); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := ag.calls.Load(); n != 1 {
		t.Fatalf("o agente foi chamado %d vezes por 5 cliques simultâneos; queria 1 (gasto repetido)", n)
	}
}

func TestPreviewComAgenteQueFalhaCaiNoMecanicoETentaDeNovoDepois(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	falha := true
	ag := &resumidorFalso{fn: func(string) (string, float64, error) {
		if falha {
			return "", 0, errors.New("passou do tempo com o conteúdo secreto da conversa")
		}
		return "Agora com agente.", 0.003, nil
	}}
	m, _, dir, _ := mgrRenovar(t, ag, nil)
	s := criaParada(t, m, dir, "Agente instável", false)
	p, err := m.RenewPreview(ctx, s.ID)
	if err != nil || p.Source != api.SummaryMechanical || p.CostUSD != 0 || !strings.Contains(p.Summary, "faça a migration 0700") {
		t.Fatalf("preview com agente falho = %+v, %v; queria o mecânico", p, err)
	}
	if strings.Contains(p.Summary, "secreto") {
		t.Error("o motivo do erro do agente vazou para o texto do resumo")
	}
	falha = false
	p, _ = m.RenewPreview(ctx, s.ID)
	if p.Source != api.SummaryAgent || p.Cached || ag.calls.Load() != 2 {
		t.Fatalf("o mecânico guardado não pode impedir nova tentativa do agente: %+v (chamadas %d)", p, ag.calls.Load())
	}
}

func TestPreviewSemResumidorUsaMecanico(t *testing.T) {
	t.Parallel()
	m, _, dir, _ := mgrRenovar(t, nil, nil)
	s := criaParada(t, m, dir, "Sem agente configurado", false)
	p, err := m.RenewPreview(context.Background(), s.ID)
	if err != nil || p.Source != api.SummaryMechanical {
		t.Fatalf("preview = %+v, %v", p, err)
	}
}

func TestPreviewMascaraSegredoDoResumo(t *testing.T) {
	t.Parallel()
	ag := &resumidorFalso{fn: func(string) (string, float64, error) {
		return "use a chave sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 no deploy", 0, nil
	}}
	m, _, dir, _ := mgrRenovar(t, ag, nil)
	s := criaParada(t, m, dir, "Com segredo", false)
	p, _ := m.RenewPreview(context.Background(), s.ID)
	if strings.Contains(p.Summary, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		t.Fatalf("segredo no resumo: %q", p.Summary)
	}
}

// Defeito nomeado: renovar no meio de um turno resumia uma conversa que ainda estava mudando.
func TestRenovarSessaoNoMeioDeTurnoDa409(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, dir, _ := mgrRenovar(t, agenteOK(), nil)
	r := req(dir)
	r.Prompt = "trabalhe nisto"
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ativa", func() bool { return statusOf(m, s.ID) == "ativa" })
	if _, err := m.RenewPreview(ctx, s.ID); !errors.Is(err, ErrBusy) {
		t.Errorf("preview em sessão ativa = %v, queria ErrBusy", err)
	}
	if _, _, err := m.Renew(ctx, s.ID, api.RenewRequest{Summary: "x"}, "k1", "h"); !errors.Is(err, ErrBusy) {
		t.Errorf("renew em sessão ativa = %v, queria ErrBusy", err)
	}
	if _, err := m.RenewPreview(ctx, "nao-existe"); !errors.Is(err, ErrNotFound) {
		t.Errorf("preview de sessão inexistente = %v, queria ErrNotFound", err)
	}
}

func TestRenovarValidaEntrada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, dir, _ := mgrRenovar(t, agenteOK(), nil)
	s := criaParada(t, m, dir, "Validar", false)
	casos := []struct {
		nome, chave, resumo string
	}{
		{"sem Idempotency-Key", "", "texto"},
		{"chave só com espaço", "   ", "texto"},
		{"resumo vazio", "k", ""},
		{"resumo só espaço", "k", " \n\t "},
		{"resumo acima de 20000", "k", strings.Repeat("a", 20001)},
	}
	for _, c := range casos {
		_, _, err := m.Renew(ctx, s.ID, api.RenewRequest{Summary: c.resumo}, c.chave, "h")
		var inv *InvalidError
		if !errors.As(err, &inv) {
			t.Errorf("%s: erro = %v, queria InvalidError", c.nome, err)
		}
	}
	all, _ := m.List(ctx, Filter{})
	if len(all) != 1 {
		t.Fatalf("pedidos inválidos abriram sessão: %d sessões", len(all))
	}
}

func TestRenovarAbreSessaoNovaEMantemAAntigaIntacta(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, st, dir, _ := mgrRenovar(t, agenteOK(), nil)
	velha := criaParada(t, m, dir, "Plano 07", false)
	texto := "Objetivo: continuar.\nEditei isto à mão."
	nova, existed, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: texto}, "chave-1", "h1")
	if err != nil || existed {
		t.Fatalf("Renew = %+v, %v, %v", nova, existed, err)
	}
	if nova.ID == velha.ID || nova.RenewedFrom == nil || *nova.RenewedFrom != velha.ID {
		t.Fatalf("a nova deveria nascer da antiga: %+v", nova)
	}
	if nova.Title != "Plano 07 (renovada)" || nova.Folder != velha.Folder || nova.Model != velha.Model || nova.Account != velha.Account || nova.ParentID != nil {
		t.Errorf("campos da nova: %+v", nova)
	}
	// o texto aprovado (editado) é o primeiro pedido da nova e o resumo da antiga
	got, _ := st.GetSession(ctx, nova.ID)
	if got.FirstPrompt != texto {
		t.Errorf("primeiro pedido da nova = %q", got.FirstPrompt)
	}
	if v, _ := st.GetSession(ctx, velha.ID); v.Summary != texto || v.EndedAt != nil || v.Status != "parada" {
		t.Errorf("a antiga não podia mudar além do resumo: %+v", v)
	}
	// o evento "created" da nova diz de onde veio
	evs, _ := st.Events(ctx, nova.ID)
	var achou bool
	for _, e := range evs {
		if e.Type == "created" && strings.Contains(e.Data, velha.ID) {
			achou = true
		}
	}
	if !achou {
		t.Errorf("sem evento created com renewed_from: %+v", evs)
	}
}

// Defeito nomeado: repetir o pedido (duplo clique, rede lenta) abria duas sessões.
func TestRenovarComAMesmaChaveNaoAbreSegundaSessao(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, dir, _ := mgrRenovar(t, agenteOK(), nil)
	velha := criaParada(t, m, dir, "Repetido", false)
	a, ex1, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: "texto"}, "mesma", "h")
	if err != nil || ex1 {
		t.Fatal(a, ex1, err)
	}
	b, ex2, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: "texto"}, "mesma", "h")
	if err != nil || !ex2 || b.ID != a.ID {
		t.Fatalf("repetição = %+v, %v, %v; queria a mesma sessão com replay", b, ex2, err)
	}
	if _, _, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: "outro texto"}, "mesma", "h2"); !errors.Is(err, ErrIdemConflict) {
		t.Errorf("mesma chave com outro corpo = %v, queria ErrIdemConflict", err)
	}
	if all, _ := m.List(ctx, Filter{}); len(all) != 2 {
		t.Fatalf("%d sessões; queria 2 (a antiga e uma nova)", len(all))
	}
}

func TestRenovarEmParaleloComAMesmaChaveAbreUmaSo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, dir, _ := mgrRenovar(t, agenteOK(), nil)
	velha := criaParada(t, m, dir, "Paralelo", false)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: "texto"}, "k-par", "h"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if all, _ := m.List(ctx, Filter{}); len(all) != 2 {
		t.Fatalf("%d sessões depois de 6 pedidos simultâneos; queria 2", len(all))
	}
}

func filhas(t *testing.T, m *Manager, dir string, pai api.Session, n int) []api.Session {
	t.Helper()
	var out []api.Session
	for i := 0; i < n; i++ {
		r := req(dir)
		r.Title, r.ParentID = fmt.Sprintf("executora %d", i), &pai.ID
		f, _, err := m.Create(context.Background(), r, "", "")
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

func TestRenovarOrquestradoraMarcaANovaEReparentaSoSeEscolhido(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, st, dir, _ := mgrRenovar(t, agenteOK(), nil)
	velha := criaParada(t, m, dir, "Orquestradora A", true)
	kids := filhas(t, m, dir, velha, 3)

	// o preview mostra as executoras vivas dentro do texto (o dono vê e edita), mas não as guarda no resumo
	p, err := m.RenewPreview(ctx, velha.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range kids {
		if !strings.Contains(p.Summary, k.ID) {
			t.Errorf("preview sem a executora %s", k.ID)
		}
	}
	if v, _ := st.GetSession(ctx, velha.ID); strings.Contains(v.Summary, kids[0].ID) {
		t.Error("a lista de executoras não deveria ficar no resumo guardado")
	}

	// sem reparentar: as executoras continuam com a mãe antiga
	n1, _, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: p.Summary}, "orq-1", "h1")
	if err != nil || !n1.Orchestrator || n1.ParentID != nil {
		t.Fatalf("Renew = %+v, %v; queria orquestradora sem mãe", n1, err)
	}
	for _, k := range kids {
		if x, _ := st.GetSession(ctx, k.ID); x.ParentID == nil || *x.ParentID != velha.ID {
			t.Fatalf("executora %s mudou de mãe sem o dono pedir: %v", k.ID, x.ParentID)
		}
	}

	// reparentando: as 3 vão para a nova
	n2, _, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: p.Summary, ReparentChildren: true}, "orq-2", "h2")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range kids {
		if x, _ := st.GetSession(ctx, k.ID); x.ParentID == nil || *x.ParentID != n2.ID {
			t.Fatalf("executora %s deveria estar na nova: %v", k.ID, x.ParentID)
		}
	}
	// a antiga, sem executoras vivas, já pode ser encerrada
	if err := m.End(ctx, velha.ID); err != nil {
		t.Errorf("encerrar a antiga depois de reparentar: %v", err)
	}
}

func TestRenovarReparentarAcimaDoLimiteDesfazATudoEPermiteTentarDeNovo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, st, dir, _ := mgrRenovar(t, agenteOK(), func(o *Options) { o.MaxChildren = 2 })
	// 3 executoras vivas: o limite de 2 é do manager, então criar a 3ª exige subir o limite só nesta etapa
	velha := criaParada(t, m, dir, "Orquestradora cheia", true)
	_ = filhas(t, m, dir, velha, 2)
	m.opt.MaxChildren = 3
	_ = filhas(t, m, dir, velha, 1)
	m.opt.MaxChildren = 2

	_, _, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: "texto", ReparentChildren: true}, "cheia", "h")
	var inv *InvalidError
	if !errors.As(err, &inv) {
		t.Fatalf("Renew acima do limite = %v, queria InvalidError", err)
	}
	// nada ficou pela metade: nenhuma sessão nova viva, nenhuma executora mudou de mãe
	for _, x := range mustList(t, m) {
		if x.RenewedFrom != nil && x.Status != "encerrada" {
			t.Errorf("sobrou sessão nova viva: %+v", x)
		}
	}
	vivas, _ := st.ListAlive(ctx)
	for _, x := range vivas {
		if x.ParentID != nil && *x.ParentID != velha.ID {
			t.Errorf("executora %s saiu da mãe antiga", x.ID)
		}
	}
	// a mesma chave pode tentar de novo, agora sem reparentar
	n, existed, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: "texto"}, "cheia", "h")
	if err != nil || existed || n.ID == "" {
		t.Fatalf("nova tentativa com a mesma chave = %+v, %v, %v", n, existed, err)
	}
}

func mustList(t *testing.T, m *Manager) []api.Session {
	t.Helper()
	all, err := m.List(context.Background(), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestHistoricoEBuscaPeloManager(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, dir, _ := mgrRenovar(t, agenteOK(), nil)
	var ids []string
	for i := 0; i < 5; i++ {
		s := criaParada(t, m, dir, fmt.Sprintf("Tarefa de câmeras %d", i), false)
		ids = append(ids, s.ID)
		if err := m.End(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
	}
	vivaID := criaParada(t, m, dir, "Câmeras ainda viva", false).ID
	h, err := m.History(ctx, "", 3, "")
	if err != nil || len(h.Items) != 3 || h.NextCursor == nil {
		t.Fatalf("história = %+v, %v", h, err)
	}
	h2, _ := m.History(ctx, "", 3, *h.NextCursor)
	if len(h2.Items) != 2 || h2.NextCursor != nil {
		t.Fatalf("2ª página = %+v", h2)
	}
	for _, it := range append(h.Items, h2.Items...) {
		if it.SessionID == vivaID {
			t.Error("sessão viva no histórico")
		}
		if it.Summary != nil {
			t.Errorf("sessão sem resumo deveria ter summary null: %q", *it.Summary)
		}
	}
	// a busca global enxerga vivas e encerradas; o histórico só as encerradas
	s, err := m.Search(ctx, "camera", 20)
	if err != nil {
		t.Fatal(err)
	}
	_ = s
	s, err = m.Search(ctx, "câmeras", 20)
	if err != nil || len(s.Items) != 6 {
		t.Fatalf("busca = %d itens, %v; queria 6 (5 encerradas + 1 viva)", len(s.Items), err)
	}
	for _, q := range []string{"", "   ", `"*()`} {
		var bq *store.ErrBadQuery
		if _, err := m.Search(ctx, q, 20); !errors.As(err, &bq) {
			t.Errorf("busca %q = %v, queria ErrBadQuery", q, err)
		}
	}
	if _, err := m.History(ctx, "", 3, "lixo!"); !errors.Is(err, store.ErrBadCursor) {
		t.Errorf("cursor lixo = %v", err)
	}
	_ = ids
}

func TestLinhaDoTempoSoDeOrquestradoraEPaginaEstavel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, dir, _ := mgrRenovar(t, agenteOK(), func(o *Options) {
		agora := time.Now().UTC()
		o.Series = func(_ context.Context, _ string, _ time.Time) ([]CostPoint, error) {
			return []CostPoint{{At: agora.Add(-time.Hour), CostUSD: 0.5}, {At: agora.Add(time.Hour), CostUSD: 4}}, nil
		}
	})
	solo := criaParada(t, m, dir, "Normal", false)
	if _, err := m.Timeline(ctx, solo.ID, 10, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("timeline de sessão comum = %v, queria ErrNotFound", err)
	}
	if _, err := m.Timeline(ctx, "nao-existe", 10, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("timeline de inexistente = %v", err)
	}
	orq := criaParada(t, m, dir, "Orquestradora", true)
	ks := filhas(t, m, dir, orq, 3)
	if err := m.End(ctx, ks[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Renew(ctx, orq.ID, api.RenewRequest{Summary: "texto"}, "tl", "h"); err != nil {
		t.Fatal(err)
	}

	var todos []api.TimelineItem
	cursor := ""
	for pag := 0; pag < 20; pag++ {
		l, err := m.Timeline(ctx, orq.ID, 2, cursor)
		if err != nil {
			t.Fatal(err)
		}
		todos = append(todos, l.Items...)
		if l.NextCursor == nil {
			break
		}
		cursor = *l.NextCursor
	}
	var tipos []string
	vistos := map[int64]bool{}
	var ultimo int64
	var custo float64
	for _, it := range todos {
		if vistos[it.ID] || it.ID <= ultimo {
			t.Fatalf("paginação repetiu ou desordenou o evento %d", it.ID)
		}
		vistos[it.ID], ultimo = true, it.ID
		if it.CostUSD < custo {
			t.Errorf("o custo acumulado diminuiu: %v depois de %v", it.CostUSD, custo)
		}
		custo = it.CostUSD
		if it.Label == "" || it.State == "" {
			t.Errorf("item sem rótulo ou estado: %+v", it)
		}
		tipos = append(tipos, it.Type)
	}
	// o ponto de custo de uma hora no futuro não entra; o de uma hora atrás entra em todos
	if custo != 0.5 {
		t.Errorf("custo acumulado final = %v, queria 0.5", custo)
	}
	conta := map[string]int{}
	for _, ty := range tipos {
		conta[ty]++
	}
	// orquestradora + 3 executoras criadas, 1 encerrada (ended). A sessão renovada é nova raiz, fora desta árvore.
	if conta["created"] != 4 || conta["ended"] != 1 {
		t.Errorf("tipos = %v", conta)
	}
	// a árvore da sessão renovada mostra a origem no rótulo
	nova := ""
	for _, x := range mustList(t, m) {
		if x.RenewedFrom != nil {
			nova = x.ID
		}
	}
	l, err := m.Timeline(ctx, nova, 10, "")
	if err != nil || len(l.Items) == 0 || l.Items[0].Type != "renewed" || !strings.Contains(l.Items[0].Label, "renovada") {
		t.Fatalf("timeline da renovada = %+v, %v", l, err)
	}
	if _, err := m.Timeline(ctx, orq.ID, 10, "abc"); !errors.Is(err, store.ErrBadCursor) {
		t.Errorf("cursor inválido = %v", err)
	}
}

// Defeito nomeado: criar sessão com a mesma Idempotency-Key (replay) gravava o evento "created" de novo.
func TestReplayNaoDuplicaOEventoCreated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, st, dir, _ := mgrRenovar(t, agenteOK(), nil)
	r := req(dir)
	a, _, err := m.Create(ctx, r, "chave-x", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, existed, _ := m.Create(ctx, r, "chave-x", "hash"); !existed {
		t.Fatal("deveria ser replay")
	}
	n := 0
	evs, _ := st.Events(ctx, a.ID)
	for _, e := range evs {
		if e.Type == "created" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d eventos created, queria 1", n)
	}
}

func TestPrimeiroPedidoMascaraSegredoEGuardaSoOPrimeiro(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, st, dir, _ := mgrRenovar(t, nil, nil)
	r := req(dir)
	r.Prompt = "use a chave sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 para entrar"
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetSession(ctx, s.ID)
	if strings.Contains(got.FirstPrompt, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") || got.FirstPrompt == "" {
		t.Fatalf("primeiro pedido = %q", got.FirstPrompt)
	}
	first := got.FirstPrompt
	waitFor(t, "viva", func() bool { x, _ := m.Get(ctx, s.ID); return x.Status != "" })
	_ = m.Input(ctx, s.ID, "segundo pedido")
	if got, _ = st.GetSession(ctx, s.ID); got.FirstPrompt != first {
		t.Fatalf("o primeiro pedido foi sobrescrito: %q", got.FirstPrompt)
	}
}

// Defeito nomeado (revisão 67C): com o chat como padrão, renovar uma sessão aberta em terminal DE PROPÓSITO a reabria em chat.
func TestRenovarMantemOModoTerminalDaSessaoAntiga(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	conv := filepath.Join(t.TempDir(), "conversa.jsonl")
	gravaConversa(t, conv, "faça a migration 0700", "agora os testes")
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		o.Summarizer = agenteOK()
		o.Transcript = func(store.Session) string { return conv }
		o.ChatEnabled = true
		o.ChatAsker = newFakeAsker()
		o.ChatPadrao = func() error { return nil } // o padrão de sessão nova é chat
	})
	r := req(dir)
	r.Mode = api.ModeTerminal
	velha, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "parada", func() bool { return statusOf(m, velha.ID) == "parada" })
	nova, _, err := m.Renew(ctx, velha.ID, api.RenewRequest{Summary: "continuar"}, "chave-modo", "h-modo")
	if err != nil {
		t.Fatal(err)
	}
	if nova.Mode != api.ModeTerminal {
		t.Fatalf("a renovada devia ficar em terminal como a antiga, ficou %q", nova.Mode)
	}
}
