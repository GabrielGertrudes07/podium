package git

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver sem cgo (o mesmo do store)
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// ErrNoWorktree: a sessão não tem worktree do Podium.
var ErrNoWorktree = errors.New("a sessão não tem worktree")

// Record é a linha de session_worktree (migration 0800): o worktree que o Podium criou para a sessão.
type Record struct {
	SessionID string
	Worktree
	CreatedAt string
	RemovedAt *string
}

// Store guarda os worktrees por sessão no mesa.db (tabela session_worktree). Banco aberto à parte,
// como o do custo: só o daemon escreve, WAL, mesma tabela schema_migrations das faixas 0600+.
type Store struct{ DB *sql.DB }

// OpenStore abre o banco em path (o mesa.db) e aplica as migrations 0800–0899. A tabela session já deve existir.
func OpenStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	uri := "file:" + strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23", " ", "%20").Replace(path)
	db, err := sql.Open("sqlite", uri+"?_txlock=immediate&_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	s := &Store{DB: db}
	if err := s.Migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close fecha o banco.
func (s *Store) Close() error { return s.DB.Close() }

type migration struct {
	version  int
	name     string
	up, down string
}

func loadMigrations() ([]migration, error) {
	ents, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	byV := map[int]*migration{}
	for _, e := range ents {
		n := e.Name()
		var base, dir string
		switch {
		case strings.HasSuffix(n, ".up.sql"):
			base, dir = strings.TrimSuffix(n, ".up.sql"), "up"
		case strings.HasSuffix(n, ".down.sql"):
			base, dir = strings.TrimSuffix(n, ".down.sql"), "down"
		default:
			continue
		}
		vs, name, _ := strings.Cut(base, "_")
		v, err := strconv.Atoi(vs)
		if err != nil {
			return nil, fmt.Errorf("migration %s: versão inválida", n)
		}
		b, err := migrationsFS.ReadFile("migrations/" + n)
		if err != nil {
			return nil, err
		}
		m := byV[v]
		if m == nil {
			m = &migration{version: v, name: name}
			byV[v] = m
		}
		if dir == "up" {
			m.up = string(b)
		} else {
			m.down = string(b)
		}
	}
	var out []migration
	for _, m := range byV {
		if m.up == "" || m.down == "" {
			return nil, fmt.Errorf("migration %04d precisa de up e down", m.version)
		}
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

const migTable = `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`

// Migrate aplica as migrations 0800–0899 ainda não aplicadas (idempotente), cada uma numa transação.
func (s *Store) Migrate() error {
	if _, err := s.DB.Exec(migTable); err != nil {
		return err
	}
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	for _, m := range ms {
		var n int
		if err := s.DB.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version=?`, m.version).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if err := s.tx(m.up, `INSERT INTO schema_migrations(version,name,applied_at) VALUES (?,?,?)`,
			m.version, m.name, time.Now().UTC().Format(time.RFC3339)); err != nil {
			return fmt.Errorf("migration %04d: %w", m.version, err)
		}
	}
	return nil
}

// Down reverte as n últimas migrations desta faixa. O chamador faz backup (VACUUM INTO) antes.
func (s *Store) Down(n int) error {
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	for i := len(ms) - 1; i >= 0 && n > 0; i-- {
		var c int
		if err := s.DB.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version=?`, ms[i].version).Scan(&c); err != nil {
			return err
		}
		if c == 0 {
			continue
		}
		if err := s.tx(ms[i].down, `DELETE FROM schema_migrations WHERE version=?`, ms[i].version); err != nil {
			return fmt.Errorf("down %04d: %w", ms[i].version, err)
		}
		n--
	}
	return nil
}

func (s *Store) tx(script, query string, args ...any) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // após Commit é no-op
	if _, err := tx.Exec(script); err != nil {
		return err
	}
	if _, err := tx.Exec(query, args...); err != nil {
		return err
	}
	return tx.Commit()
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339) }

// Put grava o worktree da sessão (uma linha por sessão; a sessão precisa existir).
func (s *Store) Put(ctx context.Context, sessionID string, w Worktree) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO session_worktree(session_id,repo,path,branch,base_ref,base_sha,created_at)
		VALUES (?,?,?,?,?,?,?)`, sessionID, w.Repo, w.Path, w.Branch, w.BaseRef, w.BaseSHA, nowUTC())
	return err
}

// Get devolve o registro da sessão; ErrNoWorktree se não houver.
func (s *Store) Get(ctx context.Context, sessionID string) (Record, error) {
	var r Record
	var removed sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT session_id,repo,path,branch,base_ref,base_sha,created_at,removed_at
		FROM session_worktree WHERE session_id = ?`, sessionID).
		Scan(&r.SessionID, &r.Repo, &r.Path, &r.Branch, &r.BaseRef, &r.BaseSHA, &r.CreatedAt, &removed)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNoWorktree
	}
	if removed.Valid {
		r.RemovedAt = &removed.String
	}
	return r, err
}

// Active devolve os worktrees ainda não removidos, por id de sessão.
func (s *Store) Active(ctx context.Context) (map[string]Worktree, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT session_id,repo,path,branch,base_ref,base_sha FROM session_worktree WHERE removed_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Worktree{}
	for rows.Next() {
		var id string
		var w Worktree
		if err := rows.Scan(&id, &w.Repo, &w.Path, &w.Branch, &w.BaseRef, &w.BaseSHA); err != nil {
			return nil, err
		}
		out[id] = w
	}
	return out, rows.Err()
}

// MarkRemoved registra a remoção (idempotente: mantém a primeira data).
func (s *Store) MarkRemoved(ctx context.Context, sessionID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE session_worktree SET removed_at = ? WHERE session_id = ? AND removed_at IS NULL`, nowUTC(), sessionID)
	return err
}
