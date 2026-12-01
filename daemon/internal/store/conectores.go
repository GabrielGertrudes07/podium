package store

import (
	"context"
	"database/sql"
	"errors"
)

// Plano 25: conectores (MCP) que o dono LIGOU em cada sessão. Só o daemon escreve. Sem linha = desligado.

// ConectorLigado é um conector ligado numa sessão.
type ConectorLigado struct {
	ID     string // conn_id estável (ver conectores.ID)
	Nome   string // nome que o Claude Code usa ("claude.ai Slack", "loja", ...)
	Origem string // claude.ai | usuario | projeto | plugin
	Tipo   string // stdio | remoto
	Ref    string // hash curto do alvo do remoto (conectores.Ref); NUNCA a URL, o comando, env ou header: podem ter segredo
}

// LigarConector grava (ou atualiza) o conector como ligado na sessão.
func (s *Store) LigarConector(ctx context.Context, sessionID string, c ConectorLigado, now string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO session_connector(session_id,conn_id,nome,origem,tipo,alvo,created_at) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(session_id,conn_id) DO UPDATE SET nome=excluded.nome, origem=excluded.origem, tipo=excluded.tipo, alvo=excluded.alvo`,
		sessionID, c.ID, c.Nome, c.Origem, c.Tipo, c.Ref, now)
	return err
}

// DesligarConector apaga a linha. Devolve false se o conector já estava desligado.
func (s *Store) DesligarConector(ctx context.Context, sessionID, connID string) (bool, error) {
	r, err := s.db.ExecContext(ctx, `DELETE FROM session_connector WHERE session_id=? AND conn_id=?`, sessionID, connID)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

// ConectoresLigados lista os ligados da sessão, na ordem em que foram ligados.
func (s *Store) ConectoresLigados(ctx context.Context, sessionID string) ([]ConectorLigado, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT conn_id,nome,origem,tipo,alvo FROM session_connector WHERE session_id=? ORDER BY created_at, conn_id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConectorLigado
	for rows.Next() {
		var c ConectorLigado
		if err := rows.Scan(&c.ID, &c.Nome, &c.Origem, &c.Tipo, &c.Ref); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ConectorLigadoDe devolve um conector ligado da sessão (ok=false se está desligado).
func (s *Store) ConectorLigadoDe(ctx context.Context, sessionID, connID string) (ConectorLigado, bool, error) {
	var c ConectorLigado
	err := s.db.QueryRowContext(ctx, `SELECT conn_id,nome,origem,tipo,alvo FROM session_connector WHERE session_id=? AND conn_id=?`, sessionID, connID).
		Scan(&c.ID, &c.Nome, &c.Origem, &c.Tipo, &c.Ref)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}
