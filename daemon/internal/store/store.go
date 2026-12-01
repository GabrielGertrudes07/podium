// Package store é o acesso ao SQLite (mesa.db). Só o daemon escreve; WAL; uma conexão
// (escritor único, sem "database is locked" entre goroutines do mesmo processo).
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver sem cgo
)

// ErrNotFound é devolvido quando o registro não existe.
var ErrNotFound = errors.New("não encontrado")

// ErrNotEnded: a operação só vale para sessão encerrada (Reopen). ErrEnded: a sessão já foi encerrada.
var (
	ErrNotEnded = errors.New("sessão não está encerrada")
	ErrEnded    = errors.New("sessão encerrada")
)

// Store envolve o *sql.DB.
type Store struct {
	db  *sql.DB
	dir string // diretório do banco ("" = memória)

	backupEnv ambienteBackup // relógio, espaço livre e checagem do backup diário (zero = reais; testes trocam)
}

// Open abre (criando) <dir>/mesa.db em modo WAL. dir ":memory:" abre banco em memória (testes).
func Open(dir string) (*Store, error) {
	var dsn, d string
	if dir == ":memory:" {
		dsn = "file::memory:?_pragma=foreign_keys(1)"
	} else {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("criar %s: %w", dir, err)
		}
		d = dir
		q := url.Values{}
		q.Add("_pragma", "journal_mode(WAL)")
		q.Add("_pragma", "busy_timeout(30000)") // o coletor de custo escreve no mesmo arquivo (plano 06)
		q.Add("_txlock", "immediate")
		q.Add("_pragma", "foreign_keys(1)")
		q.Add("_pragma", "synchronous(NORMAL)")
		dsn = "file:" + filepath.Join(dir, "mesa.db") + "?" + q.Encode()
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, dir: d}, nil
}

// DB expõe a conexão única do daemon para pacotes que guardam as próprias tabelas no mesmo banco
// (fila, plano 05). Só o daemon escreve: quem usa respeita as transações imediatas.
func (s *Store) DB() *sql.DB { return s.db }

// Close fecha o banco (faz checkpoint do WAL).
func (s *Store) Close() error { return s.db.Close() }

// Session é a linha da tabela session.
type Session struct {
	ID             string
	Title          string
	Subtitle       string
	Area           string
	Agent          string
	Model          string
	Effort         string
	Account        string
	Folder         string
	Status         string
	Orchestrator   bool
	ParentID       *string
	AgentSessionID string
	ContextTokens  int64
	CostUSD        float64
	CreatedAt      string
	UpdatedAt      string
	EndedAt        *string
	EndReason      string
	RenewedFrom    *string // plano 07: id da sessão de que esta nasceu (Renovar)
	Summary        string  // plano 07: resumo do Renovar ("" = sem resumo)
	FirstPrompt    string  // plano 07: primeiro pedido (já mascarado), indexado na busca
	StoppedReason  string  // plano 18: por que está parada ("" = não está parada ou não se sabe)
	StoppedAt      string  // plano 21: quando entrou em "parada" (RFC 3339 UTC; "" = não está parada)
	Concluded      bool    // plano 21: a filha reportou concluida=true e ainda não voltou a trabalhar
	// Plano 37: modos de abertura do Claude, registrados para o resume repetir. Lean = só o MCP do Podium
	// (sem os MCP do usuário); NoSkills = sem skills (--disable-slash-commands); Chrome = integração com o Chrome.
	Lean     bool
	NoSkills bool
	Chrome   bool
	// Plano 41: id da sessão de que este fork nasceu (nil = não é fork).
	ForkedFrom *string
	// Plano 58: motivo que a própria sessão deu ao virar orquestradora (tornar_orquestradora); "" = não foi ela.
	OrchestratorReason string
	// Plano 67a: modo da sessão, "terminal" (padrão) ou "chat". Vazio é lido como "terminal".
	Mode string
}

const sessionCols = `id,title,subtitle,area,agent,model,effort,account,folder,status,orchestrator,parent_id,
agent_session_id,context_tokens,cost_usd,created_at,updated_at,ended_at,end_reason,renewed_from,summary,first_prompt,stopped_reason,stopped_at,concluded,lean,no_skills,chrome,forked_from,orchestrator_reason,mode`

