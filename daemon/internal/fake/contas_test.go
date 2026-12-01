package fake

import (
	"net/http"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func listaContas(t *testing.T, call func(method, path string, body any) resp) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, it := range obj(t, call("GET", "/v1/accounts", nil))["items"].([]any) {
		m := it.(map[string]any)
		out[m["id"].(string)] = m
	}
	return out
}

// Plano 53: o fake responde como o daemon real (códigos e validações), porque o app e o e2e dependem dele.
func TestFakeCadastroDeContas(t *testing.T) {
	ts, _ := newTestServer(t)
	c := func(method, path string, body any) resp { return call(t, ts, method, path, testToken, body, nil) }

	casos := []struct {
		nome   string
		body   any
		status int
	}{
		{"nome vazio", api.CreateAccountRequest{Name: " ", Provider: "claude"}, 400},
		{"nome só com símbolo", api.CreateAccountRequest{Name: "!!!", Provider: "claude"}, 400},
		{"provedor inválido", api.CreateAccountRequest{Name: "X", Provider: "gemini"}, 400},
		{"dir junto com own_folder", api.CreateAccountRequest{Name: "X", Provider: "claude", Dir: "/tmp/a", OwnFolder: true}, 400},
		{"dir relativo", api.CreateAccountRequest{Name: "X", Provider: "claude", Dir: "contas/x"}, 400},
		{"dir inexistente", api.CreateAccountRequest{Name: "X", Provider: "claude", Dir: "/tmp/inexistente"}, 400},
		{"nome repetido sem diferenciar maiúsculas", api.CreateAccountRequest{Name: "principal", Provider: "claude"}, 409},
	}
	for _, k := range casos {
		if got := c("POST", "/v1/accounts", k.body); got.status != k.status {
			t.Errorf("%s: status %d, esperado %d (%s)", k.nome, got.status, k.status, got.body)
		}
	}
	if r := c("POST", "/v1/accounts", map[string]any{"name": "X", "provider": "claude", "campo_novo": 1}); r.status != 400 {
		t.Errorf("campo desconhecido deveria dar 400, deu %d", r.status)
	}

	r := c("POST", "/v1/accounts", api.CreateAccountRequest{Name: "Conta Nova", Provider: "codex", OwnFolder: true})
	if r.status != http.StatusCreated {
		t.Fatalf("cadastro: %d %s", r.status, r.body)
	}
	m := obj(t, r)
	if m["id"] != "conta-nova" || m["provider"] != api.ProviderOpenAI || m["login"] != api.LoginOut || m["folder"] != api.FolderOwn {
		t.Fatalf("conta criada: %v", m)
	}
	if got := listaContas(t, c); got["conta-nova"] == nil {
		t.Fatal("conta cadastrada não aparece em GET /v1/accounts")
	}

	// renomear: o id não muda; nome de outra conta dá 409
	if r := c("PATCH", "/v1/accounts/conta-nova", api.RenameAccountRequest{Name: "Principal"}); r.status != 409 {
		t.Errorf("renomear para nome de outra conta: %d", r.status)
	}
	if r := c("PATCH", "/v1/accounts/conta-nova", api.RenameAccountRequest{Name: "Trabalho Codex"}); r.status != 200 || obj(t, r)["id"] != "conta-nova" || obj(t, r)["name"] != "Trabalho Codex" {
		t.Errorf("renomear: %d %s", r.status, r.body)
	}
	if r := c("PATCH", "/v1/accounts/nao-existe", api.RenameAccountRequest{Name: "Y"}); r.status != 404 {
		t.Errorf("renomear inexistente: %d", r.status)
	}

	// abrir sessão na conta: vira "com login" e conta como sessão viva, que bloqueia a remoção
	rs := c("POST", "/v1/sessions", api.CreateSessionRequest{Area: api.AreaPessoal, Agent: api.AgentCodex, Model: "gpt-x", Effort: api.EffortLow, Account: "conta-nova", Folder: "/tmp/p"})
	if rs.status != http.StatusCreated {
		t.Fatalf("sessão na conta nova: %d %s", rs.status, rs.body)
	}
	cn := listaContas(t, c)["conta-nova"]
	if cn["login"] != api.LoginOK || cn["live_sessions"] != float64(1) {
		t.Errorf("depois da sessão: %v", cn)
	}
	if r := c("DELETE", "/v1/accounts/conta-nova", nil); r.status != 409 {
		t.Errorf("remover com sessão viva deveria dar 409, deu %d", r.status)
	}
	if r := c("DELETE", "/v1/sessions/"+obj(t, rs)["id"].(string), nil); r.status >= 300 {
		t.Fatalf("encerrar a sessão: %d %s", r.status, r.body)
	}
	if r := c("DELETE", "/v1/accounts/conta-nova", nil); r.status != 204 {
		t.Errorf("remover sem sessão viva: %d %s", r.status, r.body)
	}
	if got := listaContas(t, c); got["conta-nova"] != nil {
		t.Error("conta removida continua na lista")
	}
	if r := c("DELETE", "/v1/accounts/conta-nova", nil); r.status != 404 {
		t.Errorf("remover duas vezes: %d", r.status)
	}

	if r := c("GET", "/v1/accounts/sugestoes", nil); r.status != 200 || obj(t, r)["items"] == nil {
		t.Errorf("sugestões: %d %s", r.status, r.body)
	}
	for _, rota := range [][2]string{{"POST", "/v1/accounts"}, {"PATCH", "/v1/accounts/principal"}, {"DELETE", "/v1/accounts/principal"}, {"GET", "/v1/accounts/sugestoes"}} {
		if r := call(t, ts, rota[0], rota[1], "", nil, nil); r.status != 401 {
			t.Errorf("%s %s sem token: %d", rota[0], rota[1], r.status)
		}
	}
}

