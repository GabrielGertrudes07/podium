package pedidos

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

const (
	maxTexto   = 600
	maxVinculo = 20
)

// Options liga o serviço ao resto do daemon (tudo opcional; sem a fonte, o estado fica no que já se sabe).
type Options struct {
	// PR devolve o PR da branch da sessão como o gh o vê (session.Manager.PRDaSessao). nil sem erro = sem PR confirmado.
	PR func(ctx context.Context, sessionID string) (*api.GitPR, error)
	// Rodando devolve o SHA completo do commit em que o binário em execução foi construído ("" = não sei).
	Rodando func() string
	// Contem diz se o commit sha está contido em rev (git merge-base --is-ancestor, na pasta). Padrão: o git local.
	Contem func(ctx context.Context, pasta, sha, rev string) bool
	Now    func() time.Time
}

// Service é a lista de pedidos do dono.
type Service struct {
	st  *store.Store
	opt Options
	mu  sync.Mutex // um recálculo por vez: o gh tem cache, mas o estado e o estado_em são gravados em sequência
}

// New monta o serviço.
func New(st *store.Store, opt Options) *Service {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Contem == nil {
		opt.Contem = gitContem
	}
	return &Service{st: st, opt: opt}
}

func (s *Service) agora() string { return s.opt.Now().UTC().Format(time.RFC3339) }

