package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/conectores"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

const listaMcp = "claude.ai LOJA MCP: https://mcp.loja.example/mcp?key=SEGREDO-URL - ! Needs authentication\n" +
	"github: https://api.github.example/mcp (HTTP) - ✔ Connected\n" +
	"banco: npx banco --token SEGREDO-ARG - ✘ Failed to connect — SEGREDO-CORPO\n"

// Plano 25 pela API real: lista, liga/desliga, autenticar, skills; segredo nunca sai; só o token mestre alcança as rotas.
func TestConectoresESkillsPelaAPI(t *testing.T) {
	cfg := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cfg, "skills", "depurar"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "skills", "depurar", "SKILL.md"), []byte("---\nname: depurar\ndescription: Acha a causa raiz.\n---\ncorpo SEGREDO-SKILL\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := setupOrqOpts(t, "cat", 0, nil, func(op *session.Options) {
		op.Conectores = session.ConectoresOpt{
			Descobridor: &conectores.Descobridor{Rodar: func(context.Context, string, string) ([]byte, error) { return []byte(listaMcp), nil }},
			Skills:      &conectores.Skills{},
			ConfigDir:   func(string) string { return cfg },
		}
	})
	sid := o.mk("pessoal", false, "")
	base := "/v1/sessions/" + sid + "/connectors"

	code, raw := o.do(tok, "GET", base, "")
	if code != 200 {
		t.Fatalf("GET = %d %s", code, raw)
	}
	var ls []api.Conector
	if err := json.Unmarshal(raw, &ls); err != nil || len(ls) != 3 {
		t.Fatalf("lista: %v %s", err, raw)
	}
	var loja, github api.Conector
	for _, c := range ls {
		if c.Ligado {
			t.Errorf("%s nasceu ligado", c.Nome)
		}
		switch c.Nome {
		case "claude.ai LOJA MCP":
			loja = c
		case "github":
			github = c
		}
	}
	if loja.Origem != api.ConectorOrigemClaudeAI || loja.Estado != api.ConectorPrecisaLogin || github.Estado != api.ConectorOK {
		t.Fatalf("origem/estado: %+v %+v", loja, github)
	}

	// liga: 200 com aplica_em válido; aparece ligado; repetir é idempotente
	for i := 0; i < 2; i++ {
		code, raw = o.do(tok, "PUT", base+"/"+github.ID, `{"ligado":true}`)
		var r api.ConectorLigarResponse
		_ = json.Unmarshal(raw, &r)
		if code != 200 || (r.AplicaEm != api.AplicaAgora && r.AplicaEm != api.AplicaProximoTurno) {
			t.Fatalf("PUT ligar = %d %s", code, raw)
		}
	}
	_, raw = o.do(tok, "GET", base, "")
	_ = json.Unmarshal(raw, &ls)
	for _, c := range ls {
		if (c.ID == github.ID) != c.Ligado {
			t.Errorf("%s ligado=%v", c.Nome, c.Ligado)
		}
	}
	if regras, _ := o.m.RegrasConectores(sid); len(regras) != 1 || regras[0].Nome != "github" {
		t.Errorf("regras que o launcher lê: %+v", regras)
	}
	// corpo vazio ou desconhecido não liga nem desliga nada
	for _, corpo := range []string{"", `{"ligado":true,"x":1}`, `nao-json`} {
		if code, raw = o.do(tok, "PUT", base+"/"+github.ID, corpo); code != 400 {
			t.Errorf("PUT %q = %d %s, quer 400", corpo, code, raw)
		}
	}
	if regras, _ := o.m.RegrasConectores(sid); len(regras) != 1 {
		t.Errorf("um PUT inválido mudou o estado: %+v", regras)
	}
	// desliga
	if code, raw = o.do(tok, "PUT", base+"/"+github.ID, `{"ligado":false}`); code != 200 {
		t.Fatalf("PUT desligar = %d %s", code, raw)
	}
	if regras, _ := o.m.RegrasConectores(sid); len(regras) != 0 {
		t.Errorf("depois de desligar: %+v", regras)
	}

	// 404: conector e sessão inexistentes
	for _, c := range []struct{ metodo, path, corpo string }{
		{"PUT", base + "/usuario-nao-existe-aaaaaa", `{"ligado":true}`},
		{"POST", base + "/usuario-nao-existe-aaaaaa/autenticar", ""},
		{"GET", "/v1/sessions/nao-existe/connectors", ""},
		{"PUT", "/v1/sessions/nao-existe/connectors/" + github.ID, `{"ligado":true}`},
		{"GET", "/v1/skills?session=nao-existe", ""},
	} {
		if code, raw := o.do(tok, c.metodo, c.path, c.corpo); code != 404 {
			t.Errorf("%s %s = %d %s, quer 404", c.metodo, c.path, code, raw)
		}
	}

	// skills: nome, descrição e origem; sem o corpo do SKILL.md
	code, raw = o.do(tok, "GET", "/v1/skills?session="+sid, "")
	var sk []api.Skill
	if err := json.Unmarshal(raw, &sk); err != nil || code != 200 || len(sk) != 1 || sk[0].Nome != "depurar" || sk[0].Origem != api.SkillOrigemUsuario || sk[0].Descricao != "Acha a causa raiz." {
		t.Fatalf("skills = %d %s", code, raw)
	}

	// o token de escopo da orquestradora e o sem token não alcançam nenhuma das rotas
	mae := o.mk("pessoal", true, "")
	for _, c := range []struct{ metodo, path, corpo string }{
		{"GET", base, ""}, {"PUT", base + "/" + github.ID, `{"ligado":true}`}, {"POST", base + "/" + github.ID + "/autenticar", ""}, {"GET", "/v1/skills?session=" + sid, ""},
	} {
		if code, _ := o.do(o.sc.Issue(mae), c.metodo, c.path, c.corpo); code != 403 {
			t.Errorf("%s %s com token de escopo = %d, quer 403", c.metodo, c.path, code)
		}
		if code, _ := o.do("errado", c.metodo, c.path, c.corpo); code != 401 {
			t.Errorf("%s %s com token errado = %d, quer 401", c.metodo, c.path, code)
		}
	}

	// segredo nenhum saiu em nenhuma resposta (URL e argumentos do servidor, corpo do erro, corpo do SKILL.md)
	o.mu.Lock()
	visto := o.seen.String()
	o.mu.Unlock()
	for _, seg := range []string{"SEGREDO-URL", "SEGREDO-ARG", "SEGREDO-CORPO", "SEGREDO-SKILL", "mcp.loja.example"} {
		if strings.Contains(visto, seg) {
			t.Errorf("%q vazou numa resposta da API", seg)
		}
	}
}

