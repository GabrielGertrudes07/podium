package store

import "context"

// SetLab liga o laboratório de economia de tokens na sessão (plano 23). Idempotente. Sessão inexistente: ErrNotFound.
func (s *Store) SetLab(ctx context.Context, id, now string) error {
	r, err := s.db.ExecContext(ctx, `INSERT INTO session_lab(session_id, created_at) SELECT id, ? FROM session WHERE id = ?
		ON CONFLICT(session_id) DO NOTHING`, now, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		var one int
		if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM session_lab WHERE session_id = ?`, id).Scan(&one); err != nil {
			return ErrNotFound
		}
	}
	return nil
}

// IsLab diz se a sessão tem o laboratório ligado. Erro de leitura conta como desligado: o laboratório nunca bloqueia o lançamento.
func (s *Store) IsLab(ctx context.Context, id string) bool {
	var one int
	return s.db.QueryRowContext(ctx, `SELECT 1 FROM session_lab WHERE session_id = ?`, id).Scan(&one) == nil
}
