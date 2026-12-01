package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func preflight(t *testing.T, origem, metodo string) *httptest.ResponseRecorder {
	t.Helper()
	h := CORS(DefaultAllowedOrigins, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("preflight não deve chegar ao handler")
	}))
	r := httptest.NewRequest(http.MethodOptions, "/v1/awake/display", nil)
	r.Header.Set("Origin", origem)
	r.Header.Set("Access-Control-Request-Method", metodo)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Bug 29/11: o app (app://podium) faz PUT em /v1/awake/display e /v1/auto-resume e o preflight barrava.
func TestCORSPreflightLiberaPUTParaOApp(t *testing.T) {
	w := preflight(t, "app://podium", "PUT")
	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d", w.Code)
	}
	if !strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "PUT") {
		t.Fatalf("Allow-Methods sem PUT: %q", w.Header().Get("Access-Control-Allow-Methods"))
	}
	if got := preflight(t, "https://estranho.example", "PUT").Header().Get("Access-Control-Allow-Methods"); got != "" {
		t.Fatalf("origem fora da lista recebeu CORS: %q", got)
	}
}

// Toda rota registrada no daemon (qualquer pacote) precisa ter o método em Allow-Methods,
// senão o app (outra origem) é barrado no preflight e curl não pega.
func TestCORSCobreTodosOsMetodosDasRotas(t *testing.T) {
	permitidos := map[string]bool{}
	for _, m := range strings.Split(preflight(t, "app://podium", "GET").Header().Get("Access-Control-Allow-Methods"), ",") {
		permitidos[strings.TrimSpace(m)] = true
	}
	re := regexp.MustCompile(`Handle(?:Func)?\("([A-Z]+) /`)
	usados := map[string]string{}
	raiz := filepath.Join("..", "..")
	filepath.WalkDir(raiz, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, m := range re.FindAllSubmatch(b, -1) {
			usados[string(m[1])] = p
		}
		return nil
	})
	if len(usados) < 3 {
		t.Fatalf("varredura de rotas achou pouco (%v): o teste ficou cego", usados)
	}
	for m, onde := range usados {
		if !permitidos[m] {
			t.Errorf("rota %s (%s) fora de Access-Control-Allow-Methods %v", m, onde, permitidos)
		}
	}
}
