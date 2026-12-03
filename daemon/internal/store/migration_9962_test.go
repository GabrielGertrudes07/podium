package store

import (
	"context"
	"testing"
)

// Plano 142: a migration 9962 recria funcionario_execucao (o SQLite não altera CHECK) para aceitar 'aguardando_aprovacao'. O up não pode
// perder nem trocar nenhuma execução que já existia (todas as colunas, inclusive conversa_resumida_em da 9950); o down guarda tudo,
// transforma a execução aguardando em cancelada e some com a tabela de pedidos. Roda com dados reais nas duas direções.
func TestMigration9962PreservaExecucoesNoUpENoDown(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	// Volta à 9952: os dados abaixo nascem no esquema de antes da migration. Em cima da 9962 há a 9963, a 9964, a 9970 e a 9980 (e a 9960 e a 9953 abaixo
	// dela), então são 7 downs: 9980, 9970, 9964, 9963, 9962, 9960 e 9953.
	if err := s.Down(ctx, 8); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Version(ctx); v != 9952 {
		t.Fatalf("depois dos downs a versão = %d, quer 9952", v)
	}
	db := s.DB()
	if _, err := db.ExecContext(ctx, `INSERT INTO funcionario(id, nome, tipo, comando_coleta, pasta, estado, criado_em, atualizado_em) VALUES ('f1','Boletim','script','true','/tmp','ativo','2026-12-01T00:00:00Z','2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, agendada_para, iniciou_em, terminou_em, estado, classe_falha, motivo,
		custo_usd, tokens_in, tokens_out, conta, entrega_path, entrega_hash, alertas, aviso_falhou, sessao_conversa_id, agente_sessao_id, conversa_resumida_em)
		VALUES ('e1','f1',3,'k1','manual','2026-12-01T10:00:00Z','2026-12-01T10:00:01Z','2026-12-01T10:00:09Z','entregue','','ok',0.0123,10,20,'conta-a','/tmp/e1.md','abc','500 subiu',1,'sess-conv','sess-agente','2026-12-01T11:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, estado) VALUES ('e2','f1',3,'k2','agenda','teto_estourado')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, estado) VALUES ('ex','f1',3,'kx','manual','aguardando_aprovacao')`); err == nil {
		t.Fatal("antes da 9962 o CHECK devia recusar aguardando_aprovacao")
	}

	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up da 9962 com dados: %v", err)
	}
	if v, _ := s.Version(ctx); v != 9980 {
		t.Fatalf("versão = %d, quer 9980", v)
	}
	confere := func(quando string) {
		t.Helper()
		var (
			versao, tin, tout, aviso                                    int
			custo                                                       float64
			est, motivo, conta, path, hash, alertas, conv, ag, resumida string
		)
		err := db.QueryRowContext(ctx, `SELECT versao, estado, motivo, custo_usd, tokens_in, tokens_out, conta, entrega_path, entrega_hash, alertas, aviso_falhou,
			COALESCE(sessao_conversa_id,''), COALESCE(agente_sessao_id,''), COALESCE(conversa_resumida_em,'') FROM funcionario_execucao WHERE id='e1'`).
			Scan(&versao, &est, &motivo, &custo, &tin, &tout, &conta, &path, &hash, &alertas, &aviso, &conv, &ag, &resumida)
		if err != nil {
			t.Fatalf("%s: e1 sumiu: %v", quando, err)
		}
		if versao != 3 || est != "entregue" || motivo != "ok" || custo != 0.0123 || tin != 10 || tout != 20 || conta != "conta-a" || path != "/tmp/e1.md" ||
			hash != "abc" || alertas != "500 subiu" || aviso != 1 || conv != "sess-conv" || ag != "sess-agente" || resumida != "2026-12-01T11:00:00Z" {
			t.Errorf("%s: e1 mudou: %d %s %q %v %d %d %s %s %s %q %d %s %s %s", quando, versao, est, motivo, custo, tin, tout, conta, path, hash, alertas, aviso, conv, ag, resumida)
		}
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario_execucao WHERE id='e2' AND estado='teto_estourado'`).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: e2 devia continuar teto_estourado (n=%d, err=%v)", quando, n, err)
		}
		for _, ix := range []string{"idx_funcionario_execucao_func", "idx_funcionario_execucao_estado"} {
			var c int
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, ix).Scan(&c); err != nil || c != 1 {
				t.Errorf("%s: índice %s não voltou (c=%d, err=%v)", quando, ix, c, err)
			}
		}
	}
	confere("depois do up")

	// O estado novo vale, o pedido referencia a execução e é único por (funcionário, tipo) enquanto pendente.
	if _, err := db.ExecContext(ctx, `INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, estado) VALUES ('e3','f1',3,'k3','manual','aguardando_aprovacao')`); err != nil {
		t.Fatalf("depois do up o estado aguardando_aprovacao devia valer: %v", err)
	}
	ins := `INSERT INTO funcionario_aprovacao(id, tipo, funcionario_id, execucao_id, estado, criado_em, expira_em) VALUES (?,?,?,?,?, '2026-12-01T12:00:00Z','2026-12-02T12:00:00Z')`
	if _, err := db.ExecContext(ctx, ins, "a1", "estimativa_teto", "f1", "e3", "pendente"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, ins, "a2", "estimativa_teto", "f1", "e3", "pendente"); err == nil {
		t.Error("dois pedidos pendentes do mesmo tipo para o mesmo funcionário deviam ser recusados")
	}
	if _, err := db.ExecContext(ctx, ins, "a3", "estimativa_teto", "f1", "e3", "aprovado"); err != nil {
		t.Errorf("um pedido já decidido não conta como pendente: %v", err)
	}
	if _, err := db.ExecContext(ctx, ins, "a4", "retomar_pausa", "f1", nil, "pendente"); err != nil {
		t.Errorf("retomar_pausa não tem execução: %v", err)
	}
	if _, err := db.ExecContext(ctx, ins, "a5", "invento", "f1", nil, "pendente"); err == nil {
		t.Error("tipo desconhecido devia ser recusado")
	}

	// Lote 8b: a 9960 (passos, plano 139) referencia funcionario_execucao com ON DELETE CASCADE. Recriar a tabela não pode levar os passos junto.
	for _, o := range []int{1, 2} {
		if _, err := db.ExecContext(ctx, `INSERT INTO funcionario_execucao_passo(execucao_id, ordem, tipo, nome, resumo, iniciou_em, duracao_ms, custo_usd, erro) VALUES ('e1',?, 'ferramenta','Bash','ls','2026-12-01T10:00:02Z',5,0.001,'')`, o); err != nil {
			t.Fatal(err)
		}
	}
	passos := func(quando string) {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario_execucao_passo WHERE execucao_id='e1'`).Scan(&n); err != nil || n != 2 {
			t.Errorf("%s: os 2 passos da e1 deviam sobreviver à recriação de funcionario_execucao (n=%d, err=%v)", quando, n, err)
		}
		var aux int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name='_passo_bak'`).Scan(&aux); err != nil || aux != 0 {
			t.Errorf("%s: a tabela de apoio _passo_bak devia ter sumido (%d, %v)", quando, aux, err)
		}
	}

	// Down: a execução aguardando vira cancelada, os pedidos somem e o resto fica idêntico. A 9962 é a 5ª de cima: 9980, 9970, 9964, 9963 e 9962.
	if err := s.Down(ctx, 6); err != nil {
		t.Fatalf("down da 9962 com dados: %v", err)
	}
	if v, _ := s.Version(ctx); v != 9960 {
		t.Fatalf("versão depois do down = %d, quer 9960", v)
	}
	passos("depois do down")
	if tables(t, s)["funcionario_aprovacao"] {
		t.Error("o down devia apagar funcionario_aprovacao")
	}
	confere("depois do down")
	var est, motivo string
	if err := db.QueryRowContext(ctx, `SELECT estado, motivo FROM funcionario_execucao WHERE id='e3'`).Scan(&est, &motivo); err != nil || est != "cancelada" || motivo == "" {
		t.Errorf("e3 depois do down = %q %q (%v), quer cancelada com motivo", est, motivo, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, estado) VALUES ('e4','f1',3,'k4','manual','aguardando_aprovacao')`); err == nil {
		t.Error("depois do down o CHECK antigo devia voltar")
	}

	// E sobe de novo sem perder nada.
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up de novo: %v", err)
	}
	confere("depois do segundo up")
	passos("depois do segundo up")
}