// Plano 72: o fake simula o login pelo daemon (o app testa a tela de login contra ele).
func TestFakeLoginPeloDaemon(t *testing.T) {
	ts, _ := newTestServer(t)
	c := func(method, path string, body any) resp { return call(t, ts, method, path, testToken, body, nil) }
	if r := c("POST", "/v1/accounts/fantasma/login", nil); r.status != 404 {
		t.Fatalf("conta desconhecida: %d", r.status)
	}
	c("POST", "/v1/accounts", api.CreateAccountRequest{Name: "Nova", Provider: "claude", OwnFolder: true})
	r := c("POST", "/v1/accounts/nova/login", nil)
	if m := obj(t, r); r.status != 202 || m["state"] != api.LoginFlowWaiting || m["accepts_code"] != true || m["url"] == "" {
		t.Fatalf("início: %d %v", r.status, m)
	}
	if r := c("POST", "/v1/accounts/nova/login/code", api.AccountLoginCodeRequest{Code: ""}); r.status != 400 {
		t.Fatalf("código vazio: %d", r.status)
	}
	if m := obj(t, c("POST", "/v1/accounts/nova/login/code", api.AccountLoginCodeRequest{Code: "abc#ok"})); m["state"] != api.LoginFlowOK {
		t.Fatalf("código bom: %v", m)
	}
	if got := listaContas(t, c)["nova"]; got["login"] != api.LoginOK {
		t.Fatalf("depois do login a conta fica logada: %v", got)
	}
	if r := c("POST", "/v1/accounts/nova/login/code", api.AccountLoginCodeRequest{Code: "x#ok"}); r.status != 409 {
		t.Fatalf("código sem login em andamento: %d", r.status)
	}

	c("POST", "/v1/accounts", api.CreateAccountRequest{Name: "Cx", Provider: "codex", OwnFolder: true})
	c("POST", "/v1/accounts/cx/login", nil)
	if m := obj(t, c("GET", "/v1/accounts/cx/login", nil)); m["state"] != api.LoginFlowWaiting {
		t.Fatalf("codex na primeira consulta: %v", m)
	}
	if m := obj(t, c("GET", "/v1/accounts/cx/login", nil)); m["state"] != api.LoginFlowOK {
		t.Fatalf("codex na segunda consulta: %v", m)
	}
	c("POST", "/v1/accounts/nova/login", nil)
	if m := obj(t, c("DELETE", "/v1/accounts/nova/login", nil)); m["state"] != api.LoginFlowCanceled {
		t.Fatalf("cancelar: %v", m)
	}
}
