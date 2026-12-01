package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 13: create_folder pela API — 201 cria a pasta nova no home; fora do home, 400 invalid_request e nada criado.
func TestCreateFolderPelaAPI(t *testing.T) {
	dir, home, fora := t.TempDir(), t.TempDir(), t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	m := session.New(st, session.Options{Launcher: shLauncher{"cat"}, PendingAfter: time.Second,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second, Home: home})
	ts := httptest.NewServer(New(m, Options{Token: tok}).Handler())
	t.Cleanup(func() { ts.Close(); m.Shutdown(); st.Close() })
	e := &env{t: t, ts: ts, m: m, dir: dir}

	corpo := func(folder string) string {
		b, _ := json.Marshal(api.CreateSessionRequest{Title: "x", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: folder, CreateFolder: true})
		return string(b)
	}
	nova := filepath.Join(home, "projetos", "novo")
	code, _, b := e.do("POST", "/v1/sessions", corpo(nova))
	if code != 201 {
		t.Fatalf("pasta nova no home = %d %s", code, b)
	}
	if st, err := os.Stat(nova); err != nil || !st.IsDir() {
		t.Fatalf("a pasta não foi criada: %v", err)
	}

	code, _, b = e.do("POST", "/v1/sessions", corpo(filepath.Join(fora, "nova")))
	if code != 400 || errCode(b) != api.CodeInvalidRequest {
		t.Fatalf("fora do home = %d %s", code, b)
	}
	if _, err := os.Stat(filepath.Join(fora, "nova")); err == nil {
		t.Fatal("criou pasta fora do home")
	}
}
