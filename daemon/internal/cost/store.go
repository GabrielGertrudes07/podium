// Package cost é o coletor de custo do Podium: lê as transcrições do Claude e do Codex (somente
// leitura), soma tokens e US$ por mensagem, guarda no mesa.db e responde /v1/cost.
// Dono: plano 06 (migrations 0600–0699).
package cost

import (
	"database/sql"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver SQLite sem cgo
	_ "time/tzdata"        // America/Sao_Paulo mesmo em máquina sem tzdata
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store é o acesso ao mesa.db (só o daemon escreve).
type Store struct {
	DB   *sql.DB // escrita (coletor, vínculos, cota)
	Read *sql.DB // leitura das rotas, com espera curta (ver Open)
}

// Open abre (ou cria) o banco em path e aplica as migrations do custo.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	dsn := sqliteURI(path) + "?_txlock=immediate&_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	s := &Store{DB: db}
	if err := s.Migrate(); err != nil {
		db.Close()
		return nil, err
	}
	// Leitor das rotas: conexões só de leitura e espera curta pelo lock. O pool de escrita (DB) espera até
	// 30 s pelo lock, o que é certo para o coletor, mas deixava a tela presa em "Carregando custo…".
	rdsn := sqliteURI(path) + "?_pragma=busy_timeout(1500)&_pragma=query_only(1)&_pragma=foreign_keys(1)"
	rdb, err := sql.Open("sqlite", rdsn)
	if err != nil {
		db.Close()
		return nil, err
	}
	rdb.SetMaxOpenConns(4)
	s.Read = rdb
	return s, nil
}

// reader é o pool das consultas de leitura das rotas (cai no pool principal se o Store veio sem leitor).
func (s *Store) reader() *sql.DB {
	if s.Read != nil {
		return s.Read
	}
	return s.DB
}

// Close fecha o banco.
func (s *Store) Close() error {
	if s.Read != nil {
		_ = s.Read.Close()
	}
	return s.DB.Close()
}

type migration struct {
	version int
	name    string
	up      string
	down    string
}

func loadMigrations() ([]migration, error) {
	ents, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	byV := map[int]*migration{}
	for _, e := range ents {
		n := e.Name() // 0600_cost.up.sql
		base, dir := "", ""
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

// Migrate aplica as migrations do custo ainda não aplicadas (idempotente). Compartilha a tabela
// schema_migrations com as demais faixas: só olha as versões 0600–0699.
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
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(m.up); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %04d: %w", m.version, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version,name,applied_at) VALUES (?,?,?)`,
			m.version, m.name, time.Now().UTC().Format(time.RFC3339)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// MigrateDown desfaz a migration mais recente da faixa do custo (para rollback; faça backup antes).
func (s *Store) MigrateDown() error {
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	for i := len(ms) - 1; i >= 0; i-- {
		m := ms[i]
		var n int
		if err := s.DB.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version=?`, m.version).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(m.down); err != nil {
			tx.Rollback()
			return fmt.Errorf("down %04d: %w", m.version, err)
		}
		if _, err := tx.Exec(`DELETE FROM schema_migrations WHERE version=?`, m.version); err != nil {
			tx.Rollback()
			return err
		}
		return tx.Commit()
	}
	return nil
}

// normTS converte um carimbo de tempo qualquer (RFC 3339) para UTC com milissegundos fixos,
// que ordena como texto. Falha devolve "" e false.
func normTS(s string) (string, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return "", false
	}
	return t.UTC().Format("2006-01-02T15:04:05.000Z"), true
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339) }

// sqliteURI monta "file:<caminho>" escapando o que quebra a URI do SQLite (espaço, %, ? e #). O diretório de
// dados real é "~/Library/Application Support/Podium", com espaço.
func sqliteURI(path string) string {
	return "file:" + strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23", " ", "%20").Replace(path)
}
