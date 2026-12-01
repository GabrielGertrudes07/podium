// Package launcher monta o comando real de cada agente (Claude Code e Codex) para o session.Manager.
package launcher

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/agentbin"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/conectores"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Account diz onde ficam os dados de login de uma conta (vem do registro de contas, <data-dir>/accounts.json).
// Campos vazios usam os padrões do agente (~/.claude, ~/.codex).
type Account struct {
	ClaudeConfigDir string `json:"claude_config_dir"`
	CodexHome       string `json:"codex_home"`
}

// Accounts mapeia o slug da conta.
type Accounts map[string]Account

func expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

// codexNoUpdate desliga o aviso de atualização do Codex: o menu "Update now" aparece no resume e
// engole o input (Enter nele escolhe atualizar). Só linha de comando, nada escrito no ~/.codex.
const codexNoUpdate = "check_for_update_on_startup=false"

// codexYolo: decisão do dono (PODIUM-28): sessões Codex autônomas rodam sem pedir aprovação nem sandbox;
// o isolamento vem do worktree. Só Codex (novo e resume); a forma longa existe em todas as versões.
const codexYolo = "--dangerously-bypass-approvals-and-sandbox"

// Launcher implementa session.Launcher para Claude e Codex.
type Launcher struct {
	Claude   string   // caminho do binário (padrão: "claude" no PATH ou nos diretórios comuns, ver agentbin)
	Codex    string   // caminho do binário (padrão: "codex" no PATH ou nos diretórios comuns)
	Accounts Accounts // conta → diretórios de login (testes)
	// Lookup devolve os diretórios de login da conta na hora de lançar (plano 53: a lista de contas muda sem reiniciar
	// o daemon, então nada é copiado para cá). Tem precedência sobre Accounts.
	Lookup func(account string) Account
	// ExtraArgs devolve argumentos a mais por sessão (ex.: --settings com os hooks). Opcional.
	ExtraArgs func(s session.Spec) []string
	// ExtraEnv devolve variáveis a mais por sessão (ex.: PODIUM_SESSION_ID). Opcional.
	ExtraEnv func(s session.Spec) []string
	// Orchestrator devolve argumentos e ambiente do servidor MCP de uma sessão orquestradora (plano 04).
	// Erro aborta o lançamento: a orquestradora não sobe sem o MCP. Vai depois de ExtraArgs e antes do prompt.
	Orchestrator func(s session.Spec) (args, env []string, err error)
	// Papel devolve o papel da sessão no ciclo ("" = fora do ciclo). Só a executora de plano (papel executar) abre sem autocompact
	// (plano 91.3, L): ela rotaciona pelo teto de contexto, e o autocompact no meio do plano apaga o que ela ainda precisa. Opcional.
	Papel func(sessionID string) string
	// Conectores (plano 25) devolve os conectores (MCP) que o dono LIGOU na sessão. Definido, o Claude abre só com eles + o MCP do Podium
	// (o resto, inclusive os claude.ai, fica desligado); nil = não restringe (testes). Erro aborta o lançamento: nunca abre com tudo ligado.
	Conectores func(sessionID string) ([]conectores.Regra, error)
	// SettingsDir é onde o launcher grava o settings final de cada sessão (<id>.json, 0600). Só o ÚLTIMO --settings da linha vale, então o
	// arquivo de hooks e a lista de permitidos têm que ir juntos num só.
	SettingsDir string
	// Lab diz se a sessão pediu o "laboratório de economia de tokens" (plano 23; desligado por padrão). Nil ou false: nada muda.
	// Os itens que o laboratório liga vêm em LabItens. Valem em sessões novas e no resume (o daemon relê a opção a cada lançamento).
	Lab      func(sessionID string) bool
	LabItens LabItens
	// SomenteLeitura (plano 69) diz se a sessão é a conversa de um funcionário com a entrega: só Read, Grep e Glob. Vale também no resume,
	// porque o daemon relê a pergunta a cada lançamento. Nil ou false: nada muda.
	SomenteLeitura func(sessionID string) bool
	// ArgsConversa (plano 72) dá o perfil de ferramentas próprio da conversa de um funcionário leitor (web, ou leitura local com --add-dir e
	// negações). nil/vazio: vale o perfil padrão ArgsSomenteLeitura. Só é consultado quando SomenteLeitura diz que a sessão é conversa.
	ArgsConversa func(sessionID string) []string
	// ToolSearchPapeis (plano 60) devolve os papéis com a busca de ferramentas ligada; lido a cada lançamento (novo e resume).
	// Nil = nenhum papel (só o laboratório liga). Revisora diz se a sessão é a revisora automática de PR (sem papel no ciclo).
	ToolSearchPapeis func() []string
	Revisora         func(sessionID string) bool
}

