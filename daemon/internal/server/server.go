// Package server implementa a API HTTP/WebSocket v1 do daemon real sobre o session.Manager.
// O contrato está em docs/API.md; rotas de planos ainda não entregues respondem 501 not_implemented.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/agentbin"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
	"github.com/GabrielGertrudes07/podium/daemon/internal/mapa"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Options configura o servidor.
type Options struct {
	Token          string
	AllowedOrigins []string // padrão: api.DefaultAllowedOrigins
	Version        string
	// MountExtra, se definido, registra rotas de outros planos no mesmo mux (já atrás do token).
	// Cada rota montada substitui o 501 not_implemented dela.
	MountExtra func(mux *http.ServeMux)
	// MountAccounts, se definido, registra GET /v1/accounts (plano 03) no lugar do 501.
	MountAccounts func(mux *http.ServeMux)
	// MountQueue, se definido, registra GET /v1/queue e POST /v1/queue/{id}/decide (plano 05) no lugar do 501.
	MountQueue func(mux *http.ServeMux)
	// Home é a raiz do autocompletar de pastas (GET /v1/fs/complete); vazio = home do usuário. Só testes mudam.
	Home string
	// AnexosDir é onde ficam as cópias de arquivos arrastados para o chat (<data-dir>/anexos, plano 27); vazio = a rota responde 501.
	AnexosDir string
	// Auth, se definido, substitui a checagem do token mestre (plano 04: acrescenta o token de
	// escopo das orquestradoras). Recebe o mux já montado.
	Auth func(next http.Handler) http.Handler
	// MountRemote registra as rotas do plano 09 (/v1/devices*, /v1/pair, /v1/push/*) no mux.
	MountRemote func(mux *http.ServeMux)
	// Edge (plano 09) embrulha o servidor por fora do token: checagem de Host (421), cliente web sem token, token de
	// dispositivo. Recebe o mux cru e o handler já protegido pelo token local/de escopo.
	Edge func(mux, guarded http.Handler) http.Handler
	// OnReport (plano 91.6), se definido, roda depois de um reportar_status aceito: o ciclo reage a "concluída" e a "PR aberto".
	// Não pode bloquear (o ganho é só avisar o ciclo, que avalia em segundo plano).
	OnReport func(ctx context.Context, id string, r api.ReportRequest)
	// Mapa (plano 91.8): o mapa de sobreposição de arquivos. nil = git/gh de verdade.
	Mapa *mapa.Mapa
	// Contas e ContaLivre (plano 259): a conta da executora/decisora é a da mãe, salvo se ela está no limite (session.EscolherContaFilha).
	// nil em qualquer um = sempre a da mãe.
	Contas     session.ContasLidas
	ContaLivre session.ContaLivre
	// Saude (plano 28) monta GET /v1/health (hooks e versão). nil = só status ok, hooks_ok true e versões vazias.
	Saude func() api.Saude
}

// Server liga HTTP ao Manager.
type Server struct {
	m   *session.Manager
	opt Options
}

// New cria o servidor.
func New(m *session.Manager, opt Options) *Server {
	if opt.AllowedOrigins == nil {
		opt.AllowedOrigins = api.DefaultAllowedOrigins
	}
	if opt.Version == "" {
		opt.Version = api.Version
	}
	return &Server{m: m, opt: opt}
}

