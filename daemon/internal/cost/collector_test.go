package cost

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Defeito nomeado: somar errado tokens/US$ por modelo e sessão (cache 5m x 1h, subagente, sintético).
func TestColetorClaudeSomaPorModeloESessao(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	f := filepath.Join(root, "-p-a", "sess1.jsonl")
	write(t, f,
		claudeMsg("u1", "sess1", "2026-11-28T12:00:00.000Z", "claude-sonnet-5-5", 1000, 500, 10000, 2000, 0, false),
		claudeMsg("u2", "sess1", "2026-11-28T12:01:00Z", "claude-opus-5-5", 100, 50, 0, 0, 4000, false),
		claudeMsg("u3", "sess1", "2026-11-28T12:02:00Z", "<synthetic>", 0, 0, 0, 0, 0, false),
		claudeMsg("u4", "sess1", "2026-11-28T12:03:00Z", "claude-haiku-5-5", 1000000, 0, 0, 0, 0, true),
		claudeMsg("u5", "sess1", "2026-11-28T12:04:00Z", "claude-fable-5-1", 10, 10, 0, 0, 0, false),
		`{"type":"user","message":{"content":"oi"}}`,
	)
	c := &Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}
	res, err := c.Run()
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 4 {
		t.Fatalf("mensagens novas = %d, quero 4 (sintética não conta)", res.Added)
	}
	// sonnet: (1000*2+500*10+2000*2.5+10000*0.1)/1e6 = 0,013 ; opus com cache 1h: (100*4+50*20+4000*4*2)/1e6 = 0,0334 ; haiku: 1e6*0,1/1e6 = 0,1
	for model, want := range map[string]float64{"claude-sonnet-5-5": 0.013, "claude-opus-5-5": 0.0334, "claude-haiku-5-5": 0.1, "claude-fable-5-1": 0} {
		if got := one(t, s, `SELECT cost_usd FROM cost_message WHERE model=?`, model); !near(got, want) {
			t.Errorf("custo de %s = %v, quero %v", model, got, want)
		}
	}
	if got := one(t, s, `SELECT COUNT(*) FROM cost_message WHERE sidechain=1`); got != 1 {
		t.Errorf("mensagens de subagente = %v, quero 1", got)
	}
	if res.Unpriced["claude-fable-5-1"] != 1 {
		t.Errorf("modelo sem preço não foi sinalizado: %v", res.Unpriced)
	}
}

// Defeito nomeado: linha corrompida derrubar a passada ou sumir sem registro; rodar 2x duplicar.
func TestColetorPulaLinhaCorrompidaRegistraEIdempotente(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	f := filepath.Join(root, "-p-a", "s.jsonl")
	write(t, f,
		claudeMsg("u1", "s", "2026-11-28T12:00:00Z", "claude-sonnet-5-5", 10, 10, 0, 0, 0, false),
		`{"type":"assistant","message":{"usage":{"input_tokens":`, // truncada no meio, com \n
		`{"type":"assistant","uuid":"x","sessionId":"s","timestamp":"ontem","message":{"model":"claude-sonnet-5-5","usage":{"input_tokens":1}}}`,
		claudeMsg("u2", "s", "2026-11-28T12:01:00Z", "claude-sonnet-5-5", 10, 10, 0, 0, 0, false),
	)
	c := &Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}
	r1, err := c.Run()
	if err != nil {
		t.Fatal(err)
	}
	if r1.Added != 2 || r1.Skipped != 2 {
		t.Fatalf("1ª passada: novas=%d puladas=%d, quero 2 e 2", r1.Added, r1.Skipped)
	}
	if got := one(t, s, `SELECT COUNT(*) FROM cost_skip`); got != 2 {
		t.Errorf("linhas puladas registradas = %v, quero 2", got)
	}
	r2, _ := c.Run()
	if r2.Added != 0 || r2.Skipped != 0 {
		t.Fatalf("2ª passada deveria ser no-op: %+v", r2)
	}
	// zera o offset à força (releitura total): o id da mensagem impede duplicar
	if _, err := s.DB.Exec(`DELETE FROM cost_file`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if got := one(t, s, `SELECT COUNT(*) FROM cost_message`); got != 2 {
		t.Fatalf("releitura duplicou: %v mensagens, quero 2", got)
	}
}

