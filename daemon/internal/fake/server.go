// Package fake é o servidor de mentira do Podium (podiumd --fake): serve o contrato da API v1
// com dados de exemplo do mockup, em memória, para o cliente e as outras fases andarem em paralelo.
// Não persiste nada e não executa agente algum.
package fake

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"github.com/GabrielGertrudes07/podium/daemon/internal/funcionario"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/ajuste"
	"github.com/GabrielGertrudes07/podium/daemon/internal/anexo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/fscomplete"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
	"github.com/GabrielGertrudes07/podium/daemon/internal/remoto"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Options configura o fake.
type Options struct {
	Token          string
	TickEvery      time.Duration // >0: emite cost.updated periodicamente (só no fake)
	AllowedOrigins []string      // padrão: api.DefaultAllowedOrigins
	Version        string
	AnexosDir      string        // plano 27: onde gravar as cópias dos arquivos arrastados; vazio = rota responde 501
	WebDir         string        // plano 09: pasta do build do cliente web (PWA); vazio ou sem index.html = não serve o PWA (usado pelo e2e)
	SemAgente      bool          // plano 56: GET /v1/setup diz que nenhum agente está instalado (e2e da tela Primeiros passos)
	AddrForLink    string        // plano 09: endereço de escuta, para o link de pareamento quando não há URL pública
	ChatSeed       bool          // plano 67a: semeia uma sessão em modo chat com a conversa completa (PODIUM_FAKE_CHAT=1)
	ChatDelay      time.Duration // plano 67a: pausa entre pedaços do roteiro do chat (0 = 35ms; <0 = sem pausa, para teste)
}

type idemEntry struct {
	id   string
	hash [32]byte
}

// Server guarda o estado em memória.
type Server struct {
	opts             Options
	mu               sync.Mutex
	st               *state
	idem             map[string]idemEntry // Idempotency-Key -> sessão criada e hash do corpo
	hub              *hub
	previews         map[string]bool                  // sessões que já tiveram preview do Renovar (plano 07)
	tela             bool                             // chave "Tela acesa" (plano 32): o fake só guarda o desejo, não sobe processo
	pedidos          []api.PedidoSalvo                // pedidos salvos do compositor (plano 111)
	conectores       map[string][]conectorFake        // conectores por sessão (plano 25)
	orquestracaoAuto string                           // ajuste "Orquestração automática" (plano 58); "" = ligada (padrão)
	automacoes       map[string]string                // plano 91.1: preferência de cada ação automática (padrão perguntar)
	retomadaOff      bool                             // chave "Retomada automática" (plano 42) desligada; padrão ligada
	remoto           *remoto.Remote                   // plano 09: dispositivos, pareamento e push (SQLite em memória, push simulado)
	movendo          map[string]string                // plano 52: sessão -> conta de destino enquanto o mover roda
	orc              map[string]fakeOrcamento         // plano 59A: orçamento por sessão
	consumo          api.ConsumoAjustes               // plano 59A: tolerância e teto de contexto (zero = padrão)
	logins           map[string]*api.AccountLoginFlow // plano 72: login pelo daemon, simulado
	chatsMu          sync.Mutex                       // plano 67a: protege chats (ordem: mu -> chat.mu; chatsMu é folha)
	chats            map[string]*fakeChat             // plano 67a: conversa de cada sessão em modo chat
	esforcos         []api.Effort                     // plano 59B: esforços de exemplo (semeados no primeiro acesso)
	pastasAprovadas  []api.ApprovedFolder             // plano 99: repositórios que o dono aprovou para as orquestradoras
	ajuste           *ajuste.Service                  // plano 210: o mesmo núcleo do daemon (catálogo, 409, export/import) sobre o SQLite em memória
	func_            *funcionario.Service             // plano 65: o mesmo núcleo do daemon, sobre o SQLite em memória do fake
}

// pushFake guarda as assinaturas só na memória: o fake não envia push de verdade.
type pushFake struct {
	mu   sync.Mutex
	subs map[string]string // endpoint -> dispositivo
}

func (p *pushFake) PublicKey() string {
	return "BEl62iUYgUivxIkv69yViEuiBIa-Ib9-SkvMeAtA3LFgDzkrxZJjSgSnfckjBJuBkr3qBUYIHBQFLXYp5Nksh8U"
}

func (p *pushFake) Subscribe(_ context.Context, deviceID, endpoint, _, _ string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.subs[endpoint] = deviceID
	return nil
}

func (p *pushFake) Unsubscribe(_ context.Context, _, endpoint string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.subs, endpoint)
	return nil
}

// New cria o fake com os dados de exemplo.
func New(opts Options) *Server {
	if opts.AllowedOrigins == nil {
		opts.AllowedOrigins = api.DefaultAllowedOrigins
	}
	if opts.Version == "" {
		opts.Version = api.Version
	}
	s := &Server{opts: opts, st: seed(), idem: map[string]idemEntry{}, hub: newHub()}
	st, err := store.Open(":memory:")
	if err == nil {
		err = st.Migrate(context.Background())
	}
	if err != nil {
		panic("fake: banco em memória: " + err.Error()) // não depende de disco: se falhar, é bug
	}
	s.remoto = &remoto.Remote{
		Svc:    remoto.NewService(st.DB()),
		Master: opts.Token,
		Bind:   "127.0.0.1",
		Pair:   remoto.NewLimiter(5, time.Minute, nil),
		Push:   &pushFake{subs: map[string]string{}},

		AddrForLink: opts.AddrForLink,
	}
	dadosFunc := filepath.Join(os.TempDir(), "podium-fake-funcionarios") // só as entregas; o Service cria a pasta ao gravar
	s.func_ = funcionario.New(funcionario.Options{DB: st.DB(), DataDir: dadosFunc, Emitir: funcionario.Publicar(s.hub.emit)})
	if s.ajuste, err = ajuste.New(ajuste.Options{DB: st.DB(), Publish: s.hub.emit, VersaoPodium: opts.Version, Env: func(string) string { return "" }}); err != nil {
		panic("fake: ajustes: " + err.Error())
	}
	if opts.ChatSeed {
		s.semearChat()
	}
	if fi, err := os.Stat(filepath.Join(opts.WebDir, "index.html")); opts.WebDir != "" && err == nil && !fi.IsDir() {
		s.remoto.Web = remoto.WebHandler(opts.WebDir)
	}
	return s
}

