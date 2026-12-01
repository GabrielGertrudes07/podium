package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Defeito nomeado: token legível por outros usuários da máquina.
func TestTokenArquivoModo600EEstavel(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dados")
	t1, err := LoadOrCreateToken(dir)
	if err != nil || len(t1) < 32 {
		t.Fatalf("token = %q, erro %v", t1, err)
	}
	st, err := os.Stat(filepath.Join(dir, "token"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("modo do arquivo = %v, esperado 0600 (%v)", st.Mode().Perm(), err)
	}
	if t2, _ := LoadOrCreateToken(dir); t2 != t1 {
		t.Error("o token mudou entre chamadas: deveria ser lido do arquivo")
	}
}

func TestRequireTokenPoupaSoHealthz(t *testing.T) {
	h := RequireToken("segredo", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	casos := []struct {
		path, auth string
		want       int
	}{
		{"/healthz", "", 200}, {"/v1/sessions", "", 401}, {"/v1/sessions", "Bearer errado", 401},
		{"/v1/sessions", "Bearer segredo", 200}, {"/v1/sessions", "segredo", 401},
	}
	for _, c := range casos {
		req := httptest.NewRequest("GET", c.path, nil)
		if c.auth != "" {
			req.Header.Set("Authorization", c.auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s com %q: %d, esperado %d", c.path, c.auth, rec.Code, c.want)
		}
	}
}

func TestUUIDv7(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	a, b := NewUUIDv7(), NewUUIDv7()
	if !re.MatchString(a) || a == b {
		t.Errorf("uuids %q %q", a, b)
	}
}
