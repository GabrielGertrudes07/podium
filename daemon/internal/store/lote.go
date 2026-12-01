package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
)

// Plano 73: lote numerado da integradora contínua.

// Lote é uma linha de integracao_lote.
type Lote struct {
	EffortID      string
	N             int
	PRs           string // JSON: [{"n":12,"plano":3,"sha":"..."}]
	SessaoID      string
	AbertoEm      string
	FechadoEm     string // vazio = aberto
	Resultado     string // mergeado | falhou | cancelado ("" = aberto)
	SHAFinal      string
	MergePedidoEm string // quando o dono (ou a preferência sempre) liberou o merge; vazio = ainda não
}

const colunasLote = `effort_id,n,prs,sessao_id,aberto_em,COALESCE(fechado_em,''),COALESCE(resultado,''),sha_final,COALESCE(merge_pedido_em,'')`

func varrerLote(row interface{ Scan(...any) error }) (Lote, error) {
	var l Lote
	err := row.Scan(&l.EffortID, &l.N, &l.PRs, &l.SessaoID, &l.AbertoEm, &l.FechadoEm, &l.Resultado, &l.SHAFinal, &l.MergePedidoEm)
	return l, err
}

// AbrirLote cria o próximo lote do esforço (n = maior + 1, no mesmo comando: a concorrência não repete número).
func (s *Store) AbrirLote(ctx context.Context, effortID, prsJSON, at string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `INSERT INTO integracao_lote(effort_id,n,prs,aberto_em)
		SELECT ?, COALESCE(MAX(n),0)+1, ?, ? FROM integracao_lote WHERE effort_id=? RETURNING n`, effortID, prsJSON, at, effortID).Scan(&n)
	return n, err
}

// VincularLote grava a sessão integradora no lote e o número do lote no vínculo da sessão com o esforço.
func (s *Store) VincularLote(ctx context.Context, effortID string, n int, sessionID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE integracao_lote SET sessao_id=? WHERE effort_id=? AND n=?`, sessionID, effortID, n); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE effort_session SET lote_n=? WHERE session_id=?`, n, sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

// TransferirLote passa o vínculo do lote aberto da integradora `de` para a sucessora `para` (rotação, plano 73d): o lote segue aberto
// e a sucessora vira a integradora dele. Repetir não muda nada; lote fechado não é tocado.
func (s *Store) TransferirLote(ctx context.Context, de, para string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	err = tx.QueryRowContext(ctx, `SELECT n FROM integracao_lote WHERE sessao_id=? AND fechado_em IS NULL ORDER BY n DESC LIMIT 1`, de).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE integracao_lote SET sessao_id=? WHERE sessao_id=? AND n=? AND fechado_em IS NULL`, para, de, n); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE effort_session SET lote_n=? WHERE session_id=?`, n, para); err != nil {
		return err
	}
	return tx.Commit()
}

// SucessoraDe devolve a sessão que nasceu da rotação de id (renewed_from), a mais antiga se houver mais de uma.
func (s *Store) SucessoraDe(ctx context.Context, id string) (string, bool, error) {
	var suc string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM session WHERE renewed_from=? ORDER BY created_at, id LIMIT 1`, id).Scan(&suc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return suc, err == nil, err
}

// LoteAberto devolve o lote ainda sem fechamento do esforço (no máximo um).
func (s *Store) LoteAberto(ctx context.Context, effortID string) (Lote, bool, error) {
	l, err := varrerLote(s.db.QueryRowContext(ctx, `SELECT `+colunasLote+` FROM integracao_lote WHERE effort_id=? AND fechado_em IS NULL ORDER BY n DESC LIMIT 1`, effortID))
	if errors.Is(err, sql.ErrNoRows) {
		return Lote{}, false, nil
	}
	return l, err == nil, err
}

// LoteDaSessao devolve o lote de que a sessão é integradora.
func (s *Store) LoteDaSessao(ctx context.Context, sessionID string) (Lote, bool, error) {
	l, err := varrerLote(s.db.QueryRowContext(ctx, `SELECT `+colunasLote+` FROM integracao_lote WHERE sessao_id=? AND sessao_id<>'' ORDER BY n DESC LIMIT 1`, sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return Lote{}, false, nil
	}
	return l, err == nil, err
}

// ListarLotes devolve os lotes do esforço, do mais novo ao mais antigo.
func (s *Store) ListarLotes(ctx context.Context, effortID string) ([]Lote, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+colunasLote+` FROM integracao_lote WHERE effort_id=? ORDER BY n DESC`, effortID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Lote
	for rows.Next() {
		l, err := varrerLote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// FecharLote grava o resultado (só uma vez: fechar de novo não muda o que já foi gravado).
func (s *Store) FecharLote(ctx context.Context, effortID string, n int, resultado, at string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE integracao_lote SET resultado=?, fechado_em=? WHERE effort_id=? AND n=? AND fechado_em IS NULL`, resultado, at, effortID, n)
	return err
}

// PedirMergeLote marca o merge como liberado e grava o sha do preflight. Devolve true só na primeira vez (idempotente).
func (s *Store) PedirMergeLote(ctx context.Context, effortID string, n int, sha, at string) (bool, error) {
	r, err := s.db.ExecContext(ctx, `UPDATE integracao_lote SET merge_pedido_em=?, sha_final=? WHERE effort_id=? AND n=? AND merge_pedido_em IS NULL`, at, sha, effortID, n)
	if err != nil {
		return false, err
	}
	k, _ := r.RowsAffected()
	return k > 0, nil
}

// DesfazerPedidoMerge limpa o pedido de merge quando o aviso à integradora não saiu, para a liberação poder repetir.
func (s *Store) DesfazerPedidoMerge(ctx context.Context, effortID string, n int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE integracao_lote SET merge_pedido_em=NULL WHERE effort_id=? AND n=? AND fechado_em IS NULL`, effortID, n)
	return err
}

// GravarShaLote guarda o sha do preflight completo sem liberar o merge (a pergunta ao dono ainda está aberta).
func (s *Store) GravarShaLote(ctx context.Context, effortID string, n int, sha string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE integracao_lote SET sha_final=? WHERE effort_id=? AND n=?`, sha, effortID, n)
	return err
}

func chavePRSegurado(pr int) string { return "pr_segurado:" + strconv.Itoa(pr) }

// SegurarPR tira (ou devolve) o PR dos lotes: ação do dono.
func (s *Store) SegurarPR(ctx context.Context, pr int, segurar bool) error {
	if segurar {
		return s.SetMeta(ctx, chavePRSegurado(pr), "1")
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM meta WHERE key=?`, chavePRSegurado(pr))
	return err
}

// PRSegurado diz se o dono segurou o PR.
func (s *Store) PRSegurado(ctx context.Context, pr int) bool {
	v, err := s.GetMeta(ctx, chavePRSegurado(pr))
	return err == nil && v == "1"
}