// Handler devolve as rotas com CORS (lista fechada) e token obrigatório.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		api.WriteJSON(w, http.StatusOK, api.Health{Status: "ok", Version: s.opts.Version})
	})
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, _ *http.Request) { // plano 28
		api.WriteJSON(w, http.StatusOK, api.Saude{Status: "ok", HooksOK: true, VersaoRodando: "fake", VersaoInstalada: "fake", Backup: api.BackupSaude{Ok: true}})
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
	mux.HandleFunc("POST /v1/sessions/{id}/move", s.move)           // plano 52
	mux.HandleFunc("POST /v1/sessions/{id}/worktree/remove", s.removeWorktree)
	mux.HandleFunc("GET /v1/approved-folders", s.pastasAprovadasList)       // plano 99
	mux.HandleFunc("DELETE /v1/approved-folders", s.pastasAprovadasRevogar) // plano 99
	mux.HandleFunc("GET /v1/sessions/{id}/tree", s.tree)
	mux.HandleFunc("POST /v1/sessions/{id}/orchestrator", s.setOrchestrator)
	mux.HandleFunc("POST /v1/sessions/{id}/parent", s.trocarMae) // plano 91.4
	mux.HandleFunc("GET /v1/sessions/{id}/output", s.output)
	mux.HandleFunc("GET /v1/sessions/{id}/sibling", s.sibling)
	mux.HandleFunc("GET /v1/sessions/{id}/stream", s.stream)
	mux.HandleFunc("GET /v1/sessions/{id}/chat", s.chatWS)                         // plano 67a
	mux.HandleFunc("POST /v1/sessions/{id}/messages", s.chatMessages)              // plano 67a
	mux.HandleFunc("DELETE /v1/sessions/{id}/messages/{mid}", s.chatCancelarFila)  // plano 92
	mux.HandleFunc("POST /v1/sessions/{id}/interrupt", s.chatInterrupt)            // plano 67a
	mux.HandleFunc("POST /v1/sessions/{id}/mode", s.chatMode)                      // plano 67a
	mux.HandleFunc("POST /v1/sessions/{id}/permission-mode", s.chatPermissionMode) // plano 16
	mux.HandleFunc("PATCH /v1/sessions/{id}", s.patchSession)                      // plano 88
	mux.HandleFunc("GET /v1/sessions/{id}/conversation", s.chatConversation)       // plano 67a
	mux.HandleFunc("GET /v1/sessions/{id}/artifacts/{aid}", s.artifactGet)         // plano 67d
	mux.HandleFunc("GET /v1/sessions/{id}/anteriores", s.anteriores)               // plano 199

	// plano 25: conectores (MCP) por sessão e skills
	mux.HandleFunc("GET /v1/sessions/{id}/connectors", s.listConectores)
	mux.HandleFunc("POST /v1/sessions/{id}/connectors", s.postConector)
	mux.HandleFunc("DELETE /v1/sessions/{id}/connectors/{connId}", s.deleteConector)
	mux.HandleFunc("PUT /v1/sessions/{id}/connectors/{connId}", s.putConector)
	mux.HandleFunc("POST /v1/sessions/{id}/connectors/{connId}/autenticar", s.autenticarConector)
	mux.HandleFunc("GET /v1/sessions/{id}/connectors/{connId}/icon", s.iconeConector) // plano 43
	mux.HandleFunc("GET /v1/skills", s.listSkills)

	mux.HandleFunc("GET /v1/events", s.events)
	mux.HandleFunc("GET /v1/accounts", s.accounts)
	s.registerContas(mux)
	mux.HandleFunc("GET /v1/setup", s.getSetup) // plano 56
	mux.HandleFunc("GET /v1/queue", s.listQueue)
	mux.HandleFunc("POST /v1/queue/{id}/decide", s.decide)
	mux.HandleFunc("POST /v1/queue/requests", s.pedirAoDono)
	mux.HandleFunc("GET /v1/queue/{id}", s.getQueueItem)
	mux.HandleFunc("GET /v1/cost/summary", s.costSummary)
	mux.HandleFunc("GET /v1/cost/sessions/{id}", s.sessionCost)
	mux.HandleFunc("GET /v1/history", s.history)
	mux.HandleFunc("GET /v1/awake/display", s.getTela)
	mux.HandleFunc("PUT /v1/awake/display", s.putTela)
	mux.HandleFunc("GET /v1/awake/repouso", func(w http.ResponseWriter, _ *http.Request) {
		api.WriteJSON(w, http.StatusOK, api.AwakeRepouso{Ligado: true, Rodando: false, Ativas: 0})
	})
	mux.HandleFunc("GET /v1/pedidos-salvos", s.getPedidos)
	mux.HandleFunc("PUT /v1/pedidos-salvos", s.putPedidos)
	mux.HandleFunc("GET /v1/status", s.getStatusDaemon)        // plano 93
	mux.HandleFunc("POST /v1/daemon/restart", s.postReiniciar) // plano 93
	mux.HandleFunc("GET /v1/automations", s.getAutomacoes)
	mux.HandleFunc("PUT /v1/automations", s.putAutomacoes)
	mux.HandleFunc("GET /v1/auto-orchestration", s.getOrquestracaoAuto)
	mux.HandleFunc("PUT /v1/auto-orchestration", s.putOrquestracaoAuto)
	mux.HandleFunc("POST /v1/sessions/{id}/orchestrate", s.tornarOrquestradora)
	mux.HandleFunc("GET /v1/auto-resume", s.getRetomada)
	mux.HandleFunc("PUT /v1/auto-resume", s.putRetomada)
	s.mountHistorico(mux)
	s.registerConsumo(mux)                                        // plano 59A
	s.registerEsforcos(mux)                                       // plano 59B
	mux.HandleFunc("GET /v1/fs/complete", fscomplete.Handler("")) // o fake lê o disco de verdade: o autocompletar não tem como ser de mentira
	if s.opts.AnexosDir == "" {
		mux.HandleFunc("POST /v1/sessions/{id}/anexos", func(w http.ResponseWriter, _ *http.Request) {
			api.WriteError(w, http.StatusNotImplemented, api.CodeNotImplemented, "anexos desligados neste fake")
		})
	} else {
		mux.HandleFunc("POST /v1/sessions/{id}/anexos", anexo.Handler(&anexo.Store{Dir: s.opts.AnexosDir}, s.anexoVivo, s.anexoFalha))
	}
	s.remoto.Mount(mux)
	funcionario.RegisterRoutes(mux, s.func_)  // plano 65
	ajuste.RegisterRoutes(mux, s.ajuste, nil) // plano 210: /v1/config*
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "rota inexistente: "+r.URL.Path)
	})
	return api.CORS(s.opts.AllowedOrigins, s.remoto.Edge(mux, api.RequireToken(s.opts.Token, mux)))
}

