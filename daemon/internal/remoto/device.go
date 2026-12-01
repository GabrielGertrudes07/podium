// Package remoto é o acesso de fora do Mac (plano 09): dispositivos com token próprio, pareamento por código de uso único,
// checagem de Host, serviço do cliente web (PWA) e as rotas /v1/devices*, /v1/pair e /v1/push/*.
// O token do dispositivo só existe em claro na resposta de POST /v1/pair; no banco fica o SHA-256.
package remoto

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// PairTTL é a validade do código de pareamento.
const PairTTL = 5 * time.Minute

// seenEvery limita a gravação de last_seen_at: no máximo uma por minuto por dispositivo.
const seenEvery = time.Minute

// ErrGone: código de pareamento inválido, usado ou vencido (todos iguais para quem tenta adivinhar).
var ErrGone = errors.New("código de pareamento inválido, usado ou vencido")

// ErrNotFound: dispositivo inexistente.
var ErrNotFound = errors.New("dispositivo não encontrado")

// Service guarda e confere dispositivos. Só o daemon escreve no SQLite; este serviço usa o mesmo *sql.DB dele.
type Service struct {
	db  *sql.DB
	now func() time.Time

	mu    sync.Mutex
	seen  map[string]time.Time                     // dispositivo -> última gravação de last_seen_at
	conns map[string]map[uint64]context.CancelFunc // dispositivo -> WebSockets abertos (caem ao revogar)
	next  uint64
}

// NewService cria o serviço sobre o banco já migrado (migration 0900).
func NewService(db *sql.DB) *Service {
	return &Service{db: db, now: time.Now, seen: map[string]time.Time{}, conns: map[string]map[uint64]context.CancelFunc{}}
}

func (s *Service) stamp() string { return s.now().UTC().Format(time.RFC3339) }

func hashHex(v string) string {
	h := sha256.Sum256([]byte(v))
	return hex.EncodeToString(h[:])
}

func randHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

const deviceCols = `id, name, created_at, paired_at, last_seen_at, revoked_at`

func scanDevice(sc interface{ Scan(...any) error }) (api.Device, error) {
	var d api.Device
	var paired, seen, revoked sql.NullString
	if err := sc.Scan(&d.ID, &d.Name, &d.CreatedAt, &paired, &seen, &revoked); err != nil {
		return d, err
	}
	if paired.Valid {
		d.PairedAt = &paired.String
	}
	if seen.Valid {
		d.LastSeenAt = &seen.String
	}
	if revoked.Valid {
		d.RevokedAt = &revoked.String
	}
	return d, nil
}

// Create registra o dispositivo (ainda sem token) e gera o código de uso único. O código em claro só volta aqui.
func (s *Service) Create(ctx context.Context, name string) (api.Device, string, string, error) {
	name = strings.TrimSpace(name)
	code, err := randHex(16) // 128 bits
	if err != nil {
		return api.Device{}, "", "", err
	}
	id := api.NewUUIDv7()
	now := s.stamp()
	exp := s.now().Add(PairTTL).UTC().Format(time.RFC3339)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return api.Device{}, "", "", err
	}
	defer tx.Rollback() //nolint:errcheck // após Commit é no-op
	if _, err := tx.ExecContext(ctx, `INSERT INTO device(id,name,created_at) VALUES (?,?,?)`, id, name, now); err != nil {
		return api.Device{}, "", "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO pair_code(code_hash,device_id,expires_at) VALUES (?,?,?)`, hashHex(code), id, exp); err != nil {
		return api.Device{}, "", "", err
	}
	if err := tx.Commit(); err != nil {
		return api.Device{}, "", "", err
	}
	return api.Device{ID: id, Name: name, CreatedAt: now}, code, exp, nil
}

