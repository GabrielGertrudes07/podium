package launcher

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 57 (A): "a sessão virou orquestradora mas não tem as ferramentas". Uma sessão comum que é marcada e relançada com resume
// TEM de sair com o MCP do Podium, a liberação das ferramentas e as instruções de orquestradora; e a mensagem de retomada não vai no argv.
func TestSessaoPromovidaSobeComMCPEInstrucoesDeOrquestradora(t *testing.T) {
	// Plano 91.10: sem skill de orquestração do usuário o texto é o completo; o teste não pode depender do ~/.claude de quem roda.
	inj := &orchestrator.Injector{Dir: t.TempDir(), Exe: "/bin/podiumd", APIURL: "http://127.0.0.1:1", Scopes: orchestrator.NewScopes(0), Home: t.TempDir()}
	l := &Launcher{Claude: "/bin/claude", Orchestrator: inj.Prepare}
	casos := []struct {
		nome string
		sess store.Session
		sp   func(store.Session) session.Spec
		quer bool // deve ter o MCP de orquestradora
	}{
		{"comum, antes de virar", claudeSess(nil), func(x store.Session) session.Spec { return session.Spec{Session: x, Resume: true} }, false},
		{"promovida, resume com a mensagem", claudeSess(func(x *store.Session) { x.Orchestrator = true }), func(x store.Session) session.Spec {
			return session.Spec{Session: x, Resume: true, Prompt: session.MensagemVirouOrquestradora}
		}, true},
		{"promovida, sem conversa ainda (session-id novo)", claudeSess(func(x *store.Session) { x.Orchestrator = true }), func(x store.Session) session.Spec {
			return session.Spec{Session: x}
		}, true},
		{"promovida enxuta/sem skills", claudeSess(func(x *store.Session) { x.Orchestrator, x.Lean, x.NoSkills = true, true, true }), func(x store.Session) session.Spec {
			return session.Spec{Session: x, Resume: true}
		}, true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got, err := l.Command(c.sp(c.sess))
			if err != nil {
				t.Fatal(err)
			}
			i := slices.Index(got.Args, "--mcp-config")
			if !c.quer {
				if i >= 0 || slices.Contains(got.Args, "--append-system-prompt") {
					t.Fatalf("sessão comum não pode ter MCP/instruções de orquestradora: %q", got.Args)
				}
				return
			}
			if i < 0 {
				t.Fatalf("sem --mcp-config: %q", got.Args)
			}
			b, err := os.ReadFile(got.Args[i+1])
			if err != nil {
				t.Fatal(err)
			}
			var cfg struct {
				MCP map[string]any `json:"mcpServers"`
			}
			if json.Unmarshal(b, &cfg) != nil || cfg.MCP[orchestrator.ServerName] == nil {
				t.Fatalf("o arquivo do MCP não tem o servidor %q: %s", orchestrator.ServerName, b)
			}
			if j := slices.Index(got.Args, "--allowedTools"); j < 0 || got.Args[j+1] != "mcp__"+orchestrator.ServerName {
				t.Errorf("as ferramentas do Podium não estão liberadas: %q", got.Args)
			}
			j := slices.Index(got.Args, "--append-system-prompt")
			if j < 0 || got.Args[j+1] != orchestrator.Instrucoes || !strings.Contains(got.Args[j+1], "criar_sessao") {
				t.Errorf("faltam as instruções de orquestradora (--append-system-prompt): %q", got.Args)
			}
			for _, a := range got.Args {
				if a == session.MensagemVirouOrquestradora {
					t.Errorf("a mensagem de retomada não pode ir no argv (plano 57 G)")
				}
			}
		})
	}
}