// Defeito nomeado: ler linha ainda incompleta (sendo escrita) e perdê-la para sempre.
func TestColetorLinhaIncompletaFicaParaOProximoCiclo(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	f := filepath.Join(root, "-p-a", "s.jsonl")
	m1 := claudeMsg("u1", "s", "2026-11-28T12:00:00Z", "claude-sonnet-5-5", 10, 10, 0, 0, 0, false)
	m2 := claudeMsg("u2", "s", "2026-11-28T12:01:00Z", "claude-sonnet-5-5", 20, 20, 0, 0, 0, false)
	write(t, f, m1)
	appendRaw(t, f, m2[:len(m2)/2]) // metade da 2ª, sem \n
	c := &Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}
	r, _ := c.Run()
	if r.Added != 1 || r.Skipped != 0 {
		t.Fatalf("incompleta não deve contar nem ser pulada: %+v", r)
	}
	appendRaw(t, f, m2[len(m2)/2:]+"\n")
	r, _ = c.Run()
	if r.Added != 1 {
		t.Fatalf("a linha completada deveria entrar: %+v", r)
	}
	if got := one(t, s, `SELECT SUM(tokens_in) FROM cost_message`); got != 30 {
		t.Fatalf("tokens_in = %v, quero 30", got)
	}
}

// Defeito nomeado: arquivo reescrito (menor que o offset) ficar sem leitura.
func TestColetorArquivoReescritoRelê(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	f := filepath.Join(root, "-p-a", "s.jsonl")
	write(t, f, claudeMsg("u1", "s", "2026-11-28T12:00:00Z", "claude-sonnet-5-5", 10, 10, 0, 0, 0, false),
		claudeMsg("u2", "s", "2026-11-28T12:01:00Z", "claude-sonnet-5-5", 10, 10, 0, 0, 0, false))
	c := &Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}
	c.Run()
	write(t, f, claudeMsg("u3", "s", "2026-11-28T12:02:00Z", "claude-sonnet-5-5", 7, 7, 0, 0, 0, false))
	r, _ := c.Run()
	if r.Added != 1 {
		t.Fatalf("arquivo reescrito: novas=%d, quero 1", r.Added)
	}
}

