package queue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Classificação de risco e preview. Regras ESCRITAS À MÃO (tabelas abaixo), sem heurística de texto
// livre: o texto que vem do agente é dado, nunca instrução. Nada aqui executa o comando: o preview
// só descreve, a partir das regras, o que ele faria (e lê, no máximo, o tamanho de um arquivo).
//
// Postura: na dúvida, sobe o risco. Comando desconhecido é "medio", nunca "baixo".

// Request é um pedido de permissão já interpretado.
type Request struct {
	Kind    string // api.QueueAprovacao ou api.QueuePergunta
	Tool    string
	Command string // comando exato (ou a pergunta)
	Risk    string
	Preview string
	Key     string // identifica "o mesmo pedido" enquanto estiver pendente
	// SemPrazo (plano 67a, só o chat): o pedido espera o dono sem expirar. Quem o segura (ChatRunner) fecha por interrupção ou morte.
	SemPrazo bool
	// OnCreated (plano 91.1, opcional) roda logo depois do item novo ser gravado, ainda com a fila presa e antes de qualquer decisão
	// possível: quem guarda estado por item o registra aqui sem perder a corrida com OnDecided. Não pode chamar a fila nem bloquear.
	OnCreated func(it api.QueueItem)
}

const maxCommand = 16 << 10

type rule struct {
	name string
	re   *regexp.Regexp
	desc string
}

func rx(p string) *regexp.Regexp { return regexp.MustCompile(p) }

const startCmd = "(?:^|[\\s;&|(`{])" // início de um comando dentro de uma linha de shell

// startProg é o startCmd que aceita o programa com caminho (/usr/bin/sudo, ./bin/x): plano 220.
const startProg = startCmd + `(?:[^\s;&|(` + "`" + `{]*/)?`

