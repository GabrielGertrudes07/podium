// Package ciclo é o ciclo de desenvolvimento embutido do Podium (plano 59B): triagem → planejando → aguardando_aprovacao →
// cortando_orcamento → executando → concluido (ou recusado). O estado do esforço é gravado só aqui (o daemon é o único que
// escreve no SQLite); a orquestradora e as executoras pedem a transição por ferramenta MCP e o daemon confere se ela é legal.
// Nada executa sem a aprovação do dono, a decisão sobre uma versão velha da proposta é recusada, e um corte que muda o escopo
// volta ao dono.
package ciclo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// InvalidError é pedido malformado (400).
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// ConflictError é pedido bem formado que o estado do ciclo não permite (409). Code é o código da API.
type ConflictError struct{ Msg, Code string }

func (e *ConflictError) Error() string { return e.Msg }

// ForbiddenError: a sessão não tem o papel que a operação exige (403).
type ForbiddenError struct{ Msg string }

func (e *ForbiddenError) Error() string { return e.Msg }

// ErrNotFound: esforço (ou sessão do esforço) inexistente ou de outra orquestradora.
var ErrNotFound = errors.New("esforço não encontrado")

// Códigos de conflito (api.CodeConflict para o resto).
const (
	CodeStaleVersion = "stale_version"
	CodeCritico      = "critico_nao_confirmado"
	CodePlanoEspera  = "plano_em_espera" // plano 190: série, recurso ocupado ou dependência pendente
)

func invalid(f string, a ...any) error { return &InvalidError{fmt.Sprintf(f, a...)} }
func conflict(f string, a ...any) error {
	return &ConflictError{Msg: fmt.Sprintf(f, a...), Code: api.CodeConflict}
}

// Options liga o serviço ao resto do daemon.
type Options struct {
	Store *store.Store
	// Publish entrega eventos ao stream (/v1/events). Pode ser nil.
	Publish func(typ string, data any)
	// Avisar grava o child_effort da mãe e a acorda (linha "[Podium] ..."). texto é escrito aqui, nunca copia o que uma executora
	// produziu. Pode ser nil (testes).
	Avisar func(ctx context.Context, mae string, ev api.ChildEffort, titulo string)
	// Input digita na sessão (o ajuste do dono volta à planejadora). Pode ser nil.
	Input func(ctx context.Context, id, texto string) error
	// Sincronizar (plano 12) manda reavaliar o status da orquestradora quando um esforço dela entra ou sai de
	// aguardando_aprovacao (precisa_voce). Pode ser nil.
	Sincronizar func(ctx context.Context, mae string)
	// DataDir é a pasta de dados do Podium (reserva da pasta do esforço).
	DataDir string
	Now     func() time.Time

	// Plano 91.6: a fila de planos abre sozinha e a integradora. Sem Auto e Abrir nada abre sozinho (testes antigos, daemon sem motor).
	// Auto é o motor das ações automáticas; Abrir cria a sessão pelo caminho do criar_sessao (Manager.Create); Vivas conta as
	// executoras vivas da orquestradora; MaxVivas é o limite delas (0 = 8); PR devolve o PR da executora como o gh o vê (nil = sem PR).
	Auto     Automatizador
	Abrir    func(ctx context.Context, req api.CreateSessionRequest, idem, bodyHash string) (api.Session, bool, error)
	Vivas    func(ctx context.Context, mae string) (int, error)
	MaxVivas int
	PR       func(ctx context.Context, sessionID string) (*api.GitPR, error)
	// Sobreposicao (plano 91.8): ver FilaOptions.
	Sobreposicao func(ctx context.Context, mae, pasta, plano string) string
	// Plano 94: Rodar executa os comandos do "Pronto quando" (nil = exec real, só da lista permitida); TimeoutCmd é o tempo de cada um
	// (0 = 5 min); Branch devolve a branch git de uma pasta (nil = git rev-parse).
	Rodar      Rodar
	TimeoutCmd time.Duration
	Branch     func(ctx context.Context, dir string) string
	// AvisarPedido (plano 94, item D) arma a entrega de pedido do dono pendente à orquestradora mae (linha [Podium] quando ela estiver
	// parada no prompt). Pode ser nil (testes).
	AvisarPedido func(ctx context.Context, mae string)
	// Plano 73: Preflight lê .podium/preflight.json e o HEAD da pasta da integradora; Enviar escreve na sessão (mensagem [Podium]). Opcionais.
	Preflight func(ctx context.Context, sessionID string) (PreflightLote, error)
	Enviar    func(ctx context.Context, sessionID, texto string) error
	// Encerrar (plano 91.10) encerra a sessão pelo mesmo caminho do dono (Manager.End): o daemon a usa para a decisora que passou do
	// prazo. Pode ser nil (a decisora vencida só é registrada, sem encerrar).
	Encerrar func(ctx context.Context, id string) error
	// PrazoDecisora é o tempo máximo de uma decisora viva (0 = PrazoDecisoraPadrao).
	PrazoDecisora time.Duration
	// Exec (plano 78) roda gh, git e pnpm da via rápida (ExecReal no daemon). nil = a via rápida fica desligada (testes antigos).
	Exec ExecutarCmd
}