func scanSession(sc interface{ Scan(...any) error }) (Session, error) {
	var x Session
	var orch int
	var parent, ended, asid, renewed, summary, forked sql.NullString
	var concluded, lean, noSkills, chrome int
	err := sc.Scan(&x.ID, &x.Title, &x.Subtitle, &x.Area, &x.Agent, &x.Model, &x.Effort, &x.Account, &x.Folder, &x.Status,
		&orch, &parent, &asid, &x.ContextTokens, &x.CostUSD, &x.CreatedAt, &x.UpdatedAt, &ended, &x.EndReason,
		&renewed, &summary, &x.FirstPrompt, &x.StoppedReason, &x.StoppedAt, &concluded, &lean, &noSkills, &chrome, &forked, &x.OrchestratorReason, &x.Mode)
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	x.Orchestrator = orch != 0
	x.Concluded = concluded != 0
	x.Lean, x.NoSkills, x.Chrome = lean != 0, noSkills != 0, chrome != 0
	if parent.Valid {
		x.ParentID = &parent.String
	}
	if ended.Valid {
		x.EndedAt = &ended.String
	}
	x.AgentSessionID = asid.String
	if renewed.Valid {
		x.RenewedFrom = &renewed.String
	}
	x.Summary = summary.String
	if forked.Valid {
		x.ForkedFrom = &forked.String
	}
	return x, err
}

// InsertSession grava uma sessão nova. Se idemKey != "", grava junto (mesma transação) a chave de
// idempotência; se a chave já existe, devolve a sessão antiga com existed=true e não insere nada.
func (s *Store) InsertSession(ctx context.Context, x Session, idemKey, bodyHash string) (out Session, existed bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return x, false, err
	}
	defer tx.Rollback() //nolint:errcheck
	if idemKey != "" {
		var sid, h string
		err := tx.QueryRowContext(ctx, `SELECT session_id, body_hash FROM idempotency WHERE key = ?`, idemKey).Scan(&sid, &h)
		if err == nil {
			if h != bodyHash {
				return x, true, ErrIdemConflict
			}
			old, err := scanSession(tx.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM session WHERE id = ?`, sid))
			return old, true, err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return x, false, err
		}
	}
	if x.Mode == "" {
		x.Mode = "terminal"
	}
	if x.Status == "parada" && x.StoppedAt == "" {
		x.StoppedAt = x.CreatedAt // plano 21: a sessão nasce parada; o relógio do aviso de parada começa aqui
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO session(`+sessionCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		x.ID, x.Title, x.Subtitle, x.Area, x.Agent, x.Model, x.Effort, x.Account, x.Folder, x.Status, boolInt(x.Orchestrator),
		x.ParentID, nullStr(x.AgentSessionID), x.ContextTokens, x.CostUSD, x.CreatedAt, x.UpdatedAt, x.EndedAt, x.EndReason,
		x.RenewedFrom, nullStr(x.Summary), x.FirstPrompt, x.StoppedReason, x.StoppedAt, boolInt(x.Concluded), boolInt(x.Lean), boolInt(x.NoSkills), boolInt(x.Chrome), x.ForkedFrom, x.OrchestratorReason, x.Mode)
	if err != nil {
		return x, false, err
	}
	if idemKey != "" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO idempotency(key, body_hash, session_id, created_at) VALUES (?,?,?,?)`,
			idemKey, bodyHash, x.ID, x.CreatedAt); err != nil {
			return x, false, err
		}
	}
	return x, false, tx.Commit()
}

// ForgetIdempotency solta a chave de idempotência de uma sessão cujo launch falhou de vez (nada foi iniciado):
// sem isso, repetir a chave devolveria a sessão morta como se tivesse dado certo.
func (s *Store) ForgetIdempotency(ctx context.Context, sessionID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM idempotency WHERE session_id = ?`, sessionID)
	return err
}

// ErrIdemConflict: a chave de idempotência já foi usada com outro corpo.
var ErrIdemConflict = errors.New("idempotency_conflict")

