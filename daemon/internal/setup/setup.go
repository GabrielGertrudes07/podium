// Package setup é o diagnóstico "o que o Podium precisa neste Mac" (plano 56, GET /v1/setup). Só lê: roda cada item em
// paralelo, com tempo limite curto, e nunca grava, instala nem reinicia nada. Cada item diz o estado (ok, falta, negado,
// desconhecido), se é essencial, o que fazer (mensagem e ação) e, quando há, o caminho e a versão encontrados.
//
// Essencial = sem isso o Podium não serve: o daemon no ar (se está respondendo, está), um agente achado (claude ou codex)
// e uma conta logada. O resto é opcional e só importa se a pessoa quiser a funcionalidade (cota, PRs, pastas protegidas).
package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/agentbin"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Contas é o que o diagnóstico precisa do pacote de contas (interface para testar sem Keychain).
type Contas interface {
	// Quick lista as contas sem consultar a cota.
	Quick(ctx context.Context) []api.Account
	// KeychainProbe testa a leitura do item do Keychain da conta; ok=false para conta sem Keychain.
	KeychainProbe(ctx context.Context, id string) (estado string, ok bool)
}

// Detector é opcional em Contas: lista as contas já logadas neste Mac (pastas padrão, CLAUDE_CONFIG_DIR, CODEX_HOME).
// Só leitura; o cadastro é sempre um clique do usuário.
type Detector interface {
	Suggestions(ctx context.Context) []api.AccountSuggestion
}

// Diagnostico monta o relatório. Campos zerados usam o padrão.
type Diagnostico struct {
	Contas  Contas
	Addr    string
	Version string
	Label   string        // rótulo do LaunchAgent (padrão com.podium.podiumd)
	Timeout time.Duration // por item (padrão 5 s)
}

// Opcoes escolhem os testes que não rodam sozinhos.
type Opcoes struct {
	Keychain bool   // testar a leitura do Keychain de cada conta Claude (o macOS pode perguntar)
	Pasta    string // pasta a testar (EPERM = sem Acesso Total ao Disco); vazio = não testa
}

const (
	labelPadrao   = "com.podium.podiumd"
	urlClaude     = "https://docs.claude.com/en/docs/claude-code/setup"
	urlCodex      = "https://github.com/openai/codex"
	urlFullDisk   = "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"
	urlLoginItems = "x-apple.systempreferences:com.apple.LoginItems-Settings.extension"
)

func (d *Diagnostico) timeout() time.Duration {
	if d.Timeout > 0 {
		return d.Timeout
	}
	return 5 * time.Second
}

func (d *Diagnostico) label() string {
	if d.Label != "" {
		return d.Label
	}
	return labelPadrao
}

