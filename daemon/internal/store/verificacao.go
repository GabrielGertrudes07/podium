package store

import (
	"context"
	"database/sql"
	"errors"
)

// Verificacao é uma linha de verificacao_pronto (plano 94): o resultado da checagem mecânica do "Pronto quando" de uma executora.
type Verificacao struct {
	ID        int64
	SessionID string
	EffortID  string
	PlanN     int
	Chave     string
	Status    string // passou | falhou | nao_verificavel
	Data      string // JSON de api.VerificacaoPronto
	At        string
}

// AddVerificacao grava o resultado. A mesma (sessão, chave) não grava de novo (novo=false): o relato repetido não vira outra rodada.
func (s *Store) AddVerificacao(ctx context.Context, v Verificacao) (id int64, novo bool, err error) {
	r, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO verificacao_pronto(session_id, effort_id, plan_n, chave, status, data, at) VALUES (?,?,?,?,?,?,?)`,
		v.SessionID, v.EffortID, v.PlanN, v.Chave, v.Status, v.Data, v.At)
	if err != nil {
		return 0, false, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return 0, false, nil
	}
	id, err = r.LastInsertId()
	return id, true, err
}

// TemVerificacao diz se (sessão, chave) já foi verificada (ou está reservada por AddVerificacao).
func (s *Store) TemVerificacao(ctx context.Context, sessionID, chave string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM verificacao_pronto WHERE session_id=? AND chave=?`, sessionID, chave).Scan(&n)
	return n > 0, err
}

// UltimaVerificacaoDoPlano devolve a verificação mais recente do plano n do esforço (ErrNotFound se nunca houve).
func (s *Store) UltimaVerificacaoDoPlano(ctx context.Context, effortID string, n int) (Verificacao, error) {
	var v Verificacao
	err := s.db.QueryRowContext(ctx, `SELECT id, session_id, effort_id, plan_n, chave, status, data, at FROM verificacao_pronto WHERE effort_id=? AND plan_n=? ORDER BY id DESC LIMIT 1`,
		effortID, n).Scan(&v.ID, &v.SessionID, &v.EffortID, &v.PlanN, &v.Chave, &v.Status, &v.Data, &v.At)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}
