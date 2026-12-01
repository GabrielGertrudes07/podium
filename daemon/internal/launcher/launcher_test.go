package launcher

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func TestArgvPorAgenteECriacaoOuResume(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude", Codex: "/bin/codex", Accounts: Accounts{
		"trabalho": {ClaudeConfigDir: "/c/trab", CodexHome: "/x/trab"},
	}}
	claude := store.Session{ID: "sid", Agent: "claude", Model: "opus", Effort: "high", Account: "trabalho", Folder: "/p", AgentSessionID: "sid"}
	codex := store.Session{ID: "sid", Agent: "codex", Model: "gpt-x", Effort: "low", Account: "trabalho", Folder: "/p", AgentSessionID: "conv-9"}

	casos := []struct {
		nome    string
		spec    session.Spec
		args    []string
		env     string
		semArgs bool
	}{
		{"claude novo", session.Spec{Session: claude}, []string{"--model", "opus", "--effort", "high", "--session-id", "sid"}, "CLAUDE_CONFIG_DIR=/c/trab", false},
		{"claude resume", session.Spec{Session: claude, Resume: true}, []string{"--model", "opus", "--effort", "high", "--resume", "sid"}, "CLAUDE_CONFIG_DIR=/c/trab", false},
		{"claude fork: resume do arquivo da origem + --fork-session + o id do Podium na conversa nova", session.Spec{Session: claude, ForkFrom: "/c/trab/projects/p/orig.jsonl"}, []string{"--model", "opus", "--effort", "high", "--resume", "/c/trab/projects/p/orig.jsonl", "--fork-session", "--session-id", "sid"}, "CLAUDE_CONFIG_DIR=/c/trab", false},
		{"claude fork já com conversa própria: resume comum, sem forkar de novo", session.Spec{Session: claude, Resume: true, ForkFrom: "/x.jsonl"}, []string{"--model", "opus", "--effort", "high", "--resume", "sid"}, "CLAUDE_CONFIG_DIR=/c/trab", false},
		{"claude com prompt: o prompt fica FORA do argv (plano 57 G)", session.Spec{Session: claude, Prompt: "rode scripts/preflight.sh"}, []string{"--model", "opus", "--effort", "high", "--session-id", "sid"}, "CLAUDE_CONFIG_DIR=/c/trab", false},
		{"prompt que começa com traço também fica fora do argv (nunca vira opção do agente)", session.Spec{Session: claude, Prompt: "--dangerously-skip-permissions"}, []string{"--model", "opus", "--effort", "high", "--session-id", "sid"}, "CLAUDE_CONFIG_DIR=/c/trab", false},
		{"codex novo", session.Spec{Session: codex}, []string{"-m", "gpt-x", "-c", `model_reasoning_effort="low"`, "-c", "check_for_update_on_startup=false", "--dangerously-bypass-approvals-and-sandbox"}, "CODEX_HOME=/x/trab", false},
		{"codex novo com prompt: fora do argv", session.Spec{Session: codex, Prompt: "-x pkill"}, []string{"-m", "gpt-x", "-c", `model_reasoning_effort="low"`, "-c", "check_for_update_on_startup=false", "--dangerously-bypass-approvals-and-sandbox"}, "CODEX_HOME=/x/trab", false},
		{"codex resume", session.Spec{Session: codex, Resume: true}, []string{"resume", "conv-9", "-m", "gpt-x", "-c", `model_reasoning_effort="low"`, "-c", "check_for_update_on_startup=false", "--dangerously-bypass-approvals-and-sandbox"}, "CODEX_HOME=/x/trab", false},
	}
	for _, c := range casos {
		got, err := l.Command(c.spec)
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		if !reflect.DeepEqual(got.Args, c.args) {
			t.Errorf("%s: args = %q, quer %q", c.nome, got.Args, c.args)
		}
		if !slices.Contains(got.Env, c.env) || !slices.Contains(got.Env, "PODIUM_SESSION_ID=sid") {
			t.Errorf("%s: env = %q", c.nome, got.Env)
		}
		if c.spec.Prompt != "" {
			for _, a := range got.Args {
				if strings.Contains(a, strings.TrimSpace(c.spec.Prompt)) {
					t.Errorf("%s: o prompt apareceu no argv (%q): pkill -f de outra sessão a derrubaria", c.nome, a)
				}
			}
		}
		if got.Dir != "/p" {
			t.Errorf("%s: dir = %q", c.nome, got.Dir)
		}
	}
}

func TestCodexSemIdDeConversaNaoRetoma(t *testing.T) {
	l := &Launcher{Codex: "/bin/codex"}
	_, err := l.Command(session.Spec{Resume: true, Session: store.Session{Agent: "codex", Model: "m", Effort: "low"}})
	if err == nil {
		t.Fatal("resume do Codex sem agent_session_id deveria falhar com erro claro")
	}
}