// Service é o ciclo. Seguro para uso concorrente.
type Service struct {
	opt Options
	st  *store.Store
	mu  sync.Mutex // as transições leem e gravam em passos: uma por vez
	// filaMu serializa as avaliações da fila e da integradora (plano 91.6). Nunca é pedido com s.mu preso: a abertura da sessão
	// passa por Preparar, que pede s.mu.
	filaMu sync.Mutex
	wg     sync.WaitGroup
	dec    atomic.Pointer[decisoras] // plano 91.10: nil = decisoras desligadas
	// verifMu guarda as verificações do "Pronto quando" em andamento (sessão+chave): o mesmo relato repetido não roda duas vezes.
	verifMu     sync.Mutex
	verificando map[string]bool
	// plano 52: pedidos de assumir_esforco à espera do dono
	assumirOnce sync.Once
	assumirSt   *assumir
	// plano 78: fila da via rápida (PR pequeno só de app, sem integradora)
	via viaEstado
}

// New cria o serviço sobre o banco já migrado.
func New(opt Options) *Service {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Service{opt: opt, st: opt.Store}
}

func (s *Service) now() string { return s.opt.Now().UTC().Format(time.RFC3339) }

// Vinculo é o resultado de Preparar: o que Vincular grava depois que a sessão existe.
type Vinculo struct {
	EffortID string
	Papel    string
	PlanN    int
}

func papelValido(p string) bool {
	switch p {
	case api.PapelPlanejar, api.PapelCortarOrcamento, api.PapelExecutar, api.PapelRevisar, api.PapelDecidir:
		return true
	}
	return false
}

// Padrões por papel quando criar_sessao não os informa. Os nomes são as famílias do Claude Code (a tabela de preços e os ids
// vivem em cost/prices.json; aqui só se escolhe a família, nunca um id de modelo).
const (
	familiaOpus   = "opus"
	familiaSonnet = "sonnet"
)

// Preparar confere, antes de a sessão nascer, se o papel é legal no estado do esforço e preenche o que faltou (modelo, effort,
// orçamento, modo enxuto, título). Só vale para sessão com mãe. Nada se grava aqui além do esforço novo da primeira planejadora;
// o vínculo da sessão vem em Vincular. Sem papel nem ciclo: devolve nil (a sessão abre como antes).
func (s *Service) Preparar(ctx context.Context, req *api.CreateSessionRequest) (*Vinculo, error) {
	if req.Papel == "" && req.Ciclo == "" && req.PlanN == 0 {
		return nil, nil
	}
	if req.ParentID == nil {
		return nil, invalid("papel e ciclo só valem para executora de uma orquestradora (informe a mãe)")
	}
	if !papelValido(req.Papel) {
		return nil, invalid("papel inválido: use planejar, cortar_orcamento, executar, revisar ou decidir")
	}
	if strings.TrimSpace(req.Ciclo) == "" {
		return nil, invalid("ciclo (o nome do esforço) é obrigatório quando há papel")
	}
	slug, err := Slug(req.Ciclo)
	if err != nil {
		return nil, invalid("ciclo: %v", err)
	}
	if req.Papel != api.PapelExecutar && req.PlanN != 0 {
		return nil, invalid("plan_n só vale com papel executar")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.PlanoArquivo { // plano 52: executora de plano em arquivo (esforço sem proposta)
		return s.prepararPlanoArquivo(ctx, req, slug)
	}
	mae := *req.ParentID
	e, err := s.st.GetEffortBySlug(ctx, mae, slug)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	existe := err == nil
	v := &Vinculo{Papel: req.Papel, PlanN: req.PlanN}
	var plano *api.EffortPlan

	switch req.Papel {
	case api.PapelPlanejar:
		if existe && e.State != api.EffortPlanejando {
			return nil, conflict("o esforço %q está em %s: só dá para abrir uma planejadora enquanto ele está em planejando", slug, e.State)
		}
		if !existe {
			titulo := strings.TrimSpace(req.Ciclo)
			e = store.Effort{ID: api.NewUUIDv7(), OrchestratorID: mae, Slug: slug, Title: titulo, State: api.EffortPlanejando, CreatedAt: s.now(), UpdatedAt: s.now()}
			if e, _, err = s.st.InsertEffort(ctx, e); err != nil {
				return nil, err
			}
		}
	case api.PapelCortarOrcamento:
		if !existe {
			return nil, conflict("o esforço %q não existe: planeje e aprove antes de cortar o orçamento", slug)
		}
		if e.State != api.EffortCortandoOrcamento {
			return nil, conflict("o esforço %q está em %s: a cortadora só abre depois de o dono aprovar a proposta (estado cortando_orcamento)", slug, e.State)
		}
	case api.PapelExecutar, api.PapelRevisar:
		if !existe {
			return nil, conflict("o esforço %q não existe: planeje e aprove antes de executar", slug)
		}
		if e.State != api.EffortExecutando && !(req.Papel == api.PapelRevisar && e.State == api.EffortConcluido) {
			return nil, conflict("o esforço %q está em %s: nada executa antes de o dono aprovar a proposta e o orçamento ser cortado (estado executando)", slug, e.State)
		}
		if req.Papel == api.PapelExecutar {
			if req.PlanN < 1 {
				return nil, invalid("plan_n é obrigatório com papel executar (o número do plano da proposta)")
			}
			if plano, err = s.planoDe(ctx, e, req.PlanN); err != nil {
				return nil, err
			}
			if err := s.podeAbrirExecutora(ctx, e, *plano); err != nil {
				return nil, err
			}
		}
	}
	if req.Papel == api.PapelDecidir {
		if !existe {
			return nil, conflict("o esforço %q não existe: não há o que decidir", slug)
		}
		ses, err := s.st.EffortSessions(ctx, e.ID)
		if err != nil {
			return nil, err
		}
		for _, x := range ses {
			if x.Papel == api.PapelDecidir && !x.Ended && x.SessionID != SubstituiDe(ctx) { // a que está sendo rotacionada não conta (como a executora)
				return nil, conflict("o esforço %q já tem uma decisora viva (%s): uma por vez", slug, x.SessionID)
			}
		}
	}
	v.EffortID = e.ID

	// padrões por papel; o que o chamador informou vale
	set := func(model, effort string) {
		if strings.TrimSpace(req.Model) == "" {
			req.Model = model
		}
		if req.Effort == "" {
			req.Effort = effort
		}
	}
	switch req.Papel {
	case api.PapelPlanejar:
		set(familiaOpus, "high")
	case api.PapelCortarOrcamento:
		model := familiaSonnet
		if p, err := s.propostaVigente(ctx, e); err == nil && temRiscoAlto(p) {
			model = familiaOpus // Opus só se houver plano Alto/Crítico
		}
		set(model, "high")
		req.Lean = true
	case api.PapelExecutar:
		m, ef := familiaSonnet, "high"
		if plano.Model != "" {
			m = plano.Model
		}
		if plano.ModelEffort != "" {
			ef = plano.ModelEffort
		}
		set(m, ef)
		if req.BudgetUSD == nil {
			b := plano.BudgetUSD
			req.BudgetUSD = &b
		}
		if strings.TrimSpace(req.Title) == "" {
			req.Title = fmt.Sprintf("Plano %d – %s", plano.N, plano.Title)
		}
	case api.PapelRevisar:
		set(familiaOpus, "high") // revisão independente de risco Alto; o chamador baixa para Sonnet no Baixo/Médio
		req.Lean = true
	case api.PapelDecidir: // plano 91.10: decisora curta, enxuta, com teto por decisão
		set(familiaSonnet, "high")
		req.Lean = true
		if req.BudgetUSD == nil {
			b := OrcamentoDecisoraUSD
			req.BudgetUSD = &b
		}
	}
	if strings.TrimSpace(req.Title) == "" {
		req.Title = map[string]string{api.PapelPlanejar: "Planejar", api.PapelCortarOrcamento: "Cortar orçamento", api.PapelRevisar: "Revisar", api.PapelDecidir: "Decidir"}[req.Papel] + " – " + e.Title
	}
	return v, nil
}

func temRiscoAlto(p api.EffortProposal) bool {
	for _, pl := range p.Plans {
		if rankRisco[pl.Risk] >= rankRisco[api.RiscoPlanoAlto] {
			return true
		}
	}
	return false
}

// propostaVigente é a proposta da versão atual do esforço.
func (s *Service) propostaVigente(ctx context.Context, e store.Effort) (api.EffortProposal, error) {
	var p api.EffortProposal
	if e.Version < 1 {
		return p, store.ErrNotFound
	}
	row, err := s.st.EffortProposalAt(ctx, e.ID, e.Version)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(row.Body), &p); err != nil {
		return p, fmt.Errorf("proposta %d do esforço %s ilegível: %w", e.Version, e.ID, err)
	}
	p.Version, p.Kind, p.CreatedAt = row.Version, row.Kind, row.CreatedAt
	return p, nil
}

