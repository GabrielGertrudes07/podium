package launcher

import (
	"slices"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

// Plano 69: a conversa do funcionário abre só com Read, Grep e Glob; sem Bash, Write, Edit nem WebFetch, e o resume repete o perfil.
func TestConversaDoFuncionarioAbreSomenteLeitura(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude", SomenteLeitura: func(id string) bool { return id == "sid" }}
	for _, resume := range []bool{false, true} {
		c, err := l.Command(session.Spec{Session: claudeSess(nil), Resume: resume})
		if err != nil {
			t.Fatal(err)
		}
		i := slices.Index(c.Args, "--tools")
		if i < 0 || c.Args[i+1] != "Read,Grep,Glob" {
			t.Fatalf("resume=%v: sem --tools Read,Grep,Glob: %v", resume, c.Args)
		}
		j := slices.Index(c.Args, "--disallowed-tools")
		if j < 0 {
			t.Fatalf("resume=%v: sem --disallowed-tools: %v", resume, c.Args)
		}
		for _, proibida := range []string{"Bash", "Write", "Edit", "WebFetch"} {
			if !strings.Contains(c.Args[j+1], proibida) {
				t.Errorf("resume=%v: %s não está negada", resume, proibida)
			}
			if strings.Contains(c.Args[i+1], proibida) {
				t.Errorf("resume=%v: %s está liberada", resume, proibida)
			}
		}
	}
	outra := claudeSess(nil)
	outra.ID = "outra"
	c, _ := l.Command(session.Spec{Session: outra})
	if slices.Contains(c.Args, "--tools") {
		t.Errorf("sessão comum ganhou o perfil somente leitura: %v", c.Args)
	}
}

// Plano 69b: o perfil nega a LEITURA de segredos (prompt injection na entrega não pode ler credenciais, chaves, token do Podium nem .env).
// Provado com o claude real (Haiku, bypassPermissions): `Read(//caminho/**)` em --disallowed-tools bloqueia; sem a regra o arquivo-isca é lido.
func TestSomenteLeituraNegaLeituraDeSegredos(t *testing.T) {
	t.Setenv("HOME", "/Users/fulano")
	t.Setenv("PODIUM_DATA_DIR", "/var/dados-podium")
	l := &Launcher{Claude: "/bin/claude", SomenteLeitura: func(string) bool { return true }}
	c, err := l.Command(session.Spec{Session: claudeSess(nil)})
	if err != nil {
		t.Fatal(err)
	}
	j := slices.Index(c.Args, "--disallowed-tools")
	if j < 0 {
		t.Fatalf("sem --disallowed-tools: %v", c.Args)
	}
	neg := c.Args[j+1]
	for _, quer := range []string{
		"Read(//Users/fulano/.config/credenciais/**)", "Read(//Users/fulano/.ssh/**)", "Read(//Users/fulano/.config/fleet/**)",
		"Read(//Users/fulano/Library/Application Support/Podium/**)", "Read(//var/dados-podium/**)", "Read(**/.env*)",
		"Grep(//Users/fulano/.config/credenciais/**)", "Glob(//Users/fulano/.ssh/**)",
	} {
		if !strings.Contains(","+neg+",", ","+quer+",") {
			t.Errorf("negação %q ausente em %q", quer, neg)
		}
	}
	// só um valor depois de --disallowed-tools (a opção é variádica: um segundo valor viraria argumento solto)
	if j+2 < len(c.Args) && !strings.HasPrefix(c.Args[j+2], "--") {
		t.Errorf("argumento solto depois de --disallowed-tools: %q", c.Args[j+2])
	}
}

// Plano 69c (média 2): o MCP do Podium (pedir_ao_dono, tornar_orquestradora) não pode entrar numa conversa exposta a prompt injection.
func TestConversaDoFuncionarioNaoRecebeMCPDoPodium(t *testing.T) {
	chamado := false
	l := &Launcher{Claude: "/bin/claude", SomenteLeitura: func(string) bool { return true },
		Orchestrator: func(session.Spec) ([]string, []string, error) {
			chamado = true
			return []string{"--mcp-config", "{}", "--allowedTools", "mcp__podium"}, []string{"PODIUM_TOKEN=x"}, nil
		}}
	c, err := l.Command(session.Spec{Session: claudeSess(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if chamado || slices.Contains(c.Args, "--mcp-config") || slices.Contains(c.Args, "--allowedTools") {
		t.Errorf("a conversa recebeu o MCP do Podium: %v", c.Args)
	}
	j := slices.Index(c.Args, "--disallowed-tools")
	if j < 0 || !strings.Contains(c.Args[j+1], "mcp__podium") {
		t.Errorf("mcp__podium não está negado (cinto e suspensório): %v", c.Args)
	}
}

// Plano 72: o perfil próprio da conversa do leitor SUBSTITUI o perfil padrão (um único --tools e um único --disallowed-tools).
func TestArgsConversaSubstituiPerfilSomenteLeitura(t *testing.T) {
	l := &Launcher{Claude: "/bin/claude", SomenteLeitura: func(string) bool { return true },
		ArgsConversa: func(string) []string { return []string{"--tools", "WebSearch,WebFetch", "--disallowed-tools", "Bash"} }}
	c, err := l.Command(session.Spec{Session: claudeSess(nil)})
	if err != nil {
		t.Fatal(err)
	}
	n, n2 := 0, 0
	for _, a := range c.Args {
		if a == "--tools" {
			n++
		}
		if a == "--disallowed-tools" {
			n2++
		}
	}
	i := slices.Index(c.Args, "--tools")
	if n != 1 || n2 != 1 || c.Args[i+1] != "WebSearch,WebFetch" {
		t.Fatalf("perfil do leitor não substituiu o padrão (--tools x%d, --disallowed-tools x%d): %v", n, n2, c.Args)
	}
}
