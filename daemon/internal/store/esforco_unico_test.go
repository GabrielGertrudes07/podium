package store

import (
	"context"
	"sync"
	"testing"
)

// Plano 52: o esforço é uma linha única por (orquestradora, slug), mesmo com adoções simultâneas, e a migration 5000 não mexe nos existentes.

func TestInsertEffortConcorrenteGeraUmaLinhaSo(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	esforcoComMae(t, s, "mae-1", "ja-existe")
	now := Now()
	const n = 24
	ids := make([]string, n)
	criados := make([]bool, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e, novo, err := s.InsertEffort(ctx, Effort{ID: "id-" + string(rune('a'+i)), OrchestratorID: "mae-1", Slug: "novo", Title: "novo", State: "executando", CreatedAt: now, UpdatedAt: now})
			if err != nil {
				t.Error(err)
				return
			}
			ids[i], criados[i] = e.ID, novo
		}()
	}
	wg.Wait()
	l, err := s.ListEffortsBySlug(ctx, "novo")
	if err != nil || len(l) != 1 {
		t.Fatalf("linhas = %+v, %v; queria 1", l, err)
	}
	quantos := 0
	for i := range ids {
		if ids[i] != l[0].ID {
			t.Fatalf("a chamada %d devolveu %q, a linha é %q", i, ids[i], l[0].ID)
		}
		if criados[i] {
			quantos++
		}
	}
	if quantos != 1 {
		t.Fatalf("%d chamadas disseram ter criado a linha, queria 1", quantos)
	}
}

func TestMigration5000AplicadaDepoisDasOutrasPreservaEsforcosExistentes(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	esforcoComMae(t, s, "mae-1", "vivo")
	antes, err := s.GetEffortBySlug(ctx, "mae-1", "vivo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertEffortPlano(ctx, EffortPlano{EffortID: antes.ID, N: 1, Title: "t", Done: "d", Path: "/x/01-a.md", CreatedAt: Now()}); err != nil {
		t.Fatal(err)
	}
	// banco de produção antes do plano 52: tudo aplicado, menos a 5000 (a ordem das versões não importa: Migrate aplica o que falta)
	if _, err := s.db.ExecContext(ctx, `DROP TABLE effort_plano`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM schema_migration WHERE version IN (5000, 9971)`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	depois, err := s.GetEffortBySlug(ctx, "mae-1", "vivo")
	if err != nil || depois.ID != antes.ID || depois.State != antes.State || depois.Version != antes.Version || depois.OrchestratorID != antes.OrchestratorID {
		t.Fatalf("o up mexeu no esforço: antes %+v, depois %+v, %v", antes, depois, err)
	}
	if ps, err := s.EffortPlanos(ctx, antes.ID); err != nil || len(ps) != 0 {
		t.Fatalf("a tabela volta vazia: %+v, %v", ps, err)
	}
}
