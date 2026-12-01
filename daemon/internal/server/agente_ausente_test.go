package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/launcher"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 54 (auditoria 3.2): com o launcher real e o claude fora do PATH do daemon (launchd), criar sessão devolvia
// 500 "falha interna do daemon". Agora é 424 agent_not_found com a causa, o PATH usado e o que fazer.
func TestCriarSessaoSemClaudeNoPathDevolve424Acionavel(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // sem ~/.local/bin com claude de verdade
	t.Setenv("PATH", "/usr/bin:/bin")
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	m := session.New(st, session.Options{Launcher: &launcher.Launcher{},
		CheckAccount: func(string, string) error { return nil }})
	ts := httptest.NewServer(New(m, Options{Token: tok}).Handler())
	t.Cleanup(func() { ts.Close(); m.Shutdown(); st.Close() })

	body, _ := json.Marshal(api.CreateSessionRequest{Title: "t", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "a", Folder: dir})
	req, _ := http.NewRequest("POST", ts.URL+"/v1/sessions", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var env api.ErrorEnvelope
	_ = json.NewDecoder(resp.Body).Decode(&env)
	if resp.StatusCode != 424 || env.Error.Code != api.CodeAgentNotFound {
		t.Fatalf("status %d, código %q; quer 424 agent_not_found (msg %q)", resp.StatusCode, env.Error.Code, env.Error.Message)
	}
	for _, parte := range []string{"claude não encontrado no PATH do daemon", "PATH=/usr/bin:/bin", "scripts/instalar.sh"} {
		if !strings.Contains(env.Error.Message, parte) {
			t.Errorf("mensagem sem %q: %s", parte, env.Error.Message)
		}
	}
}