func (s *Service) planoDe(ctx context.Context, e store.Effort, n int) (*api.EffortPlan, error) {
	p, err := s.propostaVigente(ctx, e)
	if err != nil {
		return nil, conflict("o esforço %q não tem proposta aprovada", e.Slug)
	}
	for i := range p.Plans {
		if p.Plans[i].N == n {
			return &p.Plans[i], nil
		}
	}
	return nil, invalid("o plano %d não existe na proposta vigente de %q", n, e.Slug)
}

// podeAbrirExecutora aplica, no daemon, o que a orquestradora só devia respeitar: plano Crítico só com a confirmação do dono,
// dependências concluídas, nada paralelo ao que "não roda em paralelo" e uma executora por plano.
func (s *Service) podeAbrirExecutora(ctx context.Context, e store.Effort, pl api.EffortPlan) error {
	if pl.Risk == api.RiscoPlanoCritico && !e.CriticoOK {
		return &ConflictError{Code: CodeCritico, Msg: fmt.Sprintf("o plano %d é de risco Crítico e o dono não confirmou, ao aprovar, que ele pode tocar produção", pl.N)}
	}
	ses, err := s.st.EffortSessions(ctx, e.ID)
	if err != nil {
		return err
	}
	vivas := map[int]bool{}
	concluidas := map[int]bool{}
	subst := SubstituiDe(ctx) // rotação (plano 91.3): a sessão que está sendo trocada não conta como viva
	for _, x := range ses {
		if x.Papel != api.PapelExecutar {
			continue
		}
		switch {
		case subst != "" && x.SessionID == subst:
		case x.Concluded:
			concluidas[x.PlanN] = true
		case !x.Ended:
			vivas[x.PlanN] = true
		}
	}
	if vivas[pl.N] || concluidas[pl.N] {
		return conflict("o plano %d já tem executora (%s)", pl.N, map[bool]string{true: "viva", false: "concluída"}[vivas[pl.N]])
	}
	p, err := s.propostaVigente(ctx, e)
	if err != nil {
		return err
	}
	for _, d := range pl.DependsOn {
		if !concluidas[d] {
			return conflict("o plano %d depende do plano %d, que ainda não concluiu", pl.N, d)
		}
	}
	for _, o := range pl.NoParallelWith {
		if vivas[o] {
			return conflict("o plano %d não roda em paralelo com o plano %d, que está rodando", pl.N, o)
		}
	}
	for _, q := range p.Plans { // a restrição vale nos dois sentidos
		for _, o := range q.NoParallelWith {
			if o == pl.N && vivas[q.N] {
				return conflict("o plano %d não roda em paralelo com o plano %d, que está rodando", q.N, pl.N)
			}
		}
	}
	return nil
}

