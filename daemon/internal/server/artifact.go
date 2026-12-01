package server

import (
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/artifact"
)

// GET /v1/sessions/{id}/artifacts/{aid}?path=<caminho do evento>[&v=<versão>] (plano 67d): conteúdo da prévia que o agente gravou.
// O caminho precisa estar dentro da pasta da sessão (links resolvidos), o id tem de ser o do caminho, o arquivo tem até 5 MB e o
// tipo vale pela extensão E pelos bytes. HTML sai com os assets relativos embutidos (data URI). Com v, devolve a cópia guardada
// daquela versão (404 se já saiu da memória); sem v, o arquivo como está agora.

var reArtID = regexp.MustCompile(`^art_[0-9a-f]{12}$`)

func (s *Server) mountArtifacts(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/sessions/{id}/artifacts/{aid}", s.artifactGet)
}

func (s *Server) artifactGet(w http.ResponseWriter, r *http.Request) {
	id, aid := r.PathValue("id"), r.PathValue("aid")
	path := r.URL.Query().Get("path")
	bad := func(m string) { api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, m) }
	if !reArtID.MatchString(aid) {
		bad("id de artifact inválido")
		return
	}
	if path == "" || len(path) > 4096 {
		bad("path é obrigatório (o caminho do evento artifact)")
		return
	}
	if artifact.ID(path) != aid {
		bad("o id não é o deste caminho")
		return
	}
	se, err := s.m.Get(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	var arq *artifact.Arquivo
	if v := r.URL.Query().Get("v"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			bad("v deve ser um número a partir de 1")
			return
		}
		p, dados, ok := s.m.ArtifactVersao(id, aid, n)
		if !ok || p != path {
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "essa versão do artifact não está mais guardada")
			return
		}
		arq, err = artifact.ConferirConteudo(p, dados)
		if err != nil {
			artifactErr(w, err)
			return
		}
	} else {
		arq, err = artifact.Abrir(se.Folder, path)
		if err != nil {
			artifactErr(w, err)
			return
		}
	}
	omitidos := artifact.Preparar(arq, filepath.Dir(path), se.Folder)
	artifact.Responder(w, arq, omitidos)
}

func artifactErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, artifact.ErrFora):
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "o arquivo está fora da pasta da sessão")
	case errors.Is(err, artifact.ErrNaoEncontrou):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "o arquivo do artifact não existe mais")
	case errors.Is(err, artifact.ErrGrande):
		api.WriteError(w, http.StatusRequestEntityTooLarge, api.CodeTooLarge, "o artifact passa de 5 MB")
	case errors.Is(err, artifact.ErrTipo), errors.Is(err, artifact.ErrNaoPrevia):
		api.WriteError(w, http.StatusUnsupportedMediaType, api.CodeInvalidRequest, "o conteúdo não é uma prévia válida para essa extensão")
	default:
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui ler o artifact")
	}
}
