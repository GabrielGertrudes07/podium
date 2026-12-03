package funcionario

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 131: avatar e cor são identidade visual opcional; o daemon só valida tamanho (até 32) e formato [a-z0-9-].
func TestHTTPAvatarECor(t *testing.T) {
	c := novoCliente(t)
	pasta := t.TempDir()
	base := func(nome string, extra map[string]any) map[string]any {
		m := map[string]any{"nome": nome, "tipo": "script", "comando_coleta": "echo oi", "pasta": pasta, "prazo_s": 30}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	// ausente = vazio
	f0 := c.criar("Sem identidade", "echo oi")
	if f0.Avatar != "" || f0.Cor != "" {
		t.Fatalf("sem avatar/cor veio %q/%q, quer vazio", f0.Avatar, f0.Cor)
	}

	// criar devolve os campos e a lista também
	st, b := c.req("POST", "/v1/funcionarios", base("Com identidade", map[string]any{"avatar": "robo-2", "cor": "azul-1"}))
	var f api.Funcionario
	_ = json.Unmarshal(b, &f)
	if st != 201 || f.Avatar != "robo-2" || f.Cor != "azul-1" {
		t.Fatalf("criar: %d %s", st, b)
	}
	_, b = c.req("GET", "/v1/funcionarios", nil)
	var l api.FuncionarioLista
	_ = json.Unmarshal(b, &l)
	achou := false
	for _, x := range l.Funcionarios {
		if x.ID == f.ID {
			achou = x.Avatar == "robo-2" && x.Cor == "azul-1"
		}
	}
	if !achou {
		t.Fatalf("lista não devolve avatar/cor: %s", b)
	}

	// PATCH muda só eles e soma versão; o resto fica
	st, b = c.req("PATCH", "/v1/funcionarios/"+f.ID, map[string]any{"avatar": "gato", "cor": "verde"})
	var ed api.Funcionario
	_ = json.Unmarshal(b, &ed)
	if st != 200 || ed.Avatar != "gato" || ed.Cor != "verde" || ed.Versao != f.Versao+1 || ed.Nome != f.Nome || ed.ComandoColeta != f.ComandoColeta {
		t.Fatalf("PATCH: %d %s", st, b)
	}
	// PATCH sem eles não mexe
	st, b = c.req("PATCH", "/v1/funcionarios/"+f.ID, map[string]any{"papel": "x"})
	_ = json.Unmarshal(b, &ed)
	if st != 200 || ed.Avatar != "gato" || ed.Cor != "verde" {
		t.Fatalf("PATCH sem identidade perdeu os campos: %d %s", st, b)
	}
	// PATCH com "" limpa (volta ao padrão do app)
	st, b = c.req("PATCH", "/v1/funcionarios/"+f.ID, map[string]any{"avatar": "", "cor": ""})
	ed = api.Funcionario{} // campo vazio é omitido do JSON: não reaproveitar o valor anterior
	_ = json.Unmarshal(b, &ed)
	if st != 200 || ed.Avatar != "" || ed.Cor != "" {
		t.Fatalf("PATCH vazio não limpou: %d %s", st, b)
	}

	// formato inválido ou > 32 = 400 com codigo, em POST e PATCH, e nada é gravado
	ruins := []string{"Robo", "com espaço", "a_b", "ação", strings.Repeat("a", 33), "../x"}
	for _, campo := range []string{"avatar", "cor"} {
		for _, v := range ruins {
			st, b = c.req("POST", "/v1/funcionarios", base("Ruim "+campo, map[string]any{campo: v}))
			if cod, _ := codigo(b); st != 400 || cod != api.FuncErrIdentidadeInvalida {
				t.Errorf("POST %s=%q: %d %s, quer 400 %s", campo, v, st, b, api.FuncErrIdentidadeInvalida)
			}
			st, b = c.req("PATCH", "/v1/funcionarios/"+f.ID, map[string]any{campo: v})
			if cod, _ := codigo(b); st != 400 || cod != api.FuncErrIdentidadeInvalida {
				t.Errorf("PATCH %s=%q: %d %s, quer 400 %s", campo, v, st, b, api.FuncErrIdentidadeInvalida)
			}
		}
	}
	// 32 exatos passa
	if st, b = c.req("PATCH", "/v1/funcionarios/"+f.ID, map[string]any{"avatar": strings.Repeat("a", 32)}); st != 200 {
		t.Errorf("32 caracteres: %d %s, quer 200", st, b)
	}
}