// Run inicia o gerador periódico de eventos até stop fechar.
func (s *Server) Run(stop <-chan struct{}) {
	if s.opts.TickEvery <= 0 {
		return
	}
	t := time.NewTicker(s.opts.TickEvery)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.tick()
		}
	}
}

func (s *Server) tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.st.sessions {
		if x.Status == api.StatusAtiva {
			x.CostUSD += 0.01
			x.ContextTokens += 500
			x.UpdatedAt = api.NowUTC()
			s.hub.emit(api.EventCostUpdated, api.CostUpdatedData{SessionID: x.ID, CostUSD: x.CostUSD, TodayUSD: s.st.todayUSD(), ContextTokens: x.ContextTokens})
			s.st.decorate()
			for a := x; a != nil; a = s.st.session(deref(a.ParentID)) { // como o daemon: a sessão e as mães são republicadas
				s.hub.emit(api.EventSessionUpdated, a)
			}
			return
		}
	}
}

// --- leitura ---

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido: "+err.Error())
		return false
	}
	return true
}

func notFound(w http.ResponseWriter, what string) {
	api.WriteError(w, http.StatusNotFound, api.CodeNotFound, what+" não encontrada")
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

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status := csvSet(q, "status") // padrão: tudo menos encerrada; "all" inclui
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []api.Session{}
	s.st.decorate()
	for _, x := range s.st.sessions {
		switch {
		case status == nil && x.Status == api.StatusEncerrada:
			continue
		case status != nil && !status["all"] && !status[x.Status]:
			continue
		}
		if v := q.Get("area"); v != "" && x.Area != v {
			continue
		}
		if v := q.Get("account"); v != "" && x.Account != v {
			continue
		}
		if v := q.Get("parent_id"); v != "" && (x.ParentID == nil || *x.ParentID != v) {
			continue
		}
		if q.Get("orchestrator") == "true" && !x.Orchestrator {
			continue
		}
		out = append(out, *x)
	}
	api.WriteJSON(w, http.StatusOK, api.SessionList{Items: out})
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.decorate()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	api.WriteJSON(w, http.StatusOK, x)
}

// anexoVivo/anexoFalha ligam a rota de anexos (plano 27) ao estado do fake.
func (s *Server) anexoVivo(_ context.Context, id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(id)
	if x == nil {
		return "", errAnexoNaoAchada
	}
	if x.Status == api.StatusEncerrada {
		return "", errAnexoEncerrada
	}
	return x.Folder, nil
}

var (
	errAnexoNaoAchada = errors.New("sessão não encontrada")
	errAnexoEncerrada = errors.New("sessão encerrada")
)

func (s *Server) anexoFalha(w http.ResponseWriter, err error) {
	if errors.Is(err, errAnexoEncerrada) {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: reabra pelo Histórico antes de anexar")
		return
	}
	notFound(w, "sessão")
}

func (s *Server) tree(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.decorate()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	api.WriteJSON(w, http.StatusOK, s.st.tree(x))
}

func (s *Server) accounts(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []api.Account{}
	for _, a := range s.st.accounts {
		c := *a
		c.LiveSessions = s.liveSessions(a.ID)
		out = append(out, c)
	}
	api.WriteJSON(w, http.StatusOK, api.AccountList{Items: out})
}

func (s *Server) listQueue(w http.ResponseWriter, r *http.Request) {
	status := csvSet(r.URL.Query(), "status") // padrão: só pendentes
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []api.QueueItem{}
	for _, q := range s.st.queue {
		if status == nil && q.Status != api.QueuePendente {
			continue
		}
		if status != nil && !status["all"] && !status[q.Status] {
			continue
		}
		out = append(out, *q)
	}
	api.WriteJSON(w, http.StatusOK, api.QueueList{Items: out})
}

func (s *Server) costSummary(w http.ResponseWriter, r *http.Request) {
	n := 30
	if v := r.URL.Query().Get("days"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil || n < 1 || n > 90 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "days deve ser de 1 a 90")
			return
		}
	}
	account := r.URL.Query().Get("account")
	if len(account) > 100 {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "account inválida")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	api.WriteJSON(w, http.StatusOK, s.st.costSummary(n, account))
}

func (s *Server) sessionCost(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	api.WriteJSON(w, http.StatusOK, s.st.sessionCost(x))
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 20
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "limit deve ser de 1 a 100")
			return
		}
		limit = n
	}
	offset := 0
	if c := q.Get("cursor"); c != "" {
		n, err := strconv.Atoi(c)
		if err != nil || n < 0 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "cursor inválido")
			return
		}
		offset = n
	}
	term := strings.ToLower(q.Get("q"))
	s.mu.Lock()
	defer s.mu.Unlock()
	var match []api.HistoryItem
	for _, h := range s.st.historyAll() {
		hay := strings.ToLower(h.Title + " " + deref(h.Summary) + " " + h.Account + " " + h.Model)
		if term == "" || strings.Contains(hay, term) {
			match = append(match, h)
		}
	}
	items := []api.HistoryItem{}
	var next *string
	if offset < len(match) {
		end := offset + limit
		if end < len(match) {
			next = ptr(strconv.Itoa(end))
		} else {
			end = len(match)
		}
		items = match[offset:end]
	}
	api.WriteJSON(w, http.StatusOK, api.HistoryList{Items: items, NextCursor: next})
}

// --- escrita ---

func oneOf(v string, ok ...string) bool {
	for _, o := range ok {
		if v == o {
			return true
		}
	}
	return false
}