// Handler devolve as rotas com CORS (lista fechada) e token obrigatório (menos /healthz).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		api.WriteJSON(w, http.StatusOK, api.Health{Status: "ok", Version: s.opt.Version})
	})
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, _ *http.Request) { // plano 28: com token
		h := api.Saude{Status: "ok", HooksOK: true}
		if s.opt.Saude != nil {
			h = s.opt.Saude()
		}
		api.WriteJSON(w, http.StatusOK, h)
	})
	mux.HandleFunc("GET /v1/overlaps", s.overlaps) // plano 91.8
	mux.HandleFunc("GET /v1/sessions", s.listSessions)
	mux.HandleFunc("POST /v1/sessions", s.createSession)
	mux.HandleFunc("GET /v1/sessions/{id}", s.getSession)
	mux.HandleFunc("DELETE /v1/sessions/{id}", s.deleteSession)
	mux.HandleFunc("POST /v1/sessions/{id}/input", s.input)
	mux.HandleFunc("POST /v1/sessions/{id}/resume", s.resume)
	mux.HandleFunc("POST /v1/sessions/{id}/rename", s.rename)
	mux.HandleFunc("POST /v1/sessions/{id}/fork", s.fork)           // plano 41
	mux.HandleFunc("POST /v1/sessions/{id}/ask", s.perguntaLateral) // plano 153
	mux.HandleFunc("POST /v1/sessions/{id}/parent", s.trocarMae)    // plano 91.4: trocar a orquestradora de uma executora (só token mestre)
	mux.HandleFunc("POST /v1/sessions/{id}/move", s.move)           // plano 52
	mux.HandleFunc("POST /v1/sessions/{id}/worktree/remove", s.removeWorktree)
	mux.HandleFunc("GET /v1/sessions/{id}/tree", s.tree)
	mux.HandleFunc("GET /v1/sessions/{id}/agora", s.agora) // plano 177: cartão "Agora" (andamento das filhas, sem LLM)
	mux.HandleFunc("GET /v1/sessions/{id}/git/diff", s.gitDiff)
	mux.HandleFunc("POST /v1/sessions/{id}/orchestrator", s.setOrchestrator)
	mux.HandleFunc("POST /v1/sessions/{id}/orchestrate", s.becomeOrchestrator)
	mux.HandleFunc("GET /v1/sessions/{id}/output", s.output)
	mux.HandleFunc("GET /v1/sessions/{id}/sibling", s.sibling)
	mux.HandleFunc("GET /v1/sessions/{id}/subagentes/{tool_use_id}", s.subagente) // plano 151
	mux.HandleFunc("POST /v1/sessions/{id}/report", s.report)                     // plano 21: a executora avisa a mãe
	mux.HandleFunc("GET /v1/sessions/{id}/child-events", s.childEvents)           // plano 21: a mãe lê os avisos das filhas
	mux.HandleFunc("GET /v1/sessions/{id}/stream", s.stream)
	s.mountArtifacts(mux) // plano 67d: GET /v1/sessions/{id}/artifacts/{aid}
	s.mountChat(mux)      // plano 67a: modo chat (WS /chat, /messages, /interrupt, /mode, /conversation)
	s.mountPedidos(mux)   // plano 111
	// plano 25: conectores MCP por sessão, login de conector e skills
	s.mountConectores(mux)
	mux.HandleFunc("GET /v1/events", s.events)
	// Rotas de outros planos (03 contas, 05 fila, 06 custo): contrato existe, entrega não.
	s.mountHistorico(mux) // plano 07
	s.mountFS(mux)        // plano 12: autocompletar de pastas
	s.mountAnexos(mux)    // plano 27: anexar arquivo arrastado (cópia estável)
	var pendentes []string
	if s.opt.MountQueue != nil {
		s.opt.MountQueue(mux)
	} else {
		pendentes = append(pendentes, "GET /v1/queue", "POST /v1/queue/{id}/decide")
	}
	if s.opt.MountAccounts != nil {
		s.opt.MountAccounts(mux)
	} else {
		pendentes = append(pendentes, "GET /v1/accounts")
	}
	if s.opt.MountExtra != nil {
		s.opt.MountExtra(mux) // custo (06) entra aqui; quem montar a rota não pode constar abaixo
	} else {
		pendentes = append(pendentes, "GET /v1/cost/summary", "GET /v1/cost/sessions/{id}")
	}
	if s.opt.MountRemote != nil {
		s.opt.MountRemote(mux) // plano 09
	}
	for _, p := range pendentes {
		mux.HandleFunc(p, notImplemented)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "rota inexistente: "+r.URL.Path)
	})
	var guarded http.Handler
	if s.opt.Auth != nil {
		guarded = s.opt.Auth(mux)
	} else {
		guarded = api.RequireToken(s.opt.Token, mux)
	}
	guarded = api.PublicoGatilho(mux, guarded) // plano 156: só POST /v1/funcionarios/{id}/gatilho/{token} (o token do gatilho autentica)
	if s.opt.Edge != nil {
		return api.CORS(s.opt.AllowedOrigins, s.opt.Edge(mux, guarded))
	}
	return api.CORS(s.opt.AllowedOrigins, guarded)
}

