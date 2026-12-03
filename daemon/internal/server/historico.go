package server

// Plano 07: Histórico, busca global, Renovar e linha do tempo da orquestradora.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
)

func (s *Server) mountHistorico(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/history", s.history)
	mux.HandleFunc("GET /v1/search", s.search)
	mux.HandleFunc("POST /v1/sessions/{id}/renew/preview", s.renewPreview)
	mux.HandleFunc("POST /v1/sessions/{id}/renew", s.renew)
	mux.HandleFunc("GET /v1/sessions/{id}/timeline", s.timeline)
}

// limitParam lê ?limit= (1..max); ausente = def. Fora disso, 400 (já respondido).
func limitParam(w http.ResponseWriter, r *http.Request, def, max int) (int, bool) {
	v := r.URL.Query().Get("limit")
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > max {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "limit deve ser de 1 a "+strconv.Itoa(max))
		return 0, false
	}
	return n, true
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	limit, ok := limitParam(w, r, 20, 100)
	if !ok {
		return
	}
	out, err := s.m.History(r.Context(), r.URL.Query().Get("q"), limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	limit, ok := limitParam(w, r, 20, 50)
	if !ok {
		return
	}
	var out api.SearchList
	var err error
	switch scope := r.URL.Query().Get("scope"); scope {
	case "", "sessoes":
		out, err = s.m.Search(r.Context(), r.URL.Query().Get("q"), limit)
	case "conteudo":
		out, err = s.m.SearchConteudo(r.Context(), r.URL.Query().Get("q"), limit, orchestrator.ScopeFrom(r.Context()))
	default:
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "scope deve ser sessoes (padrão) ou conteudo")
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// renewPreview gera o resumo para revisão. Corpo vazio. Não cria sessão.
func (s *Server) renewPreview(w http.ResponseWriter, r *http.Request) {
	out, err := s.m.RenewPreview(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// renew abre a sessão nova com o texto aprovado. Só o token mestre chega aqui (o escopo da orquestradora não alcança a rota).
func (s *Server) renew(w http.ResponseWriter, r *http.Request) {
	var req api.RenewRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	canon, _ := json.Marshal(req)
	sum := sha256.Sum256(append([]byte(r.PathValue("id")+"\n"), canon...)) // a chave vale para esta sessão de origem + este corpo
	out, existed, err := s.m.Renew(r.Context(), r.PathValue("id"), req, r.Header.Get("Idempotency-Key"), hex.EncodeToString(sum[:]))
	if err != nil {
		writeErr(w, err)
		return
	}
	if existed {
		w.Header().Set("Idempotent-Replay", "true")
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	api.WriteJSON(w, http.StatusCreated, out)
}

func (s *Server) timeline(w http.ResponseWriter, r *http.Request) {
	limit, ok := limitParam(w, r, 50, 200)
	if !ok {
		return
	}
	out, err := s.m.Timeline(r.Context(), r.PathValue("id"), limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}
