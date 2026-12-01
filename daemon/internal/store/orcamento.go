package store

import (
	"context"
	"database/sql"
	"errors"
)

// Plano 59A: orçamento por sessão e marcas de aviso. Só o daemon escreve.

// Budget é o orçamento em US$ de uma sessão (só o custo próprio). BaseUSD é o que o dono definiu: a orquestradora
// só sobe até BaseUSD × tolerância sem pedir a ele.
type Budget struct {
	SessionID string
	BudgetUSD float64
	BaseUSD   float64
	UpdatedAt string
}

// SetBudget grava (ou troca) o orçamento da sessão e rearma os avisos de orçamento (apaga as marcas "budget_*").
// base=true também troca a base (decisão do dono); false mantém a base (ajuste dentro da tolerância).
func (s *Store) SetBudget(ctx context.Context, id string, usd float64, base bool, now string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	var old float64
	err = tx.QueryRowContext(ctx, `SELECT base_usd FROM session_budget WHERE session_id=?`, id).Scan(&old)
	baseNova := usd
	if err == nil && !base {
		baseNova = old
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO session_budget(session_id,budget_usd,base_usd,updated_at) VALUES (?,?,?,?)
		ON CONFLICT(session_id) DO UPDATE SET budget_usd=excluded.budget_usd, base_usd=excluded.base_usd, updated_at=excluded.updated_at`,
		id, usd, baseNova, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_guard_flag WHERE session_id=? AND substr(kind,1,7)='budget_'`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// GetBudget devolve o orçamento da sessão (ErrNotFound se não tem).
func (s *Store) GetBudget(ctx context.Context, id string) (Budget, error) {
	b := Budget{SessionID: id}
	err := s.db.QueryRowContext(ctx, `SELECT budget_usd,base_usd,updated_at FROM session_budget WHERE session_id=?`, id).Scan(&b.BudgetUSD, &b.BaseUSD, &b.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	return b, err
}

// DeleteBudget tira o orçamento e as marcas "budget_*" da sessão.
func (s *Store) DeleteBudget(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_budget WHERE session_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_guard_flag WHERE session_id=? AND substr(kind,1,7)='budget_'`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// SetFlag marca que o aviso "kind" foi entregue (idempotente: a primeira marca vale).
func (s *Store) SetFlag(ctx context.Context, id, kind, at string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO session_guard_flag(session_id,kind,at) VALUES (?,?,?)`, id, kind, at)
	return err
}

// Flags devolve as marcas da sessão (kind → quando).
func (s *Store) Flags(ctx context.Context, id string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kind,at FROM session_guard_flag WHERE session_id=?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, a string
		if err := rows.Scan(&k, &a); err != nil {
			return nil, err
		}
		out[k] = a
	}
	return out, rows.Err()
}

// ClearFlags apaga as marcas da sessão cujo kind começa por prefix (rearma o aviso).
func (s *Store) ClearFlags(ctx context.Context, id, prefix string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM session_guard_flag WHERE session_id=? AND substr(kind,1,?)=?`, id, len(prefix), prefix)
	return err
}

// ClearFlag apaga uma marca exata da sessão (plano 64: a marca pendente do aviso no meio do turno).
func (s *Store) ClearFlag(ctx context.Context, id, kind string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM session_guard_flag WHERE session_id=? AND kind=?`, id, kind)
	return err
}
