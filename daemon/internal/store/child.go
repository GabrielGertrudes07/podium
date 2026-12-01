package store

import (
	"context"
	"database/sql"
	"errors"
)

// Plano 21: eventos que o daemon registra para a mãe quando uma filha muda de estado, para de vez ou
// reporta etapa. A tabela child_event é a fonte; o cursor por orquestradora (child_cursor) diz até onde a
// mãe já recebeu.

// Tipos de child_event.
const (
	ChildState      = "child_state"      // a filha virou parada, precisa_voce ou encerrada
	ChildStalled    = "child_stalled"    // parada há mais de N min sem ter reportado concluida
	ChildReport     = "child_report"     // a própria filha reportou etapa (reportar_status)
	ChildPermission = "child_permission" // plano 57: a filha pediu permissão (a mãe decide ou encaminha ao dono)
	ChildSignal     = "child_signal"     // plano 57: o processo da filha morreu por sinal externo (143/137); retomada ou não
	ChildEffort     = "child_effort"     // plano 59B: o esforço mudou de estado (plano entregue, aprovado, ajustado, recusado…)
)

// ChildEvent é uma linha de child_event.
type ChildEvent struct {
	ID       int64
	ParentID string
	ChildID  string
	Kind     string
	Key      string
	At       string
	Data     string // JSON
}

// AddChildEvent grava o evento. A chave (key) é única por mãe: gravar de novo a mesma chave não duplica
// (inserted=false). Reinício do daemon no meio também não duplica: a chave é derivada do dado persistido.
func (s *Store) AddChildEvent(ctx context.Context, parent, child, kind, key, at, data string) (id int64, inserted bool, err error) {
	if data == "" {
		data = "{}"
	}
	r, err := s.db.ExecContext(ctx, `INSERT INTO child_event(parent_id, child_id, kind, key, at, data) VALUES (?,?,?,?,?,?)
		ON CONFLICT(parent_id, key) DO NOTHING`, parent, child, kind, key, at, data)
	if err != nil {
		return 0, false, err
	}
	n, _ := r.RowsAffected()
	if n == 0 {
		return 0, false, nil
	}
	id, err = r.LastInsertId()
	return id, true, err
}

// ChildEventsAfter lista os eventos da mãe com id > after, em ordem, no máximo limit.
func (s *Store) ChildEventsAfter(ctx context.Context, parent string, after int64, limit int) ([]ChildEvent, error) {
	return childEventsAfter(ctx, s.db, parent, after, limit)
}

type queryer interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

func childEventsAfter(ctx context.Context, q queryer, parent string, after int64, limit int) ([]ChildEvent, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, parent_id, child_id, kind, key, at, data FROM child_event
		WHERE parent_id = ? AND id > ? ORDER BY id LIMIT ?`, parent, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChildEvent
	for rows.Next() {
		var e ChildEvent
		if err := rows.Scan(&e.ID, &e.ParentID, &e.ChildID, &e.Kind, &e.Key, &e.At, &e.Data); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ConsumeChildEvents devolve os eventos novos da mãe (id acima do cursor dela) e avança o cursor até o
// último devolvido, na mesma transação: dois consumidores simultâneos nunca recebem o mesmo evento.
func (s *Store) ConsumeChildEvents(ctx context.Context, parent string, limit int) (events []ChildEvent, cursor int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	err = tx.QueryRowContext(ctx, `SELECT last_id FROM child_cursor WHERE parent_id = ?`, parent).Scan(&cursor)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, 0, err
	}
	events, err = childEventsAfter(ctx, tx, parent, cursor, limit)
	if err != nil {
		return nil, 0, err
	}
	if len(events) == 0 {
		return nil, cursor, nil
	}
	cursor = events[len(events)-1].ID
	if _, err := tx.ExecContext(ctx, `INSERT INTO child_cursor(parent_id, last_id) VALUES (?,?)
		ON CONFLICT(parent_id) DO UPDATE SET last_id = excluded.last_id`, parent, cursor); err != nil {
		return nil, 0, err
	}
	return events, cursor, tx.Commit()
}

// SetConcluded marca (ou desmarca) que a filha reportou concluida=true.
func (s *Store) SetConcluded(ctx context.Context, id string, v bool) error {
	return s.exec1(ctx, `UPDATE session SET concluded = ? WHERE id = ? AND ended_at IS NULL`, boolInt(v), id)
}

// StalledCandidates devolve as filhas vivas paradas desde antes de cutoff (RFC 3339 UTC) que não
// reportaram concluida. Sessão antiga sem stopped_at usa updated_at. background=false: as paradas de verdade
// (fim de turno etc.); background=true (plano 62): as que esperam tarefa de segundo plano, com o teto próprio.
func (s *Store) StalledCandidates(ctx context.Context, cutoff string, background bool) ([]Session, error) {
	op := "<>"
	if background {
		op = "="
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+sessionCols+` FROM session
		WHERE parent_id IS NOT NULL AND ended_at IS NULL AND status = 'parada' AND concluded = 0
		AND stopped_reason `+op+` 'background'
		AND COALESCE(NULLIF(stopped_at, ''), updated_at) <= ?`, cutoff)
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

// ChildCursor devolve até onde a mãe já recebeu (último child_event.id entregue); 0 se nunca leu.
func (s *Store) ChildCursor(ctx context.Context, parent string) (int64, error) {
	var c int64
	err := s.db.QueryRowContext(ctx, `SELECT last_id FROM child_cursor WHERE parent_id = ?`, parent).Scan(&c)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return c, err
}

// ConcludedCandidates (plano 29) devolve as filhas vivas, paradas desde antes de cutoff (RFC 3339 UTC), que
// reportaram concluida=true e não voltaram a trabalhar: as que devem se encerrar sozinhas.
func (s *Store) ConcludedCandidates(ctx context.Context, cutoff string) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sessionCols+` FROM session
		WHERE parent_id IS NOT NULL AND orchestrator = 0 AND ended_at IS NULL AND status = 'parada' AND concluded = 1
		AND COALESCE(NULLIF(stopped_at, ''), updated_at) <= ?`, cutoff)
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

// ChildApproval devolve a política da orquestradora para aprovar pedidos das filhas ("" = padrão; plano 57).
func (s *Store) ChildApproval(ctx context.Context, id string) (string, error) {
	var p string
	err := s.db.QueryRowContext(ctx, `SELECT child_approval FROM session WHERE id=?`, id).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return p, err
}