// gitContem: o commit sha é ancestral de rev? Qualquer falha (commit que esta cópia não tem, pasta sumida) = não: "no seu app" nunca é
// afirmado sem prova.
func gitContem(ctx context.Context, pasta, sha, rev string) bool {
	if pasta == "" || sha == "" || rev == "" {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return exec.CommandContext(cctx, "git", "-C", pasta, "merge-base", "--is-ancestor", sha, rev).Run() == nil
}

// Registrar anota o pedido da orquestradora mae (registrar_pedido). Texto vazio é erro; o mesmo texto ainda aberto não duplica.
func (s *Service) Registrar(ctx context.Context, mae, texto string) (api.PedidoNovoResponse, error) {
	texto = store.LimparTexto(texto)
	if texto == "" {
		return api.PedidoNovoResponse{}, &InvalidError{"texto é obrigatório"}
	}
	if len([]rune(texto)) > maxTexto {
		return api.PedidoNovoResponse{}, &InvalidError{fmt.Sprintf("texto passa de %d caracteres: registre o pedido curto, nas palavras do dono", maxTexto)}
	}
	p, dup, err := s.st.RegistrarPedido(ctx, mae, texto, s.agora())
	if err != nil {
		return api.PedidoNovoResponse{}, err
	}
	return api.PedidoNovoResponse{ID: p.ID, Duplicado: dup, Estado: p.Estado}, nil
}

// Vincular liga os pedidos ao plano (esforço, nº) que a orquestradora mae acabou de criar. Sem pedidos devolve só o aviso (não é erro): o
// plano nasceu sem dizer qual pedido do dono ele atende. Pedido inexistente é erro (id digitado errado) e nada é ligado.
func (s *Service) Vincular(ctx context.Context, mae string, req api.PedidoVincularRequest) (api.PedidoVincularResponse, error) {
	if len(req.Pedidos) > maxVinculo {
		return api.PedidoVincularResponse{}, &InvalidError{fmt.Sprintf("pedidos: no máximo %d por plano", maxVinculo)}
	}
	ef, err := s.st.GetEffortBySlug(ctx, mae, req.Esforco)
	if err != nil {
		return api.PedidoVincularResponse{}, err
	}
	for _, id := range req.Pedidos {
		if _, err := s.st.PedidoReg(ctx, id); err != nil {
			if err == store.ErrNotFound {
				return api.PedidoVincularResponse{}, &InvalidError{fmt.Sprintf("pedido %d não existe: veja o id que registrar_pedido devolveu", id)}
			}
			return api.PedidoVincularResponse{}, err
		}
	}
	var pasta string
	if x, err := s.st.GetSession(ctx, mae); err == nil {
		pasta = x.Folder
	}
	for _, id := range req.Pedidos {
		if err := s.st.VincularPedido(ctx, store.PedidoPlano{PedidoID: id, EffortID: ef.ID, PlanN: req.PlanoN, Pasta: pasta, VinculadoEm: s.agora()}); err != nil {
			return api.PedidoVincularResponse{}, err
		}
	}
	out := api.PedidoVincularResponse{Vinculados: len(req.Pedidos)}
	if len(req.Pedidos) == 0 {
		out.Aviso = s.avisoSemPedido(ctx, mae)
	}
	return out, nil
}

func (s *Service) avisoSemPedido(ctx context.Context, mae string) string {
	aviso := "Este plano não está ligado a nenhum pedido do dono, então ele não aparece em \"Meus pedidos\". Se atende um pedido, registre-o com registrar_pedido e repita criar_plano com pedidos=[id] (o plano idêntico não duplica, só vincula)."
	abertos, err := s.st.PedidosAbertosSemPlano(ctx, mae)
	if err != nil || len(abertos) == 0 {
		return aviso
	}
	var partes []string
	for i, p := range abertos {
		if i == 5 {
			partes = append(partes, fmt.Sprintf("+%d", len(abertos)-5))
			break
		}
		t := []rune(p.Texto)
		if len(t) > 60 {
			t = append(t[:60], '…')
		}
		partes = append(partes, fmt.Sprintf("#%d %q", p.ID, string(t)))
	}
	return aviso + " Pedidos seus ainda sem plano: " + strings.Join(partes, "; ") + "."
}

// Listar recalcula o estado de todo pedido que ainda não chegou ao app e devolve a lista (mais novos primeiro). desde (RFC 3339, opcional)
// só serve para contar quantos chegaram ao app depois dele.
func (s *Service) Listar(ctx context.Context, desde string) (api.PedidosLista, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.st.ListarPedidosReg(ctx)
	if err != nil {
		return api.PedidosLista{}, err
	}
	agora := s.opt.Now().UTC()
	var rev string
	if s.opt.Rodando != nil {
		rev = s.opt.Rodando()
	}
	out := api.PedidosLista{Pedidos: []api.PedidoItem{}}
	for _, p := range ps {
		item, err := s.recalcular(ctx, p, rev, agora)
		if err != nil {
			return api.PedidosLista{}, err
		}
		if item.Estado == api.PedidoNoApp {
			if desde != "" && item.EstadoEm > desde {
				out.EntreguesDesde++
			}
		} else {
			out.Abertos++
			if item.Parado {
				out.Parados++
			}
		}
		out.Pedidos = append(out.Pedidos, item)
	}
	return out, nil
}

func (s *Service) recalcular(ctx context.Context, p store.Pedido, rev string, agora time.Time) (api.PedidoItem, error) {
	vs, err := s.st.VinculosDoPedido(ctx, p.ID)
	if err != nil {
		return api.PedidoItem{}, err
	}
	item := api.PedidoItem{ID: p.ID, Texto: p.Texto, CriadoEm: p.CriadoEm, Planos: []api.PedidoPlanoRef{}}
	var estados []PlanoEstado
	for _, v := range vs {
		if p.Estado != api.PedidoNoApp { // entregue não volta atrás: o cache basta, sem gh nem git
			v = s.atualizarVinculo(ctx, v)
		}
		pe := PlanoEstado{PRURL: v.PRURL, PREstado: v.PREstado}
		if v.PREstado == "mergeado" && (p.Estado == api.PedidoNoApp || (rev != "" && s.opt.Contem(ctx, v.Pasta, v.MergeSHA, rev))) {
			pe.NoApp = true
		}
		estados = append(estados, pe)
		item.Planos = append(item.Planos, api.PedidoPlanoRef{Esforco: s.slugDe(ctx, v.EffortID), PlanN: v.PlanN, PRURL: v.PRURL, PREstado: v.PREstado, NoApp: pe.NoApp})
	}
	item.Estado = p.Estado
	if p.Estado != api.PedidoNoApp { // "no app" é definitivo: reiniciar o daemon numa versão mais velha não desentrega
		item.Estado = EstadoDoPedido(estados)
		if item.Estado != p.Estado {
			if _, err := s.st.GravarEstadoPedido(ctx, p.ID, item.Estado, agora.Format(time.RFC3339)); err != nil {
				return api.PedidoItem{}, err
			}
			p.EstadoEm = agora.Format(time.RFC3339)
		}
	}
	item.EstadoEm = p.EstadoEm
	if item.Estado != api.PedidoNoApp {
		if t, err := time.Parse(time.RFC3339, p.EstadoEm); err == nil {
			item.Parado = agora.Sub(t) > api.PedidoParadoHoras*time.Hour
		}
	}
	return item, nil
}

func (s *Service) slugDe(ctx context.Context, effortID string) string {
	if e, err := s.st.GetEffort(ctx, effortID); err == nil {
		return e.Slug
	}
	return effortID
}

// atualizarVinculo consulta o PR da executora do plano (gh, com o cache do Manager) e guarda o resultado; sem resposta do gh mantém o
// cache e, sem PR confirmado, usa o PR que a executora informou no relato. PR mergeado com commit conhecido já é definitivo.
func (s *Service) atualizarVinculo(ctx context.Context, v store.PedidoPlano) store.PedidoPlano {
	if v.PREstado == "mergeado" && v.MergeSHA != "" {
		return v
	}
	rows, err := s.st.EffortSessions(ctx, v.EffortID)
	if err != nil {
		return v
	}
	var sess string
	for _, r := range rows { // a mais nova executora desse plano
		if r.Papel == api.PapelExecutar && r.PlanN == v.PlanN {
			sess = r.SessionID
		}
	}
	if sess == "" {
		return v
	}
	if s.opt.PR != nil {
		if pr, err := s.opt.PR(ctx, sess); err == nil && pr != nil {
			v.PRURL, v.PREstado, v.MergeSHA = pr.URL, pr.State, pr.MergeSHA
			_ = s.st.GravarPRDoVinculo(ctx, v)
			return v
		}
	}
	if v.PRURL == "" {
		if url, err := s.st.LastReportedPR(ctx, sess); err == nil && url != "" {
			v.PRURL = url // informado, ainda não confirmado: pr_aberto
			_ = s.st.GravarPRDoVinculo(ctx, v)
		}
	}
	return v
}

// InvalidError é pedido inválido (vira 400).
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }
