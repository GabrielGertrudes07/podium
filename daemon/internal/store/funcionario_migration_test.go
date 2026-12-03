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

// Plano 139: a 9960 cria a tabela de passos com os CHECKs do contrato (ordem ≥ 1, tipo conhecido, chave única por execução), apaga os
// passos junto com a execução e desce/sobe sem tocar nas execuções.
func TestMigration9960PassosUpDownUp(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) error { _, err := s.DB().ExecContext(ctx, q, args...); return err }
	if err := exec(`INSERT INTO funcionario(id, nome, tipo, teto_execucao_usd, criado_em, atualizado_em) VALUES ('f1','Leitor','script',0,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, estado) VALUES ('e1','f1',1,'k1','manual','entregue')`); err != nil {
		t.Fatal(err)
	}
	passo := `INSERT INTO funcionario_execucao_passo(execucao_id, ordem, tipo, nome, iniciou_em) VALUES (?,?,?,?, '2026-01-01T00:00:00Z')`
	if err := exec(passo, "e1", 1, "ferramenta", "WebSearch"); err != nil {
		t.Fatalf("passo válido: %v", err)
	}
	if err := exec(passo, "e1", 1, "ferramenta", "WebFetch"); err == nil {
		t.Error("ordem repetida na mesma execução deveria ser recusada")
	}
	if err := exec(passo, "e1", 0, "ferramenta", "WebFetch"); err == nil {
		t.Error("ordem 0 deveria ser recusada")
	}
	if err := exec(passo, "e1", 2, "robo", "WebFetch"); err == nil {
		t.Error("tipo desconhecido deveria ser recusado")
	}
	if err := exec(`UPDATE funcionario_execucao_passo SET custo_usd = -1`); err == nil {
		t.Error("custo negativo deveria ser recusado")
	}
	if err := exec(`DELETE FROM funcionario_execucao WHERE id = 'e1'`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario_execucao_passo`).Scan(&n); err != nil || n != 0 {
		t.Errorf("passos órfãos após apagar a execução: n=%d err=%v", n, err)
	}
	if err := s.Down(ctx, 7); err != nil { // 9980, 9971, 9970, 9964, 9963, 9962 e 9960 (a 9960 já não é a última)
		t.Fatal(err)
	}
	if tables(t, s)["funcionario_execucao_passo"] {
		t.Fatal("down deveria remover a tabela de passos")
	}
	if !tables(t, s)["funcionario_execucao"] {
		t.Fatal("down da 9960 não pode tocar nas execuções")
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up depois do down: %v", err)
	}
	if !tables(t, s)["funcionario_execucao_passo"] {
		t.Fatal("up repetido deveria recriar a tabela")
	}
}