// ArgsSomenteLeitura é o perfil da conversa do funcionário: `--tools` tira as ferramentas que agem (Bash, Write, Edit…) e a negação
// explícita cobre o que ainda assim aparecer (um MCP não entra: a sessão é Lean e sem conectores herdados). Plano 69b: Read, Grep e Glob
// também NEGAM os lugares de segredo, porque conteúdo da entrega pode trazer prompt injection mandando ler credenciais. Provado com o claude
// real (Haiku, bypassPermissions): a regra `Read(//caminho/**)` em --disallowed-tools bloqueia a leitura do arquivo-isca (sem a regra, lê);
// `allow` não se usa, porque o bypass o ignora. A opção é variádica: tudo vai num único valor, separado por vírgula.
func ArgsSomenteLeitura() []string {
	neg := []string{"Bash", "Write", "Edit", "NotebookEdit", "WebFetch", "WebSearch", "mcp__podium"}
	var pastas []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		pastas = append(pastas, filepath.Join(home, ".config", "credenciais"), filepath.Join(home, ".ssh"), filepath.Join(home, ".config", "fleet"),
			filepath.Join(home, ".aws"), filepath.Join(home, ".gnupg"), filepath.Join(home, ".config", "gh"), filepath.Join(home, ".docker"), filepath.Join(home, ".kube"), filepath.Join(home, "Library", "Application Support", "Podium"))
	}
	if d := os.Getenv("PODIUM_DATA_DIR"); d != "" {
		pastas = append(pastas, filepath.Clean(d))
	}
	for _, p := range pastas {
		for _, ferr := range []string{"Read", "Grep", "Glob"} {
			neg = append(neg, ferr+"(/"+filepath.ToSlash(p)+"/**)") // "//caminho" é caminho absoluto na sintaxe de permissões
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" { // ~/.netrc é arquivo, não pasta
		for _, ferr := range []string{"Read", "Grep", "Glob"} {
			neg = append(neg, ferr+"(/"+filepath.ToSlash(filepath.Join(home, ".netrc"))+")")
		}
	}
	for _, ferr := range []string{"Read", "Grep", "Glob"} {
		neg = append(neg, ferr+"(**/.env*)")
	}
	return []string{"--tools", "Read,Grep,Glob", "--disallowed-tools", strings.Join(neg, ",")}
}

func (l *Launcher) argsConversa(id string) []string {
	if l.ArgsConversa == nil {
		return nil
	}
	return l.ArgsConversa(id)
}

// PapelDeLancamento resolve, em um só lugar, o papel que a chave tool_search_papeis enxerga: o papel do ciclo
// (executar→executora, revisar→integradora, planejar/cortar_orcamento→planejadora, decidir→decisora), a revisora automática
// (sem papel no ciclo), a orquestradora ou "comum".
func PapelDeLancamento(papelCiclo string, revisora, orquestradora bool) string {
	switch papelCiclo {
	case api.PapelExecutar:
		return session.TSExecutora
	case api.PapelRevisar:
		return session.TSIntegradora
	case api.PapelPlanejar, api.PapelCortarOrcamento:
		return session.TSPlanejadora
	case api.PapelDecidir:
		return session.TSDecisora
	}
	switch {
	case revisora:
		return session.TSRevisora
	case orquestradora:
		return session.TSOrquestradora
	}
	return session.TSComum
}

// toolSearchLigado diz se o papel da sessão está na lista configurada.
func (l *Launcher) toolSearchLigado(x store.Session) bool {
	if l.ToolSearchPapeis == nil {
		return false
	}
	papel := ""
	if l.Papel != nil {
		papel = l.Papel(x.ID)
	}
	rev := l.Revisora != nil && l.Revisora(x.ID)
	return slices.Contains(l.ToolSearchPapeis(), PapelDeLancamento(papel, rev, x.Orchestrator))
}

