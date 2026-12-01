package store

// Plano 07: histórico paginado, busca (FTS5), Reindex, Reparent e linha do tempo no armazenamento.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func openMigrated(t *testing.T) *Store {
	t.Helper()
	s, _ := open(t)
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func insertEnded(t *testing.T, s *Store, id, title, endedAt string) {
	t.Helper()
	ctx := context.Background()
	x := newSession(id)
	x.Title = title
	if _, _, err := s.InsertSession(ctx, x, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarkEnded(ctx, id, "dono encerrou", endedAt); err != nil {
		t.Fatal(err)
	}
}

// Defeito nomeado: paginar o histórico repetia ou pulava sessões com o mesmo ended_at.
func TestHistoricoPaginaSemRepetirNemPular(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	for i := 0; i < 130; i++ {
		// 10 instantes distintos: 13 sessões por instante, então o desempate por id é o que sustenta a ordem
		insertEnded(t, s, fmt.Sprintf("s%03d", i), fmt.Sprintf("Sessão %d", i), fmt.Sprintf("2026-11-28T10:%02d:00Z", i%10))
	}
	// sessão viva e sessão parada não entram no histórico
	if _, _, err := s.InsertSession(ctx, newSession("viva"), "", ""); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var order []string
	cursor, pages := "", 0
	for {
		p, err := s.History(ctx, "", 20, cursor)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, x := range p.Items {
			if seen[x.ID] {
				t.Fatalf("sessão %s apareceu duas vezes", x.ID)
			}
			seen[x.ID] = true
			order = append(order, x.ID)
		}
		if p.Next == "" {
			break
		}
		if len(p.Items) != 20 {
			t.Fatalf("página cheia esperada, veio %d", len(p.Items))
		}
		cursor = p.Next
	}
	if len(seen) != 130 || pages != 7 || seen["viva"] {
		t.Fatalf("vistas=%d páginas=%d viva=%v; queria 130, 7 e false", len(seen), pages, seen["viva"])
	}
	// ordem: ended_at decrescente (minuto 09 primeiro), depois id decrescente
	if order[0] != "s129" || order[1] != "s119" {
		t.Fatalf("ordem inicial = %v", order[:3])
	}
	// inserir uma sessão encerrada nova entre duas páginas não faz repetir item da página seguinte
	p1, _ := s.History(ctx, "", 20, "")
	insertEnded(t, s, "zz-nova", "Chegou no meio", "2026-11-28T10:30:00Z")
	p2, _ := s.History(ctx, "", 20, p1.Next)
	for _, x := range p2.Items {
		for _, y := range p1.Items {
			if x.ID == y.ID {
				t.Fatalf("%s repetiu depois de uma inserção no meio da paginação", x.ID)
			}
		}
	}
}

func TestHistoricoCursorInvalido(t *testing.T) {
	s := openMigrated(t)
	for _, c := range []string{"!!!", "YWJj", "fHg"} { // lixo, "abc" sem barra, "|x"
		if _, err := s.History(context.Background(), "", 20, c); !errors.Is(err, ErrBadCursor) {
			t.Errorf("cursor %q: erro = %v, queria ErrBadCursor", c, err)
		}
	}
}

func TestFTSQueryEntradaHostil(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	insertEnded(t, s, "a1", "Plano 07 do Podium", "2026-11-28T10:00:00Z")
	cases := []struct {
		name, in, want string
		bad            bool
	}{
		{"normal", "plano 07", `"plano"* "07"*`, false},
		{"aspas viram separador", `pla"no`, `"pla"* "no"*`, false},
		{"asterisco e dois pontos", `title:* OR x*`, `"title"* "OR"* "x"*`, false},
		{"NEAR não vira operador", `NEAR(a b)`, `"NEAR"* "a"* "b"*`, false},
		{"menos e circunflexo", `-plano ^07`, `"plano"* "07"*`, false},
		{"vazio", ``, ``, true},
		{"só espaço", `   `, ``, true},
		{"só símbolos", `"*()-^:`, ``, true},
		{"gigante", strings.Repeat("a", 201), ``, true},
	}
	for _, c := range cases {
		got, err := FTSQuery(c.in)
		var bq *ErrBadQuery
		if c.bad {
			if !errors.As(err, &bq) {
				t.Errorf("%s: queria ErrBadQuery, veio %q, %v", c.name, got, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: FTSQuery(%q) = %q, %v; queria %q", c.name, c.in, got, err, c.want)
			continue
		}
		// o parser do FTS5 aceita o resultado: nunca dá erro de sintaxe
		if _, err := s.Search(ctx, got, 5); err != nil {
			t.Errorf("%s: o FTS5 recusou %q: %v", c.name, got, err)
		}
	}
	// palavras demais são cortadas em 12
	got, _ := FTSQuery(strings.Repeat("ab ", 30))
	if n := strings.Count(got, "*"); n != 12 {
		t.Errorf("termos = %d, queria 12", n)
	}
}

func TestBuscaAchaPorTituloPrimeiroPedidoEResumoEPrefixo(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	insertEnded(t, s, "a1", "Importar clientes", "2026-11-28T10:00:00Z")
	insertEnded(t, s, "a2", "Outra coisa", "2026-11-28T10:01:00Z")
	insertEnded(t, s, "a3", "Mais uma", "2026-11-28T10:02:00Z")
	if err := s.SetFirstPromptIfEmpty(ctx, "a2", "preciso migrar o banco de câmeras"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFirstPromptIfEmpty(ctx, "a2", "SEGUNDO pedido não pode vencer"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSummary(ctx, "a3", "Decidimos usar idempotência no webhook do ERP"); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{"import": "a1", "camer": "a2", "webhook erp": "a3", "câmeras": "a2"} {
		fts, _ := FTSQuery(q)
		hits, err := s.Search(ctx, fts, 10)
		if err != nil || len(hits) != 1 || hits[0].Session.ID != want {
			t.Errorf("busca %q = %v, %v; queria só %s", q, hits, err, want)
			continue
		}
		if !strings.Contains(hits[0].Snippet, "«") {
			t.Errorf("busca %q: snippet sem marca: %q", q, hits[0].Snippet)
		}
	}
	if x, _ := s.GetSession(ctx, "a2"); x.FirstPrompt != "preciso migrar o banco de câmeras" {
		t.Errorf("o primeiro pedido foi sobrescrito: %q", x.FirstPrompt)
	}
	// trocar o título atualiza o índice (trigger)
	if err := s.Rename(ctx, "a1", "Exportar pedidos", "2026-11-28T11:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if fts, _ := FTSQuery("import"); true {
		if hits, _ := s.Search(ctx, fts, 10); len(hits) != 0 {
			t.Errorf("título antigo ainda indexado: %v", hits)
		}
	}
	// o histórico também filtra pela busca
	fts, _ := FTSQuery("exportar")
	p, err := s.History(ctx, fts, 10, "")
	if err != nil || len(p.Items) != 1 || p.Items[0].ID != "a1" {
		t.Errorf("histórico filtrado = %v, %v", p.Items, err)
	}
}

func TestReindexIdempotente(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	for i := 0; i < 5; i++ {
		insertEnded(t, s, fmt.Sprintf("r%d", i), "Reindexar isto", "2026-11-28T10:00:00Z")
	}
	// apaga o índice na mão: simula o banco vindo de antes da 0700
	if _, err := s.db.Exec(`DELETE FROM session_search`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		n, err := s.Reindex(ctx)
		if err != nil || n != 5 {
			t.Fatalf("Reindex #%d = %d, %v", i, n, err)
		}
	}
	fts, _ := FTSQuery("reindexar")
	hits, err := s.Search(ctx, fts, 50)
	if err != nil || len(hits) != 5 {
		t.Fatalf("depois de 3 Reindex: %d achados (%v); queria 5 sem duplicar", len(hits), err)
	}
}

func TestReparentTudoOuNada(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	for _, id := range []string{"velha", "nova", "k1", "k2"} {
		x := newSession(id)
		if strings.HasPrefix(id, "k") {
			x.ParentID = ptrs("velha")
		}
		if _, _, err := s.InsertSession(ctx, x, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.MarkEnded(ctx, "k2", "terminou", "2026-11-28T11:00:00Z"); err != nil {
		t.Fatal(err)
	}
	// k2 já morreu: o lote inteiro falha e k1 continua na mãe antiga
	if err := s.Reparent(ctx, []string{"k1", "k2"}, "nova", "2026-11-28T12:00:00Z"); err == nil {
		t.Fatal("Reparent com executora morta deveria falhar")
	}
	if x, _ := s.GetSession(ctx, "k1"); x.ParentID == nil || *x.ParentID != "velha" {
		t.Fatalf("k1 mudou de mãe apesar da falha: %+v", x.ParentID)
	}
	if err := s.Reparent(ctx, []string{"k1"}, "nova", "2026-11-28T12:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if x, _ := s.GetSession(ctx, "k1"); *x.ParentID != "nova" {
		t.Fatalf("k1 deveria estar na nova: %v", *x.ParentID)
	}
}

func ptrs(s string) *string { return &s }

func TestTimelineEventsOrdemEPaginacaoEstavel(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	o := newSession("orq")
	o.Orchestrator = true
	k := newSession("kid")
	k.ParentID = ptrs("orq")
	outra := newSession("fora")
	for _, x := range []Session{o, k, outra} {
		if _, _, err := s.InsertSession(ctx, x, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 7; i++ {
		sid := []string{"orq", "kid", "fora"}[i%3]
		if err := s.AddEvent(ctx, sid, "status", fmt.Sprintf(`{"status":"ativa","n":%d}`, i), "2026-11-28T10:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	var ids []int64
	var after int64
	for {
		rows, err := s.TimelineEvents(ctx, "orq", after, 3)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 0 {
			break
		}
		for _, r := range rows {
			if r.SessionID == "fora" {
				t.Fatalf("evento de sessão fora da árvore: %+v", r)
			}
			ids = append(ids, r.ID)
		}
		after = rows[len(rows)-1].ID
	}
	if len(ids) != 5 { // 7 eventos: 3 de orq, 2 de kid, 2 de fora
		t.Fatalf("eventos = %d (%v), queria 5", len(ids), ids)
	}
	for i := 1; i < len(ids); i++ {
		if ids[i] <= ids[i-1] {
			t.Fatalf("ids fora de ordem: %v", ids)
		}
	}
}

func TestPreviewNaoSobrescreveResumoAprovadoPeloDono(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	insertEnded(t, s, "q1", "Aprovada", "2026-11-28T10:00:00Z")
	if err := s.PutPreview(ctx, "q1", Preview{InputHash: "h1", Summary: "do agente", Source: "agent"}, "2026-11-28T11:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSummary(ctx, "q1", "texto editado pelo dono"); err != nil {
		t.Fatal(err)
	}
	if err := s.PutPreview(ctx, "q1", Preview{InputHash: "h2", Summary: "novo do agente", Source: "agent"}, "2026-11-28T12:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if x, _ := s.GetSession(ctx, "q1"); x.Summary != "texto editado pelo dono" {
		t.Fatalf("o preview pisou no resumo aprovado: %q", x.Summary)
	}
	if p, _, _ := s.GetPreview(ctx, "q1"); p.Summary != "novo do agente" {
		t.Fatalf("o preview em si deveria ser atualizado: %q", p.Summary)
	}
}

func TestFTSQueryMantemMarcaCombinante(t *testing.T) {
	q, err := FTSQuery("ac\u0327a\u0303o") // "ação" decomposto (NFD)
	if err != nil || q != "\"ac\u0327a\u0303o\"*" {
		t.Fatalf("q = %q, %v", q, err)
	}
}

func TestPreviewGuardaESubstituiEAtualizaResumo(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	insertEnded(t, s, "p1", "Com preview", "2026-11-28T10:00:00Z")
	if _, ok, _ := s.GetPreview(ctx, "p1"); ok {
		t.Fatal("não deveria haver preview ainda")
	}
	if err := s.PutPreview(ctx, "p1", Preview{InputHash: "h1", Summary: "um", Source: "agent", CostUSD: 0.002}, "2026-11-28T11:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := s.PutPreview(ctx, "p1", Preview{InputHash: "h2", Summary: "dois", Source: "mechanical"}, "2026-11-28T11:05:00Z"); err != nil {
		t.Fatal(err)
	}
	p, ok, err := s.GetPreview(ctx, "p1")
	if err != nil || !ok || p.InputHash != "h2" || p.Summary != "dois" || p.Source != "mechanical" {
		t.Fatalf("preview = %+v, %v, %v", p, ok, err)
	}
	if x, _ := s.GetSession(ctx, "p1"); x.Summary != "dois" {
		t.Fatalf("o resumo da sessão deveria acompanhar o preview: %q", x.Summary)
	}
}
