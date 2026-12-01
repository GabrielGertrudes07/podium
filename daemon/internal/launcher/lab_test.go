package launcher

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 23 (laboratório de economia de tokens): opção por sessão, desligada por padrão. Sem a opção nada muda; com ela entram só os
// itens configurados (tool search, hook do rtk MESCLADO ao settings do daemon, MCP da serena), no lançamento e no resume.

func envTem(env []string, prefixo string) (string, bool) {
	for _, e := range slices.Backward(env) {
		if strings.HasPrefix(e, prefixo) {
			return e, true
		}
	}
	return "", false
}

func settingsArg(t *testing.T, args []string) string {
	t.Helper()
	for i := len(args) - 2; i >= 0; i-- {
		if args[i] == "--settings" {
			return args[i+1]
		}
	}
	t.Fatalf("sem --settings nos args: %q", args)
	return ""
}

func TestLabTabela(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "hooks.json")
	if err := os.WriteFile(base, []byte(`{"hooks":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"podium-hook pre"}]}],"Stop":[{"hooks":[{"type":"command","command":"podium-hook stop"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	todos := LabItens{ToolSearch: true, RtkBin: "/lab/bin/rtk", SerenaBin: "/lab/bin/serena", SerenaHome: "/lab/serena-home", Dir: filepath.Join(dir, "lab")}
	casos := []struct {
		nome     string
		lab      func(string) bool
		itens    LabItens
		agente   string
		resume   bool
		toolSrch bool
		rtk      bool
		serena   bool
	}{
		{"sem a opção: nada muda, mesmo com itens configurados", func(string) bool { return false }, todos, "claude", false, false, false, false},
		{"sem a função Lab (nil): nada muda", nil, todos, "claude", false, false, false, false},
		{"com a opção, sem itens configurados: nada muda", func(string) bool { return true }, LabItens{}, "claude", false, false, false, false},
		{"opção + todos os itens", func(string) bool { return true }, todos, "claude", false, true, true, true},
		{"o resume repete o laboratório", func(string) bool { return true }, todos, "claude", true, true, true, true},
		{"só tool search", func(string) bool { return true }, LabItens{ToolSearch: true}, "claude", false, true, false, false},
		{"só rtk", func(string) bool { return true }, LabItens{RtkBin: "/lab/bin/rtk", Dir: filepath.Join(dir, "lab")}, "claude", false, false, true, false},
		{"só serena", func(string) bool { return true }, LabItens{SerenaBin: "/lab/bin/serena", Dir: filepath.Join(dir, "lab")}, "claude", false, false, false, true},
		{"Codex ignora o laboratório", func(string) bool { return true }, todos, "codex", false, false, false, false},
	}
	for _, c := range casos {
		l := &Launcher{Claude: "/bin/claude", Codex: "/bin/codex", Lab: c.lab, LabItens: c.itens, ExtraArgs: ClaudeHookArgs(base)}
		x := claudeSess(nil)
		x.Agent = c.agente
		if c.agente == "codex" {
			x.AgentSessionID = "conv"
		}
		got, err := l.Command(session.Spec{Session: x, Resume: c.resume})
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		_, temTS := envTem(got.Env, "ENABLE_TOOL_SEARCH=true")
		if temTS != c.toolSrch {
			t.Errorf("%s: ENABLE_TOOL_SEARCH presente=%v, quer %v: %q", c.nome, temTS, c.toolSrch, got.Env)
		}
		temMCP := slices.Contains(got.Args, "--mcp-config")
		if temMCP != c.serena {
			t.Errorf("%s: --mcp-config presente=%v, quer %v: %q", c.nome, temMCP, c.serena, got.Args)
		}
		if c.agente == "claude" {
			s := settingsArg(t, got.Args)
			b, err := os.ReadFile(s)
			if err != nil {
				t.Fatalf("%s: %v", c.nome, err)
			}
			temRtk := strings.Contains(string(b), "/lab/bin/rtk hook claude")
			if temRtk != c.rtk {
				t.Errorf("%s: hook do rtk presente=%v, quer %v", c.nome, temRtk, c.rtk)
			}
			// o hook de status do Podium nunca pode sumir (só um --settings vale para o claude)
			if !strings.Contains(string(b), "podium-hook pre") || !strings.Contains(string(b), "podium-hook stop") {
				t.Errorf("%s: os hooks do Podium se perderam no settings: %s", c.nome, b)
			}
			if !c.rtk && s != base {
				t.Errorf("%s: sem rtk o --settings deve continuar o do daemon (%s), veio %s", c.nome, base, s)
			}
		}
		if c.rtk || c.serena {
			p, ok := envTem(got.Env, "PATH=")
			if !ok || !strings.Contains(p, "/lab/bin") {
				t.Errorf("%s: PATH sem a pasta do laboratório: %q", c.nome, p)
			}
		}
	}
}

func TestLabSerenaMCPeSemSegredo(t *testing.T) {
	dir := t.TempDir()
	l := &Launcher{Claude: "/bin/claude", Lab: func(string) bool { return true },
		LabItens: LabItens{SerenaBin: "/lab/bin/serena", SerenaHome: "/lab/sh", Dir: dir}}
	got, err := l.Command(session.Spec{Session: claudeSess(nil)})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.Index(got.Args, "--mcp-config")
	if i < 0 {
		t.Fatalf("sem --mcp-config: %q", got.Args)
	}
	b, err := os.ReadFile(got.Args[i+1])
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		McpServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	s := cfg.McpServers["serena"]
	if s.Command != "/lab/bin/serena" || !slices.Contains(s.Args, "--project-from-cwd") || s.Env["SERENA_HOME"] != "/lab/sh" {
		t.Errorf("mcp da serena errado: %+v", s)
	}
	if st, _ := os.Stat(got.Args[i+1]); st.Mode().Perm() != 0o600 {
		t.Errorf("arquivo do mcp com permissão %v, quer 0600", st.Mode().Perm())
	}
}

// O laboratório nunca impede a sessão de abrir: pasta de trabalho impossível = comando original, sem erro.
func TestLabFalhaDePreparoNaoBloqueiaASessao(t *testing.T) {
	arquivo := filepath.Join(t.TempDir(), "arquivo")
	if err := os.WriteFile(arquivo, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l := &Launcher{Claude: "/bin/claude", Lab: func(string) bool { return true },
		LabItens: LabItens{ToolSearch: true, SerenaBin: "/lab/bin/serena", Dir: filepath.Join(arquivo, "sub")}} // Dir dentro de um arquivo
	got, err := l.Command(session.Spec{Session: claudeSess(nil)})
	if err != nil {
		t.Fatalf("o laboratório derrubou o lançamento: %v", err)
	}
	if _, ok := envTem(got.Env, "ENABLE_TOOL_SEARCH"); ok || slices.Contains(got.Args, "--mcp-config") {
		t.Errorf("com o preparo falho nada do laboratório deveria entrar: %q %q", got.Env, got.Args)
	}
}

func TestLabSoAplicaAEstaSessao(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude", Lab: func(id string) bool { return id == "lab" }, LabItens: LabItens{ToolSearch: true}}
	a := claudeSess(func(x *store.Session) { x.ID = "lab" })
	b := claudeSess(func(x *store.Session) { x.ID = "outra" })
	ga, _ := l.Command(session.Spec{Session: a})
	gb, _ := l.Command(session.Spec{Session: b})
	if _, ok := envTem(ga.Env, "ENABLE_TOOL_SEARCH=true"); !ok {
		t.Error("a sessão com a opção não recebeu o item")
	}
	if _, ok := envTem(gb.Env, "ENABLE_TOOL_SEARCH"); ok {
		t.Error("a opção vazou para outra sessão")
	}
}

func TestLabItensDoAmbiente(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "rtk")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"PODIUM_LAB_TOOL_SEARCH": "1", "PODIUM_LAB_RTK": bin, "PODIUM_LAB_SERENA": filepath.Join(dir, "nao-existe"), "PODIUM_LAB_SERENA_HOME": "/sh"}
	got := LabItensDoAmbiente("/d/lab", func(k string) string { return env[k] })
	if !got.ToolSearch || got.RtkBin != bin || got.SerenaBin != "" || got.SerenaHome != "/sh" || got.Dir != "/d/lab" {
		t.Errorf("itens = %+v (serena inexistente deve ficar de fora)", got)
	}
	if vazio := LabItensDoAmbiente("/d/lab", func(string) string { return "" }); vazio.Ligado() {
		t.Errorf("sem variáveis nada pode ligar: %+v", vazio)
	}
}

// Integração #163+#164: com a lista de conectores da sessão (allowedMcpServers) o claude bloqueia todo MCP fora dela; a serena do
// laboratório tem que entrar nela, sem perder o Podium nem o hook do rtk, e sem a lista de conectores nada é inventado.
func TestLabSerenaEntraNaListaDeConectoresPermitidos(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.json")
	if err := os.WriteFile(base, []byte(`{"allowedMcpServers":[{"serverName":"podium"},{"serverName":"github"}],"hooks":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	l := &Launcher{Claude: "/bin/claude", Lab: func(string) bool { return true },
		ExtraArgs: func(session.Spec) []string { return []string{"--settings", base} },
		LabItens:  LabItens{RtkBin: "/lab/bin/rtk", SerenaBin: "/lab/bin/serena", Dir: filepath.Join(dir, "lab")}}
	got, err := l.Command(session.Spec{Session: claudeSess(nil)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(settingsArg(t, got.Args))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Permitidos []map[string]string        `json:"allowedMcpServers"`
		Hooks      map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	var nomes []string
	for _, e := range cfg.Permitidos {
		nomes = append(nomes, e["serverName"])
	}
	if !slices.Equal(nomes, []string{"podium", "github", "serena"}) {
		t.Errorf("allowedMcpServers = %v, quer podium, github, serena", nomes)
	}
	if _, ok := cfg.Hooks["PreToolUse"]; !ok {
		t.Errorf("o hook do rtk sumiu do settings: %s", b)
	}
	// sem allowedMcpServers (sessão sem restrição de conectores) o settings segue o mesmo, sem lista inventada
	semLista := filepath.Join(dir, "sem.json")
	_ = os.WriteFile(semLista, []byte(`{"hooks":{}}`), 0o600)
	novo, err := permitirMCPNoSettings([]string{"--settings", semLista}, "serena", filepath.Join(dir, "x.json"))
	if err != nil || novo[1] != semLista {
		t.Errorf("sem allowedMcpServers devia devolver os args intactos: %q, %v", novo, err)
	}
}