// Command monta o argv do agente.
func (l *Launcher) Command(sp session.Spec) (session.Command, error) {
	x := sp.Session
	acc := l.Accounts[x.Account]
	if l.Lookup != nil {
		acc = l.Lookup(x.Account)
	}
	var c session.Command
	c.Dir = x.Folder
	var err error
	switch x.Agent {
	case api.AgentClaude:
		if c.Path, err = agentbin.Resolve("claude", l.Claude); err != nil {
			return c, err // *agentbin.NotFoundError: o servidor devolve 424 com a mensagem acionável
		}
		c.Args = []string{"--model", x.Model, "--effort", x.Effort}
		switch {
		case sp.Resume:
			c.Args = append(c.Args, "--resume", x.AgentSessionID)
		case sp.ForkFrom != "":
			// plano 41: a conversa nova nasce da origem (copia o histórico, não toca no arquivo dela) e fica com o id do Podium
			c.Args = append(c.Args, "--resume", sp.ForkFrom, "--fork-session", "--session-id", x.AgentSessionID)
		default:
			c.Args = append(c.Args, "--session-id", x.AgentSessionID)
		}
		// Plano 37 (executora enxuta): os modos ficam registrados na sessão e o resume os repete. --strict-mcp-config ignora os
		// MCP do usuário; o do Podium continua entrando por --mcp-config (Orchestrator, abaixo), que o strict não corta.
		if x.Lean {
			c.Args = append(c.Args, "--strict-mcp-config")
		}
		if x.NoSkills {
			c.Args = append(c.Args, "--disable-slash-commands")
		}
		if x.Chrome {
			c.Args = append(c.Args, "--chrome")
		}
		if dir := expand(acc.ClaudeConfigDir); dir != "" {
			c.Env = append(c.Env, "CLAUDE_CONFIG_DIR="+dir)
		}
		if x.Mode == api.ModeChat {
			// plano 67a: sem TUI; o prompt e as mensagens entram pelo stdin em stream-json e as decisões vêm como can_use_tool
			c.Args = append(c.Args, ClaudeChatFlags...)
		}
	case api.AgentCodex:
		if c.Path, err = agentbin.Resolve("codex", l.Codex); err != nil {
			return c, err
		}
		if sp.Resume {
			if x.AgentSessionID == "" {
				return c, fmt.Errorf("sessão Codex sem id de conversa: não dá para retomar")
			}
			c.Args = []string{"resume", x.AgentSessionID, "-m", x.Model, "-c", `model_reasoning_effort="` + x.Effort + `"`, "-c", codexNoUpdate, codexYolo}
		} else {
			c.Args = []string{"-m", x.Model, "-c", `model_reasoning_effort="` + x.Effort + `"`, "-c", codexNoUpdate, codexYolo}
		}
		if dir := expand(acc.CodexHome); dir != "" {
			c.Env = append(c.Env, "CODEX_HOME="+dir)
		}
	default:
		return c, fmt.Errorf("agente desconhecido: %q", x.Agent)
	}
	if l.ExtraArgs != nil {
		c.Args = append(c.Args, l.ExtraArgs(sp)...)
	}
	if l.ExtraEnv != nil {
		c.Env = append(c.Env, l.ExtraEnv(sp)...)
	}
	somenteLeitura := x.Agent == api.AgentClaude && l.SomenteLeitura != nil && l.SomenteLeitura(x.ID)
	// Plano 69c: a conversa do funcionário não recebe o MCP do Podium (pedir_ao_dono, tornar_orquestradora): `--tools` só filtra as
	// ferramentas embutidas e o conteúdo da entrega pode trazer prompt injection.
	if l.Orchestrator != nil && !somenteLeitura {
		oa, oe, err := l.Orchestrator(sp)
		if err != nil {
			return c, err
		}
		c.Args = append(c.Args, oa...)
		c.Env = append(c.Env, oe...)
	}
	if x.Agent == api.AgentClaude && l.Conectores != nil {
		if c.Args, err = l.restringirConectores(c.Args, x); err != nil {
			return c, err
		}
	}
	if x.Agent == api.AgentClaude && x.Mode == api.ModeChat {
		ciclo.PastaArtifacts(x.Folder) // pasta pronta e fora do git do dono (.podium/.gitignore)
		c.Args = anexarAoPromptDeSistema(c.Args, InstrucaoArtifact)
	}
	if somenteLeitura {
		if a := l.argsConversa(x.ID); len(a) > 0 {
			c.Args = append(c.Args, a...)
		} else {
			c.Args = append(c.Args, ArgsSomenteLeitura()...)
		}
	}
	if x.Agent == api.AgentClaude && l.Papel != nil && l.Papel(x.ID) == api.PapelExecutar {
		// Provado com o claude 2.1.332: `claude -p /context` mostra "Autocompact buffer 33k" e, com DISABLE_AUTO_COMPACT=1, a linha some
		// (o /compact manual segue valendo). `--settings '{"autoCompactEnabled":false}'` tem o mesmo efeito; fica o env, que não toca arquivos.
		c.Env = append(c.Env, "DISABLE_AUTO_COMPACT=1")
	}
	if x.Agent == api.AgentClaude && l.Lab != nil && l.Lab(x.ID) {
		// O laboratório nunca impede a sessão de abrir: se o preparo falhar, segue sem ele (o erro vai para o log do daemon).
		if lc, err := l.aplicarLab(c, sp); err != nil {
			log.Printf("podiumd: sessão %s: laboratório de tokens ignorado: %v", x.ID, err)
		} else {
			c = lc
		}
	}
	// Plano 60: o laboratório (acima) e o papel ligam o mesmo item (OU); sem duplicar a variável.
	if x.Agent == api.AgentClaude && l.toolSearchLigado(x) && !slices.Contains(c.Env, "ENABLE_TOOL_SEARCH=true") {
		c.Env = append(c.Env, "ENABLE_TOOL_SEARCH=true")
	}
	c.Env = append(c.Env, "PODIUM_SESSION_ID="+x.ID)
	// Plano 57 (G): o prompt NÃO vai no argv. O argv de um processo é público (ps, pkill -f): um `pkill -f scripts/preflight.sh`
	// de uma sessão derrubou as outras porque o prompt delas, no argv, citava o script. O session.Manager entrega o
	// sp.Prompt pelo PTY, depois que o agente está pronto (SessionStart do Claude; saída que assenta no Codex).
	return c, nil
}