// checkAccount valida a conta e devolve false (já respondendo) se inexistente ou esgotada (429).
func (s *Server) checkAccount(w http.ResponseWriter, id string) bool {
	a := s.st.account(id)
	if a == nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "conta inexistente: "+id)
		return false
	}
	if a.Window5h.UsedPct >= 100 {
		w.Header().Set("Retry-After", "3600")
		api.WriteError(w, http.StatusTooManyRequests, api.CodeRateLimited, "a conta "+id+" esgotou a cota de 5 horas")
		return false
	}
	return true
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var req api.CreateSessionRequest
	if !decodeBody(w, r, &req) {
		return
	}
	bad := func(m string) { api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, m) }
	switch {
	case !oneOf(req.Area, api.AreaPessoal, api.AreaTrabalho):
		bad("area deve ser pessoal ou trabalho")
		return
	case !oneOf(req.Agent, api.AgentClaude, api.AgentCodex):
		bad("agent deve ser claude ou codex")
		return
	case !oneOf(req.Effort, api.EffortLow, api.EffortMedium, api.EffortHigh, api.EffortXHigh, api.EffortMax):
		bad("effort deve ser low, medium, high, xhigh ou max")
		return
	case strings.TrimSpace(req.Model) == "" || strings.TrimSpace(req.Folder) == "" || req.Account == "":
		bad("model, folder e account são obrigatórios")
		return
	case len(req.Title) > 200:
		bad("title passa de 200 caracteres")
		return
	case req.BudgetUSD != nil && (!(*req.BudgetUSD > 0) || *req.BudgetUSD > fakeOrcMax):
		bad("budget_usd deve ser maior que 0 e no máximo 100000")
		return
	case req.Mode != "" && !oneOf(req.Mode, api.ModeTerminal, api.ModeChat):
		bad("mode deve ser terminal ou chat")
		return
	case req.Mode == api.ModeChat && req.Agent != api.AgentClaude:
		bad("mode chat só existe no Claude: o Codex segue no terminal")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := r.Header.Get("Idempotency-Key")
	var hash [32]byte
	if key != "" {
		if len(key) > 200 {
			bad("Idempotency-Key passa de 200 caracteres")
			return
		}
		b, _ := json.Marshal(req)
		hash = sha256.Sum256(b)
		if e, ok := s.idem[key]; ok {
			if e.hash != hash {
				api.WriteError(w, http.StatusConflict, api.CodeIdemConflict, "a Idempotency-Key já foi usada com outro corpo")
				return
			}
			w.Header().Set("Idempotent-Replay", "true")
			api.WriteJSON(w, http.StatusOK, s.st.session(e.id))
			return
		}
	}
	if !s.checkAccount(w, req.Account) {
		return
	}
	if req.ParentID != nil && s.st.session(*req.ParentID) == nil {
		bad("parent_id inexistente")
		return
	}
	// plano 99: o fake só tem o token do dono; o cabeçalho X-Fake-Scope=<id da orquestradora> simula o token de escopo dela
	// (as regras de pasta externa e de worktree automático que o daemon aplica ali). Sem ele, nada muda.
	if mae := r.Header.Get("X-Fake-Scope"); mae != "" {
		if !s.escopoCriar(w, mae, &req) {
			return
		}
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "Nova sessão"
	}
	folder := req.Folder
	var gs *api.GitState
	if req.Worktree {
		// o fake não tem repositório de verdade: pasta terminando em "sem-repo" simula "fora de um repositório git"
		if strings.HasSuffix(strings.TrimRight(req.Folder, "/"), "sem-repo") {
			bad("a pasta não está dentro de um repositório git: desmarque “Usar worktree” ou escolha um repositório")
			return
		}
		slug := git.Slug(title)
		folder = strings.TrimRight(req.Folder, "/") + "/.claude/worktrees/" + slug
		gs = &api.GitState{Branch: "podium/" + slug, Worktree: &api.GitWorktree{Path: folder, Branch: "podium/" + slug, Blockers: []string{}}}
	}
	now := api.NowUTC()
	x := &api.Session{ID: api.NewUUIDv7(), Title: title, Subtitle: "Recém-aberta", Area: req.Area, Agent: req.Agent, Model: req.Model,
		Effort: req.Effort, Account: req.Account, Folder: folder, Status: api.StatusAtiva, Orchestrator: req.Orchestrator,
		ParentID: req.ParentID, CreatedAt: now, UpdatedAt: now, Git: gs,
		Lean: req.Lean, Skills: req.Skills == nil || *req.Skills, Chrome: req.Chrome, Mode: api.ModeTerminal}
	if req.Mode == api.ModeChat {
		x.Mode, x.Status = api.ModeChat, api.StatusParada // chat espera a primeira mensagem
	}
	refreshWorktree(x)
	s.st.sessions = append([]*api.Session{x}, s.st.sessions...)
	if a := s.st.account(req.Account); a != nil {
		a.Login = api.LoginOK // o fake trata a sessão aberta na conta como o login feito
	}
	s.st.costs[x.ID] = costInfo{}
	s.st.decorate()
	if req.BudgetUSD != nil {
		if s.orc == nil {
			s.orc = map[string]fakeOrcamento{}
		}
		s.orc[x.ID] = fakeOrcamento{budget: *req.BudgetUSD, base: *req.BudgetUSD}
	}
	if key != "" {
		s.idem[key] = idemEntry{id: x.ID, hash: hash}
	}
	s.hub.emit(api.EventSessionCreated, x)
	if x.Mode == api.ModeChat {
		c := s.novoChat(x.ID)
		if p := strings.TrimSpace(req.Prompt); p != "" {
			s.enviarChat(c, api.ChatMessageRequest{ClientID: "prompt-inicial", Text: p})
		}
	}
	api.WriteJSON(w, http.StatusCreated, x)
}

func (s *Server) setStatus(x *api.Session, status string) {
	prev := x.Status
	x.Status = status
	x.UpdatedAt = api.NowUTC()
	if status == api.StatusParada && x.PendingChange != nil { // plano 103: a troca agendada vale ao fim do turno
		if x.PendingChange.Effort != nil {
			x.Effort = *x.PendingChange.Effort
		}
		x.PendingChange = nil
	}
	refreshWorktree(x)
	if prev != status {
		s.hub.emit(api.EventSessionStatus, api.SessionStatusData{SessionID: x.ID, Status: status, Previous: prev})
	}
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	for _, c := range s.st.children(x.ID) {
		if c.Status == api.StatusEncerrada {
			continue
		}
		if r.URL.Query().Get("cascade") != "true" { // cascata só por pedido explícito
			api.WriteError(w, http.StatusConflict, api.CodeActiveChildren, "a orquestradora ainda tem executoras ativas: encerre-as antes")
			return
		}
		now := api.NowUTC()
		c.EndedAt = &now
		s.setStatus(c, api.StatusEncerrada)
	}
	if x.Status != api.StatusEncerrada { // repetir o DELETE é inofensivo
		now := api.NowUTC()
		x.EndedAt = &now
		s.setStatus(x, api.StatusEncerrada)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) input(w http.ResponseWriter, r *http.Request) {
	var req api.InputRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Text) == "" || len(req.Text) > 100_000 {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "text deve ter de 1 a 100000 caracteres")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status == api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return
	}
	if c := s.chatDe(x.ID); c != nil { // chat: /input vira mensagem
		s.chatInput(c, req.Text)
		api.WriteJSON(w, http.StatusAccepted, api.Accepted{Accepted: true})
		return
	}
	if x.Status == api.StatusParada {
		s.setStatus(x, api.StatusAtiva)
	}
	api.WriteJSON(w, http.StatusAccepted, api.Accepted{Accepted: true})
}

