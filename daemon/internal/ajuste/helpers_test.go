package ajuste

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

type eventos struct {
	mu  sync.Mutex
	lst []api.ConfigMudouData
}

func (e *eventos) publish(typ string, data any) {
	if typ != api.EventConfigMudou {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lst = append(e.lst, data.(api.ConfigMudouData))
}

func (e *eventos) n() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.lst)
}

// novo cria um serviço sobre um banco SQLite em memória com todas as migrations (nunca a pasta real do Podium).
func novo(t *testing.T, mod func(*Options)) (*Service, *sql.DB, *eventos) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	ev := &eventos{}
	opt := Options{DB: st.DB(), Publish: ev.publish, Now: func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC) },
		Env: func(string) string { return "" }, VersaoPodium: "teste"}
	if mod != nil {
		mod(&opt)
	}
	s, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	return s, st.DB(), ev
}

func patch(versao int64, valores map[string]any) api.ConfigPatchRequest {
	m := map[string]json.RawMessage{}
	for k, v := range valores {
		b, _ := json.Marshal(v)
		m[k] = b
	}
	return api.ConfigPatchRequest{Versao: versao, Valores: m}
}

func meta(t *testing.T, db *sql.DB, chave string) (string, bool) {
	t.Helper()
	var v string
	err := db.QueryRow(`SELECT value FROM meta WHERE key = ?`, chave).Scan(&v)
	if err == sql.ErrNoRows {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return v, true
}

func setMeta(t *testing.T, db *sql.DB, k, v string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
		t.Fatal(err)
	}
}

func contaLinhas(t *testing.T, db *sql.DB, q string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