// InstrucaoArtifact (plano 89) ensina o agente do chat que o Podium mostra a prévia sozinho: no `claude -p` não existe a ferramenta
// Artifact, e sem isto o agente abria a página no navegador. Fica curta de propósito (custo por turno).
const InstrucaoArtifact = "O Podium mostra prévias no painel. Para mostrar algo ao dono (página, gráfico, logo, resumo: HTML, SVG, Markdown ou imagem), " +
	"grave SEMPRE o arquivo em .podium/artifacts/<nome>.<ext> (pasta de trabalho atual, nunca na raiz); fora dela nada aparece. " +
	"Para atualizar, regrave o mesmo arquivo. Não abra no navegador nem diga que não há artifact."

// anexarAoPromptDeSistema junta texto ao --append-system-prompt que já estiver nos args (o do MCP do Podium); o claude só
// respeita um valor dessa opção, então duas ocorrências perderiam uma delas. Sem ocorrência, acrescenta a opção.
func anexarAoPromptDeSistema(args []string, texto string) []string {
	for i := len(args) - 2; i >= 0; i-- {
		if args[i] == "--append-system-prompt" {
			out := slices.Clone(args)
			out[i+1] = args[i+1] + "\n\n" + texto
			return out
		}
	}
	return append(args, "--append-system-prompt", texto)
}

// ClaudeChatFlags são as flags do claude em modo chat (plano 67a). --verbose é exigido pelo stream-json de saída;
// --include-partial-messages dá os text_delta; --permission-prompt-tool stdio manda cada pedido de permissão pelo stream.
var ClaudeChatFlags = []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
	"--include-partial-messages", "--permission-prompt-tool", "stdio"}