// Servidor stdio não tem login por navegador: a resposta é só a instrução (abrir como terminal e /mcp), nunca URL nem comando.
func TestAutenticarConectorStdioDaSoInstrucao(t *testing.T) {
	o := setupOrqOpts(t, "cat", 0, nil, func(op *session.Options) {
		op.Conectores = session.ConectoresOpt{
			Descobridor: &conectores.Descobridor{Rodar: func(context.Context, string, string) ([]byte, error) { return []byte(listaMcp), nil }},
			Login:       &conectores.Login{Claude: func() (string, error) { return "/nao/roda", nil }},
		}
	})
	sid := o.mk("pessoal", false, "")
	_, raw := o.do(tok, "GET", "/v1/sessions/"+sid+"/connectors", "")
	var ls []api.Conector
	_ = json.Unmarshal(raw, &ls)
	var banco api.Conector
	for _, c := range ls {
		if c.Nome == "banco" {
			banco = c
		}
	}
	code, raw := o.do(tok, "POST", "/v1/sessions/"+sid+"/connectors/"+banco.ID+"/autenticar", "")
	var out api.ConectorAutenticarResponse
	if err := json.Unmarshal(raw, &out); err != nil || code != 200 || out.URL != "" || !strings.Contains(out.Instrucao, "/mcp") || strings.Contains(string(raw), "SEGREDO-ARG") {
		t.Fatalf("autenticar stdio = %d %s", code, raw)
	}
}

