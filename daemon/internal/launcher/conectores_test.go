package launcher

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/conectores"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Valor do ÚLTIMO --settings (é o único que o claude 2.1.332 respeita) e quantos há.
func settingsDe(args []string) (string, int) {
	v, n := "", 0
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "--settings" {
			v, n = args[i+1], n+1
		}
	}
	return v, n
}

func lerSettings(t *testing.T, caminho string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(caminho)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Plano 25: a sessão sobe SÓ com os conectores ligados. Prova pelos argumentos: um único --settings (o último é o que vale), com os
// hooks que já existiam preservados e a allowlist mesclada; o MCP do Podium sempre dentro; nada ligado = só o do Podium.
func TestSessaoSobeSoComOsConectoresLigados(t *testing.T) {
	dir := t.TempDir()
	hooks := filepath.Join(dir, "hooks.json")
	if err := os.WriteFile(hooks, []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"podiumd hook"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	casos := []struct {
		nome   string
		regras []conectores.Regra
		chrome bool
		allow  []map[string]string
		mcp    []string
	}{
		{"nada ligado: só o podium", nil, false, []map[string]string{{"serverName": "podium"}}, nil},
		{"chrome", nil, true, []map[string]string{{"serverName": "podium"}, {"serverName": "claude-in-chrome"}}, nil},
		{"um claude.ai (por URL) e um de projeto (por nome)", []conectores.Regra{
			{Nome: "claude.ai LOJA MCP", Origem: api.ConectorOrigemClaudeAI, Tipo: conectores.TipoRemoto, Alvo: "https://mcp.loja.example/mcp"},
			{Nome: "banco", Origem: api.ConectorOrigemProjeto, Tipo: conectores.TipoStdio, Alvo: "npx banco"},
		}, false, []map[string]string{{"serverName": "podium"}, {"serverUrl": "https://mcp.loja.example/mcp"}, {"serverName": "banco"}}, []string{"banco"}},
	}
	for _, c := range casos {
		l := &Launcher{Claude: "/bin/claude", ExtraArgs: ClaudeHookArgs(hooks), SettingsDir: filepath.Join(dir, "mcp"),
			Conectores: func(string) ([]conectores.Regra, error) { return c.regras, nil }}
		got, err := l.Command(session.Spec{Session: store.Session{ID: "s1", Agent: api.AgentClaude, Model: "m", Effort: "low", Folder: "/p", AgentSessionID: "s1", Chrome: c.chrome}})
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		v, n := settingsDe(got.Args)
		if n != 1 {
			t.Fatalf("%s: %d --settings (o claude só respeita o último): %v", c.nome, n, got.Args)
		}
		if v != filepath.Join(dir, "mcp", "s1.json") {
			t.Fatalf("%s: --settings = %q", c.nome, v)
		}
		st := lerSettings(t, v)
		if _, ok := st["hooks"]; !ok {
			t.Errorf("%s: os hooks sumiram do settings mesclado: %v", c.nome, st)
		}
		b, _ := json.Marshal(st["allowedMcpServers"])
		var allow []map[string]string
		_ = json.Unmarshal(b, &allow)
		if !reflect.DeepEqual(allow, c.allow) {
			t.Errorf("%s: allowedMcpServers = %v, quer %v", c.nome, allow, c.allow)
		}
		var mcp []string
		if x, ok := st["enabledMcpjsonServers"]; ok {
			b, _ := json.Marshal(x)
			_ = json.Unmarshal(b, &mcp)
		}
		if !reflect.DeepEqual(mcp, c.mcp) {
			t.Errorf("%s: enabledMcpjsonServers = %v, quer %v", c.nome, mcp, c.mcp)
		}
		if fi, _ := os.Stat(v); fi == nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: o arquivo de settings devia ser 0600", c.nome)
		}
	}
}

// Sem arquivo de hooks nos args, o launcher acrescenta o --settings; JSON inline também é mesclado; o arquivo original não é tocado.
func TestSettingsSemHooksEInline(t *testing.T) {
	dir := t.TempDir()
	l := &Launcher{Claude: "/bin/claude", SettingsDir: dir, Conectores: func(string) ([]conectores.Regra, error) { return nil, nil }}
	got, err := l.Command(session.Spec{Session: store.Session{ID: "s2", Agent: api.AgentClaude, Model: "m", Effort: "low", Folder: "/p", AgentSessionID: "s2"}})
	if err != nil {
		t.Fatal(err)
	}
	if v, n := settingsDe(got.Args); n != 1 || v != filepath.Join(dir, "s2.json") {
		t.Fatalf("sem hooks: %v", got.Args)
	}
	l.ExtraArgs = func(session.Spec) []string { return []string{"--settings", `{"hooks":{"X":[]}}`} }
	got, err = l.Command(session.Spec{Session: store.Session{ID: "s3", Agent: api.AgentClaude, Model: "m", Effort: "low", Folder: "/p", AgentSessionID: "s3"}})
	if err != nil {
		t.Fatal(err)
	}
	v, n := settingsDe(got.Args)
	if st := lerSettings(t, v); n != 1 || st["hooks"] == nil || st["allowedMcpServers"] == nil {
		t.Fatalf("inline: %d %v", n, st)
	}
}

// Erro ao ler as regras aborta o lançamento: subir sem restrição abriria todos os conectores da conta. Codex não é tocado.
func TestErroNasRegrasAbortaOLancamentoECodexFicaFora(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude", Codex: "/bin/codex", SettingsDir: t.TempDir(), Conectores: func(string) ([]conectores.Regra, error) { return nil, errors.New("banco fechado") }}
	if _, err := l.Command(session.Spec{Session: store.Session{ID: "s4", Agent: api.AgentClaude, Model: "m", Effort: "low", Folder: "/p", AgentSessionID: "s4"}}); err == nil {
		t.Fatal("erro nas regras devia abortar")
	}
	cx, err := l.Command(session.Spec{Session: store.Session{ID: "s5", Agent: api.AgentCodex, Model: "m", Effort: "low", Folder: "/p"}})
	if err != nil {
		t.Fatal(err)
	}
	if v, n := settingsDe(cx.Args); n != 0 || v != "" {
		t.Errorf("codex recebeu --settings: %v", cx.Args)
	}
}

// Nit 5 da revisão do #163: o settings da sessão leva a URL do remoto (pode ter chave) e ficava no disco para sempre.
func TestRemoverSettingsMCPApagaSoOArquivoDaSessao(t *testing.T) {
	dir := t.TempDir()
	escreve := func(n string) string {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte(`{"allowedMcpServers":[{"serverUrl":"https://x/mcp?key=SEGREDO"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := escreve("sessao-a.json"), escreve("sessao-b.json")
	fora := filepath.Join(filepath.Dir(dir), "fora-"+filepath.Base(dir)+".json")
	if err := os.WriteFile(fora, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(fora) })

	RemoverSettingsMCP(dir, "sessao-a")
	if _, err := os.Stat(a); !os.IsNotExist(err) {
		t.Errorf("o settings da sessão encerrada continua no disco: %v", err)
	}
	if _, err := os.Stat(b); err != nil {
		t.Errorf("apagou o de outra sessão: %v", err)
	}
	for _, ruim := range []string{"", ".", "..", "../fora-" + filepath.Base(dir), "x/../sessao-b"} { // id com caminho: ignora
		RemoverSettingsMCP(dir, ruim)
	}
	if _, err := os.Stat(fora); err != nil {
		t.Errorf("id com ../ apagou arquivo fora da pasta: %v", err)
	}
	if _, err := os.Stat(b); err != nil {
		t.Errorf("id com caminho apagou o de outra sessão: %v", err)
	}
	RemoverSettingsMCP(dir, "nunca-existiu") // não falha nem faz nada
}

// Defeito nomeado (achado ao corrigir o item 2 da revisão do #163): o criar_sessao abre a executora com lean (--strict-mcp-config), que
// ignora todo MCP fora do --mcp-config. Com conector ligado (herdado da mãe) a allowlist ficava inútil e a filha nascia sem ele.
func TestStrictMcpConfigSoSaiQuandoHaConectorLigado(t *testing.T) {
	dir := t.TempDir()
	hooks := filepath.Join(dir, "hooks.json")
	if err := os.WriteFile(hooks, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	loja := conectores.Regra{Nome: "claude.ai LOJA MCP", Origem: api.ConectorOrigemClaudeAI, Tipo: conectores.TipoRemoto, Alvo: "https://b/mcp"}
	casos := []struct {
		nome   string
		lean   bool
		regras []conectores.Regra
		strict bool
	}{
		{"lean sem conector: continua estrito", true, nil, true},
		{"lean com conector herdado: o strict sai", true, []conectores.Regra{loja}, false},
		{"sem lean com conector: nunca teve strict", false, []conectores.Regra{loja}, false},
		{"sem lean sem conector: nunca teve strict", false, nil, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			l := &Launcher{Claude: "/bin/claude", ExtraArgs: ClaudeHookArgs(hooks), SettingsDir: filepath.Join(dir, "mcp"),
				Conectores: func(string) ([]conectores.Regra, error) { return c.regras, nil }}
			got, err := l.Command(session.Spec{Session: store.Session{ID: "s9", Agent: api.AgentClaude, Model: "m", Effort: "low", Folder: "/p", AgentSessionID: "s9", Lean: c.lean}})
			if err != nil {
				t.Fatal(err)
			}
			tem := false
			for _, a := range got.Args {
				tem = tem || a == "--strict-mcp-config"
			}
			if tem != c.strict {
				t.Errorf("--strict-mcp-config presente = %v, quer %v: %v", tem, c.strict, got.Args)
			}
			if v, n := settingsDe(got.Args); n != 1 || v != filepath.Join(dir, "mcp", "s9.json") {
				t.Errorf("--settings quebrou ao tirar o strict: %q (%d)", v, n)
			}
		})
	}
}