func (s *Server) resume(w http.ResponseWriter, r *http.Request) {
	var req api.ResumeRequest
	if r.ContentLength != 0 && !decodeBody(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status != api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionNotEnded, "só sessão encerrada pode ser retomada")
		return
	}
	if req.Account != "" {
		if !s.checkAccount(w, req.Account) {
			return
		}
		x.Account = req.Account
	}
	x.EndedAt = nil
	s.setStatus(x, api.StatusParada)
	s.hub.emit(api.EventSessionUpdated, x)
	api.WriteJSON(w, http.StatusOK, x)
}

// move (plano 52): o fake simula interromper, trocar e retomar em ~300 ms. Mesmas recusas do daemon real; o fake nunca
// falha no meio (a falha real é coberta nos testes do daemon).
func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	var req api.MoveRequest
	if !decodeBody(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status == api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return
	}
	if cur, ok := s.movendo[x.ID]; ok {
		if cur != req.Account {
			api.WriteError(w, http.StatusConflict, api.CodeSessionBusy, "a sessão já está sendo movida para a conta "+cur+": espere terminar")
			return
		}
		x.MovingTo = cur
		api.WriteJSON(w, http.StatusAccepted, x)
		return
	}
	switch {
	case req.Account == "":
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "account é obrigatória: escolha a conta de destino")
		return
	case req.Account == x.Account:
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "a sessão já está nessa conta: escolha outra")
		return
	case !s.checkAccount(w, req.Account):
		return
	case x.Status == api.StatusPrecisaVoce:
		api.WriteError(w, http.StatusConflict, api.CodeSessionBusy, "a sessão espera uma resposta do dono: responda antes de mover de conta")
		return
	case x.Status == api.StatusAtiva && !req.Interrupt:
		api.WriteError(w, http.StatusConflict, api.CodeSessionBusy, "a sessão está trabalhando: confirme a interrupção (interrupt: true) ou espere ela parar")
		return
	}
	if s.movendo == nil {
		s.movendo = map[string]string{}
	}
	s.movendo[x.ID] = req.Account
	x.MovingTo = req.Account
	s.hub.emit(api.EventSessionUpdated, x)
	id, to := x.ID, req.Account
	out := *x
	go func() {
		time.Sleep(300 * time.Millisecond)
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.movendo, id)
		y := s.st.session(id)
		if y == nil {
			return
		}
		y.MovingTo = ""
		y.Account = to
		s.setStatus(y, api.StatusParada)
		s.hub.emit(api.EventSessionUpdated, y)
	}()
	api.WriteJSON(w, http.StatusAccepted, out)
}

// trocarMae (plano 91.4): move a executora viva para outra orquestradora viva, com as regras do daemon (400/404/409; limite 8).
func (s *Server) trocarMae(w http.ResponseWriter, r *http.Request) {
	var req api.ReparentRequest
	if !decodeBody(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status == api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return
	}
	bad := func(msg string) { api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, msg) }
	d := s.st.session(req.ParentID)
	switch {
	case x.Orchestrator || x.ParentID == nil:
		bad("só uma executora (sessão com orquestradora mãe) troca de mãe")
	case d == nil || d.Status == api.StatusEncerrada:
		bad("a nova orquestradora não existe ou está encerrada")
	case !d.Orchestrator:
		bad("o destino não é orquestradora: marque-o antes (tornar_orquestradora)")
	case *x.ParentID == d.ID:
		api.WriteJSON(w, http.StatusOK, x)
	default:
		vivas := 0
		for _, c := range s.st.children(d.ID) {
			if c.Status != api.StatusEncerrada {
				vivas++
			}
		}
		if vivas+1 > 8 {
			api.WriteError(w, http.StatusConflict, api.CodeConflict, "a nova orquestradora teria mais de 8 executoras vivas")
			return
		}
		x.ParentID, x.UpdatedAt = ptr(d.ID), api.NowUTC()
		s.hub.emit(api.EventSessionUpdated, x)
		api.WriteJSON(w, http.StatusOK, x)
	}
}

// fork (plano 41): sessão nova com os campos da origem; a origem não muda. Codex: 400, como no daemon real.
func (s *Server) fork(w http.ResponseWriter, r *http.Request) {
	var req api.ForkRequest
	if r.ContentLength != 0 && !decodeBody(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.st.session(r.PathValue("id"))
	if o == nil {
		notFound(w, "sessão")
		return
	}
	if o.Agent != api.AgentClaude {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "fork só existe para sessões do Claude: o Codex não tem como duplicar a conversa")
		return
	}
	acc := o.Account
	if req.Account != "" {
		if !s.checkAccount(w, req.Account) {
			return
		}
		acc = req.Account
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = o.Title + " (fork)"
	}
	folder := o.Folder
	var gs *api.GitState
	if req.Worktree {
		slug := git.Slug(title)
		folder = strings.TrimRight(o.Folder, "/") + "/.claude/worktrees/" + slug
		gs = &api.GitState{Branch: "podium/" + slug, Worktree: &api.GitWorktree{Path: folder, Branch: "podium/" + slug, Blockers: []string{}}}
	}
	now := api.NowUTC()
	from := o.ID
	x := &api.Session{ID: api.NewUUIDv7(), Title: title, Subtitle: "Recém-aberta", Area: o.Area, Agent: o.Agent, Model: o.Model,
		Effort: o.Effort, Account: acc, Folder: folder, Status: api.StatusAtiva, ParentID: o.ParentID, CreatedAt: now, UpdatedAt: now, Git: gs,
		Lean: o.Lean, Skills: o.Skills, Chrome: o.Chrome, ForkedFrom: &from}
	refreshWorktree(x)
	s.st.sessions = append([]*api.Session{x}, s.st.sessions...)
	s.st.costs[x.ID] = costInfo{}
	s.st.decorate()
	s.hub.emit(api.EventSessionCreated, x)
	api.WriteJSON(w, http.StatusCreated, x)
}

