package store

import (
	"context"
	"database/sql"
	"errors"
)

// Estados de um pedido (plano 178), do mais atrasado ao mais adiantado. Quem calcula é o pacote pedidos; aqui só se guarda.
const (
	PedidoAnotado  = "anotado"
	PedidoEmPlano  = "em_plano"
	PedidoPRAberto = "pr_aberto"
	PedidoMergeado = "mergeado"
	PedidoNoApp    = "no_app"
)

// Pedido é uma linha de pedidos: o que o dono pediu, nas palavras dele (registrar_pedido).
type Pedido struct {
	ID       int64
	MaeID    string
	Texto    string
	CriadoEm string
	Estado   string
	EstadoEm string // quando o estado mudou pela última vez (UTC): base do "parado há mais de 12 h"
}

// PedidoPlano é o vínculo de um pedido com um plano (esforço, nº) e o cache do que o gh disse sobre o PR dele.
type PedidoPlano struct {
	PedidoID    int64
	EffortID    string
	PlanN       int
	Pasta       string
	PRURL       string
	PREstado    string // aberto | mergeado | fechado | "" (sem PR conhecido)
	MergeSHA    string
	VinculadoEm string
}

const pedidoRegCols = `id, mae_id, texto, criado_em, estado, estado_em`

func scanPedidoReg(r interface{ Scan(...any) error }) (Pedido, error) {
	var p Pedido
	err := r.Scan(&p.ID, &p.MaeID, &p.Texto, &p.CriadoEm, &p.Estado, &p.EstadoEm)
	return p, err
}

// RegistrarPedido grava um pedido novo como "anotado". O mesmo texto da mesma mãe ainda aberto (não "no app") devolve o que já existe
// (dup=true): o retry de uma chamada que não obteve resposta não duplica o pedido.
func (s *Store) RegistrarPedido(ctx context.Context, mae, texto, now string) (p Pedido, dup bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return p, false, err
	}
	defer tx.Rollback() //nolint:errcheck
	p, err = scanPedidoReg(tx.QueryRowContext(ctx, `SELECT `+pedidoRegCols+` FROM pedidos WHERE mae_id=? AND texto=? AND estado<>? ORDER BY id LIMIT 1`, mae, texto, PedidoNoApp))
	if err == nil {
		return p, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return p, false, err
	}
	r, err := tx.ExecContext(ctx, `INSERT INTO pedidos(mae_id, texto, criado_em, estado, estado_em) VALUES (?,?,?,?,?)`, mae, texto, now, PedidoAnotado, now)
	if err != nil {
		return p, false, err
	}
	id, _ := r.LastInsertId()
	if p, err = scanPedidoReg(tx.QueryRowContext(ctx, `SELECT `+pedidoRegCols+` FROM pedidos WHERE id=?`, id)); err != nil {
		return p, false, err
	}
	return p, false, tx.Commit()
}

// PedidoReg lê um pedido (ErrNotFound se não existe).
func (s *Store) PedidoReg(ctx context.Context, id int64) (Pedido, error) {
	p, err := scanPedidoReg(s.db.QueryRowContext(ctx, `SELECT `+pedidoRegCols+` FROM pedidos WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// ListarPedidosReg lista todos os pedidos, do mais novo ao mais antigo.
func (s *Store) ListarPedidosReg(ctx context.Context) ([]Pedido, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+pedidoRegCols+` FROM pedidos ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pedido
	for rows.Next() {
		p, err := scanPedidoReg(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PedidosAbertosSemPlano lista (mais antigos primeiro) os pedidos ainda "anotado" da mãe: o que o aviso do criar_plano lembra.
func (s *Store) PedidosAbertosSemPlano(ctx context.Context, mae string) ([]Pedido, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+pedidoRegCols+` FROM pedidos WHERE mae_id=? AND estado=? AND NOT EXISTS (SELECT 1 FROM pedido_plano v WHERE v.pedido_id=pedidos.id) ORDER BY id`, mae, PedidoAnotado)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pedido
	for rows.Next() {
		p, err := scanPedidoReg(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// VincularPedido liga o pedido ao plano (repetir não muda nada). ErrNotFound se o pedido não existe.
func (s *Store) VincularPedido(ctx context.Context, v PedidoPlano) error {
	if _, err := s.PedidoReg(ctx, v.PedidoID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO pedido_plano(pedido_id, effort_id, plan_n, pasta, vinculado_em) VALUES (?,?,?,?,?)`,
		v.PedidoID, v.EffortID, v.PlanN, v.Pasta, v.VinculadoEm)
	return err
}

// VinculosDoPedido lista os planos ligados ao pedido, na ordem do vínculo.
func (s *Store) VinculosDoPedido(ctx context.Context, pedidoID int64) ([]PedidoPlano, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT pedido_id, effort_id, plan_n, pasta, pr_url, pr_estado, merge_sha, vinculado_em FROM pedido_plano WHERE pedido_id=? ORDER BY vinculado_em, effort_id, plan_n`, pedidoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PedidoPlano
	for rows.Next() {
		var v PedidoPlano
		if err := rows.Scan(&v.PedidoID, &v.EffortID, &v.PlanN, &v.Pasta, &v.PRURL, &v.PREstado, &v.MergeSHA, &v.VinculadoEm); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// GravarPRDoVinculo guarda o que o gh disse do PR do plano (cache: a executora e o worktree somem, o estado fica).
func (s *Store) GravarPRDoVinculo(ctx context.Context, v PedidoPlano) error {
	_, err := s.db.ExecContext(ctx, `UPDATE pedido_plano SET pr_url=?, pr_estado=?, merge_sha=? WHERE pedido_id=? AND effort_id=? AND plan_n=?`,
		v.PRURL, v.PREstado, v.MergeSHA, v.PedidoID, v.EffortID, v.PlanN)
	return err
}

// GravarEstadoPedido grava o estado calculado; estado_em só muda quando o estado muda (devolve true se mudou).
func (s *Store) GravarEstadoPedido(ctx context.Context, id int64, estado, now string) (bool, error) {
	r, err := s.db.ExecContext(ctx, `UPDATE pedidos SET estado=?, estado_em=? WHERE id=? AND estado<>?`, estado, now, id, estado)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n > 0, nil
}
