package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/fscomplete"
)

func servidorFS(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	for _, d := range []string{"Projetos/podium", "Projetos/pedidos", ".segredo"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(New(nil, Options{Token: tok, Home: home}).Handler())
	t.Cleanup(ts.Close)
	return ts, home
}

func getFS(t *testing.T, ts *httptest.Server, query string, comToken bool) (int, []byte) {
	t.Helper()
	r, _ := http.NewRequest("GET", ts.URL+"/v1/fs/complete"+query, nil)
	if comToken {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func TestFSCompletePelaAPI(t *testing.T) {
	ts, home := servidorFS(t)
	code, b := getFS(t, ts, "?path=%7E%2FProjetos%2Fp", true)
	var r fscomplete.Result
	_ = json.Unmarshal(b, &r)
	if code != 200 || len(r.Items) != 2 || r.Items[0].Name != "pedidos" || r.Items[1].Path != filepath.Join(home, "Projetos", "podium") {
		t.Fatalf("%d %s", code, b)
	}
	// ocultas só quando pedidas
	_, b = getFS(t, ts, "?path=%7E%2F", true)
	r = fscomplete.Result{}
	_ = json.Unmarshal(b, &r)
	if len(r.Items) != 1 || r.Items[0].Name != "Projetos" {
		t.Fatalf("sem hidden: %s", b)
	}
	_, b = getFS(t, ts, "?path=%7E%2F&hidden=true", true)
	r = fscomplete.Result{}
	_ = json.Unmarshal(b, &r)
	if len(r.Items) != 2 || r.Items[0].Name != ".segredo" {
		t.Fatalf("com hidden: %s", b)
	}
}

func TestFSCompleteExigeToken(t *testing.T) {
	ts, _ := servidorFS(t)
	if code, b := getFS(t, ts, "?path=%7E%2F", false); code != 401 {
		t.Fatalf("sem token = %d %s", code, b)
	}
}

// Defeito nomeado: a rota deixava ler pastas de fora do home (".." e caminho absoluto).
func TestFSCompleteRecusaForaDoHomeEEntradaInvalida(t *testing.T) {
	ts, _ := servidorFS(t)
	for q, want := range map[string]int{
		"?path=%7E%2F..%2F":                 403,
		"?path=%2Fetc%2F":                   403,
		"?path=":                            400,
		"?":                                 400,
		"?path=relativo":                    400,
		"?path=%7E%2F&limit=0":              400,
		"?path=%7E%2F&limit=9999":           400,
		"?path=%7E%2F&hidden=talvez":        400,
		"?path=%7E%2FProjetos%2F&limit=abc": 400,
	} {
		code, b := getFS(t, ts, q, true)
		if code != want {
			t.Errorf("%s = %d %s, queria %d", q, code, b, want)
		}
	}
}

func TestFSCompleteSoLoopback(t *testing.T) {
	h := fscomplete.Handler(t.TempDir())
	for addr, want := range map[string]int{"127.0.0.1:5000": 200, "[::1]:5000": 200, "192.168.0.9:5000": 403, "10.0.0.2:1": 403, "lixo": 403} {
		r := httptest.NewRequest("GET", "/v1/fs/complete?path=%7E%2F", nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		h(w, r)
		if w.Code != want {
			t.Errorf("%s = %d %s, queria %d", addr, w.Code, w.Body.String(), want)
		}
	}
}
