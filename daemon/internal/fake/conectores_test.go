package fake

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 25: o contrato que o app (plano 26) usa. Tudo nasce desligado, o MCP do Podium não aparece, a troca diz quando vale,
// conector inexistente é 404, Codex recebe lista vazia com aviso e nada na API traz URL, comando ou env do servidor.
func TestContratoConectoresESkills(t *testing.T) {
	ts, _ := newTestServer(t)
	novo := func(agent, model string) string {
		x := obj(t, call(t, ts, "POST", "/v1/sessions", testToken, api.CreateSessionRequest{Area: api.AreaPessoal, Agent: agent, Model: model, Effort: api.EffortLow, Account: "principal", Folder: "/tmp/x"}, nil))
		return x["id"].(string)
	}
	id := novo(api.AgentClaude, "opus")
	base := "/v1/sessions/" + id + "/connectors"

	r := call(t, ts, "GET", base, testToken, nil, nil)
	if r.status != 200 {
		t.Fatalf("GET = %d %s", r.status, r.body)
	}
	var lista []map[string]any
	_ = json.Unmarshal(r.body, &lista)
	if len(lista) == 0 {
		t.Fatal("lista vazia")
	}
	origens, estados := map[string]bool{}, map[string]bool{}
	for _, c := range lista {
		requireKeys(t, "conector", c, []string{"id", "nome", "origem", "ligado", "estado"})
		if c["ligado"] != false {
			t.Errorf("%v nasceu ligado", c["nome"])
		}
		if c["nome"] == "podium" {
			t.Error("o MCP do Podium apareceu na lista")
		}
		origens[c["origem"].(string)], estados[c["estado"].(string)] = true, true
		for k := range c {
			if k == "url" || k == "env" || k == "headers" || k == "comando" || k == "alvo" {
				t.Errorf("campo %q vazou na API", k)
			}
		}
	}
	for _, o := range []string{api.ConectorOrigemClaudeAI, api.ConectorOrigemUsuario, api.ConectorOrigemProjeto, api.ConectorOrigemPlugin} {
		if !origens[o] {
			t.Errorf("sem conector de origem %q", o)
		}
	}
	for _, e := range []string{api.ConectorOK, api.ConectorErro, api.ConectorPrecisaLogin} {
		if !estados[e] {
			t.Errorf("sem conector no estado %q", e)
		}
	}

	conn := lista[0]["id"].(string)
	// sessão parada: vale agora; ligar é idempotente e aparece na lista
	for i := 0; i < 2; i++ {
		r = call(t, ts, "PUT", base+"/"+conn, testToken, api.ConectorLigarRequest{Ligado: true}, nil)
		var out api.ConectorLigarResponse
		_ = json.Unmarshal(r.body, &out)
		if r.status != 200 || (out.AplicaEm != api.AplicaAgora && out.AplicaEm != api.AplicaProximoTurno) {
			t.Fatalf("PUT = %d %s", r.status, r.body)
		}
	}
	_ = json.Unmarshal(call(t, ts, "GET", base, testToken, nil, nil).body, &lista)
	if lista[0]["ligado"] != true {
		t.Errorf("não ficou ligado: %v", lista[0])
	}
	if r := call(t, ts, "PUT", base+"/nao-existe-000000", testToken, api.ConectorLigarRequest{Ligado: true}, nil); r.status != 404 {
		t.Errorf("conector inexistente = %d, quer 404", r.status)
	}
	if r := call(t, ts, "PUT", "/v1/sessions/nao-existe/connectors/"+conn, testToken, api.ConectorLigarRequest{Ligado: true}, nil); r.status != 404 {
		t.Errorf("sessão inexistente = %d, quer 404", r.status)
	}
	if r := call(t, ts, "GET", base, "errado", nil, nil); r.status != 401 {
		t.Errorf("sem token = %d, quer 401", r.status)
	}

	// autenticar: claude.ai devolve URL; sem URL só a instrução
	var aut api.ConectorAutenticarResponse
	r = call(t, ts, "POST", base+"/"+conn+"/autenticar", testToken, nil, nil)
	_ = json.Unmarshal(r.body, &aut)
	if r.status != 200 || !strings.HasPrefix(aut.URL, "https://claude.ai/") || aut.Instrucao == "" {
		t.Errorf("autenticar claude.ai = %d %s", r.status, r.body)
	}
	r = call(t, ts, "POST", base+"/"+lista[1]["id"].(string)+"/autenticar", testToken, nil, nil)
	aut = api.ConectorAutenticarResponse{}
	_ = json.Unmarshal(r.body, &aut)
	if r.status != 200 || aut.URL != "" || !strings.Contains(aut.Instrucao, "/mcp") {
		t.Errorf("autenticar sem URL = %d %s", r.status, r.body)
	}
	if r := call(t, ts, "POST", base+"/nao-existe-000000/autenticar", testToken, nil, nil); r.status != 404 {
		t.Errorf("autenticar inexistente = %d, quer 404", r.status)
	}

	// Codex: lista vazia com aviso
	cx := novo(api.AgentCodex, "gpt-6.2-astra")
	r = call(t, ts, "GET", "/v1/sessions/"+cx+"/connectors", testToken, nil, nil)
	if r.status != 200 || strings.TrimSpace(string(r.body)) != "[]" || r.header.Get("X-Podium-Aviso") == "" {
		t.Errorf("Codex = %d %s aviso=%q", r.status, r.body, r.header.Get("X-Podium-Aviso"))
	}

	// skills
	var sk []map[string]any
	r = call(t, ts, "GET", "/v1/skills?session="+id, testToken, nil, nil)
	_ = json.Unmarshal(r.body, &sk)
	if r.status != 200 || len(sk) == 0 {
		t.Fatalf("skills = %d %s", r.status, r.body)
	}
	for _, x := range sk {
		requireKeys(t, "skill", x, []string{"nome", "descricao", "origem"})
	}
	if r := call(t, ts, "GET", "/v1/skills?session=nao-existe", testToken, nil, nil); r.status != 404 {
		t.Errorf("skills de sessão inexistente = %d, quer 404", r.status)
	}
}

