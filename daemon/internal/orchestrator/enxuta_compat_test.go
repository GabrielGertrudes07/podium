package orchestrator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Plano 37: depois de instalar o binário novo e antes de reiniciar o daemon (decisão do dono), o MCP novo fala com um daemon
// que rejeita campos desconhecidos (400). A executora ainda abre, completa, e o retorno avisa; nunca "erro" que trava a orquestradora.
func TestCriarSessaoComDaemonAntigoAbreCompletaEAvisa(t *testing.T) {
	var corpos []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET":
			w.Write([]byte(`{"agent":"claude","model":"m","effort":"low","folder":"/p"}`))
		case r.Method == "POST":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			corpos = append(corpos, b)
			if _, tem := b["lean"]; tem {
				w.WriteHeader(400)
				w.Write([]byte(`{"error":{"code":"invalid_request","message":"corpo JSON inválido: json: unknown field \"lean\""}}`))
				return
			}
			w.WriteHeader(201)
			w.Write([]byte(`{"id":"f1","title":"t","status":"ativa"}`))
		}
	}))
	defer srv.Close()
	m := &MCP{Cfg: Config{API: srv.URL, Token: "t", Parent: "mae"}, HTTP: srv.Client()}
	txt, err := m.criar(context.Background(), "t", "p", "", "", "", "", "", "", false, true, true, false)
	if err != nil || !strings.Contains(txt, "id=f1") || !strings.Contains(txt, "anterior ao plano 37") {
		t.Fatalf("criar = %q, %v; quer a executora criada com o aviso", txt, err)
	}
	if len(corpos) != 2 || corpos[0]["lean"] != true {
		t.Fatalf("corpos = %v, quer 2 tentativas: a 1ª com lean, a 2ª sem", corpos)
	}
	for _, k := range []string{"lean", "skills", "chrome"} {
		if _, tem := corpos[1][k]; tem {
			t.Errorf("a 2ª tentativa não deve levar %q", k)
		}
	}
}
