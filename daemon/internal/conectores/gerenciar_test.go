package conectores

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func TestMontarJSON(t *testing.T) {
	casos := []struct {
		nome   string
		req    api.ConectorNovoRequest
		erro   bool
		espera map[string]any
	}{
		{"http com header", api.ConectorNovoRequest{Nome: "sentry", Tipo: "http", URL: "https://mcp.exemplo.test/mcp", Headers: map[string]string{"Authorization": "Bearer FALSO"}},
			false, map[string]any{"type": "http", "url": "https://mcp.exemplo.test/mcp", "headers": map[string]any{"Authorization": "Bearer FALSO"}}},
		{"sse", api.ConectorNovoRequest{Nome: "s1", Tipo: "sse", URL: "http://localhost:9000/sse"}, false, map[string]any{"type": "sse", "url": "http://localhost:9000/sse"}},
		{"stdio com env", api.ConectorNovoRequest{Nome: "meu_srv", Tipo: "stdio", Comando: "npx", Args: []string{"-y", "pacote"}, Env: map[string]string{"API_KEY": "FALSO"}},
			false, map[string]any{"type": "stdio", "command": "npx", "args": []any{"-y", "pacote"}, "env": map[string]any{"API_KEY": "FALSO"}}},
		{"stdio sem args", api.ConectorNovoRequest{Nome: "x", Tipo: "stdio", Comando: "srv"}, false, map[string]any{"type": "stdio", "command": "srv", "args": []any{}}},
		{"nome com espaço", api.ConectorNovoRequest{Nome: "meu srv", Tipo: "stdio", Comando: "x"}, true, nil},
		{"nome reservado", api.ConectorNovoRequest{Nome: "podium", Tipo: "stdio", Comando: "x"}, true, nil},
		{"tipo desconhecido", api.ConectorNovoRequest{Nome: "a", Tipo: "ws", URL: "https://a.test"}, true, nil},
		{"url sem esquema", api.ConectorNovoRequest{Nome: "a", Tipo: "http", URL: "mcp.exemplo.test"}, true, nil},
		{"url file", api.ConectorNovoRequest{Nome: "a", Tipo: "http", URL: "file:///etc/passwd"}, true, nil},
		{"stdio sem comando", api.ConectorNovoRequest{Nome: "a", Tipo: "stdio"}, true, nil},
		{"http com comando", api.ConectorNovoRequest{Nome: "a", Tipo: "http", URL: "https://a.test", Comando: "x"}, true, nil},
		{"stdio com url", api.ConectorNovoRequest{Nome: "a", Tipo: "stdio", Comando: "x", URL: "https://a.test"}, true, nil},
		{"projeto com credencial", api.ConectorNovoRequest{Nome: "a", Tipo: "http", URL: "https://a.test", Escopo: "projeto", Headers: map[string]string{"X-Key": "FALSO"}}, true, nil},
		{"escopo inválido", api.ConectorNovoRequest{Nome: "a", Tipo: "http", URL: "https://a.test", Escopo: "global"}, true, nil},
		{"env com chave ruim", api.ConectorNovoRequest{Nome: "a", Tipo: "stdio", Comando: "x", Env: map[string]string{"A=B": "1"}}, true, nil},
		{"header com chave ruim", api.ConectorNovoRequest{Nome: "a", Tipo: "http", URL: "https://a.test", Headers: map[string]string{"X Key": "1"}}, true, nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			_, b, err := MontarJSON(c.req)
			if c.erro {
				var inv *ErrInvalido
				if !errors.As(err, &inv) {
					t.Fatalf("esperava ErrInvalido, veio %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatal(err)
			}
			gj, _ := json.Marshal(got)
			ej, _ := json.Marshal(c.espera)
			if string(gj) != string(ej) {
				t.Fatalf("json = %s, esperado %s", gj, ej)
			}
		})
	}
}

// Defeito nomeado: a credencial (header/env) não pode ir na linha de comando do claude, que qualquer processo do usuário vê no ps.
func TestAdicionarMandaConfiguracaoPelaEntradaPadrao(t *testing.T) {
	var args []string
	var stdin []byte
	mudou := 0
	g := &Gerenciador{
		Rodar: func(_ context.Context, _, _ string, in []byte, a ...string) ([]byte, []byte, error) {
			args, stdin = a, in
			return []byte("Added"), nil, nil
		},
		Mudou: func(string, string) { mudou++ },
	}
	id, err := g.Adicionar(context.Background(), "conta", "/tmp", api.ConectorNovoRequest{Nome: "srv", Tipo: "http", URL: "https://a.test/mcp", Headers: map[string]string{"Authorization": "Bearer SEGREDO-FALSO"}})
	if err != nil {
		t.Fatal(err)
	}
	if id != ID(api.ConectorOrigemUsuario, "srv") {
		t.Fatalf("id = %q", id)
	}
	if strings.Join(args, " ") != "mcp add-json --scope user srv -" {
		t.Fatalf("args = %q", args)
	}
	if strings.Contains(strings.Join(args, " "), "SEGREDO") || !strings.Contains(string(stdin), "SEGREDO-FALSO") {
		t.Fatalf("a credencial tem que ir só pela entrada padrão: args=%q stdin=%q", args, stdin)
	}
	if mudou != 1 {
		t.Fatalf("Mudou chamado %d vezes", mudou)
	}
}

func TestAdicionarErros(t *testing.T) {
	falha := func(saida string) *Gerenciador {
		return &Gerenciador{Rodar: func(context.Context, string, string, []byte, ...string) ([]byte, []byte, error) {
			return nil, []byte(saida), errors.New("exit 1")
		}}
	}
	req := api.ConectorNovoRequest{Nome: "srv", Tipo: "http", URL: "https://a.test", Headers: map[string]string{"X-Key": "SEGREDO-FALSO"}, Escopo: "local"}
	if _, err := falha("MCP server srv already exists in local config").Adicionar(context.Background(), "", "", req); !errors.Is(err, ErrNomeEmUso) {
		t.Fatalf("nome em uso: %v", err)
	}
	_, err := falha(`erro ao gravar {"headers":{"X-Key":"SEGREDO-FALSO"}}`).Adicionar(context.Background(), "", "", req)
	if err == nil || strings.Contains(err.Error(), "SEGREDO") {
		t.Fatalf("erro não pode repetir a saída do claude: %v", err)
	}
}

func TestRemover(t *testing.T) {
	var args []string
	g := &Gerenciador{Rodar: func(_ context.Context, _, _ string, _ []byte, a ...string) ([]byte, []byte, error) {
		args = a
		return nil, nil, nil
	}}
	if err := g.Remover(context.Background(), "", "", "srv"); err != nil || strings.Join(args, " ") != "mcp remove srv" {
		t.Fatalf("err=%v args=%q", err, args)
	}
	var inv *ErrInvalido
	if err := g.Remover(context.Background(), "", "", "claude.ai Notion"); !errors.As(err, &inv) {
		t.Fatalf("nome do claude.ai não se remove por aqui: %v", err)
	}
}
