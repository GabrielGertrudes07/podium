package preview

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// ErrSessaoNaoExiste é o que Sessoes.Pasta devolve para id desconhecido (vira 404).
var ErrSessaoNaoExiste = errors.New("sessão não encontrada")

// Sessoes diz onde a sessão trabalha (o worktree) e se já encerrou.
type Sessoes interface {
	Pasta(ctx context.Context, id string) (dir string, encerrada bool, err error)
}

// Servico liga o Gerente às rotas /v1/sessions/{id}/preview.
type Servico struct {
	G       *Gerente
	Sessoes Sessoes
	// Config lê o [run] da pasta (nil, nil = não declarado). Quem monta o daemon liga ao leitor do worktree.toml.
	Config func(dir string) (*Config, error)
}

// RegisterRoutes monta GET, POST e DELETE /v1/sessions/{id}/preview (token mestre; o guard nega o escopo de executora).
func RegisterRoutes(mux *http.ServeMux, s *Servico) {
	mux.HandleFunc("GET /v1/sessions/{id}/preview", s.get)
	mux.HandleFunc("POST /v1/sessions/{id}/preview", s.post)
	mux.HandleFunc("DELETE /v1/sessions/{id}/preview", s.delete)
}

// estado monta a resposta (sempre 200): o que o repositório declara + o que está rodando.
func (s *Servico) estado(dir, id string) api.PreviaApp {
	cfg, cerr := s.Config(dir)
	out := api.PreviaApp{Estado: api.PreviaIndisponivel}
	if cfg != nil {
		out.Comando = cfg.Comando
		out.Estado = api.PreviaParada
	}
	if cerr != nil {
		out.Erro = cerr.Error()
	}
	if p, viva, ok := s.G.Consultar(id); ok {
		out.Comando, out.Log = p.Comando, p.Log
		if viva {
			out.Estado, out.URL, out.Porta, out.Desde = api.PreviaRodando, p.URL, p.Porta, p.Desde.UTC().Format(time.RFC3339)
		} else {
			out.Estado, out.Erro = api.PreviaParada, "o processo da prévia terminou sozinho"
		}
	}
	return out
}

func (s *Servico) sessao(w http.ResponseWriter, r *http.Request) (id, dir string, encerrada, ok bool) {
	id = r.PathValue("id")
	dir, encerrada, err := s.Sessoes.Pasta(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrSessaoNaoExiste) {
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
		} else {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui ler a sessão")
		}
		return "", "", false, false
	}
	return id, dir, encerrada, true
}

func (s *Servico) get(w http.ResponseWriter, r *http.Request) {
	id, dir, _, ok := s.sessao(w, r)
	if !ok {
		return
	}
	api.WriteJSON(w, http.StatusOK, s.estado(dir, id))
}

func (s *Servico) delete(w http.ResponseWriter, r *http.Request) {
	id, dir, _, ok := s.sessao(w, r)
	if !ok {
		return
	}
	_ = s.G.Parar(id) // sem prévia viva também é sucesso: o estado final é o mesmo
	api.WriteJSON(w, http.StatusOK, s.estado(dir, id))
}

func (s *Servico) post(w http.ResponseWriter, r *http.Request) {
	id, dir, encerrada, ok := s.sessao(w, r)
	if !ok {
		return
	}
	if encerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão já encerrou: não dá para rodar a prévia")
		return
	}
	cfg, err := s.Config(dir)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "o [run] do .podium/worktree.toml é inválido: "+err.Error())
		return
	}
	if cfg == nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "este worktree não declara [run] no .podium/worktree.toml")
		return
	}
	if _, err := s.G.Subir(r.Context(), id, dir, *cfg); err != nil {
		var f *FalhaError
		switch {
		case errors.Is(err, ErrPortaOcupada), errors.Is(err, ErrLimite):
			api.WriteError(w, http.StatusConflict, api.CodeConflict, err.Error())
		case errors.As(err, &f):
			api.WriteError(w, http.StatusFailedDependency, api.CodePreviewFailed, f.Error())
		case errors.Is(err, context.Canceled):
			api.WriteError(w, http.StatusRequestTimeout, api.CodeInternal, "pedido cancelado")
		default:
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, err.Error())
		}
		return
	}
	api.WriteJSON(w, http.StatusOK, s.estado(dir, id))
}
