package launcher

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

// LabItens é o que o "laboratório de economia de tokens" (plano 23) liga em sessões Claude novas que pedem a opção.
// Cada item é independente e só entra se estiver configurado; a sessão sem a opção nunca passa por aqui.
type LabItens struct {
	// ToolSearch liga ENABLE_TOOL_SEARCH=true (esquemas de ferramentas adiados até serem buscados).
	ToolSearch bool
	// RtkBin é o caminho do rtk (núcleo livre, de preferência o shim do laboratório que isola o HOME dele). Vazio = sem hook.
	// O hook PreToolUse(Bash) é MESCLADO ao arquivo de --settings que o daemon já passa: o claude só respeita um --settings,
	// então um segundo arquivo apagaria os hooks de status do Podium.
	RtkBin string
	// SerenaBin é o caminho do serena (processo separado, via MCP stdio; é GPL e nunca é copiada para o repositório). Vazio = sem MCP.
	SerenaBin  string
	SerenaHome string // SERENA_HOME do laboratório (config e memórias da serena ficam fora do ~/.serena do dono)
	// Dir é onde ficam os arquivos gerados por sessão (settings mesclado e mcp-config). Obrigatório com RtkBin ou SerenaBin.
	Dir string
}

// Ligado diz se há algo a aplicar.
func (i LabItens) Ligado() bool { return i.ToolSearch || i.RtkBin != "" || i.SerenaBin != "" }

// aplicarLab altera o comando de uma sessão com a opção de laboratório. Só Claude (o Codex não tem esses itens).
// Erro de preparo dos arquivos devolve o comando intacto e o erro: quem chama registra e segue sem o laboratório,
// porque o laboratório nunca pode impedir a sessão de abrir.
func (l *Launcher) aplicarLab(c session.Command, sp session.Spec) (session.Command, error) {
	it := l.LabItens
	if sp.Session.Agent != api.AgentClaude || !it.Ligado() {
		return c, nil
	}
	out := session.Command{Path: c.Path, Dir: c.Dir, Args: slices.Clone(c.Args), Env: slices.Clone(c.Env)}
	id := sp.Session.ID
	if it.ToolSearch {
		out.Env = append(out.Env, "ENABLE_TOOL_SEARCH=true")
	}
	if it.RtkBin == "" && it.SerenaBin == "" {
		return out, nil
	}
	if it.Dir == "" {
		return c, fmt.Errorf("laboratório: sem pasta de trabalho (LabItens.Dir)")
	}
	if err := os.MkdirAll(it.Dir, 0o700); err != nil {
		return c, fmt.Errorf("laboratório: %w", err)
	}
	var pathExtra []string
	if it.RtkBin != "" {
		novo, err := mesclarHookRtk(out.Args, it.RtkBin, filepath.Join(it.Dir, id+".settings.json"))
		if err != nil {
			return c, err
		}
		out.Args = novo
		pathExtra = append(pathExtra, filepath.Dir(it.RtkBin))
	}
	if it.SerenaBin != "" {
		p := filepath.Join(it.Dir, id+".mcp-serena.json")
		if err := escreverMCPSerena(p, it); err != nil {
			return c, err
		}
		// Plano 25: com a lista de conectores (allowedMcpServers no --settings) o claude bloqueia todo MCP fora dela; a serena entra nela.
		if novo, err := permitirMCPNoSettings(out.Args, "serena", filepath.Join(it.Dir, id+".settings-serena.json")); err != nil {
			return c, err
		} else {
			out.Args = novo
		}
		out.Args = append(out.Args, "--mcp-config", p)
		pathExtra = append(pathExtra, filepath.Dir(it.SerenaBin))
	}
	out.Env = append(out.Env, "PATH="+juntarPath(pathExtra, os.Getenv("PATH")))
	return out, nil
}

func juntarPath(extra []string, atual string) string {
	var ps []string
	for _, e := range extra {
		if !slices.Contains(ps, e) {
			ps = append(ps, e)
		}
	}
	if atual != "" {
		ps = append(ps, atual)
	}
	return strings.Join(ps, string(os.PathListSeparator))
}