// Plano 43: o fake serve SVG (com CSP sandbox e nosniff) para quem tem ícone e 404 para quem não tem; conector inexistente é 404.
func TestFakeIconeConector(t *testing.T) {
	ts, _ := newTestServer(t)
	x := obj(t, call(t, ts, "POST", "/v1/sessions", testToken, api.CreateSessionRequest{Area: api.AreaPessoal, Agent: api.AgentClaude, Model: "opus", Effort: api.EffortLow, Account: "principal", Folder: "/tmp/x"}, nil))
	base := "/v1/sessions/" + x["id"].(string) + "/connectors/"
	casos := []struct {
		conn   string
		status int
	}{
		{"usuario-github-d4e5f6", 200},
		{"projeto-banco-a7b8c9", 404},
		{"nao-existe", 404},
	}
	for _, c := range casos {
		r := call(t, ts, "GET", base+c.conn+"/icon", testToken, nil, nil)
		if r.status != c.status {
			t.Fatalf("%s: status %d, quer %d", c.conn, r.status, c.status)
		}
		if c.status == 200 {
			if r.header.Get("Content-Type") != "image/svg+xml" || r.header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(r.header.Get("Content-Security-Policy"), "sandbox") {
				t.Errorf("%s: cabeçalhos %v", c.conn, r.header)
			}
			if !strings.HasPrefix(string(r.body), "<svg") {
				t.Errorf("%s: corpo %q", c.conn, r.body)
			}
		}
	}
	if r := call(t, ts, "GET", base+"usuario-github-d4e5f6/icon", "", nil, nil); r.status != 401 {
		t.Errorf("sem token: %d", r.status)
	}
}
