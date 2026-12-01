package server

// Plano 27: POST /v1/sessions/{id}/anexos — guarda os bytes do arquivo arrastado numa pasta estável do data-dir
// e devolve o caminho da cópia (o app o insere no prompt). Plano 25: qualquer tipo vale; o que não é imagem nem PDF vai para
// <pasta da sessão>/.podium/anexos. Sem AnexosDir (testes) a rota responde 501.

import (
	"context"
	"errors"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/anexo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

var errEncerrada = errors.New("sessão encerrada")

func (s *Server) mountAnexos(mux *http.ServeMux) {
	if s.opt.AnexosDir == "" {
		mux.HandleFunc("POST /v1/sessions/{id}/anexos", notImplemented)
		return
	}
	vivo := func(ctx context.Context, id string) (string, error) {
		se, err := s.m.Get(ctx, id)
		if err != nil {
			return "", err
		}
		if se.Status == api.StatusEncerrada {
			return "", errEncerrada
		}
		return se.Folder, nil // pasta da sessão: lá vão os arquivos que não são imagem nem PDF (plano 25)
	}
	mux.HandleFunc("POST /v1/sessions/{id}/anexos", anexo.Handler(&anexo.Store{Dir: s.opt.AnexosDir}, vivo, func(w http.ResponseWriter, err error) {
		if errors.Is(err, errEncerrada) {
			api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: reabra pelo Histórico antes de anexar")
			return
		}
		writeErr(w, err)
	}))
}