// run executa o comando com tempo limite e devolve a saída combinada (curta) e o exit code (-1 = não rodou ou estourou o tempo).
func (d *Diagnostico) run(ctx context.Context, name string, args ...string) (string, int) {
	ctx, cancel := context.WithTimeout(ctx, d.timeout())
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.CombinedOutput()
	if len(out) > 4096 {
		out = out[:4096]
	}
	s := strings.TrimSpace(string(out))
	if err == nil {
		return s, 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ctx.Err() == nil {
		return s, ee.ExitCode()
	}
	return s, -1
}

func primeiraLinha(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func acao(tipo, valor, rotulo string) *api.SetupAction {
	return &api.SetupAction{Tipo: tipo, Valor: valor, Rotulo: rotulo}
}

// Executar roda todos os itens. Os que não dependem uns dos outros vão em paralelo; o Keychain (que depende da lista de
// contas) roda na segunda fase.
func (d *Diagnostico) Executar(ctx context.Context, o Opcoes) api.SetupReport {
	var (
		wg                                             sync.WaitGroup
		claude, codex, git, gh, ghLogin, launch, pasta api.SetupItem
		conta                                          api.SetupItem
		accounts                                       []api.Account
		achadas                                        []api.AccountSuggestion
	)
	run := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}
	run(func() { claude = d.agente(ctx, "claude", "Claude Code", urlClaude, "Como instalar o Claude Code") })
	run(func() { codex = d.agente(ctx, "codex", "Codex", urlCodex, "Como instalar o Codex") })
	run(func() { git = d.git(ctx) })
	run(func() { gh, ghLogin = d.gh(ctx) })
	run(func() { launch = d.launchAgent(ctx) })
	run(func() { pasta = d.pasta(o.Pasta) })
	run(func() { accounts = d.Contas.Quick(ctx) })
	if det, ok := d.Contas.(Detector); ok {
		run(func() { achadas = det.Suggestions(ctx) })
	}
	wg.Wait()
	conta = contaItem(accounts, claude.Estado == api.SetupOK, codex.Estado == api.SetupOK)
	conta = comDetectadas(conta, achadas, claude.Estado == api.SetupOK, codex.Estado == api.SetupOK)

	// segunda fase: Keychain por conta Claude, só sob demanda
	var keys []api.SetupItem
	for _, a := range accounts {
		if a.Provider == api.ProviderOpenAI {
			continue
		}
		keys = append(keys, api.SetupItem{ID: "keychain:" + a.ID, Titulo: "Keychain · " + a.Name})
	}
	// Em série: com o teste pedido, o macOS pode abrir uma janela de permissão por conta, e várias ao mesmo tempo confundem.
	for i := range keys {
		id := strings.TrimPrefix(keys[i].ID, "keychain:")
		keys[i] = d.keychain(ctx, id, keys[i].Titulo, o.Keychain)
	}

	agente := agenteItem(claude, codex)
	items := []api.SetupItem{d.daemon(), agente, claude, codex, conta}
	items = append(items, keys...)
	items = append(items, git, gh, ghLogin, launch, pasta)
	rep := api.SetupReport{Items: items, EssencialOK: true}
	for _, it := range items {
		if it.Essencial && it.Estado != api.SetupOK {
			rep.EssencialOK = false
		}
	}
	return rep
}

func (d *Diagnostico) daemon() api.SetupItem {
	return api.SetupItem{ID: "daemon", Titulo: "Daemon (podiumd)", Estado: api.SetupOK, Essencial: true,
		Mensagem: "O daemon está no ar.", Detalhe: fmt.Sprintf("versão %s · %s", d.Version, d.Addr)}
}

// agente acha o binário (mesmo resolvedor do launcher) e lê a versão; a versão que trava não tira o "achado".
func (d *Diagnostico) agente(ctx context.Context, nome, titulo, url, rotulo string) api.SetupItem {
	it := api.SetupItem{ID: nome, Titulo: titulo}
	p, err := agentbin.Resolve(nome, "")
	if err != nil {
		it.Estado = api.SetupFalta
		it.Mensagem = fmt.Sprintf("%s não encontrado neste Mac (nem no PATH do daemon, nem em ~/.local/bin, ~/.npm-global/bin, /opt/homebrew/bin). Instale e rode o instalador de novo para o LaunchAgent enxergá-lo.", nome)
		it.Acao = acao(api.SetupAcaoURL, url, rotulo)
		return it
	}
	it.Estado = api.SetupOK
	it.Mensagem = titulo + " encontrado."
	it.Detalhe = p
	if v, code := d.run(ctx, p, "--version"); code == 0 && v != "" {
		it.Detalhe = p + " · " + primeiraLinha(v)
	}
	return it
}

// agenteItem é o essencial: ao menos um agente achado.
func agenteItem(claude, codex api.SetupItem) api.SetupItem {
	it := api.SetupItem{ID: "agente", Titulo: "Um agente instalado", Essencial: true}
	switch {
	case claude.Estado == api.SetupOK && codex.Estado == api.SetupOK:
		it.Estado, it.Mensagem = api.SetupOK, "Claude Code e Codex encontrados."
	case claude.Estado == api.SetupOK:
		it.Estado, it.Mensagem = api.SetupOK, "Claude Code encontrado."
	case codex.Estado == api.SetupOK:
		it.Estado, it.Mensagem = api.SetupOK, "Codex encontrado."
	default:
		it.Estado = api.SetupFalta
		it.Mensagem = "Instale o Claude Code ou o Codex: sem um agente o Podium não abre sessão."
		it.Acao = acao(api.SetupAcaoURL, urlClaude, "Como instalar o Claude Code")
	}
	return it
}

// contaItem é o essencial: ao menos uma conta logada de um provedor cujo agente está instalado (plano 63: conta do
// Codex não abre sessão com só o Claude Code instalado, e vice-versa). Sem nenhum agente instalado vale qualquer conta:
// quem falta, nesse caso, é o item do agente.
func contaItem(accounts []api.Account, temClaude, temCodex bool) api.SetupItem {
	it := api.SetupItem{ID: "conta", Titulo: "Uma conta logada", Essencial: true,
		Acao: acao(api.SetupAcaoAba, "contas", "Abrir Contas")}
	cadastradas := len(accounts)
	if temClaude || temCodex {
		var uteis []api.Account
		for _, a := range accounts {
			if (a.Provider == api.ProviderOpenAI && temCodex) || (a.Provider != api.ProviderOpenAI && temClaude) {
				uteis = append(uteis, a)
			}
		}
		if len(uteis) == 0 && cadastradas > 0 {
			it.Estado = api.SetupFalta
			if temClaude {
				it.Mensagem = "Só há conta do Codex, mas o agente instalado é o Claude Code. Cadastre e logue uma conta do Claude na aba Contas."
			} else {
				it.Mensagem = "Só há conta do Claude, mas o agente instalado é o Codex. Cadastre e logue uma conta do Codex na aba Contas."
			}
			return it
		}
		accounts = uteis
	}
	var logada, desconhecida int
	for _, a := range accounts {
		switch a.Login {
		case api.LoginOK:
			logada++
		case api.LoginUnknown:
			desconhecida++
		}
	}
	switch {
	case logada > 0:
		it.Estado, it.Acao = api.SetupOK, nil
		it.Mensagem = fmt.Sprintf("%d conta(s) logada(s) de %d cadastrada(s).", logada, len(accounts))
	case len(accounts) == 0:
		it.Estado = api.SetupFalta
		it.Mensagem = "Nenhuma conta cadastrada. Cadastre a conta do Claude ou do Codex na aba Contas."
	case desconhecida > 0:
		it.Estado = api.SetupDesconhecido
		it.Mensagem = "Não deu para ver se a conta está logada (Keychain bloqueado?). Abra Contas e confira."
	default:
		it.Estado = api.SetupFalta
		it.Mensagem = "Há conta cadastrada, mas sem login. Na aba Contas, use “Fazer login”."
	}
	return it
}

// comDetectadas anexa ao item "conta" (quando não está ok) as contas logadas e ainda não cadastradas de um provedor cujo
// agente está instalado (sem nenhum agente instalado vale qualquer uma).
func comDetectadas(it api.SetupItem, achadas []api.AccountSuggestion, temClaude, temCodex bool) api.SetupItem {
	if it.Estado == api.SetupOK {
		return it
	}
	for _, s := range achadas {
		if s.Registered || s.Login != api.LoginOK {
			continue
		}
		codex := s.Provider == api.ProviderOpenAI
		if (temClaude || temCodex) && ((codex && !temCodex) || (!codex && !temClaude)) {
			continue
		}
		it.Sugestoes = append(it.Sugestoes, s)
	}
	if len(it.Sugestoes) > 0 {
		it.Mensagem = "Conta já logada detectada neste Mac. Use-a com um clique, sem copiar credenciais."
	}
	return it
}

func (d *Diagnostico) keychain(ctx context.Context, id, titulo string, testar bool) api.SetupItem {
	it := api.SetupItem{ID: "keychain:" + id, Titulo: titulo}
	if !testar {
		it.Estado = api.SetupDesconhecido
		it.Mensagem = "Ainda não testado. Só é preciso para ver a cota de 5 h e 7 d: use Testar acesso (o macOS pode pedir permissão)."
		return it
	}
	estado, ok := d.Contas.KeychainProbe(ctx, id)
	if !ok {
		estado = api.SetupDesconhecido
	}
	it.Estado = estado
	switch estado {
	case api.SetupOK:
		it.Mensagem = "O Keychain dessa conta está legível: a cota de 5 h e 7 d funciona."
	case api.SetupFalta:
		it.Mensagem = "Não há login do Claude nessa conta (item do Keychain não encontrado). Faça login na aba Contas."
		it.Acao = acao(api.SetupAcaoAba, "contas", "Abrir Contas")
	case api.SetupNegado:
		it.Mensagem = "O macOS recusou o acesso ao Keychain. Teste de novo e, no aviso, escolha “Sempre Permitir”."
		it.Acao = acao(api.SetupAcaoComando, `open -a "Keychain Access"`, "Abrir o Acesso às Chaves")
	default:
		it.Mensagem = "Não deu para ler o Keychain agora. Teste de novo."
	}
	return it
}

// git: o /usr/bin/git de um Mac sem Xcode CLT é um "stub" que abre o instalador da Apple em vez de rodar.
func (d *Diagnostico) git(ctx context.Context) api.SetupItem {
	it := api.SetupItem{ID: "git", Titulo: "git"}
	falta := func(msg string) api.SetupItem {
		it.Estado, it.Mensagem = api.SetupFalta, msg
		it.Acao = acao(api.SetupAcaoComando, "xcode-select --install", "Instalar as ferramentas de linha de comando")
		return it
	}
	p, err := agentbin.Resolve("git", "")
	if err != nil {
		return falta("git não encontrado. Worktree por sessão e o estado do repositório dependem dele.")
	}
	if p == "/usr/bin/git" {
		if _, code := d.run(ctx, "/usr/bin/xcode-select", "-p"); code != 0 {
			return falta("O git deste Mac ainda é o atalho da Apple: instale as ferramentas de linha de comando.")
		}
	}
	it.Estado, it.Mensagem, it.Detalhe = api.SetupOK, "git encontrado.", p
	if v, code := d.run(ctx, p, "--version"); code == 0 && v != "" {
		it.Detalhe = p + " · " + primeiraLinha(v)
	}
	return it
}

func (d *Diagnostico) gh(ctx context.Context) (gh, login api.SetupItem) {
	gh = api.SetupItem{ID: "gh", Titulo: "GitHub CLI (gh)"}
	login = api.SetupItem{ID: "gh_login", Titulo: "Login no GitHub (gh)"}
	p, err := agentbin.Resolve("gh", "")
	if err != nil {
		gh.Estado = api.SetupFalta
		gh.Mensagem = "O gh não está instalado: sem dados de PR nas sessões."
		gh.Acao = acao(api.SetupAcaoComando, "brew install gh", "Instalar o gh")
		login.Estado = api.SetupDesconhecido
		login.Mensagem = "Instale o gh primeiro."
		return gh, login
	}
	gh.Estado, gh.Mensagem, gh.Detalhe = api.SetupOK, "gh encontrado.", p
	if v, code := d.run(ctx, p, "--version"); code == 0 && v != "" {
		gh.Detalhe = p + " · " + primeiraLinha(v)
	}
	switch _, code := d.run(ctx, p, "auth", "status"); {
	case code == 0:
		login.Estado, login.Mensagem = api.SetupOK, "O gh está autenticado."
	case code > 0:
		login.Estado = api.SetupFalta
		login.Mensagem = "O gh não está autenticado: rode gh auth login para ver os PRs."
		login.Acao = acao(api.SetupAcaoComando, "gh auth login", "Autenticar o gh")
	default:
		login.Estado, login.Mensagem = api.SetupDesconhecido, "O gh não respondeu a tempo. Verifique de novo."
	}
	return gh, login
}

// launchAgent: o daemon sempre ligado depende do LaunchAgent carregado.
func (d *Diagnostico) launchAgent(ctx context.Context) api.SetupItem {
	it := api.SetupItem{ID: "launchagent", Titulo: "LaunchAgent (daemon sempre ligado)"}
	p, err := agentbin.Resolve("launchctl", "")
	if err != nil {
		it.Estado = api.SetupDesconhecido
		it.Mensagem = "Não consegui consultar o launchd neste sistema."
		return it
	}
	_, code := d.run(ctx, p, "print", fmt.Sprintf("gui/%d/%s", os.Getuid(), d.label()))
	switch {
	case code == 0:
		it.Estado = api.SetupOK
		it.Mensagem = "O LaunchAgent está carregado: o daemon volta sozinho depois de reiniciar o Mac. Se o desligar em Itens de Início, o daemon some."
		it.Acao = acao(api.SetupAcaoURL, urlLoginItems, "Abrir Itens de Início")
	case code > 0:
		it.Estado = api.SetupFalta
		it.Mensagem = "O LaunchAgent não está carregado: o daemon não volta sozinho depois de reiniciar o Mac. Carregue com o comando ou rode o instalador de novo (scripts/instalar.sh)."
		it.Acao = acao(api.SetupAcaoComando,
			fmt.Sprintf("launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/%s.plist", d.label()), "Carregar o LaunchAgent")
	default:
		it.Estado, it.Mensagem = api.SetupDesconhecido, "O launchctl não respondeu a tempo."
	}
	return it
}

// pasta testa se o daemon lê a pasta pedida: EPERM = o `podiumd` (e os agentes filhos) sem Acesso Total ao Disco.
func (d *Diagnostico) pasta(p string) api.SetupItem {
	it := api.SetupItem{ID: "pasta", Titulo: "Pastas protegidas (Documentos, Mesa, Downloads)"}
	if p == "" {
		it.Estado = api.SetupDesconhecido
		it.Mensagem = "Escolha uma pasta de projeto para testar o acesso."
		return it
	}
	p = filepath.Clean(expandHome(p))
	it.Detalhe = p
	err := lerPasta(p)
	switch {
	case errors.Is(err, errNaoEPasta):
		it.Estado, it.Mensagem = api.SetupFalta, "Esse caminho não é uma pasta."
	case err == nil:
		it.Estado, it.Mensagem = api.SetupOK, "O daemon lê essa pasta."
	case errors.Is(err, fs.ErrNotExist):
		it.Estado, it.Mensagem = api.SetupFalta, "Essa pasta não existe."
	case errors.Is(err, fs.ErrPermission):
		it.Estado = api.SetupNegado
		it.Mensagem = "O macOS não deixa o daemon ler essa pasta. Dê Acesso Total ao Disco ao podiumd (e saiba que recompilar o daemon pede de novo) ou, mais simples, use projetos fora de Documentos, Mesa e Downloads."
		it.Acao = acao(api.SetupAcaoURL, urlFullDisk, "Abrir Acesso Total ao Disco")
	default:
		it.Estado, it.Mensagem = api.SetupDesconhecido, "Não deu para ler a pasta: "+err.Error()
	}
	return it
}

var errNaoEPasta = errors.New("não é uma pasta")

// lerPasta confere que p é uma pasta e que dá para listar ao menos uma entrada. Stat antes do Open recusa FIFO e arquivos especiais
// (o open de um FIFO bloquearia para sempre) e Readdirnames(1) não lê uma pasta enorme inteira.
func lerPasta(p string) error {
	fi, err := os.Stat(p)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errNaoEPasta
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Readdirnames(1); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[1:])
		}
	}
	return p
}

// RegisterRoutes liga GET /v1/setup ao mux (o token é do mux de quem chama). Só o token mestre alcança: a lista fechada do
// Guard (escopo de orquestradora) e a do Edge (dispositivo) não incluem esta rota.
func RegisterRoutes(mux *http.ServeMux, d *Diagnostico) {
	mux.HandleFunc("GET /v1/setup", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		o := Opcoes{Keychain: q.Get("keychain") == "1", Pasta: q.Get("pasta")}
		if o.Pasta != "" && !filepath.IsAbs(expandHome(o.Pasta)) {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "pasta deve ser um caminho absoluto")
			return
		}
		api.WriteJSON(w, http.StatusOK, d.Executar(r.Context(), o))
	})
}