// mesclarHookRtk devolve args com o --settings trocado por uma cópia que acrescenta o hook do rtk em hooks.PreToolUse.
// Sem --settings nos args, cria um com só o hook.
func mesclarHookRtk(args []string, rtkBin, destino string) ([]string, error) {
	cfg := map[string]any{}
	idx := -1
	for i := len(args) - 2; i >= 0; i-- {
		if args[i] == "--settings" {
			idx = i + 1
			break
		}
	}
	if idx >= 0 {
		b, err := os.ReadFile(args[idx])
		if err != nil {
			return nil, fmt.Errorf("laboratório: ler settings do daemon: %w", err)
		}
		if err := json.Unmarshal(b, &cfg); err != nil {
			return nil, fmt.Errorf("laboratório: settings do daemon inválido: %w", err)
		}
	}
	hooks, _ := cfg["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	pre, _ := hooks["PreToolUse"].([]any)
	pre = append(pre, map[string]any{
		"matcher": "Bash",
		"hooks":   []any{map[string]any{"type": "command", "command": rtkBin + " hook claude"}},
	})
	hooks["PreToolUse"] = pre
	cfg["hooks"] = hooks
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(destino, b, 0o600); err != nil {
		return nil, fmt.Errorf("laboratório: gravar settings: %w", err)
	}
	out := slices.Clone(args)
	if idx >= 0 {
		out[idx] = destino
		return out, nil
	}
	return append(out, "--settings", destino), nil
}

// permitirMCPNoSettings acrescenta {serverName: nome} ao allowedMcpServers do --settings (arquivo) dos args, numa cópia em destino. Sem
// --settings em arquivo ou sem allowedMcpServers (a sessão não restringe conectores), devolve os args como estão.
func permitirMCPNoSettings(args []string, nome, destino string) ([]string, error) {
	idx := -1
	for i := len(args) - 2; i >= 0; i-- {
		if args[i] == "--settings" {
			idx = i + 1
			break
		}
	}
	if idx < 0 || strings.HasPrefix(strings.TrimSpace(args[idx]), "{") {
		return args, nil
	}
	b, err := os.ReadFile(args[idx])
	if err != nil {
		return nil, fmt.Errorf("laboratório: ler settings: %w", err)
	}
	cfg := map[string]any{}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("laboratório: settings inválido: %w", err)
	}
	lista, ok := cfg["allowedMcpServers"].([]any)
	if !ok {
		return args, nil
	}
	for _, e := range lista {
		if m, _ := e.(map[string]any); m != nil && m["serverName"] == nome {
			return args, nil
		}
	}
	cfg["allowedMcpServers"] = append(lista, map[string]any{"serverName": nome})
	if b, err = json.MarshalIndent(cfg, "", "  "); err != nil {
		return nil, err
	}
	if err := os.WriteFile(destino, b, 0o600); err != nil {
		return nil, fmt.Errorf("laboratório: gravar settings: %w", err)
	}
	out := slices.Clone(args)
	out[idx] = destino
	return out, nil
}

func escreverMCPSerena(destino string, it LabItens) error {
	env := map[string]string{}
	if it.SerenaHome != "" {
		env["SERENA_HOME"] = it.SerenaHome
	}
	cfg := map[string]any{"mcpServers": map[string]any{"serena": map[string]any{
		"command": it.SerenaBin,
		"args": []string{"start-mcp-server", "--context", "claude-code", "--project-from-cwd",
			"--enable-web-dashboard", "false", "--open-web-dashboard", "false"},
		"env": env,
	}}}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(destino, b, 0o600); err != nil {
		return fmt.Errorf("laboratório: gravar mcp da serena: %w", err)
	}
	return nil
}

// LabItensDoAmbiente lê o que o laboratório liga a partir das variáveis do daemon (nada é ligado sem configuração explícita,
// exceto o que o dono tenha colocado no ambiente do podiumd):
//
//	PODIUM_LAB_TOOL_SEARCH=1   liga ENABLE_TOOL_SEARCH=true nas sessões com a opção
//	PODIUM_LAB_RTK=<caminho>   hook do rtk (núcleo Apache-2.0; de preferência o shim do laboratório)
//	PODIUM_LAB_SERENA=<caminho> MCP da serena (processo separado); PODIUM_LAB_SERENA_HOME = SERENA_HOME dela
//
// dir é a pasta dos arquivos gerados por sessão (<dados>/lab). Caminho que não existe é ignorado (o item não entra).
func LabItensDoAmbiente(dir string, getenv func(string) string) LabItens {
	existe := func(p string) string {
		if p == "" {
			return ""
		}
		if st, err := os.Stat(expand(p)); err != nil || st.IsDir() {
			return ""
		}
		return expand(p)
	}
	return LabItens{
		ToolSearch: getenv("PODIUM_LAB_TOOL_SEARCH") == "1",
		RtkBin:     existe(getenv("PODIUM_LAB_RTK")),
		SerenaBin:  existe(getenv("PODIUM_LAB_SERENA")),
		SerenaHome: expand(getenv("PODIUM_LAB_SERENA_HOME")),
		Dir:        dir,
	}
}