// Vincular liga a sessão recém-criada ao esforço (papel e número do plano). Antes de a sessão subir: o Injector lê daqui o papel.
func (s *Service) Vincular(ctx context.Context, sessionID string, v Vinculo) error {
	if err := s.st.LinkEffortSession(ctx, store.EffortSession{SessionID: sessionID, EffortID: v.EffortID, Papel: v.Papel, PlanN: v.PlanN, CreatedAt: s.now()}); err != nil {
		return err
	}
	s.publicar(ctx, v.EffortID, api.EventEffortUpdated)
	if v.Papel == api.PapelExecutar {
		s.coordenarEvento(ctx, v.EffortID, EvExecutoraAberta, v.PlanN, "sessão "+sessionID)
	}
	return nil
}

// Papel devolve o papel da sessão no ciclo ("" se ela não faz parte de nenhum esforço).
func (s *Service) Papel(ctx context.Context, sessionID string) string {
	x, err := s.st.EffortSessionOf(ctx, sessionID)
	if err != nil {
		return ""
	}
	return x.Papel
}

// PastaDe devolve a pasta do esforço da sessão do ciclo ("" se a sessão não é de nenhum esforço ou a pasta não pôde ser criada).
func (s *Service) PastaDe(ctx context.Context, sessionID string) string {
	e, err := s.DaSessao(ctx, sessionID)
	if err != nil {
		return ""
	}
	return e.Folder
}

// ---- entrega da planejadora e da cortadora ----

// Entregar grava a proposta da planejadora (kind plano) ou da cortadora (kind corte). A sessão precisa ser dela, no estado certo.
// Plano: o esforço segue em planejando e a mãe é avisada (ela confere e chama PedirAprovacao). Corte: sem mudança de escopo o
// daemon aplica sozinho (executando); com mudança volta ao dono (aguardando_aprovacao, pending corte).
func (s *Service) Entregar(ctx context.Context, sessionID string, req api.EffortDeliverRequest) (api.Effort, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	vin, err := s.st.EffortSessionOf(ctx, sessionID)
	if err != nil || (vin.Papel != api.PapelPlanejar && vin.Papel != api.PapelCortarOrcamento) {
		return api.Effort{}, &ForbiddenError{"só a planejadora e a cortadora de um esforço entregam planos"}
	}
	e, err := s.st.GetEffort(ctx, vin.EffortID)
	if err != nil {
		return api.Effort{}, err
	}
	kind, esperado := "plano", api.EffortPlanejando
	if vin.Papel == api.PapelCortarOrcamento {
		kind, esperado = "corte", api.EffortCortandoOrcamento
	}
	if e.State != esperado {
		return api.Effort{}, conflict("o esforço %q está em %s: a entrega só vale em %s", e.Slug, e.State, esperado)
	}
	prop, err := ValidarProposta(kind, req)
	if err != nil {
		return api.Effort{}, &InvalidError{Msg: err.Error()}
	}
	now := s.now()
	prop.Version = e.Version + 1
	prop.CreatedAt = now
	var auto bool
	var motivos []string
	if kind == "corte" {
		antes, err := s.propostaVigente(ctx, e)
		if err != nil {
			return api.Effort{}, conflict("o esforço %q não tem proposta aprovada para cortar", e.Slug)
		}
		prevN := map[int]api.EffortPlan{}
		for _, p := range antes.Plans {
			prevN[p.N] = p
		}
		for i := range prop.Plans {
			if o, ok := prevN[prop.Plans[i].N]; ok {
				b := o.BudgetUSD
				prop.Plans[i].BudgetBeforeUSD = &b // o "antes" é do daemon: o que o dono aprovou, não o que a cortadora diz
			}
		}
		prop.BeforeUSD = antes.TotalUSD
		if motivos, err = MudancasDeEscopo(antes, prop); err != nil {
			return api.Effort{}, &InvalidError{Msg: err.Error()}
		}
		prop.NeedsOwner = len(motivos) > 0
		prop.NeedsOwnerBy = strings.Join(motivos, "; ")
		auto = !prop.NeedsOwner
	}
	body, _ := json.Marshal(prop)
	novo, err := s.st.AddEffortProposal(ctx, store.EffortProposal{EffortID: e.ID, Version: prop.Version, Kind: kind, Body: string(body), CreatedAt: now})
	if err != nil {
		return api.Effort{}, err
	}
	if !novo {
		return api.Effort{}, conflict("a proposta v%d de %q já foi gravada (entrega repetida ou simultânea)", prop.Version, e.Slug)
	}
	switch {
	case kind == "plano":
		// a versão vigente passa a ser a nova; o estado fica em planejando até a mãe pedir a aprovação
		ok, err := s.st.UpdateEffortState(ctx, e.ID, []string{api.EffortPlanejando}, api.EffortPlanejando, "", prop.Version, now)
		if err != nil || !ok {
			return api.Effort{}, errOr(err, conflict("o esforço %q mudou de estado durante a entrega", e.Slug))
		}
		s.avisar(ctx, e, api.EffortPlanejando, fmt.Sprintf("a planejadora entregou a proposta v%d (%d planos, US$ %.2f). Leia com estado_esforco, confira por leitura e, estando boa, chame pedir_aprovacao; se faltar algo, peça o ajuste a ela com enviar", prop.Version, len(prop.Plans), prop.TotalUSD))
	case auto:
		if err := s.st.SetEffortBudgetBefore(ctx, e.ID, prop.BeforeUSD); err != nil {
			return api.Effort{}, err
		}
		ok, err := s.st.UpdateEffortState(ctx, e.ID, []string{api.EffortCortandoOrcamento}, api.EffortExecutando, "", prop.Version, now)
		if err != nil || !ok {
			return api.Effort{}, errOr(err, conflict("o esforço %q mudou de estado durante a entrega", e.Slug))
		}
		_ = s.st.AddEffortApproval(ctx, store.EffortApproval{EffortID: e.ID, Version: prop.Version, Decision: "aprovar", DecidedBy: "daemon", Note: "corte sem mudança de escopo: aplicado sozinho", At: now})
		s.avisar(ctx, e, api.EffortExecutando, fmt.Sprintf("o corte v%d foi aplicado sozinho (não muda o escopo): orçamento de US$ %.2f para US$ %.2f. Abra as executoras por dependência, as independentes em paralelo: criar_sessao com papel=executar, ciclo e plano_n", prop.Version, prop.BeforeUSD, prop.TotalUSD))
		s.agendarFila(e.ID)
	default:
		if err := s.st.SetEffortBudgetBefore(ctx, e.ID, prop.BeforeUSD); err != nil {
			return api.Effort{}, err
		}
		ok, err := s.st.UpdateEffortState(ctx, e.ID, []string{api.EffortCortandoOrcamento}, api.EffortAguardandoAprovacao, "corte", prop.Version, now)
		if err != nil || !ok {
			return api.Effort{}, errOr(err, conflict("o esforço %q mudou de estado durante a entrega", e.Slug))
		}
		s.avisar(ctx, e, api.EffortAguardandoAprovacao, fmt.Sprintf("o corte v%d muda o escopo e voltou ao dono para aprovar (US$ %.2f para US$ %.2f). Aguarde a decisão; nada executa antes", prop.Version, prop.BeforeUSD, prop.TotalUSD))
	}
	out, err := s.Get(ctx, e.ID)
	if err != nil {
		return api.Effort{}, err
	}
	s.emitir(api.EventEffortUpdated, out)
	if out.State == api.EffortAguardandoAprovacao {
		s.emitir(api.EventEffortApproval, out)
	}
	return out, nil
}

