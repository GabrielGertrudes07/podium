package server

// Plano 25: conectores (MCP) por sessão e lista de skills. Contrato em docs/API.md e docs/types.ts; o app (plano 26) usa estas rotas.
//
//	GET  /v1/sessions/{id}/connectors                       lista (nunca URL, comando, env nem header)
//	POST /v1/sessions/{id}/connectors                       cadastra um servidor MCP novo (claude mcp add-json) → {id, ligado}
//	DELETE /v1/sessions/{id}/connectors/{connId}            tira o servidor da configuração do Claude Code
//	PUT  /v1/sessions/{id}/connectors/{connId}              {ligado} → {aplica_em: "agora"|"proximo_turno"}
//	POST /v1/sessions/{id}/connectors/{connId}/autenticar   → {url?, instrucao}
//	GET  /v1/sessions/{id}/connectors/{connId}/icon         bytes do ícone (png, ico, webp, svg) ou 404 sem_icone (plano 43)
//	GET  /v1/skills?session={id}                            skills do usuário, do projeto e dos plugins
//
// Só o token mestre (o guard do token de escopo das orquestradoras não alcança estas rotas).

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/conectores"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

// HeaderAviso leva o aviso geral de GET /connectors (hoje só o Codex: lista vazia com explicação), em percent-encoding UTF-8.
const HeaderAviso = "X-Podium-Aviso"

func (s *Server) mountConectores(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/sessions/{id}/connectors", s.listarConectores)
	mux.HandleFunc("POST /v1/sessions/{id}/connectors", s.adicionarConector)
	mux.HandleFunc("DELETE /v1/sessions/{id}/connectors/{connId}", s.removerConector)
	mux.HandleFunc("PUT /v1/sessions/{id}/connectors/{connId}", s.ligarConector)
	mux.HandleFunc("POST /v1/sessions/{id}/connectors/{connId}/autenticar", s.autenticarConector)
	mux.HandleFunc("GET /v1/sessions/{id}/connectors/{connId}/icon", s.iconeConector)
	mux.HandleFunc("GET /v1/skills", s.listarSkills)
}

func writeErrConector(w http.ResponseWriter, err error) {
	if errors.Is(err, session.ErrConectorNaoExiste) {
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "conector não encontrado nesta sessão")
		return
	}
	writeErr(w, err)
}

func (s *Server) listarConectores(w http.ResponseWriter, r *http.Request) {
	out, aviso, err := s.m.Conectores(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErrConector(w, err)
		return
	}
	if aviso != "" {
		// cabeçalho HTTP é ASCII: o texto (com acento) vai em percent-encoding UTF-8; o cliente usa decodeURIComponent
		w.Header().Set(HeaderAviso, url.PathEscape(aviso))
		w.Header().Set("Access-Control-Expose-Headers", HeaderAviso) // sem isto o fetch de outra origem não lê o cabeçalho
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) ligarConector(w http.ResponseWriter, r *http.Request) {
	var req api.ConectorLigarRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, err := s.m.SetConector(r.Context(), r.PathValue("id"), r.PathValue("connId"), req.Ligado)
	if err != nil {
		writeErrConector(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) adicionarConector(w http.ResponseWriter, r *http.Request) {
	var req api.ConectorNovoRequest
	if !decodeBodyMax(w, r, &req, false, 64<<10) {
		return
	}
	out, err := s.m.AdicionarConector(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeErrConector(w, err)
		return
	}
	api.WriteJSON(w, http.StatusCreated, out)
}

func (s *Server) removerConector(w http.ResponseWriter, r *http.Request) {
	if err := s.m.RemoverConector(r.Context(), r.PathValue("id"), r.PathValue("connId")); err != nil {
		writeErrConector(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) autenticarConector(w http.ResponseWriter, r *http.Request) {
	out, err := s.m.AutenticarConector(r.Context(), r.PathValue("id"), r.PathValue("connId"))
	if err != nil {
		writeErrConector(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) listarSkills(w http.ResponseWriter, r *http.Request) {
	out, err := s.m.Skills(r.Context(), r.URL.Query().Get("session"))
	if err != nil {
		writeErrConector(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// iconeConector serve o ícone validado pelo daemon. SVG vai com CSP sandbox e nosniff: mesmo aberto direto, não roda script.
func (s *Server) iconeConector(w http.ResponseWriter, r *http.Request) {
	ic, err := s.m.IconeConector(r.Context(), r.PathValue("id"), r.PathValue("connId"))
	if errors.Is(err, conectores.ErrSemIcone) {
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "este conector não tem ícone")
		return
	}
	if err != nil {
		writeErrConector(w, err)
		return
	}
	WriteIcone(w, ic)
}

// WriteIcone escreve os bytes de um ícone com os cabeçalhos de proteção (também usado pelo fake).
func WriteIcone(w http.ResponseWriter, ic conectores.Icone) {
	h := w.Header()
	h.Set("Content-Type", ic.Mime)
	h.Set("Content-Length", strconv.Itoa(len(ic.Bytes)))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cache-Control", "private, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(ic.Bytes)
}
