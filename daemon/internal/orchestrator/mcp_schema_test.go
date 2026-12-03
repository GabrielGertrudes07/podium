package orchestrator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Defeito nomeado: ferramenta sem parâmetro obrigatório (esperar_filhas) saía com
// "required": null. O Claude Code valida inputSchema.required como array e rejeitava o
// tools/list inteiro ("tools.4.inputSchema.required: expected array, received null"),
// então a orquestradora ficava sem nenhuma ferramenta (criar_sessao, esperar, ler...).
func TestToolsListNuncaEmiteRequiredNulo(t *testing.T) {
	d := novoFalsoDaemon(t, 0)
	for _, role := range []string{"", "filha"} {
		var buf strings.Builder
		m := d.mcp(role)
		m.writer = &buf
		m.handle(context.Background(), rpcReq{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "tools/list"})
		var r struct {
			Result struct {
				Tools []struct {
					Name        string `json:"name"`
					InputSchema struct {
						Required json.RawMessage `json:"required"`
					} `json:"inputSchema"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(buf.String()), &r); err != nil {
			t.Fatal(err)
		}
		if len(r.Result.Tools) == 0 {
			t.Fatalf("papel %q: nenhuma ferramenta", role)
		}
		for _, tl := range r.Result.Tools {
			req := strings.TrimSpace(string(tl.InputSchema.Required))
			if req == "null" {
				t.Errorf("papel %q, ferramenta %s: required é null, quer array (ou ausente)", role, tl.Name)
			}
		}
	}
}

// Plano 57 (C): nomes e descrições consistentes. A orquestradora (um modelo) escolhe ferramenta e parâmetro só pelo que o
// tools/list diz; descrição vazia ou nome diferente para a mesma coisa vira chamada errada.
// propEsquema é uma propriedade do esquema; Items.Type é o tipo dos itens de um array (plano 190: depende_de é lista de inteiros).
type propEsquema struct {
	Type, Description string
	Items             struct{ Type string }
}

func listaDeFerramentas(t *testing.T, role string) []struct {
	Name        string
	Description string
	Props       map[string]propEsquema
	Required    []string
} {
	t.Helper()
	d := novoFalsoDaemon(t, 0)
	var buf strings.Builder
	m := d.mcp(role)
	m.writer = &buf
	m.handle(context.Background(), rpcReq{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "tools/list"})
	var r struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				InputSchema struct {
					Properties map[string]propEsquema `json:"properties"`
					Required   []string               `json:"required"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(buf.String()), &r); err != nil {
		t.Fatal(err)
	}
	var out []struct {
		Name        string
		Description string
		Props       map[string]propEsquema
		Required    []string
	}
	for _, x := range r.Result.Tools {
		out = append(out, struct {
			Name        string
			Description string
			Props       map[string]propEsquema
			Required    []string
		}{x.Name, x.Description, x.InputSchema.Properties, x.InputSchema.Required})
	}
	return out
}

func TestEsquemaDasFerramentasEhCompletoEConsistente(t *testing.T) {
	ferr := listaDeFerramentas(t, "")
	nomes := map[string]bool{}
	for _, f := range ferr {
		nomes[f.Name] = true
		if strings.TrimSpace(f.Description) == "" {
			t.Errorf("%s: sem descrição", f.Name)
		}
		for p, def := range f.Props {
			if strings.TrimSpace(def.Description) == "" {
				t.Errorf("%s.%s: parâmetro sem descrição", f.Name, p)
			}
			if def.Type == "" {
				t.Errorf("%s.%s: parâmetro sem tipo", f.Name, p)
			}
			// a mesma coisa tem sempre o mesmo nome: executora é `id` (nunca `sessao`/`session`/`executora`)
			switch p {
			case "sessao", "session", "session_id", "executora", "filha":
				t.Errorf("%s.%s: use `id` para a executora", f.Name, p)
			}
		}
		for _, r := range f.Required {
			if _, ok := f.Props[r]; !ok {
				t.Errorf("%s: obrigatório %q não existe nos parâmetros", f.Name, r)
			}
		}
		// as ferramentas que esperam dizem o limite e o cuidado com o corte do Claude Code (~2 min)
		if def, ok := f.Props["timeout_s"]; ok {
			if !strings.Contains(def.Description, "600") || !strings.Contains(def.Description, "100") || !strings.Contains(def.Description, "não é erro") {
				t.Errorf("%s.timeout_s não explica o limite (600), o teto prático (~100) e que esgotar não é erro: %q", f.Name, def.Description)
			}
		}
	}
	for _, quer := range []string{"criar_sessao", "enviar", "ler", "esperar", "esperar_filhas", "encerrar", "pedir_ao_dono", "decidir_pedido"} {
		if !nomes[quer] {
			t.Errorf("a orquestradora não tem a ferramenta %s", quer)
		}
	}
	// `desde` relê sem esperar e sem consumir: o texto precisa dizer isso e de onde vem o cursor
	for _, f := range ferr {
		if f.Name == "esperar_filhas" {
			d := f.Props["desde"].Description
			if !strings.Contains(d, "cursor") || !strings.Contains(d, "sem esperar") || !strings.Contains(d, "sem consumir") {
				t.Errorf("esperar_filhas.desde pouco claro: %q", d)
			}
		}
	}
	for _, f := range listaDeFerramentas(t, "filha") {
		if f.Name != "reportar_status" && f.Name != "pedir_credencial" {
			t.Errorf("a executora enxerga %s: só reportar_status e pedir_credencial", f.Name)
		}
	}
}

// Defeito nomeado: parâmetro anunciado no esquema mas recusado pela chamada (decodeStrict) — o modelo seguia o esquema e
// recebia "argumentos inválidos". Cada parâmetro declarado tem de ser aceito.
func TestTodoParametroDoEsquemaEAceitoPelaChamada(t *testing.T) {
	d := novoFalsoDaemon(t, 0)
	m := d.mcp("")
	for _, f := range listaDeFerramentas(t, "") {
		for p, def := range f.Props {
			var v any
			switch def.Type {
			case "string":
				v = "x"
			case "integer":
				v = 1
			case "number":
				v = 1.5
			case "boolean":
				v = true
			case "array":
				v = []string{"x"}
				if def.Items.Type == "integer" {
					v = []int{1}
				}
			case "object":
				v = map[string]string{"x": "y"}
			default:
				t.Fatalf("%s.%s: tipo %q sem valor de teste", f.Name, p, def.Type)
			}
			args, _ := json.Marshal(map[string]any{p: v})
			ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
			_, err := m.call(ctx, f.Name, args)
			cancel()
			if err != nil && strings.Contains(err.Error(), "argumentos inválidos") {
				t.Errorf("%s: o esquema anuncia %q mas a chamada recusa: %v", f.Name, p, err)
			}
		}
	}
}