func TestAgenteDesconhecidoEContaSemMapeamento(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude"}
	if _, err := l.Command(session.Spec{Session: store.Session{Agent: "outro"}}); err == nil {
		t.Fatal("agente desconhecido deveria falhar")
	}
	c, err := l.Command(session.Spec{Session: store.Session{Agent: "claude", Model: "m", Effort: "low", Account: "sem-mapa", AgentSessionID: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range c.Env {
		if len(e) >= 17 && e[:17] == "CLAUDE_CONFIG_DIR" {
			t.Errorf("conta sem mapeamento não deve definir CLAUDE_CONFIG_DIR: %q", e)
		}
	}
}

// Plano 53: o launcher consulta a conta na hora de lançar. Conta cadastrada depois de o daemon subir vale sem reiniciar,
// e a conta de pasta padrão (campos vazios) não exporta CLAUDE_CONFIG_DIR nem CODEX_HOME.
func TestLookupVeAContaNaHoraDeLancar(t *testing.T) {
	contas := map[string]Account{}
	l := &Launcher{Claude: "/bin/claude", Codex: "/bin/codex", Lookup: func(id string) Account { return contas[id] }}
	sp := func(id, agent string) session.Spec {
		return session.Spec{Session: store.Session{ID: "s", Account: id, Agent: agent, Model: "m", Effort: "low", AgentSessionID: "u"}}
	}
	env := func(c session.Command, prefixo string) string {
		for _, e := range c.Env {
			if strings.HasPrefix(e, prefixo) {
				return e
			}
		}
		return ""
	}
	c, _ := l.Command(sp("nova", api.AgentClaude))
	if env(c, "CLAUDE_CONFIG_DIR=") != "" {
		t.Fatalf("conta ainda inexistente = pasta padrão, sem variável: %v", c.Env)
	}
	contas["nova"] = Account{ClaudeConfigDir: "/dados/contas/nova", CodexHome: "/dados/contas/nova"}
	c, _ = l.Command(sp("nova", api.AgentClaude))
	if env(c, "CLAUDE_CONFIG_DIR=") != "CLAUDE_CONFIG_DIR=/dados/contas/nova" {
		t.Fatalf("conta cadastrada depois deve valer na hora: %v", c.Env)
	}
	c, _ = l.Command(sp("nova", api.AgentCodex))
	if env(c, "CODEX_HOME=") != "CODEX_HOME=/dados/contas/nova" {
		t.Fatalf("codex_home: %v", c.Env)
	}
	delete(contas, "nova")
	c, _ = l.Command(sp("nova", api.AgentClaude))
	if env(c, "CLAUDE_CONFIG_DIR=") != "" {
		t.Fatalf("conta removida volta ao padrão: %v", c.Env)
	}
}

func TestHookArgsEEnvSoParaClaude(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude", Codex: "/bin/codex", ExtraArgs: ClaudeHookArgs("/d/claude-hooks.json"), ExtraEnv: HookEnv("/d/hook.sock")}
	cl, _ := l.Command(session.Spec{Session: store.Session{ID: "s1", Agent: api.AgentClaude, Model: "m", Effort: "low", AgentSessionID: "u"}})
	if !contains(cl.Args, "--settings") || !contains(cl.Args, "/d/claude-hooks.json") {
		t.Fatalf("claude sem --settings: %v", cl.Args)
	}
	cx, _ := l.Command(session.Spec{Session: store.Session{ID: "s2", Agent: api.AgentCodex, Model: "m", Effort: "low"}})
	if contains(cx.Args, "--settings") {
		t.Fatalf("codex não aceita --settings: %v", cx.Args)
	}
	for _, c := range []session.Command{cl, cx} {
		if !contains(c.Env, "PODIUM_HOOK_SOCK=/d/hook.sock") {
			t.Fatalf("falta PODIUM_HOOK_SOCK: %v", c.Env)
		}
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// Plano 91.3 (L): só a executora de plano (papel executar) do Claude abre sem autocompact. Provado com o claude 2.1.332: com
// DISABLE_AUTO_COMPACT=1 o `claude -p /context` deixa de mostrar a linha "Autocompact buffer".
func TestAutocompactDesligadoSoNoPapelExecutarDoClaude(t *testing.T) {
	papel := map[string]string{"exec": api.PapelExecutar, "rev": api.PapelRevisar}
	l := &Launcher{Claude: "/bin/claude", Codex: "/bin/codex", Papel: func(id string) string { return papel[id] }}
	casos := []struct {
		id, agente string
		quer       bool
	}{{"exec", "claude", true}, {"rev", "claude", false}, {"avulsa", "claude", false}, {"exec", "codex", false}}
	for _, c := range casos {
		got, err := l.Command(session.Spec{Session: store.Session{ID: c.id, Agent: c.agente, Model: "m", Effort: "low", Folder: "/p", AgentSessionID: c.id}})
		if err != nil {
			t.Fatal(err)
		}
		if tem := slices.Contains(got.Env, "DISABLE_AUTO_COMPACT=1"); tem != c.quer {
			t.Errorf("%s/%s: DISABLE_AUTO_COMPACT presente=%v, queria %v (env %v)", c.id, c.agente, tem, c.quer, got.Env)
		}
	}
	semPapel := &Launcher{Claude: "/bin/claude"}
	if got, _ := semPapel.Command(session.Spec{Session: store.Session{ID: "exec", Agent: "claude", Model: "m", Effort: "low", Folder: "/p", AgentSessionID: "exec"}}); slices.Contains(got.Env, "DISABLE_AUTO_COMPACT=1") {
		t.Error("sem função de papel nada muda")
	}
}