// Alto: apaga, eleva privilégio, reescreve histórico, mexe com produção/deploy ou com a máquina.
var rulesAlto = []rule{
	{"rm", rx(startCmd + `(?:\S*/)?\\?(?:rm|shred|unlink)(?:\s|$)`), "Apaga arquivos ou pastas (rm). Não há lixeira: não dá para desfazer."},
	{"find-delete", rx(`\bfind\b[^;&|\n]*\s-delete\b`), "Apaga todos os arquivos que o find encontrar."},
	{"sudo", rx(startProg + `(?:sudo|doas)(?:\s|$)`), "Roda com privilégio de administrador (sudo)."},
	{"su", rx(startProg + `su(?:\s|$)`), "Troca de usuário (su)."},
	{"git-push-forcado", rx(`\bgit\b[^;&|\n]*\bpush\b[^;&|\n]*(?:\s--force\S*|\s-[a-zA-Z]*f[a-zA-Z]*\b|\s\+\S)`), "Reescreve o histórico remoto (push forçado)."},
	// M9 (plano 220): apagar no remoto também é alto: --delete/-d, --mirror, --prune e refspec ":ref"
	{"git-push-apaga", rx(`\bgit\b[^;&|\n]*\bpush\b[^;&|\n]*(?:\s--(?:delete|mirror|prune)\b|\s-[a-zA-Z]*d[a-zA-Z]*\b|\s:\S)`), "Apaga branch ou tag no remoto (push --delete, :ref, --mirror ou --prune)."},
	{"git-reset-hard", rx(`\bgit\b[^;&|\n]*\breset\b[^;&|\n]*\s--hard\b`), "Descarta alterações locais e move o branch (reset --hard)."},
	{"git-clean", rx(`\bgit\b[^;&|\n]*\bclean\b`), "Apaga arquivos não versionados (git clean)."},
	{"git-descartar", rx(`\bgit\b[^;&|\n]*\b(?:checkout|restore)\b[^;&|\n]*\s(?:--\s+)?\.(?:\s|$)`), "Descarta alterações locais não commitadas."},
	{"git-branch-D", rx(`\bgit\b[^;&|\n]*\bbranch\b[^;&|\n]*\s-D\b`), "Apaga um branch mesmo sem merge (branch -D)."},
	{"sql-destrutivo", rx(`(?i)\b(?:drop\s+(?:table|database|schema|index|view)|truncate\s+(?:table\s+)?\w|delete\s+from)\b`), "Comando SQL destrutivo (DROP, TRUNCATE ou DELETE): apaga dados."},
	{"deploy", rx(`(?i)(?:^|[\s;&|/])(?:deploy|publish)(?:\s|$)`), "Publica ou faz deploy."},
	{"kubectl", rx(startProg + `kubectl\s+(?:apply|delete|rollout|scale|replace|patch)\b`), "Altera um cluster Kubernetes."},
	{"terraform", rx(startProg + `terraform\s+(?:apply|destroy)\b`), "Altera ou destrói infraestrutura (terraform)."},
	{"docker-destrutivo", rx(startProg + `docker\s+(?:push|rm|rmi|system\s+prune|volume\s+(?:rm|prune)|compose\s+down\s+[^;&|\n]*-v)\b`), "Docker: publica imagem ou apaga contêiner, imagem ou volume."},
	{"gh-merge", rx(startProg + `gh\s+(?:pr\s+merge|release|repo\s+delete|api\s+[^;&|\n]*-X\s*(?:DELETE|PUT|PATCH|POST))\b`), "Altera o GitHub (merge, release ou chamada que escreve)."},
	{"remoto", rx(startProg + `(?:ssh|scp|sftp|rsync)(?:\s|$)`), "Acessa ou copia para outra máquina (ssh, scp, rsync)."},
	{"launchctl", rx(startProg + `launchctl\s+(?:bootstrap|bootout|load|unload|remove|kickstart|enable|disable)\b`), "Liga ou desliga serviços do macOS (launchctl)."},
	{"permissao-recursiva", rx(startProg + `(?:chmod|chown|chgrp)\s+(?:-\S*R|--recursive)`), "Muda permissões ou dono de uma pasta inteira."},
	{"disco", rx(startProg + `(?:dd|mkfs\S*|diskutil\s+(?:erase|partition|reformat)\S*|fdisk)(?:\s|$)`), "Escreve direto em disco ou formata."},
	{"dispositivo", rx(`>\s*/dev/(?:sd|disk|rdisk|nvme)`), "Escreve direto em um dispositivo de disco."},
	{"matar", rx(startProg + `(?:kill\s+-9|pkill|killall)(?:\s|$)`), "Mata processos à força."},
	{"baixar-e-rodar", rx(`(?:curl|wget)\b[^;&\n]*\|\s*(?:(?:sudo|doas|env)(?:\s+-\S+)*\s+)?(?:\S*/)?(?:(?:ba|z|da|k|fi)?sh|python[0-9.]*|perl|ruby|node|php)\b`), "Baixa um script da internet e o executa na hora."},
	{"baixar-e-rodar", rx(startProg + "(?:(?:ba|z|da|k)?sh|eval|source|\\.)\\s[^\\n]*(?:<\\(|\\$\\(|`)\\s*(?:curl|wget)\\b"), "Baixa um script da internet e o executa na hora."},
	{"eval", rx(startProg + `eval(?:\s|$)`), "Executa texto montado em tempo de execução (eval)."},
	{"crontab", rx(startProg + `crontab(?:\s|$)`), "Altera tarefas agendadas (crontab)."},
}

// Médio: escreve em arquivo, usa a rede, instala ou executa código.
var rulesMedio = []rule{
	{"redirecionamento", rx(`(?:^|[^0-9&>=-])>{1,2}\s*[^&\s>]`), "Escreve em arquivo por redirecionamento (> ou >>)."},
	{"tee", rx(startCmd + `tee(?:\s|$)`), "Escreve em arquivo (tee)."},
	{"arquivos", rx(startCmd + `(?:mv|cp|mkdir|touch|ln|install|rmdir|truncate)(?:\s|$)`), "Cria, move, copia ou altera arquivos e pastas."},
	{"permissao", rx(startCmd + `(?:chmod|chown|chgrp)(?:\s|$)`), "Muda permissões de arquivos."},
	{"edicao-inline", rx(startCmd + `(?:sed|perl)\s+[^;&|\n]*\s-[a-zA-Z]*i`), "Edita arquivos no lugar (sed -i)."},
	{"rede", rx(startCmd + `(?:curl|wget|nc|ncat|telnet|ftp|http|https|gh)(?:\s|$)`), "Usa a rede."},
	{"pacotes", rx(startCmd + `(?:npm|pnpm|yarn|bun|pip3?|uv|poetry|brew|cargo|gem|apt|apt-get|go)\s+(?:install|i|add|remove|rm|uninstall|update|upgrade|get|run|exec|build|generate|mod|publish|test|dlx|x|tidy)\b`), "Instala dependências ou roda scripts do projeto."},
	{"git-escreve", rx(startCmd + `git\s+(?:-\S+\s+)*(?:add|commit|push|pull|fetch|checkout|switch|merge|rebase|cherry-pick|worktree|clone|restore|reset|apply|am|mv|rm|init|submodule|revert)\b`), "Altera o repositório git ou fala com o remoto."},
	{"docker", rx(startCmd + `(?:docker|docker-compose|podman)(?:\s|$)`), "Mexe com contêineres."},
	{"executa", rx(startCmd + `(?:python3?|node|deno|ruby|php|bash|sh|zsh|make|osascript|open|xargs|env|exec|source)(?:\s|$)`), "Executa código ou outro programa."},
	{"substituicao", rx("\\$\\(|`|<\\("), "Usa substituição de comando: roda outro comando por dentro."},
}

