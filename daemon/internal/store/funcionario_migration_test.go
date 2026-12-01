package store

import (
	"context"
	"testing"
)

// Plano 63: a 4800 sobe em banco vazio, os CHECKs seguram o contrato (analista sem teto, estado inválido, caderno > 2 KB) e
// descer e subir de novo é repetível.
func TestMigration4800FuncionariosUpDownUp(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) error { _, err := s.DB().ExecContext(ctx, q, args...); return err }
	base := `INSERT INTO funcionario(id, nome, tipo, teto_execucao_usd, criado_em, atualizado_em) VALUES (?,?,?,?, '2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`
	if err := exec(base, "f1", "Coletor", "script", 0); err != nil {
		t.Fatalf("script sem teto deveria valer: %v", err)
	}
	if err := exec(base, "f2", "Analista", "analista", 0); err == nil {
		t.Error("analista com teto_execucao_usd = 0 deveria ser recusado pelo CHECK")
	}
	if err := exec(base, "f3", "Coletor", "script", 0); err == nil {
		t.Error("nome duplicado deveria ser recusado (UNIQUE)")
	}
	if err := exec(base, "f4", "Outro", "robo", 0); err == nil {
		t.Error("tipo desconhecido deveria ser recusado")
	}
	big := make([]byte, 2049)
	for i := range big {
		big[i] = 'a'
	}
	if err := exec(`INSERT INTO funcionario_caderno(id, funcionario_id, criado_em, origem, texto) VALUES ('c1','f1','2026-01-01T00:00:00Z','dono',?)`, string(big)); err == nil {
		t.Error("entrada de caderno com mais de 2 KB deveria ser recusada")
	}
	if v, err := s.GetMeta(ctx, "funcionario:teto_global_mes_usd"); err != nil || v != "15" {
		t.Errorf("teto global padrão = %q (%v), quer 15", v, err)
	}
	ms, _ := LoadMigrations()
	n := 0
	for _, m := range ms {
		if m.Version >= 4800 {
			n++
		}
	}
	if err := s.Down(ctx, n); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["funcionario"] {
		t.Fatal("down deveria remover as tabelas de funcionários")
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up depois do down: %v", err)
	}
	if !tables(t, s)["funcionario_execucao"] {
		t.Fatal("up repetido deveria recriar as tabelas")
	}
}
