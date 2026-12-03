package store

// Plano 147: índice FTS5 do texto das conversas (migration 9970). Só o daemon escreve; o texto chega já mascarado.

import (
	"context"
	"database/sql"
	"errors"
)

// ConteudoMsg é uma mensagem indexada: Ord conta as mensagens da sessão (1, 2, ...) na ordem do jsonl; Role é "dono" ou "agente".
type ConteudoMsg struct {
	Ord   int
	Role  string
	UUID  string
	Texto string
}

// ConteudoCursor diz até onde do jsonl já foi lido (Offset em bytes) e quantas mensagens já entraram (Ord).
type ConteudoCursor struct {
	Path   string
	Offset int64
	Ord    int
}

// GetConteudoCursor devolve o cursor da sessão; ok=false se ela nunca foi indexada.
func (s *Store) GetConteudoCursor(ctx context.Context, id string) (c ConteudoCursor, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT path, offset, ord FROM conteudo_cursor WHERE session_id = ?`, id).Scan(&c.Path, &c.Offset, &c.Ord)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}

// PutConteudo grava as mensagens novas e o cursor numa transação só (queda no meio não deixa mensagem duplicada nem perdida).
// reset=true apaga antes o que a sessão já tinha no índice (arquivo trocado ou truncado: reindexa do zero).
func (s *Store) PutConteudo(ctx context.Context, id string, cur ConteudoCursor, msgs []ConteudoMsg, reset bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if reset {
		if _, err := tx.ExecContext(ctx, `DELETE FROM conteudo_search WHERE session_id = ?`, id); err != nil {
			return err
		}
	}
	for _, m := range msgs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO conteudo_search(session_id, ord, role, msg_uuid, texto) VALUES (?, ?, ?, ?, ?)`,
			id, m.Ord, m.Role, m.UUID, m.Texto); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO conteudo_cursor(session_id, path, offset, ord, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(session_id) DO UPDATE SET path = excluded.path, offset = excluded.offset, ord = excluded.ord, updated_at = excluded.updated_at`,
		id, cur.Path, cur.Offset, cur.Ord, Now()); err != nil {
		return err
	}
	return tx.Commit()
}

// ConteudoHit é um achado no texto de uma conversa.
type ConteudoHit struct {
	Session Session
	Ord     int
	Role    string
	UUID    string
	Snippet string
}

// SearchConteudo busca no texto das conversas (sessões vivas e encerradas), melhor primeiro. Os termos achados vêm entre « e ».
// dona != "" (token de orquestradora, plano 160) restringe, ANTES do LIMIT, à árvore dela: a própria sessão e as que têm
// parent_id = dona (o mesmo critério de IsChildOf; rotação e assumir_esforco já regravam o parent_id). "" = dono, sem filtro.
func (s *Store) SearchConteudo(ctx context.Context, fts string, limit int, dona string) ([]ConteudoHit, error) {
	filtro, args := "", []any{fts}
	if dona != "" {
		filtro = ` AND session_id IN (SELECT id FROM session WHERE id = ? OR parent_id = ?)`
		args = append(args, dona, dona)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT session_id, ord, role, msg_uuid, snippet(conteudo_search, 4, '«', '»', '…', 16)
		FROM conteudo_search WHERE conteudo_search MATCH ?`+filtro+` ORDER BY rank, session_id DESC, ord LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	var out []ConteudoHit
	var ids []string
	for rows.Next() {
		var h ConteudoHit
		var id string
		if err := rows.Scan(&id, &h.Ord, &h.Role, &h.UUID, &h.Snippet); err != nil {
			rows.Close()
			return nil, err
		}
		h.Session.ID = id
		out = append(out, h)
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close() // libera a conexão antes de ler as sessões
	cache := map[string]Session{}
	kept := out[:0]
	for i, h := range out {
		x, ok := cache[ids[i]]
		if !ok {
			x, err = s.GetSession(ctx, ids[i])
			if errors.Is(err, ErrNotFound) {
				continue // sessão apagada entre a consulta e a leitura
			}
			if err != nil {
				return nil, err
			}
			cache[ids[i]] = x
		}
		h.Session = x
		kept = append(kept, h)
	}
	return kept, nil
}

// ConteudoTamanho conta as mensagens e os bytes de texto indexados (medição do plano 147 e do /v1/health futuro).
func (s *Store) ConteudoTamanho(ctx context.Context) (msgs int, bytes int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT count(*), COALESCE(sum(length(CAST(texto AS BLOB))), 0) FROM conteudo_search`).Scan(&msgs, &bytes)
	return
}
