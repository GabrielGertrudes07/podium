package launcher

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 67a: modo chat do Claude.

func TestClaudeChatTemAsFlagsDoStreamJSONEOPromptFicaForaDoArgv(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude", Accounts: Accounts{"a": {ClaudeConfigDir: "/c/a"}}}
	x := store.Session{ID: "sid", Agent: "claude", Model: "opus", Effort: "high", Account: "a", Folder: "/p", AgentSessionID: "sid", Mode: api.ModeChat}
	got, err := l.Command(session.Spec{Session: x, Prompt: "segredo do prompt"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"-p", "--input-format", "--output-format", "--verbose", "--include-partial-messages", "--permission-prompt-tool"} {
		if !slices.Contains(got.Args, f) {
			t.Errorf("faltou %s em %v", f, got.Args)
		}
	}
	if i := slices.Index(got.Args, "--permission-prompt-tool"); got.Args[i+1] != "stdio" {
		t.Errorf("--permission-prompt-tool deve ser stdio: %v", got.Args)
	}
	if slices.Contains(got.Args, "segredo do prompt") {
		t.Error("o prompt não pode ir no argv (plano 57 G): entra como mensagem pelo stdin")
	}
	if !slices.Contains(got.Env, "CLAUDE_CONFIG_DIR=/c/a") {
		t.Errorf("a conta precisa valer no chat: %v", got.Env)
	}
	// terminal e Codex não ganham as flags
	x.Mode = api.ModeTerminal
	got, _ = l.Command(session.Spec{Session: x})
	if slices.Contains(got.Args, "-p") || slices.Contains(got.Args, "stream-json") {
		t.Errorf("modo terminal não pode ter flags de chat: %v", got.Args)
	}
}

func TestResumeEmChatMantemOResumeEAsFlags(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude"}
	x := store.Session{ID: "sid", Agent: "claude", Model: "m", Effort: "low", Folder: "/p", AgentSessionID: "sid", Mode: api.ModeChat}
	got, err := l.Command(session.Spec{Session: x, Resume: true})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.Index(got.Args, "--resume")
	if i < 0 || got.Args[i+1] != "sid" || !slices.Contains(got.Args, "-p") {
		t.Errorf("resume em chat: %v", got.Args)
	}
}

func TestHookArgsModoEscolheOSettingsPeloModo(t *testing.T) {
	f := ClaudeHookArgsModo("/d/claude-hooks.json", "/d/claude-hooks-chat.json")
	mk := func(agent, mode string) session.Spec {
		return session.Spec{Session: store.Session{Agent: agent, Mode: mode}}
	}
	if got := f(mk("claude", api.ModeChat)); len(got) != 2 || got[1] != "/d/claude-hooks-chat.json" {
		t.Errorf("chat: %v", got)
	}
	if got := f(mk("claude", api.ModeTerminal)); len(got) != 2 || got[1] != "/d/claude-hooks.json" {
		t.Errorf("terminal: %v", got)
	}
	if got := f(mk("claude", "")); got[1] != "/d/claude-hooks.json" {
		t.Errorf("modo vazio é terminal: %v", got)
	}
	if got := f(mk("codex", api.ModeChat)); got != nil {
		t.Errorf("codex não recebe settings do claude: %v", got)
	}
}

// Defeito nomeado (plano 89): o agente do chat não sabia que o Podium mostra a prévia e abria o HTML no navegador.
func TestChatClaudeGanhaAInstrucaoDeArtifactSemPerderADoMCP(t *testing.T) {
	x := store.Session{ID: "sid", Agent: "claude", Model: "m", Effort: "low", Folder: "/p", AgentSessionID: "sid", Mode: api.ModeChat}
	valor := func(args []string) (string, int) {
		n, v := 0, ""
		for i, a := range args {
			if a == "--append-system-prompt" && i+1 < len(args) {
				n++
				v = args[i+1]
			}
		}
		return v, n
	}
	// sem MCP: a opção entra uma vez, só com a instrução
	l := &Launcher{Claude: "/bin/claude"}
	got, _ := l.Command(session.Spec{Session: x})
	if v, n := valor(got.Args); n != 1 || v != InstrucaoArtifact {
		t.Fatalf("sem MCP: %d ocorrência(s), valor %q", n, v)
	}
	// com o MCP do Podium (que já traz --append-system-prompt): uma ocorrência só, com as duas instruções
	l.Orchestrator = func(session.Spec) ([]string, []string, error) {
		return []string{"--mcp-config", "/m.json", "--append-system-prompt", "INSTRUCAO DO MCP"}, nil, nil
	}
	got, _ = l.Command(session.Spec{Session: x})
	v, n := valor(got.Args)
	if n != 1 || !strings.HasPrefix(v, "INSTRUCAO DO MCP") || !strings.HasSuffix(v, InstrucaoArtifact) {
		t.Fatalf("com MCP: %d ocorrência(s), valor %q", n, v)
	}
	// terminal e Codex não ganham a instrução
	x.Mode = api.ModeTerminal
	got, _ = l.Command(session.Spec{Session: x})
	if v, _ := valor(got.Args); strings.Contains(v, "artifact") {
		t.Errorf("modo terminal não recebe a instrução: %q", v)
	}
	x.Agent, x.Mode = "codex", api.ModeChat
	l.Codex = "/bin/codex"
	got, _ = l.Command(session.Spec{Session: x})
	if slices.Contains(got.Args, InstrucaoArtifact) {
		t.Errorf("codex não recebe a instrução: %v", got.Args)
	}
}

// Defeito nomeado (plano 11): o agente gravou o HTML fora da pasta da sessão e nada apareceu; a instrução indica o caminho,
// e a pasta nasce ignorada pelo git sem tocar no .gitignore do projeto.
func TestChatInstrucaoIndicaPastaDeArtifactsEIgnoraNoGit(t *testing.T) {
	dir := t.TempDir()
	x := store.Session{ID: "sid", Agent: "claude", Model: "m", Effort: "low", Folder: dir, AgentSessionID: "sid", Mode: api.ModeChat}
	l := &Launcher{Claude: "/bin/claude"}
	got, _ := l.Command(session.Spec{Session: x})
	if !slices.Contains(got.Args, InstrucaoArtifact) || !strings.Contains(InstrucaoArtifact, ".podium/artifacts/") {
		t.Fatalf("instrução ausente ou sem o caminho: %v", got.Args)
	}
	if st, err := os.Stat(filepath.Join(dir, ".podium", "artifacts")); err != nil || !st.IsDir() {
		t.Fatalf("pasta de artifacts não criada: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".podium", ".gitignore")); string(b) != "*\n" {
		t.Errorf(".podium/.gitignore = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); err == nil {
		t.Error("não pode criar .gitignore na raiz do projeto")
	}
}

// Plano 27: numa sessão real o agente gravou o SVG e o markdown na RAIZ da pasta (a instrução só dava .html de exemplo) e nada
// foi ao painel. A instrução tem de dizer: vale para todos os tipos, nunca na raiz e, para atualizar, regravar o mesmo arquivo.
func TestInstrucaoArtifactCobreTiposRaizEAtualizacao(t *testing.T) {
	for _, quer := range []string{"HTML", "SVG", "Markdown", ".podium/artifacts/", "nunca na raiz", "regrave o mesmo arquivo"} {
		if !strings.Contains(InstrucaoArtifact, quer) {
			t.Errorf("a instrução não diz %q: %s", quer, InstrucaoArtifact)
		}
	}
	if len(InstrucaoArtifact) > 420 {
		t.Errorf("instrução com %d bytes: custo por turno, mantenha curta", len(InstrucaoArtifact))
	}
}
