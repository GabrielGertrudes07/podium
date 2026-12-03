package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir() // nunca o mesa.db do dono
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

func tables(t *testing.T, s *Store) map[string]bool {
	t.Helper()
	rows, err := s.db.Query(`SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[string]bool{}
	for rows.Next() {
		var n string
		rows.Scan(&n)
		m[n] = true
	}
	return m
}

func TestMigrationsTemUpEDownEFaixa(t *testing.T) {
	ms, err := LoadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) < 3 {
		t.Fatalf("esperava ao menos 3 migrations, vieram %d", len(ms))
	}
	for _, m := range ms {
		// 0001–0099: plano 01; 0500–0599: fila (plano 05); 0700–0799: histórico (plano 07); 1800–1899: motivo da parada (plano 18). O custo tem runner próprio (0600).
		if !(m.Version >= 1 && m.Version <= 99) && !(m.Version >= 500 && m.Version <= 599) && !(m.Version >= 700 && m.Version <= 799) && !(m.Version >= 900 && m.Version <= 999) && !(m.Version >= 1800 && m.Version <= 1899) && !(m.Version >= 2100 && m.Version <= 2199) && !(m.Version >= 2500 && m.Version <= 2599) && !(m.Version >= 3700 && m.Version <= 3799) && !(m.Version >= 4100 && m.Version <= 4199) && !(m.Version >= 4800 && m.Version <= 4899) && !(m.Version >= 5000 && m.Version <= 5099) && !(m.Version >= 5700 && m.Version <= 5799) && !(m.Version >= 5800 && m.Version <= 5899) && !(m.Version >= 5900 && m.Version <= 5949) && !(m.Version >= 5950 && m.Version <= 5999) && !(m.Version >= 6400 && m.Version <= 6499) && !(m.Version >= 6700 && m.Version <= 6799) && !(m.Version >= 7100 && m.Version <= 7399) && !(m.Version >= 9900 && m.Version <= 9999) { // 9980–9989: plano 210 (ajustes) está dentro de 9900–9999
			t.Errorf("migration %04d fora das faixas 0001–0099 (plano 01), 0500–0599 (plano 05) e 0700–0799 (plano 07) e 0900–0999 (plano 09) e 1800–1899 (plano 18) e 2100–2199 (plano 21) e 2500–2599 (plano 25) e 3700–3799 (plano 37) e 4100–4199 (plano 41) e 4800–4899 (plano 63) e 5000–5099 (plano 52) e 5700–5799 (plano 57) e 5800–5899 (plano 58) e 5900–5949 (plano 59B) e 5950–5999 (plano 59A) e 6400–6499 (plano 73) e 6700–6799 (plano 67) e 7100–7399 (plano 71, plano 14 e segredos no Podium) e 9900–9999 (plano 99)", m.Version)
		}
	}
}

func TestMigrateUpDownEUpDeNovo(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"session", "session_event", "meta", "idempotency", "queue_item", "session_search", "renew_preview", "schema_migration", "conteudo_search", "conteudo_cursor"} {
		if !tables(t, s)[n] {
			t.Errorf("tabela %s não criada pelo up", n)
		}
	}
	if v, _ := s.Version(ctx); v != 9980 {
		t.Errorf("versão = %d, quer 9980", v)
	}
	// up 2x é no-op
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up repetido: %v", err)
	}
	if v, _ := s.Version(ctx); v != 9980 {
		t.Errorf("versão após up repetido = %d, quer 9980", v)
	}
	// plano 99: a 9900 é a última depois dos downs da 9940 e da 9910 (tipo 'pasta_externa' na fila e tabela pasta_aprovada); o down de 1 tira as duas e mantém os demais itens
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO session(id, title, area, agent, model, effort, account, folder, status, created_at, updated_at) VALUES ('s99','t','pessoal','claude','m','low','a','/tmp','ativa','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("sessão de teste 99: %v", err)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO pasta_aprovada(root, approved_at) VALUES ('/tmp/repo', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("pasta_aprovada: %v", err)
	}
	for _, k := range []string{"pasta_externa", "automacao"} {
		if _, err := s.DB().ExecContext(ctx, `INSERT INTO queue_item(id, session_id, kind, command, risk, status, dedupe_key, created_at) VALUES (?, 's99', ?, 'x', 'baixo', 'pendente', ?, '2026-01-01T00:00:00Z')`, "p-"+k, k, k); err != nil {
			t.Fatalf("queue_item kind %s: %v", k, err)
		}
	}
	// plano 178: a 9953 (pedidos e pedido_plano) fica sob a 9960; o up devia criar as duas
	if !tables(t, s)["pedidos"] || !tables(t, s)["pedido_plano"] {
		t.Fatal("o up devia criar pedidos e pedido_plano (plano 178)")
	}
	// plano 147: a 9970 (índice de conteúdo) é a última; o down de 1 só tira o índice e o cursor e a 9952 volta a ser a última
	// plano 156: a 9963 (gatilho por webhook e encadeamento) fica sob a 9970; com dados nas três tabelas, o down da 9970 não pode tocá-las
	for _, id := range []string{"fa", "fb"} {
		if _, err := s.DB().ExecContext(ctx, `INSERT INTO funcionario(id, nome, tipo, criado_em, atualizado_em) VALUES (?,?, 'script', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`, id, "nome-"+id); err != nil {
			t.Fatalf("funcionário %s: %v", id, err)
		}
	}
	for _, q := range []string{
		`INSERT INTO funcionario_gatilho(funcionario_id, token_hash, eventos, criado_em, rotacionado_em) VALUES ('fa', '` + strings.Repeat("a", 64) + `', '["x"]', 't', 't')`,
		`INSERT INTO funcionario_disparo(id, funcionario_id, chave, origem, evento, payload, criado_em) VALUES ('d1','fa','k','webhook','x','{}','t')`,
		`INSERT INTO funcionario_encadeamento(origem_id, destino_id, criado_em) VALUES ('fa','fb','t')`,
		`INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, agendada_para, estado, conta) VALUES ('e1','fa',1,'evento:fa:k','evento','t','entregue','')`,
	} {
		if _, err := s.DB().ExecContext(ctx, q); err != nil {
			t.Fatalf("dados da 9963: %v (%s)", err, q)
		}
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO funcionario_encadeamento(origem_id, destino_id, criado_em) VALUES ('fa','fa','t')`); err == nil {
		t.Error("o CHECK da 9963 devia barrar A→A")
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO funcionario_disparo(id, funcionario_id, chave, origem, criado_em) VALUES ('d2','fa','k','webhook','t')`); err == nil {
		t.Error("a chave de disparo é única por funcionário")
	}
	// plano 157: a 9964 (funcionario_versao) fica sob a 9970; com dados dentro, o down da 9970 não pode tocá-la
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO funcionario(id, nome, tipo, criado_em, atualizado_em) VALUES ('fv','Versionado','script','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO funcionario_versao(funcionario_id, numero, snapshot, origem, criado_em) VALUES ('fv',1,'{}','base','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("funcionario_versao: %v", err)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO funcionario_versao(funcionario_id, numero, snapshot, origem, criado_em) VALUES ('fv',1,'{}','base','2026-01-01T00:00:00Z')`); err == nil {
		t.Error("número de versão repetido devia ser recusado")
	}
	// plano 210 e plano 190: a 9980 (ajustes) é a última, depois dela a 9971 (recursos e dependências do plano em arquivo; o down dela só tira as quatro colunas, teste próprio em plano_recursos_migration_test.go) e a 9970
	if err := s.Down(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9970 {
		t.Errorf("versão depois do down da 9980 e da 9971 = %d, quer 9970", v)
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9964 {
		t.Errorf("versão depois do down da 9970 = %d, quer 9964", v)
	}
	if tables(t, s)["conteudo_search"] || tables(t, s)["conteudo_cursor"] {
		t.Error("o down da 9970 devia tirar conteudo_search e conteudo_cursor")
	}
	if !tables(t, s)["funcionario_gatilho"] || !tables(t, s)["funcionario_versao"] {
		t.Error("o down da 9970 não pode tocar as tabelas da 9963 e da 9964")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9963 {
		t.Errorf("versão depois do down da 9964 = %d, quer 9963", v)
	}
	if tables(t, s)["funcionario_versao"] {
		t.Error("o down da 9964 devia remover funcionario_versao")
	}
	var nfv int
	if err := s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario WHERE id='fv'`).Scan(&nfv); err != nil || nfv != 1 {
		t.Errorf("o down da 9964 não pode tocar o funcionário (n=%d, %v)", nfv, err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up depois do down da 9964: %v", err)
	}
	if err := s.Down(ctx, 7); err != nil { // 9980 (plano 210), 9971, 9970, 9964, 9963, 9962 e 9960 (a 9953 fica)
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9953 {
		t.Errorf("versão depois do down da 9963 e da 9960 = %d, quer 9953", v)
	}
	for _, n := range []string{"funcionario_gatilho", "funcionario_disparo", "funcionario_encadeamento"} {
		if tables(t, s)[n] {
			t.Errorf("o down da 9963 devia apagar %s", n)
		}
	}
	var nf, ne int
	_ = s.DB().QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM funcionario), (SELECT COUNT(*) FROM funcionario_execucao WHERE gatilho = 'evento')`).Scan(&nf, &ne)
	if nf != 3 || ne != 1 {
		t.Errorf("o down da 9963 não pode tocar funcionário nem execução: %d, %d", nf, ne)
	}
	if tables(t, s)["funcionario_execucao_passo"] {
		t.Error("o down da 9960 devia remover a tabela de passos (plano 139)")
	}
	// plano 178: o down da 9953 tira só pedidos e pedido_plano; o up seguinte reaplica tudo o que está acima dela
	if !tables(t, s)["pedidos"] {
		t.Fatal("a 9953 devia estar aplicada antes do seu down")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9952 {
		t.Errorf("versão depois do down da 9953 = %d, quer 9952", v)
	}
	if tables(t, s)["pedidos"] || tables(t, s)["pedido_plano"] || !tables(t, s)["pedido_dono"] {
		t.Error("o down da 9953 devia tirar só pedidos e pedido_plano (pedido_dono, da 9940, fica)")
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up depois do down da 9953: %v", err)
	}
	if v, _ := s.Version(ctx); v != 9980 || !tables(t, s)["pedidos"] {
		t.Fatalf("o up depois do down devia recriar a 9953 e as de cima (versão %d)", v)
	}
	if err := s.Down(ctx, 8); err != nil { // 9980, 9971, 9970, 9964, 9963, 9962, 9960 e 9953
		t.Fatal(err)
	}
	// plano 131: a 9952 (avatar e cor do funcionário) é a última; o down de 1 só tira as duas colunas e a 9951 volta a ser a última
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9951 {
		t.Errorf("versão depois do down da 9952 = %d, quer 9951", v)
	}
	if hasColumn(t, s, "funcionario", "avatar") || hasColumn(t, s, "funcionario", "cor") {
		t.Error("o down da 9952 devia tirar avatar e cor")
	}
	// plano 69f: a 9951 (resumido_em na marca da conversa) é a última; o down de 1 só tira a coluna
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9950 {
		t.Errorf("versão depois do down da 9951 = %d, quer 9950", v)
	}
	if hasColumn(t, s, "funcionario_conversa_marca", "resumido_em") {
		t.Error("o down da 9951 devia tirar a coluna resumido_em")
	}
	// plano 69b: a 9950 (conversa_resumida_em) é a última; o down de 1 só tira a coluna e a 9940 volta a ser a última
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9940 {
		t.Errorf("versão depois do down da 9950 = %d, quer 9940", v)
	}
	if hasColumn(t, s, "funcionario_execucao", "conversa_resumida_em") {
		t.Error("o down da 9950 devia tirar a coluna conversa_resumida_em")
	}
	// plano 94: a 9940 é a última (verificacao_pronto e pedido_dono, aditivas); o down de 1 só tira as duas
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9910 {
		t.Errorf("versão depois do down da 9940 = %d, quer 9910", v)
	}
	if tables(t, s)["pedido_dono"] || tables(t, s)["verificacao_pronto"] {
		t.Error("o down da 9940 devia apagar pedido_dono e verificacao_pronto")
	}
	// plano 23: a 9910 (session_lab) vem logo abaixo da 9940 (já desfeita acima); o down de 1 só apaga essa tabela e volta à 9900, de onde o teste da 9900 segue
	if !tables(t, s)["session_lab"] {
		t.Error("tabela session_lab não criada pela 9910")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9900 {
		t.Errorf("versão depois do down da 9910 = %d, quer 9900", v)
	}
	if tables(t, s)["session_lab"] {
		t.Error("o down da 9910 devia apagar a tabela session_lab")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 7300 {
		t.Errorf("versão depois do down da 9900 = %d, quer 7300", v)
	}
	if tables(t, s)["pasta_aprovada"] {
		t.Error("o down da 9900 devia apagar a tabela pasta_aprovada")
	}
	var sobrou string
	_ = s.DB().QueryRowContext(ctx, `SELECT group_concat(kind) FROM queue_item WHERE session_id='s99'`).Scan(&sobrou)
	if sobrou != "automacao" {
		t.Errorf("depois do down da 9900 sobraram %q, queria só automacao", sobrou)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO queue_item(id, session_id, kind, command, risk, status, dedupe_key, created_at) VALUES ('p2', 's99', 'pasta_externa', 'x', 'baixo', 'pendente', 'k2', '2026-01-01T00:00:00Z')`); err == nil {
		t.Error("depois do down da 9900 o kind pasta_externa devia ser recusado")
	}
	_, _ = s.DB().ExecContext(ctx, `DELETE FROM queue_item WHERE session_id='s99'`)
	// segredos no Podium: a 7300 (tipo 'credencial' na fila) é a última dali; o down de 1 só tira ela, apaga os pedidos de credencial e mantém os demais itens
	for _, k := range []string{"credencial", "automacao"} {
		if _, err := s.DB().ExecContext(ctx, `INSERT INTO queue_item(id, session_id, kind, command, risk, status, dedupe_key, created_at) VALUES (?, 's99', ?, 'x', 'alto', 'pendente', ?, '2026-01-01T00:00:00Z')`, "c-"+k, k, "c"+k); err != nil {
			t.Fatalf("queue_item kind %s: %v", k, err)
		}
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 7200 {
		t.Errorf("versão depois do down da 7300 = %d, quer 7200", v)
	}
	var sobra7300 string
	_ = s.DB().QueryRowContext(ctx, `SELECT group_concat(kind) FROM queue_item WHERE session_id='s99'`).Scan(&sobra7300)
	if sobra7300 != "automacao" {
		t.Errorf("depois do down da 7300 sobraram %q, queria só automacao", sobra7300)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO queue_item(id, session_id, kind, command, risk, status, dedupe_key, created_at) VALUES ('c2', 's99', 'credencial', 'x', 'alto', 'pendente', 'k2', '2026-01-01T00:00:00Z')`); err == nil {
		t.Error("depois do down da 7300 o tipo credencial devia ser recusado")
	}
	_, _ = s.DB().ExecContext(ctx, `DELETE FROM queue_item WHERE session_id='s99'`)
	// plano 14: a 7200 é a última dali; o down de 1 só tira ela e a 7120 continua valendo
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 7120 {
		t.Errorf("versão depois do down da 7200 = %d, quer 7120", v)
	}
	// plano 91.1: a 7120 (tipo 'automacao' na fila) é a última; o down de 1 só tira ela, apaga os itens desse tipo e mantém os demais
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO session(id, title, area, agent, model, effort, account, folder, status, created_at, updated_at) VALUES ('s911','t','pessoal','claude','m','low','a','/tmp','ativa','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("sessão de teste: %v", err)
	}
	for _, k := range []string{"automacao", "plano"} {
		if _, err := s.DB().ExecContext(ctx, `INSERT INTO queue_item(id, session_id, kind, command, risk, status, dedupe_key, created_at) VALUES (?, 's911', ?, 'x', 'baixo', 'pendente', ?, '2026-01-01T00:00:00Z')`, "a-"+k, k, k); err != nil {
			t.Fatalf("queue_item kind %s: %v", k, err)
		}
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 7110 {
		t.Errorf("versão depois do down da 7120 = %d, quer 7110", v)
	}
	var restantes string
	_ = s.DB().QueryRowContext(ctx, `SELECT group_concat(kind) FROM queue_item WHERE session_id='s911'`).Scan(&restantes)
	if restantes != "plano" {
		t.Errorf("depois do down da 7120 sobraram %q, queria só plano", restantes)
	}
	_, _ = s.DB().ExecContext(ctx, `DELETE FROM queue_item WHERE session_id='s911'`)
	// plano 67a: a 7110 (tipo 'plano' na fila); o down de 1 só tira ela e a 7100 continua valendo
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 7100 {
		t.Errorf("versão depois do down da 7110 = %d, quer 7100", v)
	}
	// plano 71: o item da fila aceita virar_orquestradora; o down de 1 o tira (e apaga esses itens) sem perder os demais
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO session(id, title, area, agent, model, effort, account, folder, status, created_at, updated_at) VALUES ('s71','t','pessoal','claude','m','low','a','/tmp','ativa','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("sessão de teste: %v", err)
	}
	for _, k := range []string{"virar_orquestradora", "pedido_orquestradora"} {
		if _, err := s.DB().ExecContext(ctx, `INSERT INTO queue_item(id, session_id, kind, command, risk, status, dedupe_key, created_at) VALUES (?, 's71', ?, 'x', 'baixo', 'pendente', ?, '2026-01-01T00:00:00Z')`, "q-"+k, k, k); err != nil {
			t.Fatalf("queue_item kind %s: %v", k, err)
		}
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM queue_item`).Scan(&n)
	if n != 1 || !hasColumn(t, s, "queue_item", "decided_by") {
		t.Fatalf("down da 7100: %d itens (queria 1: o virar some, o pedido_orquestradora fica)", n)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO queue_item(id, session_id, kind, command, risk, status, dedupe_key, created_at) VALUES ('q2', 's71', 'virar_orquestradora', 'x', 'baixo', 'pendente', 'k2', '2026-01-01T00:00:00Z')`); err == nil {
		t.Fatal("depois do down o kind virar_orquestradora devia ser recusado")
	}
	// down de 1: só o modo (plano 67a) some; o orçamento e a orquestração ficam
	if !hasColumn(t, s, "session", "mode") {
		t.Fatal("up deveria criar session.mode")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if hasColumn(t, s, "session", "mode") || !tables(t, s)["session_budget"] {
		t.Fatal("down da 6700 deveria remover só session.mode")
	}
	// down de 1: o lote numerado (plano 73) some; a tabela e a coluna lote_n
	if !tables(t, s)["integracao_lote"] || !hasColumn(t, s, "effort_session", "lote_n") {
		t.Fatal("up deveria criar integracao_lote e effort_session.lote_n")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["integracao_lote"] || hasColumn(t, s, "effort_session", "lote_n") || !tables(t, s)["effort_session"] {
		t.Fatal("down da 6410 deveria remover só integracao_lote e lote_n")
	}
	// down de 1: só o orçamento por sessão e as marcas de aviso (plano 59A) somem; a orquestração (58) fica
	if !tables(t, s)["session_budget"] || !tables(t, s)["session_guard_flag"] {
		t.Fatal("up deveria criar session_budget e session_guard_flag")
	}
	if !hasColumn(t, s, "session", "orchestrator_reason") {
		t.Fatal("up deveria criar session.orchestrator_reason")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["session_budget"] || tables(t, s)["session_guard_flag"] || !hasColumn(t, s, "session", "orchestrator_reason") || !hasColumn(t, s, "session", "child_approval") {
		t.Fatal("down da 5950 deveria remover só session_budget e session_guard_flag")
	}
	// down de 1: o esforço e o ciclo (plano 59B) somem e child_event perde só o tipo child_effort; a orquestração (58) fica
	if !tables(t, s)["effort"] || !tables(t, s)["effort_session"] {
		t.Fatal("up deveria criar effort e effort_session")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["effort"] || tables(t, s)["effort_proposal"] || tables(t, s)["effort_approval"] || tables(t, s)["effort_session"] || !hasColumn(t, s, "session", "orchestrator_reason") {
		t.Fatal("down da 5900 deveria remover só as tabelas do esforço")
	}
	// down de 1: só orchestrator_reason (plano 58) some; a sessão orquestradora continua
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if hasColumn(t, s, "session", "orchestrator_reason") || !hasColumn(t, s, "session", "child_approval") {
		t.Fatal("down da 5800 deveria remover só orchestrator_reason")
	}
	// down de 1: só child_approval (plano 57) some e child_event volta aos 3 tipos antigos, sem perder os avisos comuns
	if !hasColumn(t, s, "session", "child_approval") || !hasColumn(t, s, "queue_item", "decided_by") || !hasColumn(t, s, "queue_item", "decision_note") {
		t.Fatal("up deveria criar session.child_approval e queue_item.decided_by/decision_note")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if hasColumn(t, s, "session", "child_approval") || hasColumn(t, s, "queue_item", "decided_by") || hasColumn(t, s, "queue_item", "decision_note") || !hasColumn(t, s, "session", "forked_from") || !hasColumn(t, s, "queue_item", "reason") {
		t.Fatal("down da 5700 deveria remover só child_approval e as duas colunas novas da fila")
	}
	if err := s.Migrate(ctx); err != nil { // sobe de novo (5700, 5800, 5900, 5950, 6700, 7100, 7110, 7120, 7200, 7300, 9900, 9910 e 9940): o up também é repetível depois do down
		t.Fatal(err)
	}
	if !tables(t, s)["session_budget"] || !hasColumn(t, s, "session", "orchestrator_reason") || !hasColumn(t, s, "session", "child_approval") {
		t.Fatal("o up repetido deveria recriar a 5700, a 5800 e a 5950")
	}
	if err := s.Down(ctx, 25); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["session_budget"] || tables(t, s)["effort"] || hasColumn(t, s, "session", "child_approval") || hasColumn(t, s, "session", "mode") {
		t.Fatal("down de 14 deveria tirar a 9950, a 9940, a 9910, a 9900, a 7300, a 7200, a 7120, a 7110, a 7100, a 6700, a 5950, a 5900, a 5800 e a 5700")
	}
	// down de 1: só effort_plano (plano 52, faixa 5000) some; o esquema do esforço já tinha caído com a 5900
	if !tables(t, s)["effort_plano"] {
		t.Fatal("up deveria criar effort_plano (plano 52)")
	}
	if !tables(t, s)["funcionario"] || !tables(t, s)["funcionario_caderno"] {
		t.Fatal("up deveria criar as tabelas de funcionários (4800)")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["effort_plano"] || !hasColumn(t, s, "session", "forked_from") {
		t.Fatal("down da 5000 deveria remover só effort_plano")
	}
	if err := s.Migrate(ctx); err != nil { // sobe de novo: o up da 5000 é repetível (e leva junto o resto, que o teste desce de novo abaixo)
		t.Fatal(err)
	}
	if !tables(t, s)["effort_plano"] || !tables(t, s)["effort"] {
		t.Fatal("o up repetido deveria recriar effort_plano e o esforço")
	}
	if err := s.Down(ctx, 27); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["funcionario"] || tables(t, s)["funcionario_execucao"] || tables(t, s)["funcionario_estado"] || tables(t, s)["funcionario_caderno"] || !hasColumn(t, s, "session", "forked_from") {
		t.Fatal("down da 4800 deveria remover só as tabelas de funcionários")
	}
	// down de 1: só forked_from (plano 41) some; as sessões forkadas ficam
	if !hasColumn(t, s, "session", "forked_from") {
		t.Fatal("up deveria criar session.forked_from")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if hasColumn(t, s, "session", "forked_from") || !hasColumn(t, s, "session", "lean") {
		t.Fatal("down da 4100 deveria remover só forked_from")
	}
	// down de 1: só as 3 colunas de modos de abertura (plano 37) somem; as sessões e o resto do esquema ficam
	if !hasColumn(t, s, "session", "lean") || !hasColumn(t, s, "session", "no_skills") || !hasColumn(t, s, "session", "chrome") {
		t.Fatal("up deveria criar session.lean, session.no_skills e session.chrome")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if hasColumn(t, s, "session", "lean") || hasColumn(t, s, "session", "no_skills") || hasColumn(t, s, "session", "chrome") || !hasColumn(t, s, "session", "concluded") {
		t.Fatal("down da 3700 deveria remover só lean, no_skills e chrome")
	}
	// down de 1: só session_connector (plano 25, conectores ligados por sessão); o plano 21 e o resto ficam. A linha só existe para o que foi ligado
	if !tables(t, s)["session_connector"] {
		t.Fatal("up deveria criar session_connector")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["session_connector"] || !tables(t, s)["child_event"] {
		t.Fatal("down da 2500 deveria remover só session_connector")
	}
	// down de 1: só o que o plano 21 criou (2 colunas e 2 tabelas); as sessões ficam
	if !tables(t, s)["child_event"] || !tables(t, s)["child_cursor"] || !hasColumn(t, s, "session", "stopped_at") || !hasColumn(t, s, "session", "concluded") {
		t.Fatal("up deveria criar child_event, child_cursor, session.stopped_at e session.concluded")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["child_event"] || tables(t, s)["child_cursor"] || hasColumn(t, s, "session", "stopped_at") || hasColumn(t, s, "session", "concluded") || !hasColumn(t, s, "session", "stopped_reason") {
		t.Errorf("down da 2100 deveria remover só o que o plano 21 criou")
	}
	// down de mais 1: só a coluna stopped_reason (plano 18) some; as sessões ficam
	if !hasColumn(t, s, "session", "stopped_reason") {
		t.Fatal("up deveria criar session.stopped_reason")
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if hasColumn(t, s, "session", "stopped_reason") || !tables(t, s)["session_search"] {
		t.Errorf("down da 1800 deveria remover só a coluna stopped_reason")
	}
	// down de mais 1: só os dispositivos e o push (plano 09) somem; sessões, fila e histórico ficam
	for _, n := range []string{"device", "pair_code", "push_subscription"} {
		if !tables(t, s)[n] {
			t.Fatalf("up deveria criar a tabela %s (plano 09)", n)
		}
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"device", "pair_code", "push_subscription"} {
		if tables(t, s)[n] {
			t.Errorf("down da 0900 deveria remover %s", n)
		}
	}
	if !tables(t, s)["session_search"] || !tables(t, s)["queue_item"] || !tables(t, s)["session"] {
		t.Errorf("down da 0900 não pode mexer no resto: %v", tables(t, s))
	}
	// down de mais 1: só o histórico/busca (plano 07) some; as sessões ficam
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["session_search"] || tables(t, s)["renew_preview"] || !tables(t, s)["queue_item"] || !tables(t, s)["session"] {
		t.Errorf("down da 0700 deveria remover só session_search e renew_preview: %v", tables(t, s))
	}
	// down de mais 1: só a fila some
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["queue_item"] || !tables(t, s)["idempotency"] {
		t.Errorf("down de 1 deveria remover só queue_item: %v", tables(t, s))
	}
	// down de mais 1: só idempotency some
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["idempotency"] || !tables(t, s)["session"] {
		t.Errorf("down de 1 deveria remover só idempotency: %v", tables(t, s))
	}
	// down do resto, e up de novo funciona
	if err := s.Down(ctx, 6); err != nil {
		t.Fatal(err)
	}
	if tables(t, s)["session"] || tables(t, s)["meta"] {
		t.Errorf("down total deixou tabelas: %v", tables(t, s))
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up depois do down: %v", err)
	}
	if !tables(t, s)["session"] {
		t.Error("up depois do down não recriou session")
	}
}

func TestDownFazBackupAntes(t *testing.T) {
	ctx := context.Background()
	s, dir := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "backups", "mesa-*.db"))
	if len(files) != 1 {
		t.Fatalf("esperava 1 backup, achou %d", len(files))
	}
	st, _ := os.Stat(files[0])
	if st.Mode().Perm() != 0o600 {
		t.Errorf("backup com modo %v, quer 600", st.Mode().Perm())
	}
}

// Migration quebrada não pode deixar o banco pela metade: a transação desfaz a parte que rodou.
func TestMigrationQuebradaNaoDeixaBancoPelaMetade(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if _, err := s.applied(ctx); err != nil {
		t.Fatal(err)
	}
	err := s.runTx(ctx, `CREATE TABLE a(x); CREATE TABLE a(x);`, func(tx *sql.Tx) error { return nil })
	if err == nil {
		t.Fatal("script quebrado deveria falhar")
	}
	if tables(t, s)["a"] {
		t.Fatal("tabela 'a' ficou no banco: a transação não desfez a parte que rodou")
	}
}

func newSession(id string) Session {
	return Session{ID: id, Title: "t", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal",
		Folder: "/tmp", Status: "parada", CreatedAt: "2026-11-28T10:00:00Z", UpdatedAt: "2026-11-28T10:00:00Z"}
}

func TestSessaoCicloDeVida(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InsertSession(ctx, newSession("s1"), "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSession(ctx, "nao-existe"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSession inexistente = %v", err)
	}
	alive, _ := s.ListAlive(ctx)
	if len(alive) != 1 {
		t.Fatalf("vivas = %d", len(alive))
	}
	changed, err := s.MarkEnded(ctx, "s1", "dono encerrou", "2026-11-28T11:00:00Z")
	if err != nil || !changed {
		t.Fatalf("MarkEnded = %v, %v", changed, err)
	}
	// encerrar 2x é idempotente e não sobrescreve o motivo
	changed, _ = s.MarkEnded(ctx, "s1", "outro motivo", "2026-11-28T12:00:00Z")
	got, _ := s.GetSession(ctx, "s1")
	if changed || got.EndReason != "dono encerrou" || *got.EndedAt != "2026-11-28T11:00:00Z" {
		t.Fatalf("segundo MarkEnded alterou: %+v", got)
	}
	if err := s.Reopen(ctx, "s1", "outra", "2026-11-28T13:00:00Z"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetSession(ctx, "s1")
	if got.EndedAt != nil || got.Account != "outra" || got.Status != "parada" {
		t.Fatalf("Reopen: %+v", got)
	}
}

// Achado da revisão: Reopen em sessão viva e SetStatus em sessão encerrada corrompiam o estado.
func TestReopenSoDeSessaoEncerradaESetStatusNaoRessuscita(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	s.InsertSession(ctx, newSession("s1"), "", "")
	if err := s.Reopen(ctx, "s1", "", "2026-11-28T10:00:00Z"); !errors.Is(err, ErrNotEnded) {
		t.Fatalf("Reopen de sessão viva = %v, queria ErrNotEnded", err)
	}
	if err := s.Reopen(ctx, "nao-existe", "", "2026-11-28T10:00:00Z"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Reopen inexistente = %v", err)
	}
	s.MarkEnded(ctx, "s1", "fim", "2026-11-28T11:00:00Z")
	if err := s.SetStatus(ctx, "s1", "ativa", "", "2026-11-28T11:00:01Z"); !errors.Is(err, ErrEnded) {
		t.Fatalf("SetStatus em encerrada = %v, queria ErrEnded", err)
	}
	got, _ := s.GetSession(ctx, "s1")
	if got.Status != "encerrada" || got.EndedAt == nil {
		t.Fatalf("sessão encerrada foi alterada: %+v", got)
	}
}

func TestIdempotenciaPorChaveECorpo(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	s.Migrate(ctx)
	_, existed, err := s.InsertSession(ctx, newSession("a"), "k1", "h1")
	if err != nil || existed {
		t.Fatalf("primeira: %v %v", existed, err)
	}
	got, existed, err := s.InsertSession(ctx, newSession("b"), "k1", "h1")
	if err != nil || !existed || got.ID != "a" {
		t.Fatalf("repetição deveria devolver a sessão 'a': %+v %v %v", got, existed, err)
	}
	if _, _, err := s.InsertSession(ctx, newSession("c"), "k1", "OUTRO"); !errors.Is(err, ErrIdemConflict) {
		t.Fatalf("corpo diferente deveria dar ErrIdemConflict, deu %v", err)
	}
	all, _ := s.ListSessions(ctx)
	if len(all) != 1 {
		t.Fatalf("esperava 1 sessão, há %d", len(all))
	}
	// sem chave: duas sessões iguais geram ids distintos, sem conflito
	s.InsertSession(ctx, newSession("d"), "", "")
	s.InsertSession(ctx, newSession("e"), "", "")
	all, _ = s.ListSessions(ctx)
	if len(all) != 3 {
		t.Fatalf("esperava 3 sessões, há %d", len(all))
	}
}

func TestEventosEMeta(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	s.Migrate(ctx)
	s.InsertSession(ctx, newSession("s1"), "", "")
	for _, ty := range []string{"a", "b", "c"} {
		if err := s.AddEvent(ctx, "s1", ty, "", "2026-11-28T10:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	evs, _ := s.Events(ctx, "s1")
	var order []string
	for _, e := range evs {
		order = append(order, e.Type)
	}
	if strings.Join(order, "") != "abc" {
		t.Fatalf("ordem dos eventos = %v", order)
	}
	if _, err := s.GetMeta(ctx, "k"); !errors.Is(err, ErrNotFound) {
		t.Fatal("meta ausente deveria dar ErrNotFound")
	}
	s.SetMeta(ctx, "k", "1")
	s.SetMeta(ctx, "k", "2")
	if v, _ := s.GetMeta(ctx, "k"); v != "2" {
		t.Fatalf("meta = %q", v)
	}
}

func TestCheckRejeitaEnumInvalido(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	s.Migrate(ctx)
	x := newSession("s1")
	x.Status = "voando"
	if _, _, err := s.InsertSession(ctx, x, "", ""); err == nil {
		t.Fatal("status inválido deveria ser recusado pela constraint")
	}
}

func TestDuasEscritasConcorrentes(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	s.Migrate(ctx)
	done := make(chan error, 20)
	for i := 0; i < 20; i++ {
		go func(i int) {
			x := newSession("c" + string(rune('a'+i)))
			_, _, err := s.InsertSession(ctx, x, "", "")
			done <- err
		}(i)
	}
	for i := 0; i < 20; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	all, _ := s.ListSessions(ctx)
	if len(all) != 20 {
		t.Fatalf("esperava 20, há %d", len(all))
	}
}

func hasColumn(t *testing.T, s *Store, table, col string) bool {
	t.Helper()
	rows, err := s.DB().Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == col {
			return true
		}
	}
	return false
}

// Plano 21: a mesma chave de aviso não duplica, o consumo avança o cursor e a migration 2100 volta.
func TestChildEventIdempotenteEConsumoComCursor(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	mae := Session{ID: "mae", Title: "m", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "a", Folder: "/", Status: "parada", CreatedAt: Now(), UpdatedAt: Now()}
	if _, _, err := st.InsertSession(ctx, mae, "", ""); err != nil {
		t.Fatal(err)
	}
	_, novo, err := st.AddChildEvent(ctx, "mae", "f1", ChildState, "k1", Now(), `{"to":"parada"}`)
	if err != nil || !novo {
		t.Fatalf("primeira gravação: novo=%v err=%v", novo, err)
	}
	if _, novo, _ := st.AddChildEvent(ctx, "mae", "f1", ChildState, "k1", Now(), `{"to":"parada"}`); novo {
		t.Fatal("a mesma chave duplicou o evento")
	}
	st.AddChildEvent(ctx, "mae", "f1", ChildReport, "k2", Now(), "")
	evs, cur, err := st.ConsumeChildEvents(ctx, "mae", 1)
	if err != nil || len(evs) != 1 || evs[0].Key != "k1" || cur != evs[0].ID {
		t.Fatalf("1º consumo: %+v cur=%d err=%v", evs, cur, err)
	}
	evs, _, _ = st.ConsumeChildEvents(ctx, "mae", 10)
	if len(evs) != 1 || evs[0].Key != "k2" {
		t.Fatalf("2º consumo: %+v", evs)
	}
	if evs, _, _ = st.ConsumeChildEvents(ctx, "mae", 10); len(evs) != 0 {
		t.Fatalf("3º consumo devia vir vazio: %+v", evs)
	}
}

// A migration 5700 recria child_event (o SQLite não altera CHECK): o up não pode perder avisos e o down guarda os
// três tipos antigos, descartando só os novos (plano 57).
func TestMigration5700PreservaOsAvisosNoUpENoDown(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InsertSession(ctx, newSession("mae"), "", ""); err != nil {
		t.Fatal(err)
	}
	for i, k := range []string{ChildState, ChildReport, ChildSignal, ChildPermission} {
		if _, ins, err := s.AddChildEvent(ctx, "mae", "f", k, k+"-"+string(rune('a'+i)), "2026-11-29T00:00:00Z", `{}`); err != nil || !ins {
			t.Fatalf("o up deveria aceitar o tipo %s: %v", k, err)
		}
	}
	if err := s.Down(ctx, 25); err != nil { // 9980 (plano 210), 9971, 9970, 9964, 9963, 9962, 9960, 9953, 9952, 9951, 9950, 9940, 9910 e 9900, 7300, 7200, 7120, 7110, 7100, 6700, 6410, 5950, 5900, 5800 e 5700
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM child_event`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("depois do down ficam os 2 avisos antigos, veio %d (%v)", n, err)
	}
	if _, _, err := s.AddChildEvent(ctx, "mae", "f", ChildSignal, "x", "2026-11-29T00:00:00Z", `{}`); err == nil {
		t.Fatal("depois do down o tipo child_signal não existe mais")
	}
}

// Plano 67a: a migration 6700 dá modo "terminal" a toda sessão (as de antes e as sem modo), guarda "chat", o CHECK barra
// valor inválido e o down some com a coluna sem perder a sessão.
func TestMigration6700ModoDaSessao(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	semModo, chat := newSession("s1"), newSession("s2")
	chat.Mode = "chat"
	for _, x := range []Session{semModo, chat} {
		if _, _, err := s.InsertSession(ctx, x, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{"s1": "terminal", "s2": "chat"} {
		got, err := s.GetSession(ctx, id)
		if err != nil || got.Mode != want {
			t.Fatalf("sessão %s: modo %q (err %v), esperado %q", id, got.Mode, err, want)
		}
	}
	if _, err := s.DB().ExecContext(ctx, `UPDATE session SET mode = 'voo' WHERE id = 's1'`); err == nil {
		t.Fatal("o CHECK devia barrar um modo inválido")
	}
	if err := s.Down(ctx, 20); err != nil { // 9980 (plano 210), 9971, 9970, 9964, 9963, 9962, 9960, 9953, a 9952, a 9951, a 9950, a 9940, a 9910, a 9900, a 7300, a 7200, a 7120, a 7110, a 7100 e a 6700
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `SELECT mode FROM session`); err == nil {
		t.Fatal("o down devia tirar a coluna mode")
	}
	var n int
	if err := s.DB().QueryRowContext(ctx, `SELECT count(*) FROM session`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("o down não pode perder sessões: n=%d err=%v", n, err)
	}
}

// A migration 5900 também recria child_event (para aceitar child_effort): o up não perde avisos e o down descarta só os child_effort.
func TestMigration5900AceitaChildEffortENoDownPreservaOsOutros(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InsertSession(ctx, newSession("mae"), "", ""); err != nil {
		t.Fatal(err)
	}
	for i, k := range []string{ChildState, ChildPermission, ChildEffort} {
		if _, ins, err := s.AddChildEvent(ctx, "mae", "f", k, k+"-"+string(rune('a'+i)), "2026-11-29T00:00:00Z", `{}`); err != nil || !ins {
			t.Fatalf("o up deveria aceitar o tipo %s: %v", k, err)
		}
	}
	if err := s.Down(ctx, 23); err != nil { // 9980 (plano 210), 9971, 9970, 9964, 9963, 9962, 9960, 9953, 9952, 9951, 9950, 9940, 9910 e 9900, 7300, 7200, 7120, 7110, 7100, 6700, 6410, 5950 e 5900
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM child_event`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("depois do down ficam child_state e child_permission, veio %d (%v)", n, err)
	}
	if _, _, err := s.AddChildEvent(ctx, "mae", "f", ChildEffort, "x", "2026-11-29T00:00:00Z", `{}`); err == nil {
		t.Fatal("depois do down o tipo child_effort não existe mais")
	}
}

// Plano 67a: a migration 7110 abre a fila para o tipo 'plano' sem perder os itens que já existiam nem o virar_orquestradora da 7100
// (as duas recriam o CHECK); o down volta aos 4 tipos anteriores e apaga só os itens 'plano'.
func TestMigration7110FilaAceitaPlano(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InsertSession(ctx, newSession("s1"), "", ""); err != nil {
		t.Fatal(err)
	}
	ins := func(id, kind, key string) error {
		_, err := s.DB().ExecContext(ctx, `INSERT INTO queue_item(id,session_id,kind,command,risk,status,dedupe_key,created_at) VALUES (?, 's1', ?, 'x', 'baixo', 'pendente', ?, '2026-11-29T00:00:00Z')`, id, kind, key)
		return err
	}
	for i, k := range []string{"aprovacao", "pergunta", "plano", "virar_orquestradora"} {
		if err := ins("q"+k, k, "k"+string(rune('a'+i))); err != nil {
			t.Fatalf("o up devia aceitar o tipo %s: %v", k, err)
		}
	}
	if err := ins("qruim", "voo", "kz"); err == nil {
		t.Fatal("o CHECK devia barrar um tipo inválido")
	}
	if err := ins("qdup", "aprovacao", "ka"); err == nil {
		t.Fatal("o índice de pendente igual por sessão devia barrar a duplicata")
	}
	if err := s.Down(ctx, 18); err != nil { // 9980 (plano 210), 9971, 9970, 9964, 9963, 9962, 9960, 9953, 9952, 9951, 9950, 9940, 9910 e 9900, 7300, 7200, 7120 (automacao) e 7110 (plano)
		t.Fatal(err)
	}
	var n int
	if err := s.DB().QueryRowContext(ctx, `SELECT count(*) FROM queue_item`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("depois do down ficam os 3 itens que não são plano, veio %d (%v)", n, err)
	}
	if err := ins("qvirar2", "virar_orquestradora", "kv"); err != nil {
		t.Fatalf("o down da 7110 não pode tirar o tipo da 7100: %v", err)
	}
	if err := ins("qplano2", "plano", "kp"); err == nil {
		t.Fatal("depois do down o tipo plano não existe mais")
	}
}

// plano 14: session.effort aceita "max" depois da 7200 (antes o CHECK recusava), sem apagar sessões nem eventos; o down
// devolve max para xhigh e o CHECK antigo volta.
func TestMigration7200EsforcoMax(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	ins := func(id, effort string) error {
		x := newSession(id)
		x.Effort = effort
		_, _, err := s.InsertSession(ctx, x, "", "")
		return err
	}
	if err := ins("a", "max"); err != nil {
		t.Fatalf("o up da 7200 deveria aceitar effort=max: %v", err)
	}
	if err := ins("b", "invalido"); err == nil {
		t.Fatal("effort inválido ainda deve ser recusado pelo CHECK")
	}
	if err := s.AddEvent(ctx, "a", "x", "{}", "2026-11-28T10:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := s.Down(ctx, 16); err != nil { // 9980 (plano 210), 9971, 9970, 9964, 9963, 9962, 9960, 9953, a 9952, a 9951, a 9950, a 9940, a 9910, a 9900, a 7300 e a 7200
		t.Fatal(err)
	}
	got, err := s.GetSession(ctx, "a")
	if err != nil || got.Effort != "xhigh" {
		t.Fatalf("depois do down a sessão com max vira xhigh: %+v, %v", got, err)
	}
	if evs, _ := s.Events(ctx, "a"); len(evs) != 1 {
		t.Fatalf("o down não pode apagar eventos: %d", len(evs))
	}
	if err := ins("c", "max"); err == nil {
		t.Fatal("depois do down o CHECK antigo recusa max de novo")
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ins("d", "max"); err != nil {
		t.Fatalf("up repetido deveria aceitar max: %v", err)
	}
	if evs, _ := s.Events(ctx, "a"); len(evs) != 1 {
		t.Fatalf("o up repetido não pode apagar eventos: %d", len(evs))
	}
}
