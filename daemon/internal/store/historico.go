package store

// Plano 07: histórico paginado, busca global (FTS5), vínculo do Renovar, cache do preview e linha do tempo.

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// ErrBadQuery é consulta de busca inválida (vira 400 com o texto); ErrBadCursor, cursor que não é nosso.
type ErrBadQuery struct{ Msg string }

func (e *ErrBadQuery) Error() string { return e.Msg }

var ErrBadCursor = errors.New("cursor inválido")

const maxQueryRunes = 200
const maxQueryTokens = 12

// FTSQuery transforma o que o dono digitou numa consulta FTS5 que nunca é sintaxe do FTS: cada palavra
// vira uma frase entre aspas com prefixo (`"plano"* "07"*`), unidas por AND. Aspas, `*`, `NEAR(`, `:`, `-`
// e `^` viram separador e nada chega ao parser do FTS como operador. Vazio, só espaço ou só símbolos → erro.
func FTSQuery(q string) (string, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "", &ErrBadQuery{"informe o que buscar (q vazio)"}
	}
	if len([]rune(q)) > maxQueryRunes {
		return "", &ErrBadQuery{fmt.Sprintf("a busca tem no máximo %d caracteres", maxQueryRunes)}
	}
	parts := strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) })
	if len(parts) == 0 {
		return "", &ErrBadQuery{"a busca precisa de ao menos uma palavra ou número (só símbolos não buscam nada)"}
	}
	if len(parts) > maxQueryTokens {
		parts = parts[:maxQueryTokens]
	}
	for i, p := range parts {
		parts[i] = `"` + p + `"*`
	}
	return strings.Join(parts, " "), nil
}

// SetFirstPromptIfEmpty guarda o primeiro pedido (o texto deve vir mascarado). Só escreve se ainda não há um.
func (s *Store) SetFirstPromptIfEmpty(ctx context.Context, id, text string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE session SET first_prompt = ? WHERE id = ? AND first_prompt = ''`, text, id)
	return err
}

// SetSummary grava o resumo da sessão (preview do Renovar). Não mexe em updated_at: não é atividade.
func (s *Store) SetSummary(ctx context.Context, id, summary string) error {
	return s.exec1(ctx, `UPDATE session SET summary = ? WHERE id = ?`, nullStr(summary), id)
}

// Reindex reconstrói o índice de busca a partir da tabela session (idempotente) e devolve quantas sessões indexou.
func (s *Store) Reindex(ctx context.Context) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_search`); err != nil {
		return 0, err
	}
	r, err := tx.ExecContext(ctx, `INSERT INTO session_search(session_id, title, summary, folder, first_prompt)
		SELECT id, title, COALESCE(summary, ''), folder, first_prompt FROM session`)
	if err != nil {
		return 0, err
	}
	n, _ := r.RowsAffected()
	return int(n), tx.Commit()
}

// HistoryPage é uma página do Histórico.
type HistoryPage struct {
	Items []Session
	Next  string // "" = não há mais
}

func encodeCursor(endedAt, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(endedAt + "|" + id))
}

func decodeCursor(c string) (endedAt, id string, err error) {
	b, e := base64.RawURLEncoding.DecodeString(c)
	if e != nil {
		return "", "", ErrBadCursor
	}
	endedAt, id, ok := strings.Cut(string(b), "|")
	if !ok || endedAt == "" || id == "" {
		return "", "", ErrBadCursor
	}
	return endedAt, id, nil
}

// prefixed devolve a lista de colunas de sessão com o prefixo de tabela "s.".
func prefixed() string {
	cols := strings.Fields(strings.ReplaceAll(sessionCols, ",", " "))
	for i, c := range cols {
		cols[i] = "s." + c
	}
	return strings.Join(cols, ",")
}

// History lista sessões encerradas, da mais recente para a mais antiga (ended_at, id). fts != "" filtra
// pela busca (já passada por FTSQuery). A ordem é total e estável: paginar não repete nem pula.
func (s *Store) History(ctx context.Context, fts string, limit int, cursor string) (HistoryPage, error) {
	where := []string{`s.status = 'encerrada' AND s.ended_at IS NOT NULL`}
	var args []any
	if fts != "" {
		where = append(where, `s.id IN (SELECT session_id FROM session_search WHERE session_search MATCH ?)`)
		args = append(args, fts)
	}
	if cursor != "" {
		e, id, err := decodeCursor(cursor)
		if err != nil {
			return HistoryPage{}, err
		}
		where = append(where, `(s.ended_at < ? OR (s.ended_at = ? AND s.id < ?))`)
		args = append(args, e, e, id)
	}
	args = append(args, limit+1)
	rows, err := s.db.QueryContext(ctx, `SELECT `+prefixed()+` FROM session s WHERE `+strings.Join(where, " AND ")+
		` ORDER BY s.ended_at DESC, s.id DESC LIMIT ?`, args...)
	if err != nil {
		return HistoryPage{}, err
	}
	defer rows.Close()
	var out HistoryPage
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return HistoryPage{}, err
		}
		out.Items = append(out.Items, x)
	}
	if err := rows.Err(); err != nil {
		return HistoryPage{}, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		last := out.Items[limit-1]
		out.Next = encodeCursor(*last.EndedAt, last.ID)
	}
	return out, nil
}