// Codex: input_tokens inclui o cache; separamos como no Claude. Sem preço: custo 0 e sinalizado.
func TestColetorCodex(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	f := filepath.Join(root, "2026", "11", "20", "rollout-2026-11-20T11-15-28-abc.jsonl")
	write(t, f,
		`{"timestamp":"2026-11-20T14:15:28.000Z","type":"session_meta","payload":{"id":"cdx-1","cwd":"/p/x"}}`,
		`{"timestamp":"2026-11-20T14:15:36.322Z","type":"turn_context","payload":{"turn_id":"t1","model":"gpt-6.2-sol","cwd":"/p/x"}}`,
		`{"timestamp":"2026-11-20T14:15:39.330Z","type":"token_usage_record","payload":{"session_id":"cdx-1","response_id":"r1","usage":{"input_tokens":20942,"cached_input_tokens":13696,"cache_write_input_tokens":0,"output_tokens":80,"reasoning_output_tokens":0,"total_tokens":21022}}}`,
		`{"timestamp":"2026-11-20T14:15:40.000Z","type":"token_usage_record","payload":{"session_id":"cdx-1","response_id":"r1","usage":{"input_tokens":1,"cached_input_tokens":0,"cache_write_input_tokens":0,"output_tokens":1}}}`,
	)
	c := &Collector{Store: s, Prices: prices(t), CodexRoots: []string{root}}
	r, err := c.Run()
	if err != nil {
		t.Fatal(err)
	}
	if r.Added != 1 {
		t.Fatalf("novas=%d, quero 1 (response_id repetido não duplica)", r.Added)
	}
	var in, out, cr int64
	var model, ref string
	var priced int
	if err := s.DB.QueryRow(`SELECT tokens_in,tokens_out,cache_read,model,session_ref,priced FROM cost_message WHERE agent='codex'`).Scan(&in, &out, &cr, &model, &ref, &priced); err != nil {
		t.Fatal(err)
	}
	if in != 20942-13696 || out != 80 || cr != 13696 || model != "gpt-6.2-sol" || ref != "cdx-1" || priced != 0 {
		t.Fatalf("codex: in=%d out=%d cr=%d model=%s ref=%s priced=%d", in, out, cr, model, ref, priced)
	}
	// leitura incremental mantém o modelo e a sessão do arquivo
	appendRaw(t, f, `{"timestamp":"2026-11-20T14:16:00.000Z","type":"token_usage_record","payload":{"session_id":"cdx-1","response_id":"r2","usage":{"input_tokens":100,"cached_input_tokens":40,"cache_write_input_tokens":0,"output_tokens":5}}}`+"\n")
	if _, err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if got := one(t, s, `SELECT COUNT(*) FROM cost_message WHERE model='gpt-6.2-sol' AND session_ref='cdx-1'`); got != 2 {
		t.Fatalf("incremental perdeu o estado do arquivo: %v", got)
	}
}

// Defeito nomeado: o coletor escrever (ou tocar) nas transcrições.
func TestColetorNaoAlteraATranscricao(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	f := filepath.Join(root, "-p-a", "s.jsonl")
	write(t, f, claudeMsg("u1", "s", "2026-11-28T12:00:00Z", "claude-sonnet-5-5", 10, 10, 0, 0, 0, false))
	before, _ := os.ReadFile(f)
	st1, _ := os.Stat(f)
	(&Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}).Run()
	after, _ := os.ReadFile(f)
	st2, _ := os.Stat(f)
	if string(before) != string(after) || !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("transcrição foi alterada")
	}
}

func TestMigrationDownEUpDeNovo(t *testing.T) {
	s := newStore(t)
	// MigrateDown desfaz só a mais recente por chamada: a 7200 (plano 72) primeiro, depois a 6600 (plano 66), a 6000 (plano 60), a 4400 (plano 44),
	// a 2200 (plano 22) e a 0600.
	for i := 0; i < 6; i++ {
		if err := s.MigrateDown(); err != nil {
			t.Fatal(err)
		}
	}
	if hasTable(s.DB, "cost_message") {
		t.Fatal("down não removeu as tabelas")
	}
	if err := s.Migrate(); err != nil {
		t.Fatal(err)
	}
	if !hasTable(s.DB, "cost_message") {
		t.Fatal("up não recriou")
	}
	if err := s.Migrate(); err != nil { // idempotente
		t.Fatal(err)
	}
}

func TestPrecosOverrideEModeloDesconhecido(t *testing.T) {
	p := prices(t)
	if _, ok := p.Cost("gpt-9", Usage{In: 1}); ok {
		t.Fatal("modelo fora da tabela não pode ter preço")
	}
	f := filepath.Join(t.TempDir(), "prices.json")
	os.WriteFile(f, []byte(`{"version":"x","modelos":{"m":{"in":1,"out":2,"cache_write_5m":1,"cache_read":0.5}}}`), 0o600)
	p2, err := LoadPrices(f)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := p2.Cost("m", Usage{In: 1_000_000, CacheWrite1h: 1_000_000}); !ok || !near(v, 3) { // 1 + 1h = 2x entrada
		t.Fatalf("override: %v %v", v, ok)
	}
	if _, err := LoadPrices(filepath.Join(t.TempDir(), "nao-existe.json")); err != nil {
		t.Fatalf("override ausente deve cair no padrão: %v", err)
	}
}

