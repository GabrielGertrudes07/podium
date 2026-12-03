package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Motivos de fechamento de um item (campo Reason de api.QueueItem).
const (
	MotivoDono            = "dono"
	MotivoExpirou         = "expirou"
	MotivoSessaoEncerrada = "sessao_encerrada"
	MotivoDaemonReiniciou = "daemon_reiniciou"
	MotivoTerminal        = "terminal"
	MotivoInterrompido    = "interrompido" // plano 67a: o dono interrompeu o turno (ou o processo morreu) com o pedido pendente
)

// DefaultTimeout é quanto um pedido espera o dono antes de expirar (e ser NEGADO, nunca aprovado).
// O hook do Claude tem timeout maior (hook.PermissionTimeoutSeconds), então a expiração é do daemon.
const DefaultTimeout = 30 * time.Minute

var (
	ErrNotFound       = errors.New("item da fila não encontrado")
	ErrNotDecidable   = errors.New("pergunta não se decide pelo Podium: responda no terminal da sessão")
	ErrAlreadyDecided = errors.New("o item já foi decidido")
	ErrHookGone       = errors.New("o terminal já assumiu este pedido")
	ErrSessionEnded   = errors.New("sessão encerrada")
	ErrBadRequest     = errors.New("pedido inválido")
	ErrTooMany        = errors.New("já existem pedidos demais esperando o dono nesta sessão")
	ErrBadDecision    = errors.New("decision deve ser aprovar ou negar")
	ErrAnswersNeeded  = errors.New("responder a pergunta exige answers (pergunta -> resposta)")
	// ErrCredencialSoPeloCartao: o pedido de credencial só se aprova gravando o valor pelo cartão (POST /v1/credenciais); aqui, só negar.
	ErrCredencialSoPeloCartao = errors.New("pedido de credencial se aprova digitando o valor no cartão; aqui só dá para recusar")
)

// Options configura o Service.
type Options struct {
	// Publish entrega eventos ao stream (/v1/events). Pode ser nil.
	Publish func(typ string, data any)
	// OnDecided é chamado depois de um item ser decidido pelo dono (aprovado ou negado). Pode ser nil.
	// O plano 04 usa para efetivar o pedido_orquestradora. Não pode bloquear.
	OnDecided func(it api.QueueItem)
	// OnAdded é chamado depois de um item novo entrar na fila (plano 57: o daemon avisa a mãe de uma executora). Não pode bloquear.
	OnAdded func(it api.QueueItem)
	// OnChanged (plano 19) é chamado, com a sessão dona, sempre que um item que prende uma ferramenta da sessão à espera do dono
	// (api.QueueItemPrendeSessao) entra na fila ou sai dela (decidido, expirado, fechado). O daemon reavalia o status da sessão.
	// Roda com a fila travada: não pode bloquear nem chamar a fila de volta (o daemon dispara numa goroutine).
	OnChanged func(sessionID string)
	// Timeout de espera pelo dono (padrão DefaultTimeout).
	Timeout time.Duration
	// Veto (plano 59B, opcional) responde ANTES de enfileirar, só para o papel planejar (leitura): "deny" nega na hora com a mensagem,
	// "allow" libera (escrita na pasta do esforço, leitura segura); "" não opina e o pedido segue para a fila do dono.
	Veto func(ctx context.Context, sessionID, tool string, input json.RawMessage, cwd string) (behavior, message string)
}

// Service é a fila "Precisa de você". Só o daemon escreve no SQLite (docs/STACK.md).
type Service struct {
	db  *sql.DB
	opt Options

	mu      sync.Mutex
	waiters map[string][]chan outcome // item → hooks esperando a decisão
	chat    map[string]bool           // plano 67a: itens que o ChatRunner segura (sem prazo; só ele e o dono os fecham)
	timers  map[string]*time.Timer
}

// outcome é a resposta devolvida a um hook em espera. behavior vazio = sem decisão (o terminal decide).
type outcome struct {
	behavior, message string
	extra             Extra // plano 67a: o que a decisão leva ao agente do chat (respostas, input editado, permissões)
}