// somente leitura: primeira palavra de cada trecho do comando.
var readOnly = map[string]bool{
	"ls": true, "cat": true, "pwd": true, "echo": true, "printf": true, "head": true, "tail": true, "wc": true,
	"grep": true, "rg": true, "egrep": true, "fgrep": true, "find": true, "which": true, "type": true, "date": true,
	"whoami": true, "uname": true, "tree": true, "stat": true, "file": true, "du": true, "df": true, "sort": true,
	"uniq": true, "diff": true, "cut": true, "tr": true, "basename": true, "dirname": true, "realpath": true,
	"cd": true, "true": true, "false": true, "test": true, "[": true, "sleep": true, "id": true, "hostname": true,
	"nl": true, "column": true, "less": true, "more": true, "jq": true, "readlink": true, "ps": true, "lsof": true,
}

var gitReadOnly = map[string]bool{
	"status": true, "log": true, "diff": true, "show": true, "rev-parse": true, "ls-files": true, "blame": true,
	"describe": true, "remote": true, "shortlog": true, "ls-tree": true, "cat-file": true, "grep": true,
	"rev-list": true, "name-rev": true, "merge-base": true, "config": true, "branch": true, "tag": true, "stash": true,
}

var descartaNulo = regexp.MustCompile(`[0-9]*>{1,2}\s*/dev/(?:null|stdout|stderr|tty)\b|[0-9]*>&[0-9-]`)
var splitSeg = regexp.MustCompile(`&&|\|\||;|\||\n`)
var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

func segmentReadOnly(seg string) bool {
	f := strings.Fields(seg)
	if len(f) == 0 {
		return true
	}
	// Variável no começo (GIT_EXTERNAL_DIFF=..., DYLD_INSERT_LIBRARIES=...) muda o que o programa executa: não é leitura segura.
	if envAssign.MatchString(f[0]) {
		return false
	}
	cmd := filepath.Base(f[0])
	if cmd == "git" {
		args := f[1:]
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			if args[0] == "-C" && len(args) > 1 {
				args = args[2:]
				continue
			}
			args = args[1:]
		}
		if len(args) == 0 || !gitReadOnly[args[0]] {
			return false
		}
		// --output grava em arquivo; grep -O/--open-files-in-pager executa um programa
		if gitEscreveOuExecuta.MatchString(strings.Join(args[1:], " ")) {
			return false
		}
		// subcomandos que só leem nas formas comuns; qualquer opção que escreva sobe o risco
		rest := strings.Join(args[1:], " ")
		switch args[0] {
		case "branch":
			for _, a := range args[1:] {
				if !strings.HasPrefix(a, "-") || regexp.MustCompile(`^-[a-zA-Z]*[dDmMcCuf]|^--(?:delete|move|copy|set-upstream|force)`).MatchString(a) {
					return false // nome de branch solto cria branch; -d/-m/-c/-u/-f escrevem
				}
			}
			return true
		case "tag":
			return rest == "" || strings.HasPrefix(rest, "-l") || strings.HasPrefix(rest, "--list")
		case "stash":
			return strings.HasPrefix(rest, "list") || strings.HasPrefix(rest, "show")
		case "remote":
			return rest == "" || rest == "-v" || strings.HasPrefix(rest, "show") || strings.HasPrefix(rest, "get-url")
		case "config":
			return strings.HasPrefix(rest, "--get") || strings.HasPrefix(rest, "-l") || strings.HasPrefix(rest, "--list")
		}
		return true
	}
	if !readOnly[cmd] {
		return false
	}
	if cmd == "find" && regexp.MustCompile(`\s-(?:exec|execdir|ok|okdir|fprint\S*|fls)\b`).MatchString(seg) {
		return false
	}
	// comandos "de leitura" com opção que executa programa ou grava em arquivo
	switch cmd {
	case "rg":
		if regexp.MustCompile(`\s--(?:pre|hostname-bin)(?:[=\s]|$)`).MatchString(seg) {
			return false
		}
	case "sort":
		if regexp.MustCompile(`\s(?:-[a-zA-Z]*o|--output|--compress-program)`).MatchString(seg) {
			return false
		}
	case "uniq":
		pos := 0
		for _, a := range f[1:] {
			if !strings.HasPrefix(a, "-") {
				pos++
			}
		}
		if pos > 1 { // uniq ENTRADA SAÍDA grava na saída
			return false
		}
	}
	return true
}

