package fake

import (
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/conectores"
)

// Conectores (MCP) e skills (plano 25): o fake guarda o estado ligado/desligado por sessão em memória, com a mesma regra do
// daemon: tudo nasce desligado, o MCP do Podium nunca aparece, sessão ativa aplica no próximo turno e parada aplica já.

type conectorFake struct {
	api.Conector
	url   string // só para a rota autenticar (o daemon também nunca devolve a URL do servidor na lista)
	icone string // SVG do ícone (plano 43); "" = sem ícone (404, o app mostra a inicial)
}

// Ícones de mentira (plano 43): desenhos simples, sem marca de ninguém.
const (
	iconeFakeLoja   = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><rect width="24" height="24" rx="5" fill="#2f9e44"/><path d="M7 6h6a3 3 0 0 1 0 6H7zm0 6h7a3 3 0 0 1 0 6H7z" fill="#fff"/></svg>`
	iconeFakeGithub = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><rect width="24" height="24" rx="5" fill="#24292f"/><circle cx="12" cy="12" r="6" fill="none" stroke="#fff" stroke-width="2"/></svg>`
)

// conectoresPadrao são os conectores de mentira de toda sessão (um de cada origem e cada estado).
func conectoresPadrao() []conectorFake {
	return []conectorFake{
		{Conector: api.Conector{ID: "claude-ai-loja-mcp-a1b2c3", Nome: "claude.ai LOJA MCP", Origem: api.ConectorOrigemClaudeAI, Estado: api.ConectorPrecisaLogin, Aviso: "Precisa entrar de novo no claude.ai."},
			url: "https://claude.ai/api/organizations/org-fake/mcp/start-auth/loja?product_surface=sdk-cli", icone: iconeFakeLoja},
		{Conector: api.Conector{ID: "usuario-github-d4e5f6", Nome: "github", Origem: api.ConectorOrigemUsuario, Estado: api.ConectorOK}, icone: iconeFakeGithub},
		{Conector: api.Conector{ID: "projeto-banco-a7b8c9", Nome: "banco", Origem: api.ConectorOrigemProjeto, Estado: api.ConectorErro, Aviso: "Não conectou."}},
		{Conector: api.Conector{ID: "plugin-docs-0a1b2c", Nome: "plugin:docs", Origem: api.ConectorOrigemPlugin, Estado: api.ConectorOK}},
	}
}

// conectoresDe devolve (criando) a lista da sessão. Chamar com s.mu preso.
func (s *Server) conectoresDe(id string) []conectorFake {
	if s.conectores == nil {
		s.conectores = map[string][]conectorFake{}
	}
	if _, ok := s.conectores[id]; !ok {
		s.conectores[id] = conectoresPadrao()
	}
	return s.conectores[id]
}