// GetSession lê uma sessão.
func (s *Store) GetSession(ctx context.Context, id string) (Session, error) {
	return scanSession(s.db.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM session WHERE id = ?`, id))
}

// ListSessions devolve todas, da mais nova para a mais antiga (UUID v7 ordena por tempo).
func (s *Store) ListSessions(ctx context.Context) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sessionCols+` FROM session ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ListAlive devolve as sessões sem ended_at (as que devem voltar após reinício do daemon).
func (s *Store) ListAlive(ctx context.Context) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sessionCols+` FROM session WHERE ended_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SetStatus grava o status derivado (o que a API mostra com o daemon parado). reason é o motivo da parada
// (plano 18): só vale com status "parada"; em qualquer outro status o motivo é limpo.
func (s *Store) SetStatus(ctx context.Context, id, status, reason, now string) error {
	if status != "parada" {
		reason = ""
	}
	// Guarda de ended_at: evento atrasado (hook, timer, rollout) nunca ressuscita sessão encerrada.
	r, err := s.db.ExecContext(ctx, `UPDATE session SET
		stopped_at = CASE WHEN ? <> 'parada' THEN '' WHEN status = 'parada' THEN stopped_at ELSE ? END,
		status = ?, stopped_reason = ?, updated_at = ? WHERE id = ? AND ended_at IS NULL`, status, now, status, reason, now, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		if _, err := s.GetSession(ctx, id); err != nil {
			return err
		}
		return ErrEnded
	}
	return nil
}

// RestartStop (plano 62) troca o motivo de uma sessão que já estava parada e reinicia o relógio da parada:
// a espera por tarefa de segundo plano acabou e a sessão parou de verdade agora.
func (s *Store) RestartStop(ctx context.Context, id, reason, now string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE session SET stopped_reason = ?, stopped_at = ?, updated_at = ?
		WHERE id = ? AND ended_at IS NULL AND status = 'parada'`, reason, now, now, id)
	return err
}

// SetStoppedReason troca só o motivo da parada de uma sessão parada (plano 18).
func (s *Store) SetStoppedReason(ctx context.Context, id, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE session SET stopped_reason = ? WHERE id = ? AND ended_at IS NULL AND status = 'parada'`, reason, id)
	return err
}

// CountEventsSince conta os eventos de um tipo gravados na sessão a partir de since (RFC 3339 UTC).
func (s *Store) CountEventsSince(ctx context.Context, sessionID, typ, since string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM session_event WHERE session_id = ? AND type = ? AND at >= ?`, sessionID, typ, since).Scan(&n)
	return n, err
}

// SetAgentSessionID guarda o id da conversa no agente (necessário ao resume do Codex).
func (s *Store) SetAgentSessionID(ctx context.Context, id, asid, now string) error {
	return s.exec1(ctx, `UPDATE session SET agent_session_id = ?, updated_at = ? WHERE id = ?`, asid, now, id)
}

// SetStats grava o custo e o contexto da sessão (vindos do coletor de custo). Não mexe em updated_at:
// gasto novo não é atividade do agente.
func (s *Store) SetStats(ctx context.Context, id string, costUSD float64, contextTokens int64) error {
	return s.exec1(ctx, `UPDATE session SET cost_usd = ?, context_tokens = ? WHERE id = ?`, costUSD, contextTokens, id)
}

// Rename troca o título.
func (s *Store) Rename(ctx context.Context, id, title, now string) error {
	return s.exec1(ctx, `UPDATE session SET title = ?, updated_at = ? WHERE id = ?`, title, now, id)
}

// SetOrchestrator liga ou desliga a marca de orquestradora.
func (s *Store) SetOrchestrator(ctx context.Context, id string, on bool, now string) error {
	v := 0
	if on {
		v = 1
	}
	// desmarcar (ou marcar à mão) apaga o motivo: ele só vale para quem se marcou sozinha (plano 58)
	return s.exec1(ctx, `UPDATE session SET orchestrator = ?, orchestrator_reason = '', updated_at = ? WHERE id = ?`, v, now, id)
}

// SetOrchestratorAuto marca a sessão como orquestradora por decisão dela mesma (tornar_orquestradora), guardando o motivo.
func (s *Store) SetOrchestratorAuto(ctx context.Context, id, reason, now string) error {
	return s.exec1(ctx, `UPDATE session SET orchestrator = 1, orchestrator_reason = ?, updated_at = ? WHERE id = ?`, reason, now, id)
}

// HasIdempotencyKey diz se a chave já criou uma sessão (a repetição devolve a antiga, sem regras novas).
func (s *Store) HasIdempotencyKey(ctx context.Context, key string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM idempotency WHERE key = ?`, key).Scan(&n)
	return n > 0, err
}

// EhRevisoraAutomatica diz se a sessão foi aberta pela revisão automática de PR: o marcador que já existe é a chave de
// idempotência "revisao-<pr>-<sha>" gravada na criação (session/revisao.go). Erro conta como não.
func (s *Store) EhRevisoraAutomatica(ctx context.Context, id string) bool {
	var n int
	return s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM idempotency WHERE session_id = ? AND key LIKE 'revisao-%'`, id).Scan(&n) == nil && n > 0
}

// MarkEnded marca encerrada (idempotente: só preenche se ainda estava viva). Devolve se mudou.
func (s *Store) MarkEnded(ctx context.Context, id, reason, now string) (bool, error) {
	return s.MarkEndedWith(ctx, id, reason, "", now)
}

