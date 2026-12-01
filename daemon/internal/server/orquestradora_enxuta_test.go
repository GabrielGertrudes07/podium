package server

import (
	"encoding/json"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 37: a executora aberta por orquestradora nasce ENXUTA (só o MCP do Podium); plano 44: e SEM skills (skills:true as liga);
// os parâmetros lean/skills/chrome do criar_sessao mudam isso, e a chave de idempotência os distingue.
func TestCriarSessaoPadraoEnxutaSemSkills(t *testing.T) {
	o := setupOrq(t, "cat", 0)
	mae := o.mk("pessoal", true, "")
	c := o.mcp(mae, 0)

	txt, isErr := c.call("criar_sessao", map[string]any{"titulo": "padrao", "prompt": "x"})
	if isErr {
		t.Fatalf("criar_sessao: %s", txt)
	}
	f := o.session(idDaExecutora(t, txt))
	if !f.Lean || f.Skills || f.Chrome {
		t.Errorf("padrão da executora = lean %v skills %v chrome %v, quer true/false/false", f.Lean, f.Skills, f.Chrome)
	}

	txt, isErr = c.call("criar_sessao", map[string]any{"titulo": "com skills", "prompt": "x", "skills": true})
	if isErr {
		t.Fatalf("criar_sessao skills:true: %s", txt)
	}
	if h := o.session(idDaExecutora(t, txt)); !h.Lean || !h.Skills || h.Chrome {
		t.Errorf("skills:true = lean %v skills %v chrome %v, quer true/true/false", h.Lean, h.Skills, h.Chrome)
	}

	txt, isErr = c.call("criar_sessao", map[string]any{"titulo": "padrao", "prompt": "x", "lean": false, "skills": false, "chrome": true})
	if isErr {
		t.Fatalf("criar_sessao com modos: %s", txt)
	}
	g := o.session(idDaExecutora(t, txt))
	if g.ID == f.ID {
		t.Fatalf("modos diferentes são outra executora (a chave de idempotência inclui os modos)")
	}
	if g.Lean || g.Skills || !g.Chrome {
		t.Errorf("com lean=false skills=false chrome=true: lean %v skills %v chrome %v", g.Lean, g.Skills, g.Chrome)
	}

	// retry da mesma chamada devolve a mesma executora
	txt, _ = c.call("criar_sessao", map[string]any{"titulo": "padrao", "prompt": "x", "lean": false, "skills": false, "chrome": true})
	if idDaExecutora(t, txt) != g.ID {
		t.Errorf("retry = %q, quer a mesma executora %s", txt, g.ID)
	}
}

// Pela API (POST /v1/sessions) omitir os campos mantém o comportamento de antes; só o criar_sessao tem o padrão enxuto.
func TestAPISemCamposNaoViraEnxuta(t *testing.T) {
	o := setupOrq(t, "cat", 0)
	s := o.session(o.mk("pessoal", false, ""))
	if s.Lean || !s.Skills || s.Chrome {
		t.Errorf("POST /v1/sessions sem os campos = lean %v skills %v chrome %v, quer false/true/false", s.Lean, s.Skills, s.Chrome)
	}
	var b map[string]any
	code, raw := o.do(tok, "GET", "/v1/sessions/"+s.ID, "")
	if code != 200 || json.Unmarshal(raw, &b) != nil || b["lean"] != false || b["skills"] != true || b["chrome"] != false {
		t.Errorf("GET traz lean/skills/chrome sempre: %s", raw)
	}
	_ = api.Session{}
}
