package fake

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/accounts"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Cadastro de contas do fake (plano 53): mesmas validações e códigos do daemon real, em memória.
// Conta nova nasce "sem login"; abrir uma sessão nela conta como o login feito (o agente abre a tela de login sozinho).

const fakeNomeMax = 60

func (s *Server) registerContas(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/accounts/sugestoes", s.accountSuggestions)
	mux.HandleFunc("POST /v1/accounts", s.createAccount)
	mux.HandleFunc("PATCH /v1/accounts/{id}", s.renameAccount)
	mux.HandleFunc("DELETE /v1/accounts/{id}", s.deleteAccount)
	mux.HandleFunc("POST /v1/accounts/{id}/login", s.startLogin)
	mux.HandleFunc("GET /v1/accounts/{id}/login", s.getLogin)
	mux.HandleFunc("POST /v1/accounts/{id}/login/code", s.loginCode)
	mux.HandleFunc("DELETE /v1/accounts/{id}/login", s.cancelLogin)
}

// Login pelo daemon (plano 72), simulado: POST começa com um link falso; no Claude, qualquer código terminado em "ok" conclui (outro
// código falha como o claude recusando); no Codex, a primeira consulta depois do início conclui (o navegador "terminou"). Concluir
// marca a conta como logada e a cota como ok.

// loginDe devolve a conta e o fluxo dela (chamar com s.mu preso); conta inexistente já respondeu 404.
func (s *Server) loginDe(w http.ResponseWriter, id string) (*api.Account, *api.AccountLoginFlow, bool) {
	a := s.st.account(id)
	if a == nil {
		notFound(w, "conta")
		return nil, nil, false
	}
	f := s.logins[id]
	if f == nil {
		f = &api.AccountLoginFlow{Account: id, State: api.LoginFlowIdle}
	}
	return a, f, true
}

func fakeConcluir(a *api.Account, f *api.AccountLoginFlow) {
	f.State, f.Message = api.LoginFlowOK, "Login feito."
	a.Login, a.Quota, a.QuotaReason = api.LoginOK, api.QuotaOK, ""
}

func (s *Server) startLogin(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, f, ok := s.loginDe(w, r.PathValue("id"))
	if !ok {
		return
	}
	if f.State != api.LoginFlowWaiting {
		f = &api.AccountLoginFlow{Account: a.ID, State: api.LoginFlowWaiting, AcceptsCode: a.Provider != api.ProviderOpenAI,
			URL: "https://claude.ai/oauth/authorize?fake=" + a.ID, StartedAt: ts(0)}
		if a.Provider == api.ProviderOpenAI {
			f.URL = "https://auth.openai.com/oauth/authorize?fake=" + a.ID
		}
		if s.logins == nil {
			s.logins = map[string]*api.AccountLoginFlow{}
		}
		s.logins[a.ID] = f
	}
	api.WriteJSON(w, http.StatusAccepted, *f)
}

func (s *Server) getLogin(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, f, ok := s.loginDe(w, r.PathValue("id"))
	if !ok {
		return
	}
	out := *f
	if f.State == api.LoginFlowWaiting && !f.AcceptsCode {
		fakeConcluir(a, f) // Codex: a resposta desta consulta ainda é "esperando"; a próxima vem concluída
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) loginCode(w http.ResponseWriter, r *http.Request) {
	var req api.AccountLoginCodeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	code := strings.TrimSpace(req.Code)
	if code == "" || len(code) > 1024 || strings.IndexFunc(code, unicode.IsControl) >= 0 {
		fakeInvalid(w, "cole o código mostrado no navegador no fim do login")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a, f, ok := s.loginDe(w, r.PathValue("id"))
	if !ok {
		return
	}
	if f.State != api.LoginFlowWaiting {
		fakeConflict(w, "não há login em andamento nesta conta: clique em Fazer login de novo")
		return
	}
	if !f.AcceptsCode {
		fakeConflict(w, "o login do Codex termina sozinho no navegador; não há código para colar")
		return
	}
	if strings.HasSuffix(code, "ok") {
		fakeConcluir(a, f)
	} else {
		f.State, f.Message = api.LoginFlowFailed, "Couldn't log in: That code wasn't accepted."
	}
	api.WriteJSON(w, http.StatusOK, *f)
}

func (s *Server) cancelLogin(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, f, ok := s.loginDe(w, r.PathValue("id"))
	if !ok {
		return
	}
	if f.State == api.LoginFlowWaiting {
		f.State, f.Message = api.LoginFlowCanceled, "Login cancelado."
	}
	api.WriteJSON(w, http.StatusOK, *f)
}

// liveSessions conta as sessões não encerradas da conta (chamar com s.mu preso).
func (s *Server) liveSessions(id string) int {
	n := 0
	for _, x := range s.st.sessions {
		if x.Account == id && x.Status != api.StatusEncerrada {
			n++
		}
	}
	return n
}

func (s *Server) accountSuggestions(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	registered := false // o Codex padrão conta como cadastrado quando há alguma conta Codex de pasta padrão
	for _, a := range s.st.accounts {
		if a.Provider == api.ProviderOpenAI && a.Folder == api.FolderDefault {
			registered = true
		}
	}
	items := []api.AccountSuggestion{
		{Provider: api.ProviderAnthropic, Name: "Claude", Path: "~/.claude", Login: api.LoginOK, Registered: true},
		{Provider: api.ProviderOpenAI, Name: "Codex", Path: "~/.codex", Login: api.LoginOK, Registered: registered},
	}
	api.WriteJSON(w, http.StatusOK, api.AccountSuggestionList{Items: items})
}

func fakeInvalid(w http.ResponseWriter, format string, a ...any) {
	api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, fmt.Sprintf(format, a...))
}

func fakeConflict(w http.ResponseWriter, format string, a ...any) {
	api.WriteError(w, http.StatusConflict, api.CodeConflict, fmt.Sprintf(format, a...))
}

func fakeValidName(w http.ResponseWriter, name string) (string, bool) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		fakeInvalid(w, "o nome da conta é obrigatório")
	case utf8.RuneCountInString(name) > fakeNomeMax:
		fakeInvalid(w, "o nome da conta passa de %d caracteres", fakeNomeMax)
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		fakeInvalid(w, "o nome da conta tem caractere de controle")
	case accounts.Slug(name) == "":
		fakeInvalid(w, "o nome da conta precisa ter ao menos uma letra ou número")
	default:
		return name, true
	}
	return "", false
}