func errOr(err, fallback error) error {
	if err != nil {
		return err
	}
	return fallback
}

// PedirAprovacao é pedir_aprovacao da orquestradora: põe o esforço em aguardando_aprovacao com a proposta de plano vigente.
// Repetir com a mesma versão já pendente devolve o esforço (idempotente).
func (s *Service) PedirAprovacao(ctx context.Context, mae, nome string) (api.Effort, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.doMae(ctx, mae, nome)
	if err != nil {
		return api.Effort{}, err
	}
	if e.State == api.EffortAguardandoAprovacao && e.PendingKind == "plano" {
		return s.Get(ctx, e.ID)
	}
	if e.State != api.EffortPlanejando {
		return api.Effort{}, conflict("o esforço %q está em %s: só se pede a aprovação do plano em planejando", e.Slug, e.State)
	}
	p, err := s.propostaVigente(ctx, e)
	if err != nil || p.Kind != "plano" {
		return api.Effort{}, conflict("a planejadora ainda não entregou a proposta de %q (ferramenta entregar_planos)", e.Slug)
	}
	if ap, err := s.st.EffortApprovals(ctx, e.ID); err == nil && len(ap) > 0 && ap[len(ap)-1].Version == e.Version {
		return api.Effort{}, conflict("o dono já decidiu sobre a v%d de %q: a planejadora precisa entregar uma versão nova antes de pedir a aprovação de novo", e.Version, e.Slug)
	}
	ok, err := s.st.UpdateEffortState(ctx, e.ID, []string{api.EffortPlanejando}, api.EffortAguardandoAprovacao, "plano", e.Version, s.now())
	if err != nil || !ok {
		return api.Effort{}, errOr(err, conflict("o esforço %q mudou de estado", e.Slug))
	}
	out, err := s.Get(ctx, e.ID)
	if err != nil {
		return api.Effort{}, err
	}
	s.emitir(api.EventEffortUpdated, out)
	s.emitir(api.EventEffortApproval, out)
	return out, nil
}

// ---- decisão do dono ----

// Decisao é o que o dono decide sobre a proposta pendente.
type Decisao string

// Decisões.
const (
	Aprovar Decisao = "aprovar"
	Ajustar Decisao = "ajustar"
	Recusar Decisao = "recusar"
)

const maxTextoDono = 4000