// ClaudeHookArgsModo é o ClaudeHookArgs que escolhe o arquivo de hooks pelo modo da sessão (o do chat não tem PermissionRequest).
func ClaudeHookArgsModo(terminal, chat string) func(session.Spec) []string {
	return func(s session.Spec) []string {
		if s.Session.Agent != api.AgentClaude {
			return nil
		}
		if s.Session.Mode == api.ModeChat && chat != "" {
			return []string{"--settings", chat}
		}
		return []string{"--settings", terminal}
	}
}

// ClaudeHookArgs devolve o ExtraArgs que passa `--settings <arquivo de hooks>` só ao Claude.
func ClaudeHookArgs(settingsPath string) func(session.Spec) []string {
	return func(s session.Spec) []string {
		if s.Session.Agent != api.AgentClaude {
			return nil
		}
		return []string{"--settings", settingsPath}
	}
}

// HookEnv devolve o ExtraEnv com o socket onde `podiumd hook` entrega os eventos.
func HookEnv(sock string) func(session.Spec) []string {
	return func(session.Spec) []string { return []string{"PODIUM_HOOK_SOCK=" + sock} }
}

// RemoverSettingsMCP apaga o <dir>/<id>.json que restringirConectores gravou (leva a URL do remoto, que pode ter chave). Chamado quando a
// sessão encerra; se ela reabrir, o launcher grava de novo. Id com separador de caminho é ignorado.
func RemoverSettingsMCP(dir, id string) {
	if dir == "" || id == "" || id != filepath.Base(id) || id == "." || id == ".." {
		return
	}
	_ = os.Remove(filepath.Join(dir, id+".json"))
}

// restringirConectores mescla `allowedMcpServers` (e `enabledMcpjsonServers`) no settings da sessão: o arquivo de hooks que já está
// nos args (ou nada) mais a lista dos conectores ligados. Devolve os args com o --settings apontando para o arquivo mesclado.
func (l *Launcher) restringirConectores(args []string, x store.Session) ([]string, error) {
	regras, err := l.Conectores(x.ID)
	if err != nil {
		return nil, fmt.Errorf("conectores da sessão: %w", err)
	}
	base := map[string]any{}
	idx := -1
	for i := len(args) - 2; i >= 0; i-- {
		if args[i] == "--settings" {
			idx = i + 1
			break
		}
	}
	if idx >= 0 {
		var raw []byte
		if v := strings.TrimSpace(args[idx]); strings.HasPrefix(v, "{") {
			raw = []byte(v)
		} else if raw, err = os.ReadFile(v); err != nil {
			return nil, fmt.Errorf("ler o settings de hooks: %w", err)
		}
		if err := json.Unmarshal(raw, &base); err != nil {
			return nil, fmt.Errorf("settings de hooks inválido: %w", err)
		}
	}
	if len(regras) > 0 {
		// --strict-mcp-config (Lean, padrão do criar_sessao) ignora todo MCP que não vem de --mcp-config: com conector ligado ele
		// anularia a lista de permitidos e a executora nasceria sem o que herdou. A allowlist já restringe a sessão ao que foi ligado
		// (+ Podium), então o strict só sai quando há o que carregar; sem conector ligado ele continua (cinto e suspensório).
		args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--strict-mcp-config" })
		if idx >= 0 { // o índice do --settings andou se o strict vinha antes dele
			idx = -1
			for i := len(args) - 2; i >= 0; i-- {
				if args[i] == "--settings" {
					idx = i + 1
					break
				}
			}
		}
	}
	permitidos, mcpJSON := conectores.Permitidos(regras, x.Chrome)
	base["allowedMcpServers"] = permitidos
	if len(mcpJSON) > 0 {
		base["enabledMcpjsonServers"] = mcpJSON
	}
	dir := l.SettingsDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "podium-mcp-settings")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	b, err := json.Marshal(base)
	if err != nil {
		return nil, err
	}
	caminho := filepath.Join(dir, x.ID+".json")
	if err := os.WriteFile(caminho, b, 0o600); err != nil {
		return nil, err
	}
	out := slices.Clone(args)
	if idx >= 0 {
		out[idx] = caminho
		return out, nil
	}
	return append(out, "--settings", caminho), nil
}
