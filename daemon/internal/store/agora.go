package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Plano 177: leituras do cartão "Agora" (GET /v1/sessions/{id}/agora). Só leitura.

// LastEventOfTypes devolve o evento mais novo da sessão entre os tipos dados (ok=false se não há nenhum).
func (s *Store) LastEventOfTypes(ctx context.Context, sessionID string, types ...string) (SessionEvent, bool, error) {
	var e SessionEvent
	if len(types) == 0 {
		return e, false, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(types)), ",")
	args := []any{sessionID}
	for _, t := range types {
		args = append(args, t)
	}
	err := s.db.QueryRowContext(ctx, `SELECT id, at, type, data FROM session_event WHERE session_id = ? AND type IN (`+ph+`) ORDER BY id DESC LIMIT 1`, args...).
		Scan(&e.ID, &e.At, &e.Type, &e.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return e, false, nil
	}
	return e, err == nil, err
}

// DuracoesPlanos devolve, em segundos, quanto levaram as executoras de plano já concluídas e encerradas do modelo dado (as mais recentes
// primeiro, no máximo limit). É a base do "costuma levar X a Y" do cartão Agora: sem histórico, a lista vem vazia.
func (s *Store) DuracoesPlanos(ctx context.Context, model string, limit int) ([]int64, error) {
	if limit < 1 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `SELECT x.created_at, x.ended_at FROM effort_session es JOIN session x ON x.id = es.session_id
		WHERE es.plan_n > 0 AND es.papel = 'executar' AND x.model = ? AND x.concluded = 1 AND x.ended_at IS NOT NULL
		ORDER BY x.ended_at DESC LIMIT ?`, model, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var c, e string
		if err := rows.Scan(&c, &e); err != nil {
			return nil, err
		}
		tc, err1 := time.Parse(time.RFC3339, c)
		te, err2 := time.Parse(time.RFC3339, e)
		if err1 != nil || err2 != nil || !te.After(tc) {
			continue
		}
		out = append(out, int64(te.Sub(tc).Seconds()))
	}
	return out, rows.Err()
}
