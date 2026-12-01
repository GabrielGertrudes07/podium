package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Migration é um par up/down versionado (arquivos NNNN_nome.up.sql e NNNN_nome.down.sql).
type Migration struct {
	Version     int
	Name        string
	Up, Down    string
	Destructive bool // o up contém a linha "-- destructive": exige backup antes
}

// LoadMigrations lê as migrations embutidas, em ordem de versão. Exige up e down para cada versão.
func LoadMigrations() ([]Migration, error) {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	byVersion := map[int]*Migration{}
	for _, e := range entries {
		name := e.Name()
		var dir string
		switch {
		case strings.HasSuffix(name, ".up.sql"):
			dir = "up"
		case strings.HasSuffix(name, ".down.sql"):
			dir = "down"
		default:
			return nil, fmt.Errorf("migration %q: use .up.sql ou .down.sql", name)
		}
		base := strings.TrimSuffix(strings.TrimSuffix(name, ".up.sql"), ".down.sql")
		num, label, ok := strings.Cut(base, "_")
		v, err := strconv.Atoi(num)
		if !ok || err != nil || len(num) != 4 {
			return nil, fmt.Errorf("migration %q: nome deve ser NNNN_nome", name)
		}
		b, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return nil, err
		}
		m := byVersion[v]
		if m == nil {
			m = &Migration{Version: v, Name: label}
			byVersion[v] = m
		}
		if m.Name != label {
			return nil, fmt.Errorf("migration %04d: nomes diferentes (%q e %q)", v, m.Name, label)
		}
		if dir == "up" {
			m.Up = string(b)
			m.Destructive = strings.Contains(m.Up, "-- destructive")
		} else {
			m.Down = string(b)
		}
	}
	out := make([]Migration, 0, len(byVersion))
	for _, m := range byVersion {
		if strings.TrimSpace(m.Up) == "" || strings.TrimSpace(m.Down) == "" {
			return nil, fmt.Errorf("migration %04d_%s: falta up ou down", m.Version, m.Name)
		}
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

const createMigrationTable = `CREATE TABLE IF NOT EXISTS schema_migration (
  version    INTEGER PRIMARY KEY,
  name       TEXT NOT NULL,
  applied_at TEXT NOT NULL
)`

func (s *Store) applied(ctx context.Context) (map[int]bool, error) {
	if _, err := s.db.ExecContext(ctx, createMigrationTable); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT version FROM schema_migration`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[int]bool{}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		m[v] = true
	}
	return m, rows.Err()
}

// Migrate aplica as migrations pendentes, cada uma numa transação (falha no meio não deixa o
// banco pela metade). Rodar de novo é no-op. Antes de uma migration marcada "-- destructive"
// faz backup do mesa.db.
func (s *Store) Migrate(ctx context.Context) error {
	ms, err := LoadMigrations()
	if err != nil {
		return err
	}
	done, err := s.applied(ctx)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if done[m.Version] {
			continue
		}
		if m.Destructive {
			if _, err := s.Backup(ctx); err != nil {
				return fmt.Errorf("backup antes da migration %04d: %w", m.Version, err)
			}
		}
		if err := s.runTx(ctx, m.Up, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO schema_migration(version, name, applied_at) VALUES (?,?,?)`,
				m.Version, m.Name, time.Now().UTC().Format(time.RFC3339))
			return err
		}); err != nil {
			return fmt.Errorf("migration %04d_%s: %w", m.Version, m.Name, err)
		}
		if err := s.recarregaEsquemaSe(ctx, m.Up); err != nil {
			return fmt.Errorf("migration %04d_%s: %w", m.Version, m.Name, err)
		}
	}
	return nil
}

// Down reverte as últimas n migrations aplicadas (mais nova primeiro), com backup antes.
func (s *Store) Down(ctx context.Context, n int) error {
	ms, err := LoadMigrations()
	if err != nil {
		return err
	}
	done, err := s.applied(ctx)
	if err != nil {
		return err
	}
	var todo []Migration
	for i := len(ms) - 1; i >= 0 && len(todo) < n; i-- {
		if done[ms[i].Version] {
			todo = append(todo, ms[i])
		}
	}
	if len(todo) == 0 {
		return nil
	}
	if _, err := s.Backup(ctx); err != nil {
		return fmt.Errorf("backup antes do down: %w", err)
	}
	for _, m := range todo {
		if err := s.runTx(ctx, m.Down, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `DELETE FROM schema_migration WHERE version = ?`, m.Version)
			return err
		}); err != nil {
			return fmt.Errorf("down %04d_%s: %w", m.Version, m.Name, err)
		}
		if err := s.recarregaEsquemaSe(ctx, m.Down); err != nil {
			return fmt.Errorf("down %04d_%s: %w", m.Version, m.Name, err)
		}
	}
	return nil
}

// Version devolve a maior versão aplicada (0 = nenhuma).
func (s *Store) Version(ctx context.Context) (int, error) {
	if _, err := s.applied(ctx); err != nil {
		return 0, err
	}
	var v sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migration`).Scan(&v); err != nil {
		return 0, err
	}
	return int(v.Int64), nil
}

func (s *Store) runTx(ctx context.Context, script string, after func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // após Commit é no-op
	if _, err := tx.ExecContext(ctx, script); err != nil {
		return err
	}
	if err := after(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Backup copia o banco com VACUUM INTO para <dir>/backups/mesa-AAAAMMDD-HHMMSS.db (consistente,
// sem parar o daemon). Devolve o caminho. Banco em memória não tem backup.
func (s *Store) Backup(ctx context.Context) (string, error) {
	if s.dir == "" {
		return "", fmt.Errorf("banco sem diretório: backup indisponível")
	}
	bdir := filepath.Join(s.dir, "backups")
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		return "", err
	}
	base := "mesa-" + time.Now().UTC().Format("20060102-150405.000")
	dst := filepath.Join(bdir, base+".db")
	for i := 2; ; i++ { // dois backups no mesmo milissegundo não podem se sobrescrever nem falhar
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			break
		}
		dst = filepath.Join(bdir, fmt.Sprintf("%s-%d.db", base, i))
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO `+quote(dst)); err != nil {
		return "", err
	}
	return dst, os.Chmod(dst, 0o600)
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// recarregaEsquemaSe: a migration que edita o texto do esquema (PRAGMA writable_schema) só vale para a conexão aberta
// depois de o SQLite reler o esquema; incrementar o schema_version força isso (o daemon usa uma conexão só).
func (s *Store) recarregaEsquemaSe(ctx context.Context, sqlText string) error {
	if !strings.Contains(sqlText, "writable_schema") {
		return nil
	}
	var v int
	if err := s.db.QueryRowContext(ctx, `PRAGMA schema_version`).Scan(&v); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, fmt.Sprintf(`PRAGMA schema_version = %d`, v+1))
	return err
}
