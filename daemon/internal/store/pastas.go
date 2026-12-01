package store

import (
	"context"
	"database/sql"
	"errors"
)

// Plano 99: raízes de repositório que o dono aprovou para a orquestradora abrir executoras fora da pasta dela. Só o daemon escreve.

// PastaAprovada é uma raiz (caminho canônico, sem links simbólicos) aprovada pelo dono.
type PastaAprovada struct {
	Root       string `json:"root"`
	ApprovedAt string `json:"approved_at"`
	ApprovedBy string `json:"approved_by"`
	SessionID  string `json:"session_id"` // a orquestradora que pediu (informativo; a aprovação vale para qualquer uma)
}

// AprovarPasta grava (ou mantém) a raiz como aprovada. Repetir não muda a data original.
func (s *Store) AprovarPasta(ctx context.Context, root, by, sessionID, now string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO pasta_aprovada(root,approved_at,approved_by,session_id) VALUES (?,?,?,?)
		ON CONFLICT(root) DO NOTHING`, root, now, by, sessionID)
	return err
}

// PastaEstaAprovada diz se a raiz exata está aprovada.
func (s *Store) PastaEstaAprovada(ctx context.Context, root string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM pasta_aprovada WHERE root=?`, root).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// ListarPastasAprovadas devolve as raízes aprovadas, da mais antiga para a mais nova.
func (s *Store) ListarPastasAprovadas(ctx context.Context) ([]PastaAprovada, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT root,approved_at,approved_by,session_id FROM pasta_aprovada ORDER BY approved_at, root`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PastaAprovada{}
	for rows.Next() {
		var p PastaAprovada
		if err := rows.Scan(&p.Root, &p.ApprovedAt, &p.ApprovedBy, &p.SessionID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// RevogarPasta tira a aprovação. Devolve false se a raiz não estava aprovada.
func (s *Store) RevogarPasta(ctx context.Context, root string) (bool, error) {
	r, err := s.db.ExecContext(ctx, `DELETE FROM pasta_aprovada WHERE root=?`, root)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}
