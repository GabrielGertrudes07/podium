package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Estados de um pedido do dono.
const (
	PedidoPendente = "pendente"
	PedidoEntregue = "entregue"
)

// PedidoDono é uma linha de pedido_dono (plano 94): pedido do dono à orquestradora de um esforço.
type PedidoDono struct {
	ID         int64
	EffortID   string
	Texto      string
	ClientID   string
	Estado     string
	CriadoEm   string
	EntregueEm string
	EntregueA  string
}

const pedidoCols = `id, effort_id, texto, client_id, estado, criado_em, entregue_em, entregue_a`

func scanPedido(r interface{ Scan(...any) error }) (PedidoDono, error) {
	var p PedidoDono
	err := r.Scan(&p.ID, &p.EffortID, &p.Texto, &p.ClientID, &p.Estado, &p.CriadoEm, &p.EntregueEm, &p.EntregueA)
	return p, err
}

// AddPedidoDono grava o pedido como pendente. Com clientID, o mesmo (esforço, clientID) repetido devolve o pedido que já existe
// (dup=true): o clique repetido ou o retry do app não duplica.
func (s *Store) AddPedidoDono(ctx context.Context, effortID, texto, clientID, now string) (p PedidoDono, dup bool, err error) {
	r, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO pedido_dono(effort_id, texto, client_id, criado_em) VALUES (?,?,?,?)`, effortID, texto, clientID, now)
	if err != nil {
		return p, false, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		p, err = scanPedido(s.db.QueryRowContext(ctx, `SELECT `+pedidoCols+` FROM pedido_dono WHERE effort_id=? AND client_id=?`, effortID, clientID))
		return p, true, err
	}
	id, _ := r.LastInsertId()
	p, err = scanPedido(s.db.QueryRowContext(ctx, `SELECT `+pedidoCols+` FROM pedido_dono WHERE id=?`, id))
	return p, false, err
}

// PedidosDoEsforco lista os pedidos do esforço, do mais antigo ao mais novo.
func (s *Store) PedidosDoEsforco(ctx context.Context, effortID string) ([]PedidoDono, error) {
	return s.listPedidos(ctx, `SELECT `+pedidoCols+` FROM pedido_dono WHERE effort_id=? ORDER BY id`, effortID)
}

// PedidosPendentesDaMae lista, do mais antigo ao mais novo, os pedidos ainda não entregues dos esforços que a orquestradora mae tem
// AGORA. Como o esforço muda de orquestradora na rotação (TransferEfforts), o pedido segue para a mãe nova sem cópia.
func (s *Store) PedidosPendentesDaMae(ctx context.Context, mae string) ([]PedidoDono, error) {
	return s.listPedidos(ctx, `SELECT p.id, p.effort_id, p.texto, p.client_id, p.estado, p.criado_em, p.entregue_em, p.entregue_a
		FROM pedido_dono p JOIN effort e ON e.id = p.effort_id WHERE e.orchestrator_id=? AND p.estado=? ORDER BY p.id`, mae, PedidoPendente)
}

func (s *Store) listPedidos(ctx context.Context, q string, args ...any) ([]PedidoDono, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PedidoDono
	for rows.Next() {
		p, err := scanPedido(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// EntregarPedidos marca como entregues, para a orquestradora mae, os pedidos ids que ainda estavam pendentes, e devolve QUANTOS mudaram.
// Só um chamador vence cada pedido (UPDATE condicionado ao estado): entregue uma vez, mesmo com duas linhas [Podium] concorrentes.
func (s *Store) EntregarPedidos(ctx context.Context, ids []int64, mae, now string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	total := 0
	for _, id := range ids {
		r, err := tx.ExecContext(ctx, `UPDATE pedido_dono SET estado=?, entregue_em=?, entregue_a=? WHERE id=? AND estado=?`, PedidoEntregue, now, mae, id, PedidoPendente)
		if err != nil {
			return 0, err
		}
		n, _ := r.RowsAffected()
		total += int(n)
	}
	return total, tx.Commit()
}

// ReabrirPedidos devolve a pendente os pedidos ids entregues a mae (a digitação da linha falhou depois da marcação).
func (s *Store) ReabrirPedidos(ctx context.Context, ids []int64, mae string) error {
	for _, id := range ids {
		if _, err := s.db.ExecContext(ctx, `UPDATE pedido_dono SET estado=?, entregue_em='', entregue_a='' WHERE id=? AND estado=? AND entregue_a=?`, PedidoPendente, id, PedidoEntregue, mae); err != nil {
			return err
		}
	}
	return nil
}

// PedidoPorID lê um pedido (ErrNotFound se não existe).
func (s *Store) PedidoPorID(ctx context.Context, id int64) (PedidoDono, error) {
	p, err := scanPedido(s.db.QueryRowContext(ctx, `SELECT `+pedidoCols+` FROM pedido_dono WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// LimparTexto é usado por quem grava: o texto do pedido é do dono, mas nunca entra com NUL.
func LimparTexto(t string) string { return strings.TrimSpace(strings.ReplaceAll(t, "\x00", "")) }