// Decidir registra a decisão do dono (token mestre) sobre a versão que ele viu. Versão velha: 409 stale_version.
func (s *Service) Decidir(ctx context.Context, id string, d Decisao, req api.EffortDecideRequest) (api.Effort, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.st.GetEffort(ctx, id)
	if err != nil {
		return api.Effort{}, mapNF(err)
	}
	if e.State != api.EffortAguardandoAprovacao {
		return api.Effort{}, conflict("o esforço %q está em %s: não há proposta esperando decisão", e.Slug, e.State)
	}
	if req.Version != e.Version {
		return api.Effort{}, &ConflictError{Code: CodeStaleVersion, Msg: fmt.Sprintf("a proposta mudou (você viu a v%d, a vigente é a v%d): recarregue o cartão", req.Version, e.Version)}
	}
	if len(req.Text) > maxTextoDono {
		return api.Effort{}, invalid("text passa de %d bytes", maxTextoDono)
	}
	texto := strings.TrimSpace(req.Text)
	prop, err := s.propostaVigente(ctx, e)
	if err != nil {
		return api.Effort{}, err
	}
	now := s.now()
	pend := e.PendingKind
	registra := func(decisao, nota string) error {
		return s.st.AddEffortApproval(ctx, store.EffortApproval{EffortID: e.ID, Version: e.Version, Decision: decisao, DecidedBy: "dono", Note: nota, At: now})
	}
	trans := func(para string) error {
		ok, err := s.st.UpdateEffortState(ctx, e.ID, []string{api.EffortAguardandoAprovacao}, para, "", e.Version, now)
		if err != nil || !ok {
			return errOr(err, conflict("o esforço %q mudou de estado durante a decisão", e.Slug))
		}
		return nil
	}
	switch d {
	case Aprovar:
		nota, err := respostas(prop, req.Answers)
		if err != nil {
			return api.Effort{}, &InvalidError{Msg: err.Error()}
		}
		crit := false
		for _, pl := range prop.Plans {
			crit = crit || pl.Risk == api.RiscoPlanoCritico
		}
		if crit && !req.ConfirmCritical {
			return api.Effort{}, &ConflictError{Code: CodeCritico, Msg: "a proposta tem plano de risco Crítico: confirme (confirm_critical) que ele pode tocar produção, ou ajuste a proposta"}
		}
		if crit {
			nota = strings.TrimSpace(nota + " [Crítico confirmado pelo dono]")
		}
		if err := registra("aprovar", nota); err != nil {
			return api.Effort{}, err
		}
		if err := s.st.SetEffortCriticoOK(ctx, e.ID, crit && req.ConfirmCritical); err != nil {
			return api.Effort{}, err
		}
		if pend == "corte" {
			if err := trans(api.EffortExecutando); err != nil {
				return api.Effort{}, err
			}
			s.avisar(ctx, e, api.EffortExecutando, fmt.Sprintf("o dono aprovou o corte v%d (US$ %.2f para US$ %.2f). Abra as executoras por dependência, as independentes em paralelo: criar_sessao com papel=executar, ciclo e plano_n", e.Version, prop.BeforeUSD, prop.TotalUSD))
			s.agendarFila(e.ID)
		} else {
			if err := trans(api.EffortCortandoOrcamento); err != nil {
				return api.Effort{}, err
			}
			s.avisar(ctx, e, api.EffortCortandoOrcamento, fmt.Sprintf("o dono aprovou a proposta v%d (US$ %.2f). As respostas dele às perguntas estão em estado_esforco. Abra UMA sessão de corte: criar_sessao com papel=cortar_orcamento e ciclo; não execute nada antes", e.Version, prop.TotalUSD))
		}
	case Ajustar:
		if texto == "" {
			return api.Effort{}, invalid("ajustar exige o texto do pedido de mudança")
		}
		if err := registra("ajustar", texto); err != nil {
			return api.Effort{}, err
		}
		volta, papel := api.EffortPlanejando, api.PapelPlanejar
		if pend == "corte" {
			volta, papel = api.EffortCortandoOrcamento, api.PapelCortarOrcamento
		}
		if err := trans(volta); err != nil {
			return api.Effort{}, err
		}
		sessao := s.sessaoViva(ctx, e.ID, papel)
		resumo := "o pedido foi enviado à sessão dele"
		if sessao != "" && s.opt.Input != nil {
			msg := fmt.Sprintf("O dono pediu ajuste da proposta v%d: %s\n\nRefaça o que for preciso e entregue a proposta de novo com entregar_planos.", e.Version, texto)
			if err := s.opt.Input(ctx, sessao, msg); err != nil {
				sessao = ""
			}
		} else {
			sessao = ""
		}
		if sessao == "" {
			resumo = "a sessão dela já terminou: abra outra com criar_sessao (papel=" + papel + " e ciclo) e leia o pedido do dono em estado_esforco"
		}
		s.avisar(ctx, e, volta, fmt.Sprintf("o dono pediu ajuste da proposta v%d; %s", e.Version, resumo))
	case Recusar:
		if err := registra("recusar", texto); err != nil {
			return api.Effort{}, err
		}
		if err := trans(api.EffortRecusado); err != nil {
			return api.Effort{}, err
		}
		s.avisar(ctx, e, api.EffortRecusado, fmt.Sprintf("o dono recusou a proposta v%d de %q: não execute nada e encerre as sessões dele", e.Version, e.Slug))
	default:
		return api.Effort{}, invalid("decisão inválida")
	}
	out, err := s.Get(ctx, e.ID)
	if err != nil {
		return api.Effort{}, err
	}
	s.emitir(api.EventEffortUpdated, out)
	return out, nil
}

// respostas confere as respostas do dono contra as perguntas da proposta e as devolve em texto de uma linha para o registro.
func respostas(p api.EffortProposal, as []api.EffortAnswer) (string, error) {
	var partes []string
	vistas := map[int]bool{}
	for _, a := range as {
		if a.Question < 0 || a.Question >= len(p.Questions) {
			return "", fmt.Errorf("resposta à pergunta %d, que não existe", a.Question+1)
		}
		if vistas[a.Question] {
			return "", fmt.Errorf("a pergunta %d foi respondida duas vezes", a.Question+1)
		}
		vistas[a.Question] = true
		ok := false
		for _, o := range p.Questions[a.Question].Options {
			ok = ok || o.Label == a.Option
		}
		if !ok {
			return "", fmt.Errorf("a alternativa escolhida na pergunta %d não é uma das opções", a.Question+1)
		}
		partes = append(partes, fmt.Sprintf("P%d: %s", a.Question+1, a.Option))
	}
	return strings.Join(partes, "; "), nil
}