// SearchHit é um resultado da busca global.
type SearchHit struct {
	Session Session
	Snippet string
}

// Search busca nas sessões vivas e encerradas (título, resumo, pasta e primeiro pedido), melhor primeiro.
// Os termos achados vêm entre « e » no trecho.
func (s *Store) Search(ctx context.Context, fts string, limit int) ([]SearchHit, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+prefixed()+`, snippet(session_search, -1, '«', '»', '…', 12)
		FROM session_search JOIN session s ON s.id = session_search.session_id
		WHERE session_search MATCH ? ORDER BY rank, s.id DESC LIMIT ?`, fts, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SearchHit
	for rows.Next() {
		var h SearchHit
		var orch, concluded, lean, noSkills, chrome int
		var parent, ended, asid, renewed, summary, forked sql.NullString
		x := &h.Session
		if err := rows.Scan(&x.ID, &x.Title, &x.Subtitle, &x.Area, &x.Agent, &x.Model, &x.Effort, &x.Account, &x.Folder, &x.Status,
			&orch, &parent, &asid, &x.ContextTokens, &x.CostUSD, &x.CreatedAt, &x.UpdatedAt, &ended, &x.EndReason,
			&renewed, &summary, &x.FirstPrompt, &x.StoppedReason, &x.StoppedAt, &concluded, &lean, &noSkills, &chrome, &forked, &x.OrchestratorReason, &x.Mode, &h.Snippet); err != nil {
			return nil, err
		}
		x.Orchestrator = orch != 0
		x.Concluded = concluded != 0
		x.Lean, x.NoSkills, x.Chrome = lean != 0, noSkills != 0, chrome != 0
		if ended.Valid {
			x.EndedAt = &ended.String
		}
		x.Summary = summary.String
		if forked.Valid {
			x.ForkedFrom = &forked.String
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// Preview é o cache do preview do Renovar.
type Preview struct {
	InputHash string
	Summary   string
	Source    string
	CostUSD   float64
}

// GetPreview devolve o preview guardado da sessão (ok=false se não há).
func (s *Store) GetPreview(ctx context.Context, id string) (p Preview, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT input_hash, summary, source, cost_usd FROM renew_preview WHERE session_id = ?`, id).
		Scan(&p.InputHash, &p.Summary, &p.Source, &p.CostUSD)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

// PutPreview grava (ou troca) o preview e o resumo da sessão numa transação só.
func (s *Store) PutPreview(ctx context.Context, id string, p Preview, now string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	// O resumo da sessão só acompanha o preview se ainda for vazio ou o preview anterior: o texto que o dono
	// aprovou num Renovar (SetSummary) nunca é sobrescrito por um novo preview.
	if _, err := tx.ExecContext(ctx, `UPDATE session SET summary = ? WHERE id = ?
		AND (summary IS NULL OR summary = '' OR summary = (SELECT summary FROM renew_preview WHERE session_id = ?))`, p.Summary, id, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO renew_preview(session_id, input_hash, summary, source, cost_usd, created_at)
		VALUES (?,?,?,?,?,?) ON CONFLICT(session_id) DO UPDATE SET input_hash=excluded.input_hash, summary=excluded.summary,
		source=excluded.source, cost_usd=excluded.cost_usd, created_at=excluded.created_at`,
		id, p.InputHash, p.Summary, p.Source, p.CostUSD, now); err != nil {
		return err
	}
	return tx.Commit()
}

// Reparent move as sessões ids para a mãe newParent, de forma atômica (tudo ou nada).
func (s *Store) Reparent(ctx context.Context, ids []string, newParent, now string) error {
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
	return tx.Commit()
}

// TimelineRow é um evento da árvore de uma orquestradora.
type TimelineRow struct {
	ID           int64
	At           string
	Type         string
	Data         string
	SessionID    string
	SessionTitle string
}

// TimelineEvents devolve os eventos da sessão root e de todas as descendentes, em ordem de gravação
// (id crescente = ordem estável), a partir de afterID (exclusivo).
func (s *Store) TimelineEvents(ctx context.Context, root string, afterID int64, limit int) ([]TimelineRow, error) {
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE tree(sid) AS (
		  SELECT ? UNION SELECT c.id FROM session c JOIN tree t ON c.parent_id = t.sid)
		SELECT e.id, e.at, e.type, e.data, e.session_id, s.title
		FROM session_event e JOIN session s ON s.id = e.session_id
		WHERE e.session_id IN (SELECT sid FROM tree) AND e.id > ? ORDER BY e.id LIMIT ?`, root, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimelineRow
	for rows.Next() {
		var r TimelineRow
		if err := rows.Scan(&r.ID, &r.At, &r.Type, &r.Data, &r.SessionID, &r.SessionTitle); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