// perguntaLateral (plano 153): resposta de mentira, sem custo; Codex 400 como no daemon real.
func (s *Server) perguntaLateral(w http.ResponseWriter, r *http.Request) {
	var req api.PerguntaLateralRequest
	if !decodeBody(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.st.session(r.PathValue("id"))
	if o == nil {
		notFound(w, "sessão")
		return
	}
	if o.Agent != api.AgentClaude {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "pergunta lateral só existe para sessões do Claude: o Codex não tem como duplicar a conversa")
		return
	}
	out := api.PerguntaLateralResponse{Model: "haiku", EstimativaUSD: 0.02, TetoUSD: 0.5}
	if !req.Estimar {
		out.Resposta = "(resposta de teste)"
		out.CustoUSD = 0.01
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) rename(w http.ResponseWriter, r *http.Request) {
	var req api.RenameRequest
	if !decodeBody(w, r, &req) {
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || len(title) > 200 {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "title deve ter de 1 a 200 caracteres")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	x.Title, x.UpdatedAt = title, api.NowUTC()
	s.hub.emit(api.EventSessionUpdated, x)
	api.WriteJSON(w, http.StatusOK, x)
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	var req api.DecideRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if !oneOf(req.Decision, api.DecisaoAprovar, api.DecisaoNegar) {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "decision deve ser aprovar ou negar")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.st.item(r.PathValue("id"))
	if q == nil {
		notFound(w, "item da fila")
		return
	}
	chat := false
	if sx := s.st.session(q.SessionID); sx != nil && sx.Mode == api.ModeChat {
		chat = true
	}
	if q.Kind == api.QueuePergunta && !chat { // como no daemon real: pergunta se responde no terminal (no chat, pelo cartão)
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "pergunta não se decide pelo Podium: responda no terminal da sessão")
		return
	}
	want := api.QueueAprovado
	if req.Decision == api.DecisaoNegar {
		want = api.QueueNegado
	}
	if q.Status != api.QueuePendente { // mesma decisão repetida é idempotente; outra é conflito
		if q.Status == want {
			api.WriteJSON(w, http.StatusOK, q)
			return
		}
		api.WriteError(w, http.StatusConflict, api.CodeAlreadyDecided, "o item já foi decidido: "+q.Status)
		return
	}
	if chat && q.Kind == api.QueuePergunta && want == api.QueueAprovado && len(req.Answers) == 0 {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "responder a pergunta exige answers (pergunta -> resposta)")
		return
	}
	now := api.NowUTC()
	q.Status, q.Reason, q.DecidedAt = want, "dono", &now
	if chat {
		s.chatDecidido(q, req) // o turno do chat retoma e cuida do status
	} else if x := s.st.session(q.SessionID); x != nil && x.Status != api.StatusEncerrada {
		pending := false
		for _, o := range s.st.queue {
			if o.SessionID == x.ID && o.Status == api.QueuePendente {
				pending = true
			}
		}
		if !pending {
			if want == api.QueueAprovado {
				s.setStatus(x, api.StatusAtiva)
			} else {
				s.setStatus(x, api.StatusParada)
			}
		}
	}
	if q.Kind == api.QueuePastaExterna && want == api.QueueAprovado {
		s.pastasAprovadas = append(s.pastasAprovadas, api.ApprovedFolder{Root: q.Command, ApprovedAt: api.NowUTC(), ApprovedBy: "dono", SessionID: q.SessionID})
	}
	if q.Kind == api.QueueVirarOrquestradora && want == api.QueueAprovado {
		if x := s.st.session(q.SessionID); x != nil && !x.Orchestrator {
			x.Orchestrator, x.OrchestratorReason, x.UpdatedAt = true, q.Command, api.NowUTC()
			s.hub.emit(api.EventSessionUpdated, x)
		}
	}
	s.hub.emit(api.EventQueueDecided, q)
	api.WriteJSON(w, http.StatusOK, q)
}

// pedirAoDono simula POST /v1/queue/requests (o fake só tem o token do dono: session_id é obrigatório).
func (s *Server) pedirAoDono(w http.ResponseWriter, r *http.Request) {
	var req api.QueuePedidoRequest
	if !decodeBody(w, r, &req) {
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" || len(text) > 2000 || req.SessionID == "" {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "session_id e text são obrigatórios; text vai até 2000 bytes")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(req.SessionID)
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status == api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada")
		return
	}
	n := 0
	for _, o := range s.st.queue {
		if o.SessionID == x.ID && o.Kind == api.QueuePedidoOrquestradora && o.Status == api.QueuePendente {
			if o.Command == text {
				api.WriteJSON(w, http.StatusOK, o)
				return
			}
			n++
		}
	}
	if n >= 5 {
		api.WriteError(w, http.StatusTooManyRequests, api.CodeRateLimited, "pedidos pendentes demais para esta sessão")
		return
	}
	q := &api.QueueItem{ID: api.NewUUIDv7(), SessionID: x.ID, Kind: api.QueuePedidoOrquestradora, Command: text, Risk: api.RiscoBaixo,
		Preview: "A orquestradora pede uma decisão sua. Aprovar não executa comando: só responde a ela, que decide o que fazer.",
		Status:  api.QueuePendente, CreatedAt: api.NowUTC(), ExpiresAt: fut(30 * time.Minute)}
	s.st.queue = append(s.st.queue, q)
	s.hub.emit(api.EventQueueAdded, q)
	api.WriteJSON(w, http.StatusCreated, q)
}

func (s *Server) getQueueItem(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.st.item(r.PathValue("id"))
	if q == nil {
		notFound(w, "item da fila")
		return
	}
	api.WriteJSON(w, http.StatusOK, q)
}

func (s *Server) setOrchestrator(w http.ResponseWriter, r *http.Request) {
	var req api.OrchestratorRequest
	if !decodeBody(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status == api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return
	}
	if !req.Orchestrator {
		for _, c := range s.st.children(x.ID) {
			if c.Status != api.StatusEncerrada {
				api.WriteError(w, http.StatusConflict, api.CodeActiveChildren, "a orquestradora ainda tem executoras ativas: encerre-as antes")
				return
			}
		}
	}
	if req.Orchestrator && x.Status == api.StatusAtiva {
		api.WriteError(w, http.StatusConflict, api.CodeSessionBusy, "a sessão está no meio de um turno: espere ficar parada")
		return
	}
	if x.Orchestrator != req.Orchestrator {
		x.Orchestrator = req.Orchestrator
		x.UpdatedAt = api.NowUTC()
		s.hub.emit(api.EventSessionUpdated, x)
	}
	api.WriteJSON(w, http.StatusOK, x)
}

func (s *Server) output(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status == api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return
	}
	api.WriteJSON(w, http.StatusOK, api.SessionOutput{SessionID: x.ID, Status: x.Status, Text: "(saída de exemplo do fake)\n" + x.Title + "\n", Source: "tela"})
}