// Defeito real achado na conferência (24/11): a mesma mensagem existe em duas transcrições (sessão bifurcada),
// uma com uso real e a cópia com zeros. Vale a de mais tokens, em qualquer ordem de leitura, e a linha importada
// do monitor nunca pode ser sobrescrita por zeros.
func TestMensagemDuplicadaEntreTranscricoesFicaComMaisTokens(t *testing.T) {
	real := claudeMsg("dup", "orig", "2026-11-24T15:00:00.000Z", "claude-sonnet-5-5", 2, 1159, 366419, 0, 0, false)
	zero := claudeMsg("dup", "fork", "2026-11-24T15:00:00.000Z", "claude-sonnet-5-5", 0, 0, 0, 0, 0, false)
	for nome, ordem := range map[string][2]string{"real-primeiro": {real, zero}, "zero-primeiro": {zero, real}} {
		t.Run(nome, func(t *testing.T) {
			s := newStore(t)
			root := t.TempDir()
			write(t, filepath.Join(root, "-p", "a.jsonl"), ordem[0])
			if _, err := (&Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}).Run(); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(root, "-p", "b.jsonl"), ordem[1])
			if _, err := (&Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}).Run(); err != nil {
				t.Fatal(err)
			}
			if got := one(t, s, `SELECT tokens_out FROM cost_message`); got != 1159 {
				t.Fatalf("saída = %v, quero 1159", got)
			}
			if got := one(t, s, `SELECT COUNT(*) FROM cost_message`); got != 1 {
				t.Fatalf("duplicou: %v", got)
			}
		})
	}
}

// Defeito nomeado (revisão Opus, 28/11): o Claude grava várias linhas por resposta (uuid diferente, mesmo
// message.id + requestId + uso). Contar por uuid dobra o custo; a resposta conta uma vez, mesmo quando a cópia
// vem em outra transcrição (sessão bifurcada) e a linha de streaming parcial vem antes da final.
func TestVariasLinhasDaMesmaRespostaContamUmaVez(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	ts := "2026-11-24T15:00:00.000Z"
	write(t, filepath.Join(root, "-p", "a.jsonl"),
		claudeMsgReq("u1", "msg_1", "req_1", "S", ts, "claude-sonnet-5-5", 3, 10, 0, 0, 0), // parcial (streaming)
		claudeMsgReq("u2", "msg_1", "req_1", "S", ts, "claude-sonnet-5-5", 3, 500, 1000, 0, 0),
		claudeMsgReq("u3", "msg_1", "req_1", "S", ts, "claude-sonnet-5-5", 3, 500, 1000, 0, 0), // bloco de tool_use, mesmo uso
		claudeMsgReq("u4", "msg_2", "req_2", "S", ts, "claude-sonnet-5-5", 1, 1, 0, 0, 0))
	write(t, filepath.Join(root, "-p", "b.jsonl"), // histórico copiado numa sessão bifurcada
		claudeMsgReq("u2", "msg_1", "req_1", "F", ts, "claude-sonnet-5-5", 3, 500, 1000, 0, 0))
	if _, err := (&Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}).Run(); err != nil {
		t.Fatal(err)
	}
	if got := one(t, s, `SELECT COUNT(*) FROM cost_message`); got != 2 {
		t.Fatalf("mensagens = %v, quero 2 (msg_1 e msg_2)", got)
	}
	if got := one(t, s, `SELECT tokens_out FROM cost_message WHERE id='m:msg_1:req_1'`); got != 500 {
		t.Fatalf("msg_1 deveria ficar com o uso final (500), veio %v", got)
	}
	if got := one(t, s, `SELECT SUM(tokens_out) FROM cost_message`); got != 501 {
		t.Fatalf("saída total = %v, quero 501", got)
	}
}

