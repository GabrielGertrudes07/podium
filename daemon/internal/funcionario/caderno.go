package funcionario

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"
)

// cortarBytes corta texto em no máximo n bytes sem partir um caractere UTF-8.
func cortarBytes(texto string, n int) string {
	if len(texto) <= n {
		return texto
	}
	texto = texto[:n]
	for !utf8.ValidString(texto) && len(texto) > 0 {
		texto = texto[:len(texto)-1]
	}
	return texto
}

// Caderno devolve as entradas do caderno de memória, da mais nova para a mais antiga.
func (s *Service) Caderno(ctx context.Context, id string) ([]Entrada, error) {
	rows, err := s.o.DB.QueryContext(ctx, `SELECT id, funcionario_id, criado_em, origem, COALESCE(execucao_id,''), texto FROM funcionario_caderno WHERE funcionario_id = ? ORDER BY id DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entrada
	for rows.Next() {
		var e Entrada
		if err := rows.Scan(&e.ID, &e.FuncionarioID, &e.CriadoEm, &e.Origem, &e.ExecucaoID, &e.Texto); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AnotarCaderno acrescenta uma entrada (origem execucao, conversa ou dono; texto até 2 KB). O limite do caderno (50 entradas ou 32 KB)
// é aplicado na MESMA transação da inserção: as mais antigas saem, nunca a nova.
func (s *Service) AnotarCaderno(ctx context.Context, id, origem, execID, texto string) error {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return inv("a anotação está vazia")
	}
	if len(texto) > MaxCaderno {
		return inv("a anotação passa de 2 KB")
	}
	if origem != "execucao" && origem != "conversa" && origem != "dono" {
		return inv("origem da anotação inválida")
	}
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.anotarTx(ctx, tx, id, origem, execID, texto); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) anotarTx(ctx context.Context, tx *sql.Tx, id, origem, execID, texto string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO funcionario_caderno(id, funcionario_id, criado_em, origem, execucao_id, texto) VALUES (?,?,?,?,?,?)`,
		s.ids.novo(s.agora()), id, fmtT(s.agora()), origem, nulo(execID), texto); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, length(CAST(texto AS BLOB)) FROM funcionario_caderno WHERE funcionario_id = ? ORDER BY id DESC`, id)
	if err != nil {
		return err
	}
	var apagar []string
	total, n := 0, 0
	for rows.Next() {
		var eid string
		var tam int
		if err := rows.Scan(&eid, &tam); err != nil {
			rows.Close()
			return err
		}
		n++
		total += tam
		if n > CadernoMaxEntradas || total > CadernoMaxBytes {
			apagar = append(apagar, eid)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, eid := range apagar {
		if _, err := tx.ExecContext(ctx, `DELETE FROM funcionario_caderno WHERE id = ?`, eid); err != nil {
			return err
		}
	}
	return nil
}

// SetNotas grava as notas do funcionário (até 2 KB; sobrescreve).
func (s *Service) SetNotas(ctx context.Context, id, notas string) error {
	if len(notas) > MaxNotas {
		return inv("as notas passam de 2 KB")
	}
	if _, err := s.Obter(ctx, id); err != nil {
		return err
	}
	_, err := s.o.DB.ExecContext(ctx, `INSERT INTO funcionario_estado(funcionario_id, notas, atualizado_em) VALUES (?,?,?)
		ON CONFLICT(funcionario_id) DO UPDATE SET notas = excluded.notas, atualizado_em = excluded.atualizado_em`, id, notas, fmtT(s.agora()))
	return err
}

// Estado lê o estado do funcionário.
func (s *Service) Estado(ctx context.Context, id string) (cursor, notas string, err error) {
	err = s.o.DB.QueryRowContext(ctx, `SELECT cursor, notas FROM funcionario_estado WHERE funcionario_id = ?`, id).Scan(&cursor, &notas)
	if err == sql.ErrNoRows {
		return "", "", nil
	}
	return
}

// EsquecerEstado apaga a memória do funcionário: cursor, notas e caderno (ação explícita do dono; o histórico de execuções fica).
func (s *Service) EsquecerEstado(ctx context.Context, id string) error {
	if _, err := s.Obter(ctx, id); err != nil {
		return err
	}
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM funcionario_estado WHERE funcionario_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM funcionario_caderno WHERE funcionario_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