// sibling simula GET /v1/sessions/{id}/sibling (plano 07, K): visão só-leitura de exemplo.
func (s *Server) sibling(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status == api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return
	}
	api.WriteJSON(w, http.StatusOK, api.SiblingView{SessionID: x.ID, Title: x.Title, Status: x.Status, Etapa: "etapa de exemplo", Text: "(saída de exemplo do fake)\n"})
}

// removeWorktree simula POST /v1/sessions/{id}/worktree/remove com as mesmas regras do daemon real:
// confirm obrigatório, sessão encerrada, worktree limpo e mergeado; repetir devolve already=true.
func (s *Server) removeWorktree(w http.ResponseWriter, r *http.Request) {
	var req api.WorktreeRemoveRequest
	if !decodeBody(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if !req.Confirm {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "confirm precisa ser true: a remoção apaga a pasta do worktree")
		return
	}
	if prev, ok := s.st.removed[x.ID]; ok {
		prev.Removed, prev.Already = false, true
		api.WriteJSON(w, http.StatusOK, prev)
		return
	}
	if x.Git == nil || x.Git.Worktree == nil {
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "a sessão não tem worktree")
		return
	}
	wt := x.Git.Worktree
	if !wt.Removable {
		api.WriteError(w, http.StatusConflict, api.CodeWorktreeBlocked, "o worktree não pode ser removido agora: "+strings.Join(wt.Blockers, "; "))
		return
	}
	out := api.WorktreeRemoved{Removed: true, Path: wt.Path, Branch: wt.Branch, BranchDeleted: true}
	s.st.removed[x.ID] = out
	x.Git = nil
	x.UpdatedAt = api.NowUTC()
	api.WriteJSON(w, http.StatusOK, out)
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// getTela e putTela: chave "Tela acesa" (plano 32). No fake não há caffeinate: rodando acompanha ligado.
func (s *Server) getTela(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	api.WriteJSON(w, http.StatusOK, api.AwakeDisplay{Ligado: s.tela, Rodando: s.tela})
}

func (s *Server) putTela(w http.ResponseWriter, r *http.Request) {
	var req api.AwakeDisplayRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Ligado == nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"ligado": true|false}`)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tela = *req.Ligado
	api.WriteJSON(w, http.StatusOK, api.AwakeDisplay{Ligado: s.tela, Rodando: s.tela})
}

// getRetomada e putRetomada: chave "Retomada automática" (plano 42). No fake só guarda o valor (padrão ligada).
func (s *Server) getRetomada(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	api.WriteJSON(w, http.StatusOK, api.AutoResume{Ligado: !s.retomadaOff})
}

func (s *Server) putRetomada(w http.ResponseWriter, r *http.Request) {
	var req api.AutoResumeRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Ligado == nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"ligado": true|false}`)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retomadaOff = !*req.Ligado
	api.WriteJSON(w, http.StatusOK, api.AutoResume{Ligado: *req.Ligado})
}

// getStatusDaemon e postReiniciar (plano 93): no fake nunca há versão nova instalada, então não há o que reiniciar.
func (s *Server) getStatusDaemon(w http.ResponseWriter, _ *http.Request) {
	api.WriteJSON(w, http.StatusOK, api.DaemonStatus{Version: s.opts.Version, IdleMinutes: 10})
}

func (s *Server) postReiniciar(w http.ResponseWriter, _ *http.Request) {
	api.WriteError(w, http.StatusConflict, api.CodeConflict, "não há versão nova instalada para reiniciar")
}

// getAutomacoes e putAutomacoes: preferência das ações automáticas do daemon (plano 91.1). No fake só guarda os valores (padrão perguntar).
func (s *Server) getAutomacoes(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	api.WriteJSON(w, http.StatusOK, s.automacoesLocked())
}

func (s *Server) automacoesLocked() api.Automations {
	out := map[string]string{}
	for _, t := range []string{api.AutoEncerrarConcluida, api.AutoRotacionar, api.AutoAbrirPlanos, api.AutoIntegradora, api.AutoTrocarOrquestradora, api.AutoContinuarSessao, api.AutoTrocarConta, api.AutoRevisarPR, api.AutoReiniciarOcioso, api.AutoMergearLote, api.AutoViaRapida} {
		out[t] = api.AutoPerguntar
		if t == api.AutoViaRapida {
			out[t] = api.AutoSempre // plano 78: ligada por padrão
		}
		if v, ok := s.automacoes[t]; ok {
			out[t] = v
		}
	}
	return api.Automations{Preferencias: out}
}

func (s *Server) putAutomacoes(w http.ResponseWriter, r *http.Request) {
	var req api.AutomationsRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || len(req.Preferencias) == 0 {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"preferencias": {"<tipo>": "perguntar"|"sempre"|"nunca"}}`)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	atual := s.automacoesLocked().Preferencias
	for t, v := range req.Preferencias {
		if _, ok := atual[t]; !ok || (v != api.AutoPerguntar && v != api.AutoSempre && v != api.AutoNunca && !(v == api.AutoDreno && t == api.AutoReiniciarOcioso)) {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "tipo ou valor de automação inválido: "+t+"="+v)
			return
		}
	}
	if s.automacoes == nil {
		s.automacoes = map[string]string{}
	}
	for t, v := range req.Preferencias {
		s.automacoes[t] = v
	}
	api.WriteJSON(w, http.StatusOK, s.automacoesLocked())
}

// getOrquestracaoAuto e putOrquestracaoAuto: ajuste "Orquestração automática" (plano 58). No fake só guarda o valor (padrão ligada).
func (s *Server) getOrquestracaoAuto(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	modo := s.orquestracaoAuto
	if modo == "" {
		modo = api.OrchAutoLigada
	}
	api.WriteJSON(w, http.StatusOK, api.OrchestrationAuto{Modo: modo})
}

func (s *Server) putOrquestracaoAuto(w http.ResponseWriter, r *http.Request) {
	var req api.OrchestrationAutoRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || (req.Modo != api.OrchAutoLigada && req.Modo != api.OrchAutoPerguntar && req.Modo != api.OrchAutoDesligada) {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"modo": "ligada"|"perguntar"|"desligada"}`)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.orquestracaoAuto = req.Modo
	api.WriteJSON(w, http.StatusOK, api.OrchestrationAuto{Modo: req.Modo})
}