// Defeito nomeado: arquivo reescrito por cima, ficando MAIOR que o offset salvo, não pode ser lido só do offset.
func TestArquivoReescritoMaiorQueOOffsetERelido(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	f := filepath.Join(root, "-p", "a.jsonl")
	ts := "2026-11-24T15:00:00.000Z"
	write(t, f, claudeMsgReq("a1", "msg_a", "req_a", "S", ts, "claude-sonnet-5-5", 1, 5, 0, 0, 0))
	run := func() {
		t.Helper()
		if _, err := (&Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}).Run(); err != nil {
			t.Fatal(err)
		}
	}
	run()
	write(t, f, // mesmo arquivo, conteúdo novo e mais longo
		claudeMsgReq("b1", "msg_b", "req_b", "S", ts, "claude-sonnet-5-5", 1, 7, 0, 0, 0),
		claudeMsgReq("b2", "msg_c", "req_c", "S", ts, "claude-sonnet-5-5", 1, 9, 0, 0, 0),
		claudeMsgReq("b3", "msg_d", "req_d", "S", ts, "claude-sonnet-5-5", 1, 11, 0, 0, 0))
	run()
	if got := one(t, s, `SELECT COUNT(*) FROM cost_message WHERE id IN ('m:msg_b:req_b','m:msg_c:req_c','m:msg_d:req_d')`); got != 3 {
		t.Fatalf("conteúdo reescrito não foi relido: %v de 3", got)
	}
}

func TestCodexSemModeloGuardaComoDesconhecido(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	write(t, filepath.Join(root, "2026", "11", "24", "rollout-x.jsonl"),
		`{"timestamp":"2026-11-24T15:00:00.000Z","type":"session_meta","payload":{"id":"cx","cwd":"/p"}}`,
		`{"timestamp":"2026-11-24T15:00:01.000Z","type":"token_usage_record","payload":{"session_id":"cx","response_id":"r9","usage":{"input_tokens":10,"cached_input_tokens":0,"output_tokens":5}}}`)
	if _, err := (&Collector{Store: s, Prices: prices(t), CodexRoots: []string{root}}).Run(); err != nil {
		t.Fatal(err)
	}
	if got := one(t, s, `SELECT COUNT(*) FROM cost_message WHERE model='desconhecido' AND priced=0`); got != 1 {
		t.Fatalf("uso sem modelo deveria ser guardado como desconhecido (sem preço): %v", got)
	}
}

// Defeito nomeado: o diretório real de dados tem espaço ("Application Support"); o DSN não pode quebrar.
func TestStoreAbreCaminhoComEspacoEInterrogacao(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Application Support", "Po?dium#1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(dir, "mesa.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := os.Stat(filepath.Join(dir, "mesa.db")); err != nil {
		t.Fatalf("o banco foi criado em outro lugar: %v", err)
	}
}

// Plano 44: o down da 4400 recria cost_calib_sample vazia e idêntica à da 2200 (colunas, CHECK e índice).
func TestMigration4400DropEDownRecriaTabelaIdentica(t *testing.T) {
	s := newStore(t)
	if hasTable(s.DB, "cost_calib_sample") {
		t.Fatal("a 4400 deveria ter apagado cost_calib_sample")
	}
	if err := s.MigrateDown(); err != nil { // desfaz a 7200
		t.Fatal(err)
	}
	if err := s.MigrateDown(); err != nil { // desfaz a 6600
		t.Fatal(err)
	}
	if err := s.MigrateDown(); err != nil { // desfaz a 6000
		t.Fatal(err)
	}
	if err := s.MigrateDown(); err != nil { // desfaz a 4400
		t.Fatal(err)
	}
	if !hasTable(s.DB, "cost_calib_sample") {
		t.Fatal("down da 4400 não recriou cost_calib_sample")
	}
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM cost_calib_sample`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("tabela recriada deveria estar vazia: n=%d err=%v", n, err)
	}
	if _, err := s.DB.Exec(`INSERT INTO cost_calib_sample(account,win,taken_at,resets_at,used_pct,cost_usd) VALUES ('a','5h','t','r',1,1)`); err != nil {
		t.Fatalf("colunas diferentes da 2200: %v", err)
	}
	if _, err := s.DB.Exec(`INSERT INTO cost_calib_sample(account,win,taken_at,resets_at,used_pct,cost_usd) VALUES ('a','1d','t','r',1,1)`); err == nil {
		t.Fatal("CHECK (win IN ('5h','7d')) da 2200 não foi recriado")
	}
	var idx int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='ix_cost_calib_sample'`).Scan(&idx); err != nil || idx != 1 {
		t.Fatalf("índice ix_cost_calib_sample ausente: %d %v", idx, err)
	}
	if err := s.Migrate(); err != nil { // up de novo apaga outra vez
		t.Fatal(err)
	}
	if hasTable(s.DB, "cost_calib_sample") {
		t.Fatal("up da 4400 após o down não apagou a tabela")
	}
}

