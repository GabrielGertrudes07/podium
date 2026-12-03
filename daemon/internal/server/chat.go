package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

// Rotas do modo chat (plano 67a). O contrato é o do fake (`podiumd --fake`), que o app já consome.

const (
	chatImagemMax  = 5 << 20
	chatClientIDMx = 100
	chatTextoMax   = 100_000
	chatAnexosMax  = 10
	// corpo da mensagem: até 3 imagens de 5 MB em base64 (+33%) mais o texto; o teto geral de 1 MiB do decodeBody recusava foto comum
	chatCorpoMax = 24 << 20
)

func (s *Server) mountChat(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/sessions/{id}/chat", s.chatWS)
	mux.HandleFunc("POST /v1/sessions/{id}/messages", s.chatMessages)
	mux.HandleFunc("DELETE /v1/sessions/{id}/messages/{mid}", s.chatCancelQueued)
	mux.HandleFunc("POST /v1/sessions/{id}/interrupt", s.chatInterrupt)
	mux.HandleFunc("POST /v1/sessions/{id}/mode", s.chatMode)
	mux.HandleFunc("POST /v1/sessions/{id}/permission-mode", s.chatPermissionMode) // plano 16
	mux.HandleFunc("PATCH /v1/sessions/{id}", s.patchSession)                      // plano 88: modelo e esforço da sessão
	mux.HandleFunc("GET /v1/sessions/{id}/conversation", s.chatConversation)
	mux.HandleFunc("GET /v1/sessions/{id}/anteriores", s.chatAnteriores) // plano 199
}

// chatAnteriores (plano 199): a cadeia de sessões que esta continua, só leitura (o app mostra o histórico delas acima do chat).
func (s *Server) chatAnteriores(w http.ResponseWriter, r *http.Request) {
	items, err := s.m.Anteriores(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, api.SessionAnteriores{Items: items})
}

func imagemValida(a api.ChatAnexo) bool {
	switch a.MediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return false
	}
	b, err := base64.StdEncoding.DecodeString(a.Data)
	if err != nil || len(b) == 0 || len(b) > chatImagemMax {
		return false
	}
	// os bytes têm que ser a imagem que o media_type declara (aparelho pareado não grava lixo no histórico da sessão)
	return http.DetectContentType(b) == a.MediaType
}

func (s *Server) chatMessages(w http.ResponseWriter, r *http.Request) {
	var req api.ChatMessageRequest
	if !decodeBodyMax(w, r, &req, false, chatCorpoMax) {
		return
	}
	bad := func(m string) { api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, m) }
	switch {
	case req.ClientID == "" || len(req.ClientID) > chatClientIDMx:
		bad("client_id é obrigatório (até 100 bytes)")
		return
	case strings.TrimSpace(req.Text) == "" && len(req.Anexos) == 0:
		bad("a mensagem precisa de texto ou anexo")
		return
	case len(req.Text) > chatTextoMax:
		bad("text passa de 100000 caracteres")
		return
	case len(req.Anexos) > chatAnexosMax:
		bad("no máximo 10 anexos por mensagem")
		return
	}
	for _, a := range req.Anexos {
		if a.Data != "" && !imagemValida(a) {
			bad("imagem inválida: use png, jpeg, gif ou webp em base64, até 5 MB")
			return
		}
		if a.Data == "" && a.Path == "" {
			bad("anexo sem data nem path")
			return
		}
	}
	res, err := s.m.ChatSend(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusAccepted, res)
}

// chatCancelQueued (plano 92) cancela uma mensagem que espera na fila do daemon: 204 cancelada; 404 se já saiu ou não existe.
func (s *Server) chatCancelQueued(w http.ResponseWriter, r *http.Request) {
	ok, err := s.m.ChatCancelQueued(r.Context(), r.PathValue("id"), r.PathValue("mid"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if !ok {
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "a mensagem não está na fila: já foi enviada ou cancelada")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) chatInterrupt(w http.ResponseWriter, r *http.Request) {
	res, err := s.m.ChatInterrupt(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, res)
}

func (s *Server) chatMode(w http.ResponseWriter, r *http.Request) {
	var req api.ModeRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, err := s.m.SetMode(r.Context(), r.PathValue("id"), req.Mode)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) chatPermissionMode(w http.ResponseWriter, r *http.Request) {
	var req api.PermissionModeRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, err := s.m.ChatSetPermissionMode(r.Context(), r.PathValue("id"), req.Mode)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) chatConversation(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before := int64(1<<62 - 1)
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "cursor inválido")
			return
		}
		before = n
	}
	limit := 200
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "limit deve ir de 1 a 500")
			return
		}
		limit = n
	}
	all, err := s.m.ChatHistory(r.Context(), r.PathValue("id"))
	if errors.Is(err, session.ErrEnded) {
		// plano 199: sessão encerrada (ex.: a antiga de uma troca de sessão) lê o histórico do arquivo de sessão do agente, só leitura
		all, err = s.m.ChatHistoryEnded(r.Context(), r.PathValue("id"))
		if err != nil && !errors.Is(err, session.ErrNotChat) && !errors.Is(err, session.ErrNotFound) {
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "histórico indisponível: a conversa não tem arquivo de sessão")
			return
		}
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	var sel []api.ChatEvent
	for _, e := range all {
		if e.Seq < before {
			sel = append(sel, e)
		}
	}
	out := api.ChatHistory{Events: []api.ChatEvent{}}
	if len(sel) > limit {
		out.Before = strconv.FormatInt(sel[len(sel)-limit].Seq, 10)
		sel = sel[len(sel)-limit:]
	}
	out.Events = append(out.Events, sel...)
	api.WriteJSON(w, http.StatusOK, out)
}

// chatWS: um frame de texto por evento normalizado (JSON bruto do claude nunca sai do daemon). ?since=N reenvia o que o
// cliente não viu; o que já saiu do anel vem como evento gap. Cliente lento: o daemon fecha e ele reconecta com ?since.
func (s *Server) chatWS(w http.ResponseWriter, r *http.Request) {
	var since int64
	if v := r.URL.Query().Get("since"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "since deve ser um inteiro >= 0")
			return
		}
		since = n
	}
	past, gap, sub, err := s.m.ChatSubscribe(r.Context(), r.PathValue("id"), since)
	if err != nil {
		writeErr(w, err) // 404/409 antes do upgrade, em JSON
		return
	}
	defer sub.Close()
	conn, err := s.accept(w, r)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx := conn.CloseRead(r.Context())
	send := func(v any) bool {
		b, _ := json.Marshal(v)
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return conn.Write(wctx, websocket.MessageText, b) == nil
	}
	if gap != nil {
		if !send(api.ChatEvent{Kind: api.ChatGap, Gap: gap}) {
			return
		}
	}
	for _, ev := range past {
		if !send(ev) {
			return
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.C:
			if !ok {
				conn.Close(websocket.StatusTryAgainLater, "reconecte com ?since")
				return
			}
			if !send(ev) {
				return
			}
		}
	}
}

// patchSession é o PATCH /v1/sessions/{id} (plano 88): modelo e/ou esforço da sessão, valendo da próxima mensagem em diante.
func (s *Server) patchSession(w http.ResponseWriter, r *http.Request) {
	var req api.UpdateSessionRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, err := s.m.Update(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}