// tornarOrquestradora simula POST /v1/sessions/{id}/orchestrate (plano 58, pedido ao dono no 71): 200 com a sessão se já é
// orquestradora; senão 202 com o item virar_orquestradora da fila.
func (s *Server) tornarOrquestradora(w http.ResponseWriter, r *http.Request) {
	var req api.BecomeOrchestratorRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if m := strings.TrimSpace(req.Motivo); m == "" || len(m) > 300 {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "motivo é obrigatório (até 300 caracteres)")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.st.session(r.PathValue("id"))
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if x.Status == api.StatusEncerrada {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return
	}
	if s.orquestracaoAuto == api.OrchAutoDesligada {
		api.WriteError(w, http.StatusConflict, api.CodeConflict, "a orquestração automática está desligada")
		return
	}
	if x.Orchestrator {
		api.WriteJSON(w, http.StatusOK, x)
		return
	}
	// plano 71: pede ao dono (item virar_orquestradora; um pendente por sessão); a marca vem quando ele aprova em decide
	for _, o := range s.st.queue {
		if o.SessionID == x.ID && o.Kind == api.QueueVirarOrquestradora && o.Status == api.QueuePendente {
			api.WriteJSON(w, http.StatusAccepted, o)
			return
		}
	}
	q := &api.QueueItem{ID: api.NewUUIDv7(), SessionID: x.ID, Kind: api.QueueVirarOrquestradora, Command: strings.TrimSpace(req.Motivo), Risk: api.RiscoBaixo,
		Preview: "Orquestradora planeja e delega o trabalho a executoras paralelas, sem executar. Aprovar marca esta sessão como orquestradora; recusar mantém tudo como está e a sessão faz o trabalho ela mesma.",
		Status:  api.QueuePendente, CreatedAt: api.NowUTC(), ExpiresAt: fut(30 * time.Minute)}
	s.st.queue = append(s.st.queue, q)
	s.hub.emit(api.EventQueueAdded, q)
	api.WriteJSON(w, http.StatusAccepted, q)
}

// overlaps (plano 91.8): o mapa de sobreposição de exemplo. A sessão precisa existir; o arquivo pedido em files que
// for "daemon/internal/orchestrator/mcp.go" aparece tocado por uma executora de outra orquestradora e por um PR.
func (s *Server) overlaps(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("session")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "session é obrigatório")
		return
	}
	s.mu.Lock()
	x := s.st.session(id)
	s.mu.Unlock()
	if x == nil {
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
		return
	}
	out := api.Overlaps{Files: []string{}, Items: []api.Overlap{}}
	for _, f := range strings.Split(r.URL.Query().Get("files"), ",") {
		if f = strings.TrimSpace(f); f == "" {
			continue
		}
		out.Files = append(out.Files, f)
		if f == "daemon/internal/orchestrator/mcp.go" {
			out.Items = append(out.Items, api.Overlap{File: f, Suggestion: "combinar pelo COORDENACAO ou esperar o PR #99 (aviso, não bloqueia)", Touchers: []api.OverlapToucher{
				{Kind: "worktree", SessionID: "exemplo", Title: "plano 99", Orchestrator: "outra", Branch: "podium/plano-99"},
				{Kind: "pr", Branch: "podium/plano-97", PR: 99},
			}})
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// escopoCriar simula o scopeCreate do daemon (plano 99), com s.mu preso: a executora abre dentro da pasta da mãe; fora dela só em repositório
// aprovado (o fake não tem git: a raiz é a própria pasta, sem barra final); na 1ª vez cria o item pasta_externa e responde 202. Sem
// worktree/no_worktree, outra sessão viva (que não é a mãe) na mesma pasta faz a nova ganhar worktree.
func (s *Server) escopoCriar(w http.ResponseWriter, mae string, req *api.CreateSessionRequest) bool {
	deny := func(m string) bool {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, m)
		return false
	}
	m := s.st.session(mae)
	if m == nil {
		notFound(w, "sessão")
		return false
	}
	if req.ParentID != nil && *req.ParentID != mae {
		return deny("a orquestradora só abre executoras abaixo dela mesma")
	}
	req.ParentID = &mae
	if !strings.HasPrefix(req.Folder, "/") {
		return deny("a pasta da executora precisa ser um caminho absoluto")
	}
	fold := strings.TrimRight(req.Folder, "/")
	sob := func(base, dir string) bool {
		base = strings.TrimRight(base, "/")
		return dir == base || strings.HasPrefix(dir, base+"/")
	}
	if !sob(m.Folder, fold) {
		ok := false
		for _, a := range s.pastasAprovadas {
			ok = ok || sob(a.Root, fold)
		}
		if !ok {
			for _, o := range s.st.queue {
				if o.SessionID == mae && o.Kind == api.QueuePastaExterna && o.Command == fold {
					if o.Status == api.QueuePendente {
						api.WriteJSON(w, http.StatusAccepted, o)
						return false
					}
					if o.Status == api.QueueNegado {
						return deny("o dono recusou abrir executoras fora da pasta da orquestradora neste repositório (" + fold + "): não peça de novo nesta tarefa")
					}
				}
			}
			q := &api.QueueItem{ID: api.NewUUIDv7(), SessionID: mae, Kind: api.QueuePastaExterna, Command: fold, Risk: api.RiscoMedio,
				Preview: "A orquestradora quer abrir executoras neste repositório, fora da pasta dela. Aprovar libera este repositório (e as pastas dentro dele) para as orquestradoras daqui em diante; você pode revogar depois. Recusar mantém tudo como está.",
				Status:  api.QueuePendente, CreatedAt: api.NowUTC(), ExpiresAt: fut(30 * time.Minute)}
			s.st.queue = append(s.st.queue, q)
			s.hub.emit(api.EventQueueAdded, q)
			api.WriteJSON(w, http.StatusAccepted, q)
			return false
		}
	}
	if !req.Worktree && !req.NoWorktree {
		for _, o := range s.st.sessions {
			if o.ID != mae && o.Status != api.StatusEncerrada && strings.TrimRight(o.Folder, "/") == fold {
				req.Worktree = true
				break
			}
		}
	}
	return true
}

// pastasAprovadasList simula GET /v1/approved-folders (plano 99; só o token do dono).
func (s *Server) pastasAprovadasList(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := append([]api.ApprovedFolder{}, s.pastasAprovadas...)
	api.WriteJSON(w, http.StatusOK, api.ApprovedFolders{Items: items})
}

// pastasAprovadasRevogar simula DELETE /v1/approved-folders?path=.
func (s *Server) pastasAprovadasRevogar(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimRight(r.URL.Query().Get("path"), "/")
	if !strings.HasPrefix(p, "/") {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "path precisa ser um caminho absoluto")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.pastasAprovadas {
		if a.Root == p {
			s.pastasAprovadas = append(s.pastasAprovadas[:i:i], s.pastasAprovadas[i+1:]...)
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	notFound(w, "pasta aprovada")
}