// New cria o serviço sobre o banco já migrado.
func New(db *sql.DB, opt Options) *Service {
	if opt.Timeout <= 0 {
		opt.Timeout = DefaultTimeout
	}
	return &Service{db: db, opt: opt, waiters: map[string][]chan outcome{}, chat: map[string]bool{}, timers: map[string]*time.Timer{}}
}

const cols = `id,session_id,kind,command,risk,preview,status,reason,created_at,expires_at,decided_at,decided_by,decision_note`

func scan(sc interface{ Scan(...any) error }) (api.QueueItem, error) {
	var it api.QueueItem
	var exp, dec sql.NullString
	if err := sc.Scan(&it.ID, &it.SessionID, &it.Kind, &it.Command, &it.Risk, &it.Preview, &it.Status, &it.Reason,
		&it.CreatedAt, &exp, &dec, &it.DecidedBy, &it.Note); err != nil {
		return it, err
	}
	if exp.Valid {
		it.ExpiresAt = &exp.String
	}
	if dec.Valid {
		it.DecidedAt = &dec.String
	}
	return it, nil
}

func (s *Service) publish(typ string, it api.QueueItem) {
	if s.opt.Publish != nil {
		s.opt.Publish(typ, it)
	}
}

// IntegradoraParadaApos é a espera a partir da qual a permissão da integradora de um lote passa à frente na fila do dono (plano 73).
const IntegradoraParadaApos = 10 * time.Minute

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// ResetPending fecha, ao subir o daemon, os itens que ficaram pendentes: o hook que esperava
// morreu junto com o processo anterior, então ninguém mais recebe a decisão. Nunca aprova.
// Plano 18: o status "negado" é só o fechamento (o schema não tem "cancelado"); o motivo daemon_reiniciou
// diz que o dono não negou, a tela mostra "cancelado" e a sessão retomada recebe a mensagem para repetir
// a ação, o que cria um item novo e pendente (o índice de pendente igual só vale enquanto está pendente).
func (s *Service) ResetPending(ctx context.Context) (int64, error) {
	r, err := s.db.ExecContext(ctx, `UPDATE queue_item SET status='negado', reason=?, decided_at=? WHERE status='pendente'`,
		MotivoDaemonReiniciou, now())
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// Enqueue cria o item pendente. O mesmo pedido (mesma chave) ainda pendente na sessão não duplica:
// devolve o existente (created=false). Sessão inexistente ou encerrada é erro.
func (s *Service) Enqueue(ctx context.Context, sessionID string, r Request) (it api.QueueItem, created bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enqueueLocked(ctx, sessionID, r)
}

func (s *Service) enqueueLocked(ctx context.Context, sessionID string, r Request) (api.QueueItem, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return api.QueueItem{}, false, err
	}
	defer tx.Rollback()
	var ended sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT ended_at FROM session WHERE id=?`, sessionID).Scan(&ended); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return api.QueueItem{}, false, ErrNotFound
		}
		return api.QueueItem{}, false, err
	}
	if ended.Valid {
		return api.QueueItem{}, false, ErrSessionEnded
	}
	if r.Key == "" {
		r.Key = api.NewUUIDv7() // sem chave de repetição: nunca deduplica
	}
	var existing api.QueueItem
	row := tx.QueryRowContext(ctx, `SELECT `+cols+` FROM queue_item WHERE session_id=? AND dedupe_key=? AND status='pendente'`, sessionID, r.Key)
	if e, err := scan(row); err == nil {
		existing = e
		return existing, false, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return api.QueueItem{}, false, err
	}
	kind := r.Kind
	if kind == "" {
		kind = api.QueueAprovacao
	}
	it := api.QueueItem{ID: api.NewUUIDv7(), SessionID: sessionID, Kind: kind, Command: r.Command, Risk: r.Risk,
		Preview: r.Preview, Status: api.QueuePendente, CreatedAt: now()}
	expira := comPrazo(kind) && !r.SemPrazo // SemPrazo (plano 67a): pedido do chat espera o dono sem expirar
	if expira {
		e := time.Now().UTC().Add(s.opt.Timeout).Format(time.RFC3339)
		it.ExpiresAt = &e
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO queue_item(id,session_id,kind,command,risk,preview,status,reason,dedupe_key,created_at,expires_at)
VALUES (?,?,?,?,?,?, 'pendente','',?,?,?)`, it.ID, it.SessionID, it.Kind, it.Command, it.Risk, it.Preview, r.Key, it.CreatedAt, it.ExpiresAt); err != nil {
		return api.QueueItem{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return api.QueueItem{}, false, err
	}
	if r.OnCreated != nil {
		r.OnCreated(it)
	}
	if expira {
		id := it.ID
		s.timers[id] = time.AfterFunc(s.opt.Timeout, func() { s.expire(id) })
	}
	s.publish(api.EventQueueAdded, it)
	if s.opt.OnAdded != nil {
		s.opt.OnAdded(it)
	}
	s.mudouLocked(it)
	return it, true, nil
}

