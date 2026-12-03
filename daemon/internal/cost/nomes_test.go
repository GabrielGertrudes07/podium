package cost

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lnTitulo(sess, custom, ai string) string {
	if custom != "" {
		return `{"type": "custom-title", "customTitle": "` + custom + `", "sessionId": "` + sess + `"}`
	}
	return `{"type":"ai-title","aiTitle":"` + ai + `","sessionId":"` + sess + `"}`
}

func lnPedido(sess, content string) string {
	return `{"type":"user","isSidechain":false,"sessionId":"` + sess + `","message":{"role":"user","content":` + content + `}}`
}

// rotulos coleta e devolve o rótulo e a pasta da sessão sem vínculo Podium (chave = session_ref).
func rotulo(t *testing.T, svc *Service, key string) (string, string) {
	t.Helper()
	sum, err := svc.Summary(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	r := row(t, sum.BySession, key)
	return r.Label, r.Project
}

func svcCom(t *testing.T, linhas map[string][]string) (*Service, *Store, *Collector, string) {
	t.Helper()
	s := newStore(t)
	root := t.TempDir()
	for sess, ls := range linhas {
		write(t, filepath.Join(root, "-p-a", sess+".jsonl"), append(ls, claudeMsg("m-"+sess, sess, "2026-11-28T14:00:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false))...)
	}
	c := &Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}
	if _, err := c.Run(); err != nil {
		t.Fatal(err)
	}
	return &Service{Store: s, Now: func() time.Time { return time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC) }}, s, c, root
}

// Defeito nomeado: todas as sessões do Dashboard aparecerem com o nome da pasta ("MIGRACAO-RUST").
func TestRotuloDoCustoPrioridade(t *testing.T) {
	longo := strings.Repeat("palavra ", 20)
	svc, _, _, _ := svcCom(t, map[string][]string{
		"varios":  {lnTitulo("varios", "", "IA velho"), lnTitulo("varios", "PLANO 04 - velho", ""), lnTitulo("varios", "", "Central API Rust"), lnTitulo("varios", "PLANO 04 - Central Rust lote 1", "")},
		"soai":    {lnPedido("soai", `"ignorado"`), lnTitulo("soai", "", "Só o título da IA")},
		"pedido":  {lnPedido("pedido", `"<local-command-caveat>Caveat: x</local-command-caveat>"`), lnPedido("pedido", `"<system-reminder>lixo</system-reminder>"`), lnPedido("pedido", `"  Corrige o\n  login   do app  "`), lnPedido("pedido", `"segundo pedido"`)},
		"blocos":  {lnPedido("blocos", `[{"type":"text","text":"Pedido em bloco"}]`)},
		"longo":   {lnPedido("longo", `"`+longo+`"`)},
		"nada":    {`{"type":"mode","mode":"normal","sessionId":"nada"}`},
		"subnada": {`{"type":"user","isSidechain":true,"sessionId":"subnada","message":{"content":"pedido de subagente"}}`},
	})
	casos := map[string]string{
		"varios":  "PLANO 04 - Central Rust lote 1",
		"soai":    "Só o título da IA",
		"pedido":  "Corrige o login do app",
		"blocos":  "Pedido em bloco",
		"nada":    "a", // pasta (cwd /p/a)
		"subnada": "a",
	}
	for k, want := range casos {
		got, proj := rotulo(t, svc, k)
		if got != want {
			t.Errorf("%s: rótulo = %q, quero %q", k, got, want)
		}
		if proj != "a" {
			t.Errorf("%s: pasta = %q, quero a", k, proj)
		}
	}
	got, _ := rotulo(t, svc, "longo")
	if n := len([]rune(got)); n > 61 || !strings.HasSuffix(got, "…") {
		t.Errorf("pedido longo não foi cortado em ~60 caracteres com reticências: %q (%d)", got, n)
	}
}

// Defeito nomeado: renomear no Podium não mudar o nome no custo (o título do Podium vale sobre o do jsonl).
func TestRotuloPodiumVenceJsonl(t *testing.T) {
	svc, s, _, _ := svcCom(t, map[string][]string{"s1": {lnTitulo("s1", "Nome do jsonl", "")}})
	if err := s.LinkSession("s1", "S-1", "", "principal", "Nome no Podium"); err != nil {
		t.Fatal(err)
	}
	if got, _ := rotulo(t, svc, "S-1"); got != "Nome no Podium" {
		t.Errorf("rótulo = %q, quero o título do Podium", got)
	}
	if err := s.LinkSession("s1", "S-1", "", "principal", "Renomeada"); err != nil {
		t.Fatal(err)
	}
	if got, _ := rotulo(t, svc, "S-1"); got != "Renomeada" {
		t.Errorf("após renomear: %q", got)
	}
}

func TestRotuloSessaoPodiumSemTituloUsaJsonl(t *testing.T) {
	svc, s, _, _ := svcCom(t, map[string][]string{"s2": {lnTitulo("s2", "Nome do jsonl", "")}})
	if err := s.LinkSession("s2", "S-2", "", "principal", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := rotulo(t, svc, "S-2"); got != "Nome do jsonl" {
		t.Errorf("sem título no Podium: %q", got)
	}
}

// Defeito nomeado: a leitura incremental reler tudo / perder o nome novo gravado depois do offset / duplicar.
func TestNomesIncrementalSemDuplicarEAtualiza(t *testing.T) {
	svc, s, c, root := svcCom(t, map[string][]string{"inc": {lnPedido("inc", `"Primeiro pedido"`), lnTitulo("inc", "", "IA 1")}})
	f := filepath.Join(root, "-p-a", "inc.jsonl")
	if got, _ := rotulo(t, svc, "inc"); got != "IA 1" {
		t.Fatalf("rótulo = %q", got)
	}
	// o dono renomeia (custom-title novo no fim) e o usuário faz outro pedido: o pedido NÃO substitui o primeiro
	appendRaw(t, f, lnTitulo("inc", "Nome do dono", "")+"\n"+lnPedido("inc", `"Segundo pedido"`)+"\n")
	if _, err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if got, _ := rotulo(t, svc, "inc"); got != "Nome do dono" {
		t.Errorf("após renomear: %q", got)
	}
	if n := one(t, s, `SELECT COUNT(*) FROM cost_name WHERE session_ref='inc'`); n != 1 {
		t.Errorf("linhas em cost_name = %v, quero 1", n)
	}
	if p := func() string {
		var p string
		_ = s.DB.QueryRow(`SELECT prompt FROM cost_name WHERE session_ref='inc'`).Scan(&p)
		return p
	}(); p != "Primeiro pedido" {
		t.Errorf("prompt = %q, quero o primeiro pedido", p)
	}
	// nova passada sem mudança não mexe em nada
	res, err := c.Run()
	if err != nil || res.Files != 0 {
		t.Errorf("passada sem novidade: %+v %v", res, err)
	}
}

// Defeito nomeado: sessões já lidas antes desta versão ficarem sem nome (offset no fim do arquivo).
func TestMigrationReleHistoricoParaNomes(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	f := filepath.Join(root, "-p-a", "velha.jsonl")
	write(t, f, lnTitulo("velha", "Sessão antiga", ""), claudeMsg("v1", "velha", "2026-11-28T14:00:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false))
	c := &Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}
	if _, err := c.Run(); err != nil {
		t.Fatal(err)
	}
	// simula o estado de antes da migration: sem nomes e offset no fim
	if _, err := s.DB.Exec(`DELETE FROM cost_name`); err != nil {
		t.Fatal(err)
	}
	b, err := migrationsFS.ReadFile("migrations/6000_nomes.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`DROP TABLE cost_name`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(string(b)); err != nil {
		t.Fatal(err)
	}
	c.seen = nil // a migration roda antes de o coletor existir: cache de stat vazio
	res, err := c.Run()
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 0 {
		t.Errorf("a releitura duplicou/alterou mensagens: %d", res.Added)
	}
	var n string
	if err := s.DB.QueryRow(`SELECT custom FROM cost_name WHERE session_ref='velha'`).Scan(&n); err != nil || n != "Sessão antiga" {
		t.Errorf("nome = %q %v", n, err)
	}
	if v := one(t, s, `SELECT COUNT(*) FROM cost_message`); v != 1 {
		t.Errorf("mensagens = %v, quero 1", v)
	}
}

// Defeito nomeado: o 1º pedido do Codex vir com as instruções do AGENTS.md.
func TestNomesCodexPrimeiroPedido(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	user := func(txt string) string {
		return `{"timestamp":"2026-11-28T14:00:00.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"` + txt + `"}]}}`
	}
	write(t, filepath.Join(root, "2026", "rollout-x.jsonl"),
		`{"timestamp":"2026-11-28T14:00:00.000Z","type":"session_meta","payload":{"id":"cx1","cwd":"/p/codexproj"}}`,
		`{"timestamp":"2026-11-28T14:00:00.000Z","type":"turn_context","payload":{"model":"gpt-x"}}`,
		user(`# AGENTS.md instructions for /p\n\n<INSTRUCTIONS>x</INSTRUCTIONS>`),
		user(`<environment_context>x</environment_context>`),
		user(`procura os vídeos modelo`),
		user(`outro pedido`),
		`{"timestamp":"2026-11-28T14:00:01.000Z","type":"token_usage_record","payload":{"response_id":"r1","usage":{"input_tokens":10,"output_tokens":5}}}`)
	c := &Collector{Store: s, Prices: prices(t), CodexRoots: []string{root}}
	if _, err := c.Run(); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Store: s, Now: func() time.Time { return time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC) }}
	if got, proj := rotulo(t, svc, "cx1"); got != "procura os vídeos modelo" || proj != "codexproj" {
		t.Errorf("rótulo = %q pasta = %q", got, proj)
	}
}
