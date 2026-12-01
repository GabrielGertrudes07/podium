package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrEffortSlugTaken: o destino da troca de mãe já tem um esforço com o mesmo slug.
var ErrEffortSlugTaken = errors.New("a nova orquestradora já tem um esforço com o mesmo nome")

// ReparentWithEffort move as sessões ids para newParent e, se effortID != "", o esforço junto (orchestrator_id), tudo numa transação.
// Sessão que não está mais viva desfaz tudo.
func (s *Store) ReparentWithEffort(ctx context.Context, ids []string, effortID, newParent, now string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	for _, id := range ids {
		r, err := tx.ExecContext(ctx, `UPDATE session SET parent_id = ?, updated_at = ? WHERE id = ? AND ended_at IS NULL`, newParent, now, id)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return fmt.Errorf("executora %s não está mais viva", id)
		}
	}
	if effortID != "" {
		var taken int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM effort e JOIN effort o ON o.slug = e.slug AND o.orchestrator_id = ? AND o.id <> e.id
			WHERE e.id = ?`, newParent, effortID).Scan(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return ErrEffortSlugTaken
		}
		if _, err := tx.ExecContext(ctx, `UPDATE effort SET orchestrator_id = ?, updated_at = ? WHERE id = ?`, newParent, now, effortID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// LastReportData devolve o JSON (api.ChildReport) do último relato da executora ("" se nunca reportou).
func (s *Store) LastReportData(ctx context.Context, child string) (string, error) {
	var d string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM child_event WHERE child_id = ? AND kind = ? ORDER BY id DESC LIMIT 1`, child, ChildReport).Scan(&d)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return d, err
}

// EffortRenomeado é um esforço que mudou de slug ao passar para a nova orquestradora (o slug antigo já existia nela).
type EffortRenomeado struct {
	ID, Slug, SlugAntigo string
}

// TransferEfforts passa TODOS os esforços de oldOrch para newOrch numa transação (plano 91.5: troca da orquestradora). Slug repetido na
// nova ganha sufixo -2, -3… (o do esforço que veio perde, o da nova fica). Devolve os esforços movidos (slug final) e os renomeados.
func (s *Store) TransferEfforts(ctx context.Context, oldOrch, newOrch, now string) (movidos []Effort, renomeados []EffortRenomeado, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	rows, err := tx.QueryContext(ctx, `SELECT `+effortCols+` FROM effort WHERE orchestrator_id = ? ORDER BY created_at, id`, oldOrch)
	if err != nil {
		return nil, nil, err
	}
	var lista []Effort
	for rows.Next() {
		e, err := scanEffort(rows)
		if err != nil {
			rows.Close()
			return nil, nil, err
		}
		lista = append(lista, e)
	}
	if err := rows.Close(); err != nil {
		return nil, nil, err
	}
	for _, e := range lista {
		slug, err := moverEsforco(ctx, tx, e, newOrch, now)
		if err != nil {
			return nil, nil, err
		}
		if slug != e.Slug {
			renomeados = append(renomeados, EffortRenomeado{ID: e.ID, Slug: slug, SlugAntigo: e.Slug})
		}
		e.OrchestratorID, e.Slug = newOrch, slug
		movidos = append(movidos, e)
	}
	return movidos, renomeados, tx.Commit()
}

// moverEsforco passa o esforço e para newOrch dentro da transação e devolve o slug final. A pasta do esforço é <slug>: o slug da pasta
// é o que vale (plano 52). Se a nova já tem um esforço com o mesmo slug que é só uma casca (adotado da pasta, sem proposta, sem
// sessão), a casca some e o esforço que veio mantém o slug. Só com colisão de dois esforços de verdade o que veio ganha sufixo -2, -3…
// (então pasta e slug divergem, e o chamador avisa pelos renomeados).
func moverEsforco(ctx context.Context, tx *sql.Tx, e Effort, newOrch, now string) (string, error) {
	slug := e.Slug
	for n := 2; ; n++ {
		var id string
		var version, sessoes int
		err := tx.QueryRowContext(ctx, `SELECT id, version, (SELECT COUNT(*) FROM effort_session WHERE effort_id = effort.id) FROM effort WHERE orchestrator_id = ? AND slug = ?`,
			newOrch, slug).Scan(&id, &version, &sessoes)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return "", err
		}
		if slug == e.Slug && id != e.ID && version == 0 && sessoes == 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM effort_plano WHERE effort_id = ?`, id); err != nil {
				return "", err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM effort WHERE id = ?`, id); err != nil {
				return "", err
			}
			break
		}
		slug = fmt.Sprintf("%s-%d", e.Slug, n)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE effort SET orchestrator_id = ?, slug = ?, updated_at = ? WHERE id = ?`, newOrch, slug, now, e.ID); err != nil {
		return "", err
	}
	return slug, nil
}

// TransferEffort passa UM esforço para newOrch (assumir_esforco aprovado pelo dono). Devolve o esforço com o dono e o slug finais.
func (s *Store) TransferEffort(ctx context.Context, effortID, newOrch, now string) (Effort, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Effort{}, false, err
	}
	defer tx.Rollback() //nolint:errcheck
	e, err := scanEffort(tx.QueryRowContext(ctx, `SELECT `+effortCols+` FROM effort WHERE id = ?`, effortID))
	if err != nil {
		return e, false, err
	}
	if e.OrchestratorID == newOrch {
		return e, false, nil
	}
	slug, err := moverEsforco(ctx, tx, e, newOrch, now)
	if err != nil {
		return e, false, err
	}
	e.OrchestratorID, e.Slug, e.UpdatedAt = newOrch, slug, now
	return e, true, tx.Commit()
}