func notImplemented(w http.ResponseWriter, _ *http.Request) {
	api.WriteError(w, http.StatusNotImplemented, api.CodeNotImplemented, "ainda não implementado neste daemon (plano futuro)")
}

// writeErr traduz erros de domínio para o envelope. Erro desconhecido vira 500 sem detalhe (vai ao log).
func writeErr(w http.ResponseWriter, err error) {
	var inv *session.InvalidError
	var bq *store.ErrBadQuery
	var rl *session.RateLimitedError
	var nr *git.NotRemovableError
	var anf *agentbin.NotFoundError
	var cu *session.ChatUnsupportedError
	var cf *session.ConflictError
	var ac *session.ActiveChildrenError
	var ge *session.GravacaoError
	if ciclo.Erro(w, err) { // plano 59B: papel/ciclo ao criar sessão (400/403/404/409 com o código do ciclo)
		return
	}
	switch {
	case errors.As(err, &inv):
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, inv.Msg)
	case errors.As(err, &bq):
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, bq.Msg)
	case errors.As(err, &anf):
		api.WriteError(w, http.StatusFailedDependency, api.CodeAgentNotFound, anf.Error())
	case errors.Is(err, store.ErrBadCursor):
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "cursor inválido")
	case errors.As(err, &rl):
		w.Header().Set("Retry-After", strconv.Itoa(rl.RetryAfter))
		api.WriteError(w, http.StatusTooManyRequests, api.CodeRateLimited, rl.Msg)
	case errors.As(err, &cf):
		api.WriteError(w, http.StatusConflict, api.CodeSessionBusy, cf.Msg)
	case errors.As(err, &nr):
		api.WriteError(w, http.StatusConflict, api.CodeWorktreeBlocked, nr.Error())
	case errors.As(err, &cu):
		api.WriteError(w, http.StatusFailedDependency, api.CodeChatUnsupported, cu.Error())
	case errors.Is(err, session.ErrNotChat):
		api.WriteError(w, http.StatusConflict, api.CodeConflict, "a sessão não está em modo chat")
	case errors.Is(err, session.ErrNoTerminal):
		api.WriteError(w, http.StatusConflict, api.CodeSessionChat, "a sessão está em modo chat: não tem terminal (use a aba Chat)")
	case errors.Is(err, git.ErrNotRepo):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "a pasta da sessão não é um repositório git")
	case errors.Is(err, session.ErrNoWorktree):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "a sessão não tem worktree")
	case errors.Is(err, session.ErrNotFound):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
	case errors.Is(err, session.ErrEnded):
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
	case errors.Is(err, session.ErrNotEnded):
		api.WriteError(w, http.StatusConflict, api.CodeSessionNotEnded, "a sessão não está encerrada")
	case errors.As(err, &ac):
		api.WriteError(w, http.StatusConflict, api.CodeOrchestratorHasChildren, ac.Error())
	case errors.Is(err, session.ErrActiveChildren):
		api.WriteError(w, http.StatusConflict, api.CodeActiveChildren, "há sessões filhas ainda ativas: encerre-as primeiro")
	case errors.Is(err, session.ErrBusy):
		api.WriteError(w, http.StatusConflict, api.CodeSessionBusy, "a sessão está no meio de um turno: espere ela parar e tente de novo")
	case errors.As(err, &ge):
		log.Printf("podiumd: %v", err)
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui gravar o encerramento da sessão; ela continua viva. Tente de novo em instantes")
	case errors.Is(err, store.ErrIdemConflict):
		api.WriteError(w, http.StatusConflict, api.CodeIdemConflict, "a Idempotency-Key já foi usada com outro corpo")
	default:
		log.Printf("podiumd: erro interno: %v", err)
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any, allowEmpty bool) bool {
	return decodeBodyMax(w, r, v, allowEmpty, 1<<20)
}