var gitEscreveOuExecuta = regexp.MustCompile(`(?:^|\s)(?:--output(?:[=\s]|$)|-O\S*|--open-files-in-pager)`)

// ClassifyBash devolve o risco e as descrições dos efeitos de um comando de shell (sem saber a pasta da sessão:
// redirecionamento para caminho absoluto fora de /tmp conta como fora dela). Ver risk_shell.go.
func ClassifyBash(cmd string) (risk string, effects []string) {
	return classifyShell(cmd, "", 0)
}

var sensivel = []*regexp.Regexp{
	rx(`(?:^|/)\.ssh(?:/|$)`), rx(`(?:^|/)\.aws(?:/|$)`), rx(`(?:^|/)\.gnupg(?:/|$)`),
	rx(`(?:^|/)\.env(?:\.[^/]*)?$`), rx(`^/etc/`), rx(`(?:^|/)\.git/hooks/`), rx(`/Library/Launch(?:Agents|Daemons)/`),
	rx(`(?:^|/)\.config/credenciais(?:/|$)`), rx(`(?:^|/)\.(?:claude|codex)(?:/|$)`), rx(`(?:^|/)(?:id_rsa|id_ed25519)[^/]*$`),
	rx(`\.pem$`), rx(`(?:^|/)authorized_keys$`), rx(`(?:^|/)\.(?:zshrc|zprofile|bashrc|bash_profile|profile)$`),
	rx(`(?:^|/)\.npmrc$`), rx(`(?:^|/)\.netrc$`),
}

// CaminhoSensivel diz se escrever neste arquivo é de alto risco (segredos, chaves, shell, serviços).
func CaminhoSensivel(p string) bool {
	p = filepath.ToSlash(filepath.Clean(p))
	for _, r := range sensivel {
		if r.MatchString(p) {
			return true
		}
	}
	return false
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

func exactCommand(s string) string {
	if len(s) <= maxCommand {
		return s
	}
	cut := s[:maxCommand]
	for !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return fmt.Sprintf("%s… [truncado: %d de %d bytes]", cut, len(cut), len(s))
}

func keyOf(tool string, input json.RawMessage) string {
	var v any
	canon := []byte(input)
	if json.Unmarshal(input, &v) == nil {
		if b, err := json.Marshal(v); err == nil {
			canon = b
		}
	}
	h := sha256.Sum256(append([]byte(tool+"\x00"), canon...))
	return hex.EncodeToString(h[:])
}

// KeyOf é a chave de "o mesmo pedido" (ferramenta + entrada canônica).
func KeyOf(tool string, input json.RawMessage) string { return keyOf(tool, input) }

// keyEm é a chave do pedido com o cwd (plano 220): o risco do mesmo comando muda com a pasta (rm em /tmp × no projeto),
// então aprovar um não pode aprovar o outro. Formato "<keyOf>.<hash do cwd>": o prefixo continua casando com o
// PostToolUse da ferramenta (que pode chegar com outro cwd depois de um cd), ver chaveCasa.
func keyEm(tool string, input json.RawMessage, cwd string) string {
	k := keyOf(tool, input)
	if cwd == "" {
		return k
	}
	h := sha256.Sum256([]byte(cwd))
	return k + "." + hex.EncodeToString(h[:8])
}

// chaveCasa diz se a chave de um item pendente é a deste pedido de ferramenta (com ou sem cwd).
func chaveCasa(key, match string) bool {
	return key == match || strings.HasPrefix(key, match+".")
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func joinEffects(e []string) string { return strings.Join(e, " ") }

// Classify interpreta um pedido de permissão do agente. cwd entra no preview, no risco do shell e na chave.
func Classify(tool string, input json.RawMessage, cwd string) Request {
	var m map[string]any
	_ = json.Unmarshal(input, &m)
	if m == nil {
		m = map[string]any{}
	}
	req := Request{Kind: api.QueueAprovacao, Tool: tool, Key: keyEm(tool, input, cwd)}
	where := ""
	if cwd != "" {
		where = " em " + cwd
	}
	switch tool {
	case "Bash":
		c := str(m, "command")
		risk, eff := ClassifyBashEm(c, cwd)
		req.Command, req.Risk = exactCommand(c), risk
		req.Preview = "Roda no shell" + where + ". " + joinEffects(eff)
		if d := str(m, "description"); d != "" {
			req.Preview += " O agente descreve assim (texto dele, não verificado): " + clip(d, 200)
		}
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		p := str(m, "file_path")
		if p == "" {
			p = str(m, "notebook_path")
		}
		req.Command = tool + " " + p
		req.Risk = api.RiscoMedio
		if CaminhoSensivel(p) {
			req.Risk = api.RiscoAlto
		}
		req.Preview = previewEscrita(tool, p, m)
		if req.Risk == api.RiscoAlto {
			req.Preview += " Arquivo sensível (segredo, chave, shell ou serviço)."
		}
	case "Read", "Glob", "Grep", "LS", "NotebookRead":
		alvo := str(m, "file_path")
		if alvo == "" {
			alvo = str(m, "path")
		}
		if alvo == "" {
			alvo = str(m, "pattern")
		}
		req.Command, req.Risk = strings.TrimSpace(tool+" "+alvo), api.RiscoBaixo
		req.Preview = "Só lê arquivos: não altera nada."
		if CaminhoSensivel(alvo) {
			req.Risk = api.RiscoMedio
			req.Preview = "Lê um arquivo sensível (segredo, chave ou configuração)."
		}
	case "WebFetch", "WebSearch":
		alvo := str(m, "url")
		if alvo == "" {
			alvo = str(m, "query")
		}
		req.Command, req.Risk = tool+" "+alvo, api.RiscoMedio
		req.Preview = "Usa a rede: consulta " + clip(alvo, 300) + ". Não altera arquivos."
	case "Task", "Agent":
		req.Command, req.Risk = tool+" "+clip(str(m, "description"), 200), api.RiscoMedio
		req.Preview = "Abre um subagente que pode usar ferramentas por conta própria."
	case "AskUserQuestion":
		req.Kind, req.Risk = api.QueuePergunta, api.RiscoBaixo
		req.Command, req.Preview = perguntaTexto(m)
	default:
		b, _ := json.Marshal(m)
		req.Command, req.Risk = tool+" "+exactCommand(string(b)), api.RiscoMedio
		req.Preview = "Ferramenta fora das regras do Podium (" + clip(tool, 80) + "): tratada como risco médio."
		if strings.HasPrefix(tool, "mcp__") {
			req.Preview = "Chama uma ferramenta externa (MCP) com os parâmetros acima. Efeito desconhecido para o Podium."
		}
	}
	return req
}

func previewEscrita(tool, p string, m map[string]any) string {
	switch tool {
	case "Write":
		novo := len(str(m, "content"))
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return fmt.Sprintf("Sobrescreve o arquivo existente (%d bytes) com %d bytes novos.", st.Size(), novo)
		}
		return fmt.Sprintf("Cria um arquivo novo com %d bytes.", novo)
	case "Edit":
		return fmt.Sprintf("Troca um trecho do arquivo: remove %q e coloca %q.", clip(str(m, "old_string"), 160), clip(str(m, "new_string"), 160))
	case "MultiEdit":
		n := 0
		if e, ok := m["edits"].([]any); ok {
			n = len(e)
		}
		return fmt.Sprintf("Aplica %d edições no mesmo arquivo.", n)
	}
	return "Altera o notebook."
}

func perguntaTexto(m map[string]any) (command, preview string) {
	qs, _ := m["questions"].([]any)
	var texts, opts []string
	for _, q := range qs {
		qm, _ := q.(map[string]any)
		if t := str(qm, "question"); t != "" {
			texts = append(texts, t)
		}
		if os, ok := qm["options"].([]any); ok {
			for _, o := range os {
				if om, ok := o.(map[string]any); ok && str(om, "label") != "" {
					opts = append(opts, str(om, "label"))
				}
			}
		}
	}
	command = strings.Join(texts, " / ")
	if command == "" {
		command = "O agente fez uma pergunta."
	}
	preview = "Pergunta aberta do agente. Responda no terminal da sessão: o Podium só avisa."
	if len(opts) > 0 {
		preview += " Opções: " + clip(strings.Join(opts, ", "), 300) + "."
	}
	return exactCommand(command), preview
}