// Nit 4 da revisão do #163: o aviso do Codex tem acento e cabeçalho HTTP é ASCII (o fetch lia "nÃ£o"). Vai em percent-encoding UTF-8 e o
// cabeçalho é exposto para o cliente de outra origem.
func TestAvisoDoCodexVaiAsciiEExposto(t *testing.T) {
	o := setupOrqOpts(t, "cat", 0, nil, func(op *session.Options) {
		op.Conectores = session.ConectoresOpt{Descobridor: &conectores.Descobridor{Rodar: func(context.Context, string, string) ([]byte, error) { return []byte(listaMcp), nil }}}
	})
	b := strings.Replace(o.body("pessoal", o.dir, false, ""), `"agent":"claude"`, `"agent":"codex"`, 1)
	code, raw := o.do(tok, "POST", "/v1/sessions", b)
	if code != 201 {
		t.Skipf("não consegui criar sessão Codex neste cenário (%d %s)", code, raw)
	}
	var s api.Session
	_ = json.Unmarshal(raw, &s)
	r, _ := http.NewRequest("GET", o.ts.URL+"/v1/sessions/"+s.ID+"/connectors", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	h := resp.Header.Get(HeaderAviso)
	for _, c := range []byte(h) {
		if c >= 0x80 || c < 0x20 {
			t.Fatalf("o cabeçalho tem byte fora do ASCII (%q)", h)
		}
	}
	if dec, err := url.PathUnescape(h); err != nil || dec != session.AvisoCodexSemConectores {
		t.Errorf("aviso decodificado = %q (%v), quer %q", dec, err, session.AvisoCodexSemConectores)
	}
	if !strings.Contains(resp.Header.Get("Access-Control-Expose-Headers"), HeaderAviso) {
		t.Errorf("o cabeçalho de aviso não está exposto: %q", resp.Header.Get("Access-Control-Expose-Headers"))
	}
}

// Cadastro de conector novo pela API: o servidor entra na configuração do Claude Code (claude mcp add-json), aparece na lista, já
// ligado na sessão; remover desliga e tira da configuração. Credencial nunca volta na resposta.
func TestCadastrarERemoverConectorPelaAPI(t *testing.T) {
	var mu = make(chan struct{}, 1)
	mu <- struct{}{}
	lista := "github: https://api.github.example/mcp (HTTP) - ✔ Connected\n"
	var chamadas []string
	desc := &conectores.Descobridor{Rodar: func(context.Context, string, string) ([]byte, error) {
		<-mu
		defer func() { mu <- struct{}{} }()
		return []byte(lista), nil
	}}
	ger := &conectores.Gerenciador{
		Rodar: func(_ context.Context, _, _ string, stdin []byte, a ...string) ([]byte, []byte, error) {
			<-mu
			defer func() { mu <- struct{}{} }()
			chamadas = append(chamadas, strings.Join(a, " "))
			switch a[1] {
			case "add-json":
				if strings.Contains(lista, a[4]+":") {
					return nil, []byte("MCP server " + a[4] + " already exists in user config"), context.Canceled
				}
				lista += a[4] + ": https://novo.example/mcp (HTTP) - ✔ Connected\n"
			case "remove":
				lista = strings.Replace(lista, a[2]+": https://novo.example/mcp (HTTP) - ✔ Connected\n", "", 1)
			}
			return []byte("ok"), nil, nil
		},
		Mudou: func(string, string) { desc.InvalidarTudo() },
	}
	o := setupOrqOpts(t, "cat", 0, nil, func(op *session.Options) {
		op.Conectores = session.ConectoresOpt{Descobridor: desc, Gerenciador: ger}
	})
	sid := o.mk("pessoal", false, "")
	base := "/v1/sessions/" + sid + "/connectors"
	if code, raw := o.do(tok, "GET", base, ""); code != 200 {
		t.Fatalf("GET = %d %s", code, raw)
	}

	code, raw := o.do(tok, "POST", base, `{"nome":"novo","tipo":"http","url":"https://novo.example/mcp","headers":{"Authorization":"Bearer SEGREDO-FALSO"},"ligar":true}`)
	if code != 201 || strings.Contains(string(raw), "SEGREDO") {
		t.Fatalf("POST = %d %s", code, raw)
	}
	var r api.ConectorNovoResponse
	if err := json.Unmarshal(raw, &r); err != nil || r.ID != conectores.ID(api.ConectorOrigemUsuario, "novo") || !r.Ligado {
		t.Fatalf("resposta: %v %s", err, raw)
	}
	_, raw = o.do(tok, "GET", base, "")
	var ls []api.Conector
	_ = json.Unmarshal(raw, &ls)
	achou := false
	for _, c := range ls {
		if c.ID == r.ID {
			achou = c.Ligado
		}
	}
	if !achou {
		t.Fatalf("conector novo não aparece ligado: %s", raw)
	}

	// nome repetido = 400; pedido inválido = 400 sem chamar o claude
	if code, raw = o.do(tok, "POST", base, `{"nome":"novo","tipo":"http","url":"https://novo.example/mcp"}`); code != 400 {
		t.Fatalf("repetido = %d %s", code, raw)
	}
	antes := len(chamadas)
	for _, corpo := range []string{`{"nome":"a b","tipo":"http","url":"https://x.example"}`, `{"nome":"a","tipo":"stdio"}`, `{"nome":"a","tipo":"http","url":"https://x.example","campo":1}`} {
		if code, raw = o.do(tok, "POST", base, corpo); code != 400 {
			t.Errorf("POST %s = %d %s, quer 400", corpo, code, raw)
		}
	}
	if len(chamadas) != antes {
		t.Errorf("pedido inválido chamou o claude: %q", chamadas[antes:])
	}

	// remover: desliga na sessão e tira da configuração; conector de outra origem não se remove por aqui
	if code, raw = o.do(tok, "DELETE", base+"/"+r.ID, ""); code != 204 {
		t.Fatalf("DELETE = %d %s", code, raw)
	}
	if regras, _ := o.m.RegrasConectores(sid); len(regras) != 0 {
		t.Errorf("continuou ligado depois de remover: %+v", regras)
	}
	if chamadas[len(chamadas)-1] != "mcp remove novo" {
		t.Errorf("última chamada = %q", chamadas[len(chamadas)-1])
	}
	if code, raw = o.do(tok, "DELETE", base+"/"+r.ID, ""); code != 404 {
		t.Errorf("DELETE de novo = %d %s, quer 404", code, raw)
	}
}