// decodeBodyMax é o decodeBody com teto próprio (a mensagem do chat leva imagem em base64, que passa de 1 MiB).
func decodeBodyMax(w http.ResponseWriter, r *http.Request, v any, allowEmpty bool, max int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, max)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if allowEmpty && err.Error() == "EOF" {
			return true
		}
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido: "+err.Error())
		return false
	}
	return true
}

func csvSet(q url.Values, key string) map[string]bool {
	v := q.Get(key)
	if v == "" {
		return nil
	}
	m := map[string]bool{}
	for _, p := range strings.Split(v, ",") {
		m[strings.TrimSpace(p)] = true
	}
	return m
}

var validStatus = map[string]bool{api.StatusAtiva: true, api.StatusPrecisaVoce: true, api.StatusParada: true, api.StatusEncerrada: true}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := session.Filter{Area: q.Get("area"), Account: q.Get("account"), ParentID: q.Get("parent_id")}
	if st := csvSet(q, "status"); st != nil {
		if st["all"] {
			f.All = true
		} else {
			for k := range st {
				if !validStatus[k] {
					api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "status inválido: "+k)
					return
				}
			}
			f.Status = st
		}
	}
	if v := q.Get("orchestrator"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "orchestrator deve ser true ou false")
			return
		}
		f.Orchestrator = &b
	}
	items, err := s.m.List(r.Context(), f)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, api.SessionList{Items: items})
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var req api.CreateSessionRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	ctx := r.Context()
	if owner := orchestrator.ScopeFrom(ctx); owner != "" {
		if !s.scopeCreate(w, r, owner, &req) {
			return
		}
		ctx = session.ComWorktreeAuto(ctx) // plano 99: worktree automático por concorrência (o Manager decide)
	}
	var motivo string
	// hash do corpo já decodificado: espaço em branco e ordem das chaves não geram conflito falso
	canon, _ := json.Marshal(req)
	sum := sha256.Sum256(canon)
	// plano 259: a conta da filha depende da cota de agora, então é escolhida DEPOIS do hash (senão repetir a mesma Idempotency-Key
	// com a cota mudada daria 409 por corpo diferente). A repetição devolve a sessão de antes, com a conta de antes.
	if owner := orchestrator.ScopeFrom(ctx); owner != "" {
		req.Account, motivo = s.contaDaFilha(ctx, req)
		ctx = session.ComMotivoConta(ctx, motivo)
	}
	out, existed, err := s.m.Create(ctx, req, r.Header.Get("Idempotency-Key"), hex.EncodeToString(sum[:]))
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

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	out, err := s.m.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// scopeCreate aplica ao pedido de uma orquestradora (token de escopo) as regras que o servidor não
// deixa ao cliente: a mãe é ela mesma, a executora nunca é orquestradora, a pasta fica dentro da dela.
func (s *Server) scopeCreate(w http.ResponseWriter, r *http.Request, owner string, req *api.CreateSessionRequest) bool {
	deny := func(msg string) bool {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, msg)
		return false
	}
	if req.ParentID != nil && *req.ParentID != owner {
		return deny("a orquestradora só abre executoras abaixo dela mesma")
	}
	if req.Orchestrator {
		return deny("executora aberta por orquestradora não pode ser orquestradora")
	}
	mother, err := s.m.Get(r.Context(), owner)
	if err != nil {
		writeErr(w, err)
		return false
	}
	req.ParentID = &owner
	if strings.TrimSpace(req.Folder) == "" {
		req.Folder = mother.Folder
	} else {
		if !filepath.IsAbs(req.Folder) {
			return deny("a pasta da executora precisa ser um caminho absoluto")
		}
		if !within(mother.Folder, req.Folder) {
			// plano 99: fora da pasta da orquestradora só com o "sim" do dono, uma vez por repositório (raiz git canônica, sem seguir links para fora)
			canon, err := session.CanonicalDir(req.Folder)
			if err != nil {
				return deny(err.Error())
			}
			estado, it, err := s.m.ConferirPastaExterna(r.Context(), owner, canon)
			if err != nil {
				var inv *session.InvalidError
				var fb *session.ForbiddenError
				if errors.As(err, &inv) || errors.As(err, &fb) {
					return deny(err.Error())
				}
				writeErr(w, err)
				return false
			}
			switch estado {
			case session.PastaRecusada:
				return deny("o dono recusou abrir executoras fora da pasta da orquestradora neste repositório (" + session.RaizDaPasta(canon) + "): não peça de novo nesta tarefa; trabalhe dentro da sua pasta ou avise o dono")
			case session.PastaPendente:
				api.WriteJSON(w, http.StatusAccepted, it) // aguardando o dono: criar_sessao repete a chamada quando ele aprovar
				return false
			}
			req.Folder = canon // o que foi aprovado é o caminho canônico: é ele que vai ao disco
		}
	}
	req.Account = mother.Account // a mãe é o ponto de partida; contaDaFilha só a troca (depois do hash) se ela está no limite
	return true
}