// MarkEndedWith é o MarkEnded que mantém um motivo (stopped_reason) na sessão encerrada: plano 29, a filha
// que concluiu e se fechou sozinha fica com "concluido" para o cliente e a mãe saberem por quê.
func (s *Store) MarkEndedWith(ctx context.Context, id, reason, stoppedReason, now string) (bool, error) {
	r, err := s.db.ExecContext(ctx, `UPDATE session SET status = 'encerrada', stopped_reason = ?, stopped_at = '', ended_at = ?, end_reason = ?, updated_at = ?
		WHERE id = ? AND ended_at IS NULL`, stoppedReason, now, reason, now, id)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n > 0, nil
}

// Reopen tira a sessão de "encerrada" (resume), opcionalmente trocando a conta.
// Só reabre sessão encerrada, de forma atômica: dois resumes simultâneos não passam os dois.
func (s *Store) Reopen(ctx context.Context, id, account, now string) error {
	r, err := s.db.ExecContext(ctx, `UPDATE session SET status = 'parada', stopped_at = ?, concluded = 0, ended_at = NULL, end_reason = '',
		account = CASE WHEN ? = '' THEN account ELSE ? END, updated_at = ? WHERE id = ? AND ended_at IS NOT NULL`, now, account, account, now, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		if _, err := s.GetSession(ctx, id); err != nil {
			return err
		}
		return ErrNotEnded
	}
	return nil
}

// SetAccount troca a conta gravada da sessão (plano 52: desfaz a troca quando a retomada na conta nova falhou).
func (s *Store) SetAccount(ctx context.Context, id, account, now string) error {
	return s.exec1(ctx, `UPDATE session SET account = ?, updated_at = ? WHERE id = ?`, account, now, id)
}

// SetMode troca o modo da sessão (terminal | chat; plano 67a). O CHECK da tabela recusa outro valor.
func (s *Store) SetMode(ctx context.Context, id, mode, now string) error {
	return s.exec1(ctx, `UPDATE session SET mode = ?, updated_at = ? WHERE id = ?`, mode, now, id)
}

// SetModelEffort troca o modelo e o esforço gravados da sessão (plano 88); o próximo lançamento (--resume) usa os novos.
func (s *Store) SetModelEffort(ctx context.Context, id, model, effort, now string) error {
	return s.exec1(ctx, `UPDATE session SET model = ?, effort = ?, updated_at = ? WHERE id = ?`, model, effort, now, id)
}

func (s *Store) exec1(ctx context.Context, q string, args ...any) error {
	r, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddEvent registra um evento da sessão (hook, status, ciclo de vida) para auditoria e linha do tempo.
func (s *Store) AddEvent(ctx context.Context, sessionID, typ, data, at string) error {
	if strings.TrimSpace(data) == "" {
		data = "{}"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO session_event(session_id, at, type, data) VALUES (?,?,?,?)`, sessionID, at, typ, data)
	return err
}

// HasEvent diz se a sessão já registrou um evento desse tipo.
func (s *Store) HasEvent(ctx context.Context, sessionID, typ string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM session_event WHERE session_id = ? AND type = ?`, sessionID, typ).Scan(&n)
	return n > 0, err
}

// AddEventID é o AddEvent que devolve o id da linha (chave de idempotência dos avisos às mães, plano 21).
func (s *Store) AddEventID(ctx context.Context, sessionID, typ, data, at string) (int64, error) {
	if strings.TrimSpace(data) == "" {
		data = "{}"
	}
	r, err := s.db.ExecContext(ctx, `INSERT INTO session_event(session_id, at, type, data) VALUES (?,?,?,?)`, sessionID, at, typ, data)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// SessionEvent é uma linha de session_event.
type SessionEvent struct {
	ID   int64
	At   string
	Type string
	Data string
}

// Events lista os eventos de uma sessão em ordem.
func (s *Store) Events(ctx context.Context, sessionID string) ([]SessionEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, at, type, data FROM session_event WHERE session_id = ? ORDER BY id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionEvent
	for rows.Next() {
		var e SessionEvent
		if err := rows.Scan(&e.ID, &e.At, &e.Type, &e.Data); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SetMeta e GetMeta guardam pares chave/valor (ex.: instante do último shutdown limpo).
func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO meta(key,value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) GetMeta(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// ListMetaPrefix devolve os pares da meta cuja chave começa com prefixo (plano 104: lotes de avisos pendentes).
func (s *Store) ListMetaPrefix(ctx context.Context, prefixo string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM meta WHERE substr(key, 1, ?) = ?`, len(prefixo), prefixo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// Now é o instante atual em RFC 3339 UTC.
func Now() string { return time.Now().UTC().Format(time.RFC3339) }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