// nomeEmUso: outra conta (≠ except) com o mesmo nome, sem diferenciar maiúsculas.
func (s *Server) nomeEmUso(name, except string) *api.Account {
	for _, a := range s.st.accounts {
		if a.ID != except && strings.EqualFold(strings.TrimSpace(a.Name), name) {
			return a
		}
	}
	return nil
}

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request) {
	var req api.CreateAccountRequest
	if !decodeBody(w, r, &req) {
		return
	}
	name, ok := fakeValidName(w, req.Name)
	if !ok {
		return
	}
	var prov string
	switch strings.ToLower(strings.TrimSpace(req.Provider)) {
	case "claude", api.ProviderAnthropic:
		prov = api.ProviderAnthropic
	case "codex", api.ProviderOpenAI:
		prov = api.ProviderOpenAI
	default:
		fakeInvalid(w, "provedor inválido: use claude ou codex")
		return
	}
	dir := strings.TrimSpace(req.Dir)
	if req.OwnFolder && dir != "" {
		fakeInvalid(w, "escolha só uma: pasta própria (own_folder) ou uma pasta existente (dir)")
		return
	}
	folder := api.FolderDefault
	if req.OwnFolder {
		folder = api.FolderOwn
	}
	if dir != "" {
		if !filepath.IsAbs(dir) && !strings.HasPrefix(dir, "~/") {
			fakeInvalid(w, "a pasta precisa ser um caminho absoluto (ou começar com ~/)")
			return
		}
		// o fake não olha o disco: pasta terminando em "inexistente" simula uma pasta que não existe
		if strings.HasSuffix(strings.TrimRight(dir, "/"), "inexistente") {
			fakeInvalid(w, "a pasta %q não existe", dir)
			return
		}
		folder = api.FolderCustom
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if o := s.nomeEmUso(name, ""); o != nil {
		fakeConflict(w, "já existe uma conta chamada %q", o.Name)
		return
	}
	id := accounts.Slug(name)
	for i := 2; s.st.account(id) != nil; i++ {
		id = fmt.Sprintf("%s-%d", accounts.Slug(name), i)
	}
	a := &api.Account{ID: id, Name: name, Provider: prov, Quota: api.QuotaOK, UpdatedAt: api.NowUTC(),
		Login: api.LoginOut, Folder: folder}
	s.st.accounts = append(s.st.accounts, a)
	api.WriteJSON(w, http.StatusCreated, *a)
}

func (s *Server) renameAccount(w http.ResponseWriter, r *http.Request) {
	var req api.RenameAccountRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.NoAutomation != nil && req.Name == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		a := s.st.account(r.PathValue("id"))
		if a == nil {
			notFound(w, "conta")
			return
		}
		a.NoAutomation = *req.NoAutomation
		out := *a
		out.LiveSessions = s.liveSessions(a.ID)
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	name, ok := fakeValidName(w, req.Name)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.st.account(r.PathValue("id"))
	if a == nil {
		notFound(w, "conta")
		return
	}
	if o := s.nomeEmUso(name, a.ID); o != nil {
		fakeConflict(w, "já existe uma conta chamada %q", o.Name)
		return
	}
	a.Name = name
	out := *a
	out.LiveSessions = s.liveSessions(a.ID)
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	a := s.st.account(id)
	if a == nil {
		notFound(w, "conta")
		return
	}
	if n := s.liveSessions(id); n > 0 {
		fakeConflict(w, "a conta %q tem %d sessão(ões) viva(s): encerre antes de remover", a.Name, n)
		return
	}
	for i, x := range s.st.accounts {
		if x.ID == id {
			s.st.accounts = append(s.st.accounts[:i], s.st.accounts[i+1:]...)
			break
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
