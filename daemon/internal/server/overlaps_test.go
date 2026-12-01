package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/mapa"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// runnerMapa finge git/gh: pasta1 e pasta2 são o mesmo repositório; a executora da outra orquestradora mexeu em a.go.
type runnerMapa struct{ pasta1, pasta2 string }

func (r runnerMapa) Run(_ context.Context, dir, name string, args ...string) (string, error) {
	cmd := name + " " + strings.Join(args, " ")
	switch {
	case strings.Contains(cmd, "--git-common-dir"):
		return "/repo/.git\n", nil
	case strings.Contains(cmd, "--show-toplevel"):
		return r.pasta1 + "\n", nil
	case cmd == "git diff --name-only origin/main...HEAD" && dir == r.pasta2:
		return "a.go\n", nil
	case name == "gh":
		return "[]", nil
	}
	return "", nil
}

// Plano 91.8: GET /v1/overlaps vê a sessão viva de OUTRA orquestradora na mesma pasta, mas não a própria orquestradora.
func TestOverlapsPelaAPIVeExecutoraDeOutraOrquestradora(t *testing.T) {
	dir, p1, p2 := t.TempDir(), t.TempDir(), t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	m := session.New(st, session.Options{Launcher: shLauncher{"cat"}, PendingAfter: time.Second,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second, Home: dir})
	ts := httptest.NewServer(New(m, Options{Token: tok, Mapa: mapa.New(runnerMapa{p1, p2}, 0)}).Handler())
	t.Cleanup(func() { ts.Close(); m.Shutdown(); st.Close() })
	e := &env{t: t, ts: ts, m: m, dir: dir}
	criar := func(folder string, orq bool, pai *string) string {
		b, _ := json.Marshal(api.CreateSessionRequest{Title: "s", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: folder, Orchestrator: orq, ParentID: pai})
		code, _, body := e.do("POST", "/v1/sessions", string(b))
		if code != 201 {
			t.Fatalf("criar = %d %s", code, body)
		}
		var s api.Session
		_ = json.Unmarshal([]byte(body), &s)
		return s.ID
	}
	orqA := criar(p1, true, nil)
	orqB := criar(p2, true, nil)
	criar(p2, false, &orqB)

	code, _, body := e.do("GET", "/v1/overlaps?session="+orqA+"&files=a.go,../fora.go", "")
	if code != 200 {
		t.Fatalf("overlaps = %d %s", code, body)
	}
	var got api.Overlaps
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 1 || len(got.Items) != 1 || got.Items[0].Touchers[0].Orchestrator != orqB || !strings.Contains(got.Items[0].Suggestion, "COORDENACAO") {
		t.Fatalf("mapa inesperado: %s", body)
	}
	if code, _, _ := e.do("GET", "/v1/overlaps", ""); code != 400 {
		t.Fatalf("sem session = %d, quer 400", code)
	}
	if code, _, _ := e.do("GET", "/v1/overlaps?session=nao-existe", ""); code != 404 {
		t.Fatalf("sessão inexistente = %d, quer 404", code)
	}
}
