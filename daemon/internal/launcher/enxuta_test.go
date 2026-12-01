package launcher

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 37 (executora enxuta): a sessão enxuta não carrega os MCP do usuário (--strict-mcp-config), mas o MCP do Podium
// continua entrando por --mcp-config; skills=false vira --disable-slash-commands; o resume repete os mesmos modos.

func claudeSess(mut func(*store.Session)) store.Session {
	x := store.Session{ID: "sid", Agent: "claude", Model: "m", Effort: "low", Folder: "/p", AgentSessionID: "sid"}
	if mut != nil {
		mut(&x)
	}
	return x
}

func TestModosDaExecutoraNoArgvDoClaude(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude"}
	casos := []struct {
		nome      string
		mut       func(*store.Session)
		strictMCP bool
		semSkills bool
		comChrome bool
	}{
		{"padrão: tudo como antes", nil, false, false, false},
		{"enxuta", func(x *store.Session) { x.Lean = true }, true, false, false},
		{"sem skills", func(x *store.Session) { x.NoSkills = true }, false, true, false},
		{"chrome", func(x *store.Session) { x.Chrome = true }, false, false, true},
		{"enxuta + sem skills + chrome", func(x *store.Session) { x.Lean, x.NoSkills, x.Chrome = true, true, true }, true, true, true},
	}
	for _, c := range casos {
		for _, resume := range []bool{false, true} { // o resume repete os modos registrados na sessão
			got, err := l.Command(session.Spec{Session: claudeSess(c.mut), Resume: resume, Prompt: "oi"})
			if err != nil {
				t.Fatalf("%s: %v", c.nome, err)
			}
			if slices.Contains(got.Args, "--strict-mcp-config") != c.strictMCP {
				t.Errorf("%s (resume=%v): --strict-mcp-config presente=%v, quer %v: %q", c.nome, resume, !c.strictMCP, c.strictMCP, got.Args)
			}
			if slices.Contains(got.Args, "--disable-slash-commands") != c.semSkills {
				t.Errorf("%s (resume=%v): --disable-slash-commands presente=%v, quer %v: %q", c.nome, resume, !c.semSkills, c.semSkills, got.Args)
			}
			if slices.Contains(got.Args, "--chrome") != c.comChrome {
				t.Errorf("%s (resume=%v): --chrome presente=%v, quer %v: %q", c.nome, resume, !c.comChrome, c.comChrome, got.Args)
			}
			if slices.Contains(got.Args, "oi") {
				t.Errorf("%s: o prompt não pode ir no argv (plano 57 G), veio %q", c.nome, got.Args)
			}
		}
	}
}

func TestModosDaExecutoraNaoMudamOCodex(t *testing.T) {
	l := &Launcher{Codex: "/bin/codex"}
	base, _ := l.Command(session.Spec{Session: store.Session{ID: "s", Agent: "codex", Model: "m", Effort: "low", AgentSessionID: "c"}})
	got, err := l.Command(session.Spec{Session: store.Session{ID: "s", Agent: "codex", Model: "m", Effort: "low", AgentSessionID: "c", Lean: true, NoSkills: true, Chrome: true}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(base.Args, got.Args) {
		t.Errorf("o Codex não tem esses modos: args = %q, quer os mesmos de sempre %q", got.Args, base.Args)
	}
}

// A sessão enxuta de uma executora NÃO pode perder o MCP do Podium (reportar_status): o --mcp-config do Podium continua,
// e o arquivo carrega o servidor "podium". Sem o strict, o MCP do usuário também entraria.
func TestExecutoraEnxutaMantemOMCPDoPodium(t *testing.T) {
	dir := t.TempDir()
	inj := &orchestrator.Injector{Dir: dir, Exe: "/bin/podiumd", APIURL: "http://127.0.0.1:1", Scopes: orchestrator.NewScopes(0)}
	l := &Launcher{Claude: "/bin/claude", Orchestrator: inj.Prepare}
	mae := "mae"
	for _, orq := range []bool{false, true} { // executora (com mãe) e orquestradora
		x := claudeSess(func(x *store.Session) { x.Lean, x.NoSkills = true, true; x.Orchestrator = orq })
		if !orq {
			x.ParentID = &mae
		}
		got, err := l.Command(session.Spec{Session: x, Prompt: "faça X"})
		if err != nil {
			t.Fatal(err)
		}
		i := slices.Index(got.Args, "--mcp-config")
		if i < 0 || !slices.Contains(got.Args, "--strict-mcp-config") || !slices.Contains(got.Args, "--disable-slash-commands") {
			t.Fatalf("orquestradora=%v: faltam --mcp-config/--strict-mcp-config/--disable-slash-commands: %q", orq, got.Args)
		}
		b, err := os.ReadFile(got.Args[i+1])
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			MCP map[string]any `json:"mcpServers"`
		}
		if err := json.Unmarshal(b, &cfg); err != nil || cfg.MCP["podium"] == nil || len(cfg.MCP) != 1 {
			t.Fatalf("o arquivo %s deve ter só o servidor podium: %s (%v)", filepath.Base(got.Args[i+1]), b, err)
		}
		if slices.Contains(got.Args, "faça X") {
			t.Errorf("o prompt não pode ir no argv (plano 57 G): %q", got.Args)
		}
	}
}