// Get devolve um item.
func (s *Service) Get(ctx context.Context, id string) (api.QueueItem, error) {
	it, err := scan(s.db.QueryRowContext(ctx, `SELECT `+cols+` FROM queue_item WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return it, ErrNotFound
	}
	return it, err
}

// List devolve os itens. statuses vazio = só pendentes; "all" = todos. Ordem: mais antigo primeiro.
func (s *Service) List(ctx context.Context, statuses []string) ([]api.QueueItem, error) {
	q := `SELECT ` + cols + ` FROM queue_item`
	var args []any
	all := false
	for _, st := range statuses {
		if st == "all" {
			all = true
		}
	}
	if len(statuses) == 0 {
		q += ` WHERE status='pendente'`
	} else if !all {
		ph := make([]string, 0, len(statuses))
		for _, st := range statuses {
			ph = append(ph, "?")
			args = append(args, st)
		}
		q += ` WHERE status IN (` + strings.Join(ph, ",") + `)`
	}
	// Plano 73: permissão pendente da integradora de um lote há mais de 10 min (ela trava o lote inteiro) sobe para o topo.
	q += ` ORDER BY CASE WHEN status='pendente' AND kind=? AND created_at<=? AND session_id IN (SELECT session_id FROM effort_session WHERE lote_n>0) THEN 0 ELSE 1 END, created_at, rowid`
	// rowid, não id: created_at tem resolução de segundo e o UUIDv7 não é monotônico dentro do mesmo milissegundo, então desempatar por id embaralhava a ordem de chegada (flake herdado da main)
	args = append(args, api.QueueAprovacao, time.Now().UTC().Add(-IntegradoraParadaApos).Format(time.RFC3339))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.QueueItem{}
	for rows.Next() {
		it, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// Decide aprova ou nega um item pendente. Transacional e idempotente: a mesma decisão repetida devolve
// o item como está; decisão diferente da registrada é ErrAlreadyDecided. Duas decisões simultâneas
// nunca passam as duas: a trava do serviço e o UPDATE condicional (status='pendente') garantem uma só.
func (s *Service) Decide(ctx context.Context, id, decision string) (api.QueueItem, error) {
	return s.DecideBy(ctx, id, decision, ByDono, "")
}

// ByDono é o decided_by das decisões do dono (clique no app, token mestre). A orquestradora grava "orquestradora:<id>".
const ByDono = "dono"

// DecideBy é Decide com o registro de quem decidiu e do motivo (plano 57). A conferência de quem PODE decidir é de quem chama:
// aqui só se grava.
func (s *Service) DecideBy(ctx context.Context, id, decision, by, note string) (api.QueueItem, error) {
	return s.DecideFull(ctx, id, decision, by, note, Extra{})
}

// DecideFull é DecideBy com o que só o chat usa (plano 67a): as respostas de uma pergunta, o input editado e as permissões
// a lembrar. Num item que não é do chat, Extra é ignorado.
func (s *Service) DecideFull(ctx context.Context, id, decision, by, note string, ex Extra) (api.QueueItem, error) {
	want := ""
	switch decision {
	case api.DecisaoAprovar:
		want = api.QueueAprovado
	case api.DecisaoNegar:
		want = api.QueueNegado
	default:
		return api.QueueItem{}, ErrBadDecision
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.decideLocked(ctx, id, want, by, note, ex)
}

func (s *Service) decideLocked(ctx context.Context, id, want, by, note string, ex Extra) (api.QueueItem, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return api.QueueItem{}, err
	}
	defer tx.Rollback()
	cur, err := scan(tx.QueryRowContext(ctx, `SELECT `+cols+` FROM queue_item WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return cur, ErrNotFound
	}
	if err != nil {
		return cur, err
	}
	if cur.Status != api.QueuePendente {
		if cur.Status == want && cur.Reason == MotivoDono && (cur.DecidedBy == by || (cur.DecidedBy == "" && by == ByDono)) {
			return cur, nil // repetição da mesma decisão de quem já decidiu (plano 97: vale também para a pergunta do chat, já fechada)
		}
		return cur, ErrAlreadyDecided
	}
	if cur.Kind == api.QueuePergunta && !s.chat[id] { // pergunta do terminal se responde no terminal; a do chat, pelo cartão
		return cur, ErrNotDecidable
	}
	if (cur.Kind == api.QueueAprovacao || cur.Kind == api.QueuePlano) && len(s.waiters[id]) == 0 {
		return cur, ErrHookGone // ninguém espera a resposta: aprovar aqui não chegaria ao agente
	}
	if cur.Kind == api.QueueCredencial && want == api.QueueAprovado && !ex.credencialSalva {
		return cur, ErrCredencialSoPeloCartao // aprovar sem gravar diria ao agente que o arquivo existe
	}
	if cur.Kind == api.QueuePergunta && want == api.QueueAprovado && len(ex.Answers) == 0 {
		return cur, ErrAnswersNeeded
	}
	at := now()
	res, err := tx.ExecContext(ctx, `UPDATE queue_item SET status=?, reason=?, decided_at=?, decided_by=?, decision_note=? WHERE id=? AND status='pendente'`,
		want, MotivoDono, at, by, note, id)
	if err != nil {
		return cur, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return cur, ErrAlreadyDecided
	}
	if err := tx.Commit(); err != nil {
		return cur, err
	}
	cur.Status, cur.Reason, cur.DecidedAt, cur.DecidedBy, cur.Note = want, MotivoDono, &at, by, note
	o := outcome{behavior: "allow", extra: ex}
	if want == api.QueueNegado {
		quem := "O dono negou"
		if by != ByDono {
			quem = "A orquestradora negou"
		}
		o = outcome{behavior: "deny", message: quem + " este pedido no Podium." + notaNaMensagem(note), extra: Extra{}}
	}
	s.releaseLocked(id, o)
	s.regraDecididaLocked(ctx, cur) // plano 106: resposta do dono a uma sugestão de regra
	s.publish(api.EventQueueDecided, cur)
	if want == api.QueueAprovado {
		s.sugerirLocked(ctx, cur)
	}
	if s.opt.OnDecided != nil {
		s.opt.OnDecided(cur)
	}
	s.mudouLocked(cur)
	return cur, nil
}

// mudouLocked avisa o daemon que a lista de pedidos pendentes da sessão mudou (plano 19). Exige s.mu.
func (s *Service) mudouLocked(it api.QueueItem) {
	if s.opt.OnChanged != nil && api.QueueItemPrendeSessao(it.Kind) {
		s.opt.OnChanged(it.SessionID)
	}
}

// releaseLocked entrega o resultado aos hooks em espera e apaga o timer. Exige s.mu.
func (s *Service) releaseLocked(id string, o outcome) {
	for _, ch := range s.waiters[id] {
		select {
		case ch <- o:
		default:
		}
	}
	delete(s.waiters, id)
	delete(s.chat, id)
	if t := s.timers[id]; t != nil {
		t.Stop()
		delete(s.timers, id)
	}
}

// closeLocked fecha um item pendente sem ser o dono (expiração, terminal, sessão encerrada).
func (s *Service) closeLocked(ctx context.Context, id, status, reason string, o outcome) {
	at := now()
	res, err := s.db.ExecContext(ctx, `UPDATE queue_item SET status=?, reason=?, decided_at=? WHERE id=? AND status='pendente'`, status, reason, at, id)
	if err != nil {
		log.Printf("podiumd: fila: não consegui fechar %s: %v", id, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return
	}
	s.releaseLocked(id, o)
	if it, err := scan(s.db.QueryRowContext(ctx, `SELECT `+cols+` FROM queue_item WHERE id=?`, id)); err == nil {
		s.publish(api.EventQueueDecided, it)
		s.mudouLocked(it)
	}
}

func (s *Service) expire(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked(ctx, id, api.QueueNegado, MotivoExpirou,
		outcome{behavior: "deny", message: "Expirou sem resposta do dono no Podium; pedido negado."})
}

// comPrazo diz se o item expira (e vale como negado) quando o dono não responde: aprovação e os dois pedidos ao dono.
func comPrazo(kind string) bool {
	return kind == api.QueueAprovacao || kind == api.QueuePedidoOrquestradora || kind == api.QueueVirarOrquestradora || kind == api.QueuePastaExterna || kind == api.QueueCredencial
}

type pendente struct{ id, kind, key string }

// pendingOf lista os pendentes da sessão. Sem incluiPedidos, o pedido_orquestradora e o virar_orquestradora ficam de fora: ele
// não depende de hook, então um PostToolUse/Stop da orquestradora não pode fechá-lo (nem aprová-lo).
func (s *Service) pendingOf(ctx context.Context, sessionID string, incluiPedidos bool) []pendente {
	q := `SELECT id, kind, dedupe_key FROM queue_item WHERE session_id=? AND status='pendente'`
	if !incluiPedidos {
		q += ` AND kind NOT IN ('` + api.QueuePedidoOrquestradora + `','` + api.QueueVirarOrquestradora + `','` + api.QueueAutomacao + `','` + api.QueuePastaExterna + `','` + api.QueueCredencial + `')`
	}
	rows, err := s.db.QueryContext(ctx, q, sessionID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []pendente
	for rows.Next() {
		var p pendente
		if rows.Scan(&p.id, &p.kind, &p.key) == nil {
			out = append(out, p)
		}
	}
	return out
}

// SessionEnded fecha como negado os pendentes de uma sessão que acabou (ninguém mais espera).
func (s *Service) SessionEnded(sessionID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.pendingOf(ctx, sessionID, true) {
		s.closeLocked(ctx, p.id, api.QueueNegado, MotivoSessaoEncerrada, outcome{})
	}
}

// Observed recebe todo hook que NÃO é PermissionRequest. Se o dono respondeu direto no terminal,
// o agente segue (PostToolUse) ou recusa (PermissionDenied) e o item pendente fecha com o motivo "terminal".
// Plano 220 (M11): o evento de ferramenta fecha só o pedido DAQUELA ferramenta (tool_name + tool_input do payload,
// mesma chave do pedido sem o cwd); com subagentes em paralelo, a ferramenta de B não some com o pedido de A.
// Pergunta (AskUserQuestion) fecha com qualquer AskUserQuestion da sessão: a resposta muda o tool_input.
// Evento de ferramenta sem tool_name não fecha nada (o item expira ou o Stop o fecha).
// Aproximação documentada: Stop/UserPromptSubmit com item ainda pendente = negado (fecha todos: o turno acabou).
func (s *Service) Observed(sessionID, event string, payload json.RawMessage) {
	status, porFerramenta := "", false
	switch event {
	case "PostToolUse", "PostToolUseFailure":
		status, porFerramenta = api.QueueAprovado, true
	case "PermissionDenied":
		status, porFerramenta = api.QueueNegado, true
	case "Stop", "StopFailure", "UserPromptSubmit":
		status = api.QueueNegado
	default:
		return
	}
	var p permissionPayload
	if porFerramenta {
		if json.Unmarshal(payload, &p) != nil || p.ToolName == "" {
			return
		}
	}
	match := keyOf(p.ToolName, p.ToolInput)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range s.pendingOf(ctx, sessionID, false) {
		if s.chat[it.id] {
			continue // o ChatRunner é a única autoridade sobre o pedido do chat: hook de outra ferramenta não o fecha
		}
		if porFerramenta && !chaveCasa(it.key, match) && !(it.kind == api.QueuePergunta && p.ToolName == "AskUserQuestion") {
			continue
		}
		s.closeLocked(ctx, it.id, status, MotivoTerminal, outcome{})
	}
}

type permissionPayload struct {
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
	Cwd       string          `json:"cwd"`
}

// Permission trata um PermissionRequest do Claude. Bloqueia até o dono decidir, a fila expirar ou ctx
// acabar (o hook morreu: o terminal assumiu). Devolve a linha JSON que o hook imprime em stdout
// ("" = sem decisão: o diálogo do terminal segue valendo). NUNCA devolve "allow" por conta própria:
// só uma decisão explícita do dono (Decide) aprova. Única exceção: o Options.Veto do papel planejar (plano 59B), que libera
// leitura segura e escrita na pasta do esforço e nega o resto sem incomodar o dono.
func (s *Service) Permission(ctx context.Context, sessionID string, payload json.RawMessage) string {
	var p permissionPayload
	if json.Unmarshal(payload, &p) != nil || p.ToolName == "" {
		return ""
	}
	if s.opt.Veto != nil {
		if b, msg := s.opt.Veto(ctx, sessionID, p.ToolName, p.ToolInput, p.Cwd); b == "allow" || b == "deny" {
			return decisionLine(outcome{behavior: b, message: msg})
		}
	}
	req := Classify(p.ToolName, p.ToolInput, p.Cwd)
	if s.regraPermite(ctx, req, p.ToolInput) { // plano 106: regra global que o dono aceitou
		log.Printf("podiumd: regra de permissão liberou %q", req.Command)
		return decisionLine(outcome{behavior: "allow"})
	}

	s.mu.Lock()
	it, _, err := s.enqueueLocked(ctx, sessionID, req)
	if err != nil {
		s.mu.Unlock()
		if !errors.Is(err, ErrSessionEnded) && !errors.Is(err, ErrNotFound) {
			log.Printf("podiumd: fila: %v", err)
		}
		return ""
	}
	if it.Kind != api.QueueAprovacao { // pergunta: aparece na fila, responde-se no terminal
		s.mu.Unlock()
		return ""
	}
	ch := make(chan outcome, 1)
	s.waiters[it.ID] = append(s.waiters[it.ID], ch)
	s.mu.Unlock()

	select {
	case o := <-ch:
		return decisionLine(o)
	case <-ctx.Done():
		s.mu.Lock()
		list := s.waiters[it.ID]
		for i, c := range list {
			if c == ch {
				s.waiters[it.ID] = append(list[:i:i], list[i+1:]...)
				break
			}
		}
		s.mu.Unlock()
		select { // a decisão pode ter chegado junto com o cancelamento
		case o := <-ch:
			return decisionLine(o)
		default:
		}
		return ""
	}
}

// notaNaMensagem anexa o motivo de quem negou (uma linha, até 300 caracteres) à mensagem que o agente lê.
func notaNaMensagem(note string) string {
	note = strings.Join(strings.Fields(note), " ")
	if r := []rune(note); len(r) > 300 {
		note = string(r[:300]) + "…"
	}
	if note == "" {
		return ""
	}
	return " Motivo: " + note
}

func decisionLine(o outcome) string {
	if o.behavior == "" {
		return ""
	}
	d := map[string]string{"behavior": o.behavior}
	if o.behavior == "deny" && o.message != "" {
		d["message"] = o.message
	}
	b, _ := json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PermissionRequest", "decision": d}})
	return string(b)
}