func (s *Server) listConectores(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	x := s.st.session(id)
	if x == nil {
		notFound(w, "sessão")
		return
	}
	out := []api.Conector{}
	if x.Agent == api.AgentCodex {
		w.Header().Set("X-Podium-Aviso", url.PathEscape("O Codex não tem conectores por sessão.")) // ASCII, como o daemon real
	} else {
		for _, c := range s.conectoresDe(id) {
			out = append(out, c.Conector)
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) putConector(w http.ResponseWriter, r *http.Request) {
	var req api.ConectorLigarRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo inválido")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	x := s.st.session(id)
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Agent == api.AgentCodex {
		notFound(w, "conector")
		return
	}
	lista := s.conectoresDe(id)
	for i := range lista {
		if lista[i].ID != r.PathValue("connId") {
			continue
		}
		lista[i].Ligado = req.Ligado
		aplica := api.AplicaAgora
		if x.Status == api.StatusAtiva || x.Status == api.StatusPrecisaVoce {
			aplica = api.AplicaProximoTurno
		}
		api.WriteJSON(w, http.StatusOK, api.ConectorLigarResponse{AplicaEm: aplica})
		return
	}
	notFound(w, "conector")
}

func (s *Server) autenticarConector(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	if s.st.session(id) == nil {
		notFound(w, "sessão")
		return
	}
	for _, c := range s.conectoresDe(id) {
		if c.ID != r.PathValue("connId") {
			continue
		}
		if c.url != "" {
			api.WriteJSON(w, http.StatusOK, api.ConectorAutenticarResponse{URL: c.url, Instrucao: "Abra o link, entre no conector e volte: o estado atualiza sozinho."})
			return
		}
		api.WriteJSON(w, http.StatusOK, api.ConectorAutenticarResponse{Instrucao: "Abra a sessão como terminal e rode /mcp para entrar neste conector."})
		return
	}
	notFound(w, "conector")
}

// iconeConector (plano 43): SVG para quem tem ícone, 404 para quem não tem (o app mostra a inicial do serviço).
func (s *Server) iconeConector(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	if s.st.session(id) == nil {
		notFound(w, "sessão")
		return
	}
	for _, c := range s.conectoresDe(id) {
		if c.ID != r.PathValue("connId") {
			continue
		}
		if c.icone == "" {
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "este conector não tem ícone")
			return
		}
		h := w.Header()
		h.Set("Content-Type", "image/svg+xml")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		_, _ = w.Write([]byte(c.icone))
		return
	}
	notFound(w, "conector")
}

func (s *Server) listSkills(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id := r.URL.Query().Get("session"); id != "" && s.st.session(id) == nil {
		notFound(w, "sessão")
		return
	}
	api.WriteJSON(w, http.StatusOK, []api.Skill{
		{Nome: "depurar-bug", Descricao: "Acha a causa raiz antes de corrigir.", Origem: api.SkillOrigemUsuario},
		{Nome: "entregar", Descricao: "Fecha a tarefa com validação e PR.", Origem: api.SkillOrigemProjeto},
		{Nome: "plugin:revisar", Descricao: "Revisa o diff.", Origem: api.SkillOrigemPlugin},
	})
}

// postConector cadastra um conector de mentira na lista da sessão (valida como o daemon; não guarda URL, comando nem segredo).
func (s *Server) postConector(w http.ResponseWriter, r *http.Request) {
	var req api.ConectorNovoRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo inválido")
		return
	}
	nome, _, err := conectores.MontarJSON(req)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	x := s.st.session(id)
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Agent == api.AgentCodex {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "O Codex não tem conectores por sessão no Podium.")
		return
	}
	lista := s.conectoresDe(id)
	for _, c := range lista {
		if c.Nome == nome {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Já existe um conector com esse nome. Escolha outro nome ou remova o antigo.")
			return
		}
	}
	origem := conectores.OrigemDoEscopo(req.Escopo)
	c := conectorFake{Conector: api.Conector{ID: conectores.ID(origem, nome), Nome: nome, Origem: origem, Estado: api.ConectorOK, Ligado: req.Ligar}}
	s.conectores[id] = append(lista, c)
	out := api.ConectorNovoResponse{ID: c.ID, Ligado: req.Ligar}
	if req.Ligar {
		out.AplicaEm = api.AplicaAgora
	}
	api.WriteJSON(w, http.StatusCreated, out)
}

// deleteConector tira um conector do usuário ou do projeto da lista da sessão.
func (s *Server) deleteConector(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	if s.st.session(id) == nil {
		notFound(w, "sessão")
		return
	}
	lista := s.conectoresDe(id)
	for i, c := range lista {
		if c.ID != r.PathValue("connId") {
			continue
		}
		if c.Origem != api.ConectorOrigemUsuario && c.Origem != api.ConectorOrigemProjeto {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Esse conector não se remove por aqui.")
			return
		}
		s.conectores[id] = append(lista[:i:i], lista[i+1:]...)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	notFound(w, "conector")
}