// contaDaFilha é o plano 259: a conta da mãe (req.Account, posta por scopeCreate), salvo se ela está no limite ou perto e há outra
// conta livre do mesmo provedor. Devolve também o porquê, que o Manager grava no evento de criação.
func (s *Server) contaDaFilha(ctx context.Context, req api.CreateSessionRequest) (string, string) {
	if s.opt.Contas == nil {
		return req.Account, ""
	}
	conta, motivo := session.EscolherContaFilha(ctx, req.Account, req.Agent, s.opt.Contas(ctx), s.opt.ContaLivre)
	return conta, motivo
}

// within diz se dir é base ou fica abaixo dela, depois de resolver links simbólicos nos dois lados
// (um atalho dentro da pasta da mãe não pode levar a executora para fora). Pasta que não existe
// não resolve e é recusada. O agente segue com as próprias permissões do usuário.
func within(base, dir string) bool {
	b, err := filepath.EvalSymlinks(filepath.Clean(base))
	if err != nil {
		return false
	}
	d, err := filepath.EvalSymlinks(filepath.Clean(dir))
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(b, d)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (s *Server) setOrchestrator(w http.ResponseWriter, r *http.Request) {
	var req api.OrchestratorRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, err := s.m.SetOrchestratorOpts(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// becomeOrchestrator é a ferramenta tornar_orquestradora (plano 58, mudada no 71): a sessão de primeiro nível PEDE ao dono para virar
// orquestradora. 202 + o item da fila (virar_orquestradora) enquanto o dono não decide (repetir devolve o mesmo item); 200 + a sessão se
// ela já é orquestradora; 409 se o dono recusou nesta tarefa (ou desmarcou, ou a chave está desligada). A marca em si acontece quando o
// dono aprova (Manager.PedidoVirarDecidido), sem reiniciar. Só com
// o token de escopo DA PRÓPRIA sessão (o token mestre usa /orchestrator, que cuida de reabrir o agente com o MCP; marcar por aqui uma
// sessão que não carregou o MCP a deixaria orquestradora sem ferramentas).
func (s *Server) becomeOrchestrator(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if owner := orchestrator.ScopeFrom(r.Context()); owner == "" || owner != id {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só a própria sessão (pelo MCP do Podium) se marca por aqui; o dono usa /orchestrator")
		return
	}
	var req api.BecomeOrchestratorRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, it, err := s.m.PedirParaVirar(r.Context(), id, req)
	if err != nil {
		writeErr(w, err)
		return
	}
	if it != nil {
		api.WriteJSON(w, http.StatusAccepted, it)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// report grava o relato da própria sessão (reportar_status). O token de escopo só chega aqui para a própria sessão
// (o Guard confere); a conferência de novo aqui é a segunda trava.
func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if owner := orchestrator.ScopeFrom(r.Context()); owner != "" && owner != id {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só a própria sessão pode reportar o próprio status")
		return
	}
	var req api.ReportRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	if err := s.m.ReportStatus(r.Context(), id, req); err != nil {
		writeErr(w, err)
		return
	}
	if s.opt.OnReport != nil {
		s.opt.OnReport(context.WithoutCancel(r.Context()), id, req)
	}
	w.WriteHeader(http.StatusNoContent)
}

// childEvents devolve os avisos das executoras da orquestradora {id}. Sem peek: só os novos desde o cursor dela
// (que avança). ?peek=1&after=N relê a partir de N sem mexer no cursor.
func (s *Server) childEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	owner := orchestrator.ScopeFrom(r.Context())
	if owner != "" && owner != id {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só a própria orquestradora lê os avisos das suas executoras")
		return
	}
	q := r.URL.Query()
	o := session.ChildEventsOpts{Peek: q.Get("peek") == "1"}
	if v := q.Get("after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "after deve ser um inteiro não negativo")
			return
		}
		o.After = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "limit deve ser de 1 a 200")
			return
		}
		o.Limit = n
	}
	fila := s.m.ChatQueueLen(id) // plano 92: mensagem do dono esperando o turno da mãe fechar
	if fila > 0 && !o.Peek {
		s.m.LimparEspera(id) // vai encerrar o turno para ler o dono: trabalho real, não ociosidade
		// não consome os avisos das filhas: a mãe encerra o turno, lê o dono, e os avisos continuam aqui
		api.WriteJSON(w, http.StatusOK, api.ChildEventList{Events: []api.ChildEvent{}, Cursor: o.After, OwnerQueue: fila})
		return
	}
	evs, cur, err := s.m.ChildEvents(r.Context(), id, o)
	if err != nil {
		writeErr(w, err)
		return
	}
	// plano 75d: só o laço do esperar_filhas (espera=1) da PRÓPRIA orquestradora (token dela) prova "entre turnos". Leitura do app
	// (a cada 15 s), peek, `podiumd filhas` e a sondagem da fila do dono acontecem com a mãe em turno real: nunca marcam.
	if len(evs) == 0 {
		if q.Get("espera") == "1" && owner == id && !o.Peek && fila == 0 {
			s.m.MarcarEspera(id)
		}
	} else {
		s.m.LimparEspera(id)
	}
	api.WriteJSON(w, http.StatusOK, api.ChildEventList{Events: evs, Cursor: cur, OwnerQueue: fila})
}