// List devolve os dispositivos, do mais novo para o mais antigo.
func (s *Service) List(ctx context.Context) ([]api.Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+deviceCols+` FROM device ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Get devolve um dispositivo.
func (s *Service) Get(ctx context.Context, id string) (api.Device, error) {
	d, err := scanDevice(s.db.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM device WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// Revoke invalida o dispositivo: o token deixa de valer na hora, o código ainda não usado morre, as assinaturas de push
// são apagadas e os WebSockets abertos caem. Idempotente: revogar de novo não muda revoked_at.
func (s *Service) Revoke(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	var one int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM device WHERE id=?`, id).Scan(&one); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device SET revoked_at=COALESCE(revoked_at,?) WHERE id=?`, s.stamp(), id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pair_code WHERE device_id=? AND used_at IS NULL`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM push_subscription WHERE device_id=?`, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.dropConns(id)
	return nil
}

// Pair troca o código pelo token do dispositivo. O código vale uma vez (a troca é atômica) e 5 minutos.
func (s *Service) Pair(ctx context.Context, code string) (api.PairResult, error) {
	code = strings.TrimSpace(code)
	if code == "" || len(code) > 128 {
		return api.PairResult{}, ErrGone
	}
	tok, err := randHex(32)
	if err != nil {
		return api.PairResult{}, err
	}
	now := s.stamp()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return api.PairResult{}, err
	}
	defer tx.Rollback() //nolint:errcheck
	ch := hashHex(code)
	r, err := tx.ExecContext(ctx, `UPDATE pair_code SET used_at=? WHERE code_hash=? AND used_at IS NULL AND expires_at>?
		AND device_id IN (SELECT id FROM device WHERE revoked_at IS NULL AND token_hash IS NULL)`, now, ch, now)
	if err != nil {
		return api.PairResult{}, err
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return api.PairResult{}, ErrGone
	}
	var id string
	if err := tx.QueryRowContext(ctx, `SELECT device_id FROM pair_code WHERE code_hash=?`, ch).Scan(&id); err != nil {
		return api.PairResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device SET token_hash=?, paired_at=? WHERE id=?`, hashHex(tok), now, id); err != nil {
		return api.PairResult{}, err
	}
	d, err := scanDevice(tx.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM device WHERE id=?`, id))
	if err != nil {
		return api.PairResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return api.PairResult{}, err
	}
	return api.PairResult{Token: tok, Device: d}, nil
}

// Authenticate devolve o id do dispositivo dono do token, se ele existe e não foi revogado. A comparação dos hashes
// é em tempo constante; last_seen_at é gravado no máximo uma vez por minuto por dispositivo.
func (s *Service) Authenticate(ctx context.Context, token string) (string, bool) {
	if token == "" || len(token) > 256 {
		return "", false
	}
	want := hashHex(token)
	var id, got string
	var revoked sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT id, token_hash, revoked_at FROM device WHERE token_hash=?`, want).Scan(&id, &got, &revoked)
	if err != nil || revoked.Valid || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return "", false
	}
	s.touch(ctx, id)
	return id, true
}

func (s *Service) touch(ctx context.Context, id string) {
	now := s.now()
	s.mu.Lock()
	last, ok := s.seen[id]
	if ok && now.Sub(last) < seenEvery {
		s.mu.Unlock()
		return
	}
	s.seen[id] = now
	s.mu.Unlock()
	_, _ = s.db.ExecContext(ctx, `UPDATE device SET last_seen_at=? WHERE id=? AND revoked_at IS NULL`, now.UTC().Format(time.RFC3339), id)
}

// Track registra uma conexão longa (WebSocket) do dispositivo: o contexto devolvido é cancelado quando ele for revogado.
func (s *Service) Track(parent context.Context, id string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	s.mu.Lock()
	s.next++
	n := s.next
	if s.conns[id] == nil {
		s.conns[id] = map[uint64]context.CancelFunc{}
	}
	s.conns[id][n] = cancel
	s.mu.Unlock()
	return ctx, func() {
		s.mu.Lock()
		delete(s.conns[id], n)
		if len(s.conns[id]) == 0 {
			delete(s.conns, id)
		}
		s.mu.Unlock()
		cancel()
	}
}

func (s *Service) dropConns(id string) {
	s.mu.Lock()
	cs := s.conns[id]
	delete(s.conns, id)
	s.mu.Unlock()
	for _, c := range cs {
		c()
	}
}
