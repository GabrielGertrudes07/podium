package server

// Plano 12, item B: GET /v1/fs/complete — autocompletar da "Pasta do projeto" no modal Nova sessão.
// A lógica fica em fscomplete (compartilhada com o fake): só lê, só diretórios, só dentro do home, só loopback com token.

import (
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/fscomplete"
)

func (s *Server) mountFS(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/fs/complete", fscomplete.Handler(s.opt.Home))
}
