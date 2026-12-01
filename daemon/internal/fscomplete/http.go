package fscomplete

// Handler HTTP de GET /v1/fs/complete, compartilhado pelo daemon real e pelo fake (o e2e roda contra o fake).
// Só lê, só devolve diretórios, só a partir do home e só para quem chega por loopback (o token é checado antes, no middleware).

import (
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// IsLoopback diz se o endereço remoto (ip:porta) é do próprio computador.
func IsLoopback(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Handler devolve o handler da rota. home vazio usa o home do usuário (só testes passam um home próprio).
func Handler(home string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !IsLoopback(r.RemoteAddr) {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "esta rota só atende o próprio computador")
			return
		}
		q := r.URL.Query()
		limit := 0
		if v := q.Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > MaxLimit {
				api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "limit deve ser de 1 a "+strconv.Itoa(MaxLimit))
				return
			}
			limit = n
		}
		hidden := false
		switch q.Get("hidden") {
		case "", "0", "false":
		case "1", "true":
			hidden = true
		default:
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "hidden deve ser true ou false")
			return
		}
		c := &Completer{Home: home}
		if c.Home == "" {
			cc, err := NewCompleter()
			if err != nil {
				log.Printf("podiumd: fs/complete: sem home: %v", err)
				api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
				return
			}
			c = cc
		}
		res, err := c.Complete(q.Get("path"), hidden, limit)
		switch {
		case errors.Is(err, ErrCaminhoInvalido):
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		case errors.Is(err, ErrForaDoHome):
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, err.Error())
		case err != nil:
			log.Printf("podiumd: fs/complete: %v", err)
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
		default:
			api.WriteJSON(w, http.StatusOK, res)
		}
	}
}