func (s *Service) sessaoViva(ctx context.Context, effortID, papel string) string {
	ses, err := s.st.EffortSessions(ctx, effortID)
	if err != nil {
		return ""
	}
	for i := len(ses) - 1; i >= 0; i-- {
		if ses[i].Papel == papel && !ses[i].Ended {
			return ses[i].SessionID
		}
	}
	return ""
}

func mapNF(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

// ---- conclusão ----

// Concluir é concluir_esforco da orquestradora: com todas as executoras dos planos concluídas, fecha o esforço e devolve a retro
// (previsto × real). Repetir em concluido devolve o esforço.
func (s *Service) Concluir(ctx context.Context, mae, nome string) (api.Effort, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.doMae(ctx, mae, nome)
	if err != nil {
		return api.Effort{}, err
	}
	if e.State == api.EffortConcluido {
		return s.Get(ctx, e.ID)
	}
	if e.State != api.EffortExecutando {
		return api.Effort{}, conflict("o esforço %q está em %s: só se conclui em executando", e.Slug, e.State)
	}
	cur, err := s.Get(ctx, e.ID)
	if err != nil {
		return api.Effort{}, err
	}
	var falta []string
	if cur.Proposal != nil {
		for _, pl := range cur.Proposal.Plans {
			if pl.State != "concluido" {
				falta = append(falta, fmt.Sprint(pl.N))
			}
		}
	}
	if len(falta) > 0 {
		return api.Effort{}, conflict("faltam planos concluídos: %s (cada executora fecha com reportar_status concluida=true e você confere por leitura)", strings.Join(falta, ", "))
	}
	ok, err := s.st.UpdateEffortState(ctx, e.ID, []string{api.EffortExecutando}, api.EffortConcluido, "", e.Version, s.now())
	if err != nil || !ok {
		return api.Effort{}, errOr(err, conflict("o esforço %q mudou de estado", e.Slug))
	}
	out, err := s.Get(ctx, e.ID)
	if err != nil {
		return api.Effort{}, err
	}
	s.emitir(api.EventEffortUpdated, out)
	return out, nil
}

// doMae devolve o esforço da orquestradora pelo nome (outra orquestradora: não encontrado, igual a inexistente).
func (s *Service) doMae(ctx context.Context, mae, nome string) (store.Effort, error) {
	slug, err := Slug(nome)
	if err != nil {
		return store.Effort{}, invalid("esforco: %v", err)
	}
	e, err := s.st.GetEffortBySlug(ctx, mae, slug)
	if errors.Is(err, store.ErrNotFound) {
		return s.Adotar(ctx, mae, slug, false) // plano 52: esforço que só existe como pasta é adotado
	}
	if err != nil {
		return store.Effort{}, mapNF(err)
	}
	return e, nil
}

// ---- leitura ----

// Get monta o esforço para a tela: proposta vigente, decisões, sessões com custo, planos com executora e previsto × real.
func (s *Service) Get(ctx context.Context, id string) (api.Effort, error) {
	e, err := s.st.GetEffort(ctx, id)
	if err != nil {
		return api.Effort{}, mapNF(err)
	}
	return s.montar(ctx, e)
}

// DaMae é o Get pelo nome, restrito à orquestradora dona.
func (s *Service) DaMae(ctx context.Context, mae, nome string) (api.Effort, error) {
	e, err := s.doMae(ctx, mae, nome)
	if err != nil {
		return api.Effort{}, err
	}
	s.reregistrar(ctx, e) // plano 52: planos novos na pasta de um esforço sem proposta
	out, err := s.montar(ctx, e)
	if err == nil {
		s.enriquecer(ctx, &out) // plano 94: resumo vivo e caixa de pedidos (é o que estado_esforco mostra)
	}
	return out, err
}

// GetCompleto é o Get com o resumo vivo e a caixa de pedidos do dono (plano 94): a leitura do app.
func (s *Service) GetCompleto(ctx context.Context, id string) (api.Effort, error) {
	out, err := s.Get(ctx, id)
	if err == nil {
		s.enriquecer(ctx, &out)
	}
	return out, err
}

// DaSessao devolve o esforço a que a sessão (planejadora ou cortadora) pertence.
func (s *Service) DaSessao(ctx context.Context, sessionID string) (api.Effort, error) {
	v, err := s.st.EffortSessionOf(ctx, sessionID)
	if err != nil {
		return api.Effort{}, ErrNotFound
	}
	out, err := s.Get(ctx, v.EffortID)
	if err != nil {
		return out, err
	}
	if mae, err := s.st.GetSession(ctx, out.OrchestratorID); err == nil {
		if dir, err := PastaDoEsforco(mae.Folder, s.opt.DataDir, out.Slug); err == nil {
			out.Folder = dir
		}
	}
	return out, nil
}

// Lista devolve os esforços (state vazio = todos), do mais recente para o mais antigo.
func (s *Service) Lista(ctx context.Context, state string) ([]api.Effort, error) {
	rows, err := s.st.ListEfforts(ctx, state)
	if err != nil {
		return nil, err
	}
	out := make([]api.Effort, 0, len(rows))
	for _, e := range rows {
		x, err := s.montar(ctx, e)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

func (s *Service) montar(ctx context.Context, e store.Effort) (api.Effort, error) {
	out := api.Effort{ID: e.ID, Title: e.Title, Slug: e.Slug, OrchestratorID: e.OrchestratorID, State: e.State, Version: e.Version,
		CriticoOK: e.CriticoOK, BudgetBeforeUSD: e.BudgetBeforeUSD, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt, Approvals: []api.EffortApproval{}, Sessions: []api.EffortSession{}}
	if e.State == api.EffortAguardandoAprovacao {
		out.Pending = e.PendingKind
	}
	ap, err := s.st.EffortApprovals(ctx, e.ID)
	if err != nil {
		return out, err
	}
	for _, a := range ap {
		out.Approvals = append(out.Approvals, api.EffortApproval{Version: a.Version, Decision: a.Decision, By: a.DecidedBy, Note: a.Note, At: a.At})
	}
	ses, err := s.st.EffortSessions(ctx, e.ID)
	if err != nil {
		return out, err
	}
	custo := map[int]float64{}
	ultima := map[int]store.EffortSessionRow{}
	for _, x := range ses {
		es := api.EffortSession{SessionID: x.SessionID, Title: x.Title, Papel: x.Papel, PlanN: x.PlanN, Status: x.Status, Ended: x.Ended, Concluded: x.Concluded, CostUSD: arredonda(x.CostUSD)}
		if b, err := s.st.GetBudget(ctx, x.SessionID); err == nil && b.BudgetUSD > 0 {
			es.BudgetUSD = b.BudgetUSD
			switch pct := x.CostUSD / b.BudgetUSD; {
			case pct >= 1:
				es.Alert = "esgotado"
			case pct >= 0.8:
				es.Alert = "aviso"
			}
		}
		out.Sessions = append(out.Sessions, es)
		out.SpentUSD += x.CostUSD
		if x.Papel == api.PapelExecutar {
			out.ExecutionUSD += x.CostUSD
			custo[x.PlanN] += x.CostUSD
			ultima[x.PlanN] = x
		}
	}
	out.SpentUSD, out.ExecutionUSD = arredonda(out.SpentUSD), arredonda(out.ExecutionUSD)
	prPlano := map[int]string{} // plano 91.6: o PR informado, da executora mais nova para a mais antiga
	for i := len(ses) - 1; i >= 0; i-- {
		if x := ses[i]; x.Papel == api.PapelExecutar && prPlano[x.PlanN] == "" {
			if r, err := s.st.LastReportedPR(ctx, x.SessionID); err == nil {
				prPlano[x.PlanN] = r
			}
		}
	}
	if e.Version > 0 {
		p, err := s.propostaVigente(ctx, e)
		if err != nil {
			return out, err
		}
		for i := range p.Plans {
			pl := &p.Plans[i]
			pl.State = "pendente"
			pl.PR = prPlano[pl.N]
			if n := numeroDoPR(pl.PR); n > 0 && s.st.PRSegurado(ctx, n) {
				pl.Held = true
			}
			if x, ok := ultima[pl.N]; ok {
				pl.SessionID = x.SessionID
				pl.CostUSD = arredonda(custo[pl.N])
				switch {
				case x.Concluded:
					pl.State = "concluido"
				case x.Ended:
					pl.State = "encerrado"
				default:
					pl.State = "rodando"
				}
			}
		}
		out.Proposal = &p
		out.BudgetUSD = p.TotalUSD
	}
	if e.Version == 0 { // plano 52: esforço sem proposta lista os planos em arquivo; os que têm executora formam a "rodada" (proposta derivada)
		pls, err := s.st.EffortPlanos(ctx, e.ID)
		if err != nil {
			return out, err
		}
		var rodada []api.EffortPlan
		for _, pl := range pls {
			estado := "pendente"
			if st := statusDoArquivo(pl.Path); st != "" {
				estado = st // sem executora no banco, vale a linha Status do .md
			}
			if x, ok := ultima[pl.N]; ok {
				estado = estadoDaExecutora(x)
				rodada = append(rodada, api.EffortPlan{N: pl.N, Title: pl.Title, Done: pl.Done, Risk: api.RiscoPlanoMedio, State: estado,
					SessionID: x.SessionID, CostUSD: arredonda(custo[pl.N]), PR: prPlano[pl.N]})
			}
			out.Planos = append(out.Planos, api.EffortPlanoArquivo{N: pl.N, Title: pl.Title, Path: pl.Path, State: estado})
		}
		if len(rodada) > 0 {
			out.Proposal = &api.EffortProposal{Kind: "plano", Plans: rodada}
		}
	}
	out.OverBudget = out.BudgetUSD > 0 && out.ExecutionUSD > out.BudgetUSD
	return out, nil
}

// ---- avisos e eventos ----

func (s *Service) publicar(ctx context.Context, id, typ string) {
	if s.opt.Publish == nil {
		return
	}
	if out, err := s.Get(ctx, id); err == nil {
		s.opt.Publish(typ, out)
	}
}

func (s *Service) emitir(typ string, out api.Effort) {
	if s.opt.Publish != nil {
		s.opt.Publish(typ, out)
	}
	if typ == api.EventEffortUpdated && out.ID != "" {
		s.agendarEstado(out.ID) // plano 91.10: o ESTADO.md acompanha cada mudança do esforço
	}
	if typ == api.EventEffortUpdated && s.opt.Sincronizar != nil && out.OrchestratorID != "" {
		s.opt.Sincronizar(context.Background(), out.OrchestratorID)
	}
}

// avisar escreve na mãe (child_effort + linha). O texto é do daemon.
func (s *Service) avisar(ctx context.Context, e store.Effort, estado, texto string) {
	if s.opt.Avisar == nil {
		return
	}
	s.opt.Avisar(ctx, e.OrchestratorID, api.ChildEffort{Esforco: e.Slug, Estado: estado, Texto: texto}, e.Title)
}