func (s *Server) output(w http.ResponseWriter, r *http.Request) {
	n := 16 << 10
	if v := r.URL.Query().Get("bytes"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "bytes deve ser um número inteiro")
			return
		}
	}
	out, err := s.m.Output(r.Context(), r.PathValue("id"), n, r.URL.Query().Get("source") == "transcript")
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// sibling (plano 07, K): visão só-leitura de executora de outra orquestradora da mesma pasta. O guard confere a regra;
// o token mestre também passa pela mesma checagem de dono quando há escopo.
func (s *Server) sibling(w http.ResponseWriter, r *http.Request) {
	n := 16 << 10
	if v := r.URL.Query().Get("bytes"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "bytes deve ser um número inteiro")
			return
		}
	}
	out, err := s.m.Sibling(r.Context(), r.PathValue("id"), n)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) removeWorktree(w http.ResponseWriter, r *http.Request) {
	var req api.WorktreeRemoveRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, err := s.m.RemoveWorktree(r.Context(), r.PathValue("id"), req.Confirm)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// arquivoInvalido barra opção (-), NUL, caminho absoluto, pathspec mágico (prefixo ":") e ".." como componente
// (também com barra invertida). O git ainda recebe o caminho depois de "--" e com --literal-pathspecs.
func arquivoInvalido(arq string) bool {
	if strings.HasPrefix(arq, "-") || strings.HasPrefix(arq, ":") || strings.Contains(arq, "\x00") || filepath.IsAbs(arq) {
		return true
	}
	for _, c := range strings.Split(strings.ReplaceAll(arq, "\\", "/"), "/") {
		if c == ".." {
			return true
		}
	}
	return false
}

// gitDiff é GET /v1/sessions/{id}/git/diff[?arquivo=caminho]: só leitura; sem arquivo devolve o resumo por arquivo.
func (s *Server) gitDiff(w http.ResponseWriter, r *http.Request) {
	arq := r.URL.Query().Get("arquivo")
	if arquivoInvalido(arq) {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "arquivo inválido")
		return
	}
	out, err := s.m.DiffGit(r.Context(), r.PathValue("id"), arq)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	if v := r.URL.Query().Get("cascade"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "cascade deve ser true ou false")
			return
		}
		if b {
			if err := s.m.EndCascade(r.Context(), r.PathValue("id")); err != nil {
				writeErr(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	if err := s.m.End(r.Context(), r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) input(w http.ResponseWriter, r *http.Request) {
	var req api.InputRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	if err := s.m.InputDoDono(r.Context(), r.PathValue("id"), req.Text); err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusAccepted, api.Accepted{Accepted: true})
}

func (s *Server) resume(w http.ResponseWriter, r *http.Request) {
	var req api.ResumeRequest
	if !decodeBody(w, r, &req, true) {
		return
	}
	out, err := s.m.Resume(r.Context(), r.PathValue("id"), req.Account)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// move (plano 52): troca de conta em segundo plano (interrompe, espera parar, encerra, retoma, avisa). 202 com a sessão já
// com moving_to; o resultado vem por session.updated (sem moving_to) ou session.move_failed. Token mestre, ou o de escopo da mãe
// (plano 10) só para as executoras dela e sem interrupt.
func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	var req api.MoveRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	if orchestrator.ScopeFrom(r.Context()) != "" { // plano 10: a orquestradora move a executora PARADA; cortar um turno é do dono
		req.Interrupt = false
	}
	out, err := s.m.Mover(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusAccepted, out)
}

// fork (plano 41): sessão nova com a conversa da origem. Só o token mestre (o Guard nega o de escopo).
func (s *Server) fork(w http.ResponseWriter, r *http.Request) {
	var req api.ForkRequest
	if !decodeBody(w, r, &req, true) {
		return
	}
	out, err := s.m.Fork(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusCreated, out)
}

// perguntaLateral (plano 153): responde numa cópia efêmera da conversa, sem entrar no contexto da sessão.
// Só o token mestre (plano 159): o Guard já nega o de escopo (cai no default) e aqui é a segunda trava, como no /fork e no /parent.
func (s *Server) perguntaLateral(w http.ResponseWriter, r *http.Request) {
	if orchestrator.ScopeFrom(r.Context()) != "" {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o token mestre faz pergunta lateral")
		return
	}
	var req api.PerguntaLateralRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, err := s.m.PerguntaLateral(r.Context(), r.PathValue("id"), req)
	var le *session.LateralError
	if errors.As(err, &le) {
		api.WriteError(w, http.StatusUnprocessableEntity, api.CodeInvalidRequest, le.Msg)
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// trocarMae move a executora viva para outra orquestradora (só o token mestre; o Guard já recusa o de escopo, e aqui é a segunda trava).
func (s *Server) trocarMae(w http.ResponseWriter, r *http.Request) {
	if orchestrator.ScopeFrom(r.Context()) != "" {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o token mestre troca a orquestradora de uma executora")
		return
	}
	var req api.ReparentRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, err := s.m.TrocarMae(r.Context(), r.PathValue("id"), req.ParentID)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) rename(w http.ResponseWriter, r *http.Request) {
	var req api.RenameRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, err := s.m.Rename(r.Context(), r.PathValue("id"), req.Title)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// agora devolve o cartão "Agora" da sessão {id} (plano 177). Token de sessão só lê a própria.
func (s *Server) agora(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if owner := orchestrator.ScopeFrom(r.Context()); owner != "" && owner != id {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só a própria sessão lê o próprio andamento")
		return
	}
	out, err := s.m.Agora(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) tree(w http.ResponseWriter, r *http.Request) {
	out, err := s.m.Tree(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// subagente (plano 151): ferramentas, resposta e uso do subagente de um Task da sessão. Só leitura.
func (s *Server) subagente(w http.ResponseWriter, r *http.Request) {
	out, err := s.m.Subagente(r.Context(), r.PathValue("id"), r.PathValue("tool_use_id"))
	if errors.Is(err, session.ErrSubagenteNaoEncontrado) {
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "subagente sem transcrição")
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}
