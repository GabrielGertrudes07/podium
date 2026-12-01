package fake

import (
	"net/http"
	"path/filepath"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// GET /v1/setup do fake (plano 56): mesmo formato e mesmos ids do daemon real, com valores de exemplo. A conta vem das
// contas do fake (sem nenhuma conta logada o essencial falta, como no real); o agente some com Options.SemAgente
// (PODIUM_FAKE_SEM_AGENTE=1), para o e2e provar a tela que bloqueia.
func (s *Server) getSetup(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	testarKeychain := q.Get("keychain") == "1"
	pasta := q.Get("pasta")
	if pasta != "" && !filepath.IsAbs(pasta) && !strings.HasPrefix(pasta, "~/") {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "pasta deve ser um caminho absoluto")
		return
	}
	s.mu.Lock()
	var logadas int
	var keys []api.SetupItem
	for _, a := range s.st.accounts {
		if a.Login == api.LoginOK {
			logadas++
		}
		if a.Provider == api.ProviderOpenAI {
			continue
		}
		it := api.SetupItem{ID: "keychain:" + a.ID, Titulo: "Keychain · " + a.Name, Estado: api.SetupDesconhecido,
			Mensagem: "Ainda não testado. Só é preciso para ver a cota de 5 h e 7 d: use Testar acesso (o macOS pode pedir permissão)."}
		if testarKeychain {
			it.Estado, it.Mensagem = api.SetupOK, "O Keychain dessa conta está legível: a cota de 5 h e 7 d funciona."
		}
		keys = append(keys, it)
	}
	s.mu.Unlock()

	claude := api.SetupItem{ID: "claude", Titulo: "Claude Code", Estado: api.SetupOK, Mensagem: "Claude Code encontrado.", Detalhe: "/Users/exemplo/.local/bin/claude · 2.9.1"}
	codex := api.SetupItem{ID: "codex", Titulo: "Codex", Estado: api.SetupOK, Mensagem: "Codex encontrado.", Detalhe: "/opt/homebrew/bin/codex · codex-cli 0.9"}
	agente := api.SetupItem{ID: "agente", Titulo: "Um agente instalado", Estado: api.SetupOK, Essencial: true, Mensagem: "Claude Code e Codex encontrados."}
	if s.opts.SemAgente {
		claude = api.SetupItem{ID: "claude", Titulo: "Claude Code", Estado: api.SetupFalta,
			Mensagem: "claude não encontrado neste Mac.", Acao: &api.SetupAction{Tipo: api.SetupAcaoURL, Valor: "https://docs.claude.com/en/docs/claude-code/setup", Rotulo: "Como instalar o Claude Code"}}
		codex = api.SetupItem{ID: "codex", Titulo: "Codex", Estado: api.SetupFalta,
			Mensagem: "codex não encontrado neste Mac.", Acao: &api.SetupAction{Tipo: api.SetupAcaoURL, Valor: "https://github.com/openai/codex", Rotulo: "Como instalar o Codex"}}
		agente = api.SetupItem{ID: "agente", Titulo: "Um agente instalado", Estado: api.SetupFalta, Essencial: true,
			Mensagem: "Instale o Claude Code ou o Codex: sem um agente o Podium não abre sessão.",
			Acao:     &api.SetupAction{Tipo: api.SetupAcaoURL, Valor: "https://docs.claude.com/en/docs/claude-code/setup", Rotulo: "Como instalar o Claude Code"}}
	}
	conta := api.SetupItem{ID: "conta", Titulo: "Uma conta logada", Estado: api.SetupOK, Essencial: true, Mensagem: "Há conta logada."}
	if logadas == 0 {
		conta.Estado = api.SetupFalta
		conta.Mensagem = "Nenhuma conta logada. Cadastre a conta do Claude ou do Codex na aba Contas."
		conta.Acao = &api.SetupAction{Tipo: api.SetupAcaoAba, Valor: "contas", Rotulo: "Abrir Contas"}
	}
	pastaItem := api.SetupItem{ID: "pasta", Titulo: "Pastas protegidas (Documentos, Mesa, Downloads)", Estado: api.SetupDesconhecido,
		Mensagem: "Escolha uma pasta de projeto para testar o acesso."}
	if pasta != "" {
		pastaItem.Estado, pastaItem.Mensagem, pastaItem.Detalhe = api.SetupOK, "O daemon lê essa pasta.", pasta
	}
	items := []api.SetupItem{
		{ID: "daemon", Titulo: "Daemon (podiumd)", Estado: api.SetupOK, Essencial: true, Mensagem: "O daemon está no ar.", Detalhe: "versão " + s.opts.Version + " · fake"},
		agente, claude, codex, conta,
	}
	items = append(items, keys...)
	items = append(items,
		api.SetupItem{ID: "git", Titulo: "git", Estado: api.SetupOK, Mensagem: "git encontrado.", Detalhe: "/usr/bin/git · git version 2.50.0"},
		api.SetupItem{ID: "gh", Titulo: "GitHub CLI (gh)", Estado: api.SetupOK, Mensagem: "gh encontrado.", Detalhe: "/opt/homebrew/bin/gh · gh version 2.70.0"},
		api.SetupItem{ID: "gh_login", Titulo: "Login no GitHub (gh)", Estado: api.SetupFalta, Mensagem: "O gh não está autenticado: rode gh auth login para ver os PRs.",
			Acao: &api.SetupAction{Tipo: api.SetupAcaoComando, Valor: "gh auth login", Rotulo: "Autenticar o gh"}},
		api.SetupItem{ID: "launchagent", Titulo: "LaunchAgent (daemon sempre ligado)", Estado: api.SetupOK,
			Mensagem: "O LaunchAgent está carregado: o daemon volta sozinho depois de reiniciar o Mac."},
		pastaItem,
	)
	rep := api.SetupReport{Items: items, EssencialOK: true}
	for _, it := range items {
		if it.Essencial && it.Estado != api.SetupOK {
			rep.EssencialOK = false
		}
	}
	api.WriteJSON(w, http.StatusOK, rep)
}
