package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
	"github.com/GabrielGertrudes07/podium/daemon/internal/mapa"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

const maxPlanoLido = 256 << 10

var (
	mapaOnce sync.Once
	mapaPad  *mapa.Mapa
)

func (s *Server) mapa() *mapa.Mapa {
	if s.opt.Mapa != nil {
		return s.opt.Mapa
	}
	mapaOnce.Do(func() { mapaPad = mapa.New(git.ExecRunner{}, 0) })
	return mapaPad
}

// overlaps responde GET /v1/overlaps?session=<orquestradora>&files=a,b&plan=<caminho.md>&pasta=<dentro da dela> (plano 91.8):
// cruza os arquivos do plano com as worktrees vivas e os PRs abertos da mesma pasta, de todas as orquestradoras. Nunca bloqueia.
func (s *Server) overlaps(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := q.Get("session")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "session é obrigatório")
		return
	}
	me, err := s.m.Get(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	pasta := me.Folder
	if p := q.Get("pasta"); p != "" {
		p = filepath.Clean(p)
		if rel, err := filepath.Rel(me.Folder, p); err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "pasta precisa ficar dentro da pasta da orquestradora")
			return
		}
		pasta = p
	}
	var arqs []string
	for _, f := range strings.Split(q.Get("files"), ",") {
		if f = strings.TrimSpace(f); f != "" {
			arqs = append(arqs, f)
		}
	}
	texto := lerPlano(q.Get("plan"))
	res, err := calcularMapa(r.Context(), s.m, s.mapa(), id, pasta, arqs, texto)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, res)
}

// calcularMapa junta as sessões vivas (exceto orquestradoras e a própria) e cruza com os arquivos.
func calcularMapa(ctx context.Context, m *session.Manager, mp *mapa.Mapa, id, pasta string, arqs []string, texto string) (api.Overlaps, error) {
	all, err := m.List(ctx, session.Filter{})
	if err != nil {
		return api.Overlaps{}, err
	}
	var vivas []mapa.Viva
	for _, x := range all {
		if x.Orchestrator || x.Folder == "" || x.ID == id {
			continue
		}
		orq := ""
		if x.ParentID != nil {
			orq = *x.ParentID
		}
		vivas = append(vivas, mapa.Viva{SessionID: x.ID, Title: x.Title, Orchestrator: orq, Path: x.Folder})
	}
	return mp.Sobreposicoes(ctx, mapa.Entrada{Pasta: pasta, Arquivos: arqs, Texto: texto, Orchestrator: id}, vivas), nil
}

// AvisoDePlano devolve a função que a abertura automática de planos chama (plano 91.8): o mesmo mapa do criar_sessao, em texto.
// "" = nada a avisar. Nunca falha: erro de leitura vira aviso parcial.
func AvisoDePlano(m *session.Manager, mp *mapa.Mapa) func(ctx context.Context, mae, pasta, plano string) string {
	if mp == nil {
		mp = mapa.New(git.ExecRunner{}, 0)
	}
	return func(ctx context.Context, mae, pasta, plano string) string {
		texto := lerPlano(plano)
		res, err := calcularMapa(ctx, m, mp, mae, pasta, nil, texto)
		if err != nil {
			return "não consegui conferir sobreposição de arquivos: " + err.Error()
		}
		return strings.TrimSpace(orchestrator.FormatarSobreposicao(res))
	}
}

func lerPlano(p string) string {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxPlanoLido || !strings.HasSuffix(p, ".md") {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return string(b)
}
