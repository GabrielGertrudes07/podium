package store

import (
	"context"
	"testing"
)

// Plano 190: a 9971 acrescenta arquivos/recursos/depende_de/campos ao plano em arquivo. Down só tira as colunas; o plano e o resto ficam.
func TestMigration9971PlanoRecursosUpDownUp(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	esforcoComMae(t, s, "mae-190", "frente")
	ef, err := s.GetEffortBySlug(ctx, "mae-190", "frente")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"arquivos", "recursos", "depende_de", "campos"} {
		if !hasColumn(t, s, "effort_plano", c) {
			t.Fatalf("o up da 9971 devia criar effort_plano.%s", c)
		}
	}
	// grava o formato novo e lê de volta (lista vazia explícita "[]" é diferente de "não declarado" "")
	if _, err := s.UpsertEffortPlano(ctx, EffortPlano{EffortID: ef.ID, N: 1, Title: "novo", Done: "d", Path: "/x/01-a.md", CreatedAt: Now(),
		Arquivos: `["daemon/a/"]`, Recursos: `[]`, DependeDe: `[2]`, Campos: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertEffortPlano(ctx, EffortPlano{EffortID: ef.ID, N: 2, Title: "antigo", Done: "d", Path: "/x/02-b.md", CreatedAt: Now()}); err != nil {
		t.Fatal(err)
	}
	p1, err := s.EffortPlanoN(ctx, ef.ID, 1)
	if err != nil || p1.Arquivos != `["daemon/a/"]` || p1.Recursos != `[]` || p1.DependeDe != `[2]` || !p1.Campos {
		t.Fatalf("plano 1 lido = %+v, %v", p1, err)
	}
	p2, err := s.EffortPlanoN(ctx, ef.ID, 2)
	if err != nil || p2.Campos || p2.Recursos != "" || p2.Arquivos != "" || p2.DependeDe != "" {
		t.Fatalf("plano antigo devia voltar sem campos: %+v, %v", p2, err)
	}
	// reler o mesmo arquivo atualiza os campos (o .md é editado)
	if _, err := s.UpsertEffortPlano(ctx, EffortPlano{EffortID: ef.ID, N: 2, Title: "antigo", Done: "d", Path: "/x/02-b.md", CreatedAt: Now(), Recursos: `["porta 1"]`, Campos: true}); err != nil {
		t.Fatal(err)
	}
	if p2, _ = s.EffortPlanoN(ctx, ef.ID, 2); !p2.Campos || p2.Recursos != `["porta 1"]` {
		t.Fatalf("a releitura do .md devia atualizar os campos: %+v", p2)
	}

	if err := s.Down(ctx, 2); err != nil { // a 9980 (plano 210, ajustes) é a última; depois dela a 9971
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9970 {
		t.Errorf("versão depois do down da 9971 = %d, quer 9970", v)
	}
	for _, c := range []string{"arquivos", "recursos", "depende_de", "campos"} {
		if hasColumn(t, s, "effort_plano", c) {
			t.Errorf("o down da 9971 devia tirar effort_plano.%s", c)
		}
	}
	var n int
	if err := s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM effort_plano WHERE effort_id=?`, ef.ID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("o down da 9971 não pode apagar os planos (n=%d, %v)", n, err)
	}
	if _, err := s.GetEffort(ctx, ef.ID); err != nil {
		t.Fatalf("o down da 9971 não pode tocar o esforço: %v", err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up depois do down: %v", err)
	}
	if p, err := s.EffortPlanoN(ctx, ef.ID, 1); err != nil || p.Campos || p.Recursos != "" {
		t.Fatalf("depois do down+up o plano volta como antigo (sem campos): %+v, %v", p, err)
	}
}