// Plano 53 (achados 1.3 e 2.3): conta com pasta de login própria tinha custo e contexto zerados, e o coletor
// procurava num caminho fixo. As raízes vêm das contas, pelo RootsFn lido a cada passada (conta nova vale sem
// reiniciar), mais os padrões, sem duplicar pasta que é link para outra.
func TestColetorLeAsPastasDasContasEContaNovaSemReiniciar(t *testing.T) {
	s := newStore(t)
	home := t.TempDir()
	propria := t.TempDir() // <claude_config_dir> de uma conta cadastrada depois
	write(t, filepath.Join(home, ".claude", "projects", "-p-a", "padrao.jsonl"),
		claudeMsg("u1", "padrao", "2026-11-28T12:00:00Z", "claude-sonnet-5-5", 10, 10, 0, 0, 0, false))
	write(t, filepath.Join(propria, "projects", "-p-b", "propria.jsonl"),
		claudeMsg("u2", "propria", "2026-11-28T12:00:00Z", "claude-sonnet-5-5", 10, 10, 0, 0, 0, false))
	codexHome := t.TempDir()
	write(t, filepath.Join(codexHome, "sessions", "2026", "11", "28", "rollout-x.jsonl"), `{"type":"session_meta","payload":{"id":"c1"}}`)

	extraClaude := []string{}
	c := &Collector{Store: s, Prices: prices(t), RootsFn: func() ([]string, []string) {
		return Roots(home, extraClaude, []string{filepath.Join(codexHome, "sessions")})
	}}
	if _, err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if n := one(t, s, `SELECT COUNT(*) FROM cost_message`); n != 1 {
		t.Fatalf("antes de cadastrar a conta: %v mensagens, quero 1 (só a do padrão)", n)
	}
	extraClaude = append(extraClaude, filepath.Join(propria, "projects")) // cadastro feito com o daemon no ar
	if _, err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if n := one(t, s, `SELECT COUNT(*) FROM cost_message`); n != 2 {
		t.Fatalf("depois de cadastrar: %v mensagens, quero 2 (a da pasta própria entrou)", n)
	}
	if n := one(t, s, `SELECT COUNT(*) FROM cost_message WHERE session_ref='propria'`); n != 1 {
		t.Errorf("a sessão da pasta própria não foi coletada")
	}
}

func TestRootsSoPastasQueExistemESemDuplicarLink(t *testing.T) {
	home := t.TempDir()
	real := filepath.Join(home, ".claude", "projects")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "projects-link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	cl, cx := Roots(home, []string{link, filepath.Join(home, "nao-existe"), real}, nil)
	if len(cl) != 1 {
		t.Errorf("claude: %v, quero 1 (link e pasta real são a mesma; inexistente fora)", cl)
	}
	if len(cx) != 0 {
		t.Errorf("codex sem pasta: %v", cx)
	}
}
