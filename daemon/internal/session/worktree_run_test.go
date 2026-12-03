package session

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Plano 180: a seção [run] do worktree.toml (prévia do app do worktree).
func TestParseWorktreeRun(t *testing.T) {
	tests := []struct {
		nome    string
		src     string
		want    *RunConfig
		wantErr string // trecho do erro; "" = sem erro
	}{
		{"ausente", "preparar = \"x\"\n", nil, ""},
		{"comando e porta fixa", "[run]\ncomando = \"pnpm dev --port 5173\"\nporta = 5173 # fixa\n", &RunConfig{Comando: "pnpm dev --port 5173", Porta: 5173, Variavel: "PORT"}, ""},
		{"só comando: porta livre na variável PORT", "[run]\ncomando = 'npm start'\n", &RunConfig{Comando: "npm start", Variavel: "PORT"}, ""},
		{"variável própria", "[run]\ncomando = \"vite\"\nvariavel = \"VITE_PORT\"\n", &RunConfig{Comando: "vite", Variavel: "VITE_PORT"}, ""},
		{"setup e run juntos", "preparar = \"npm i\"\n[run]\ncomando = \"npm start\"\n", &RunConfig{Comando: "npm start", Variavel: "PORT"}, ""},
		{"sem comando", "[run]\nporta = 3000\n", nil, "comando: obrigatório"},
		{"comando vazio", "[run]\ncomando = \"  \"\n", nil, "vazio"},
		{"porta fora da faixa", "[run]\ncomando = \"x\"\nporta = 80\n", nil, "1024 e 65535"},
		{"porta não numérica", "[run]\ncomando = \"x\"\nporta = \"abc\"\n", nil, "1024 e 65535"},
		{"variável inválida", "[run]\ncomando = \"x\"\nvariavel = \"A-B\"\n", nil, "variável de ambiente"},
		{"chave desconhecida", "[run]\ncomando = \"x\"\nhost = \"0.0.0.0\"\n", nil, "desconhecida"},
		{"seção desconhecida", "[servidor]\ncomando = \"x\"\n", nil, "seção desconhecida"},
	}
	for _, tt := range tests {
		t.Run(tt.nome, func(t *testing.T) {
			c, err := parseWorktreeConfig(tt.src)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("erro = %v; queria conter %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(c.Run, tt.want) {
				t.Fatalf("Run = %+v; queria %+v", c.Run, tt.want)
			}
		})
	}
}

func TestLerRun(t *testing.T) {
	dir := t.TempDir()
	if r, err := LerRun(dir); r != nil || err != nil {
		t.Fatalf("sem arquivo: %v %v", r, err)
	}
	os.MkdirAll(filepath.Join(dir, ".podium"), 0o755)
	os.WriteFile(filepath.Join(dir, worktreeConfigPath), []byte("[run]\ncomando = \"go run .\"\n"), 0o644)
	r, err := LerRun(dir)
	if err != nil || r == nil || r.Comando != "go run ." || r.Variavel != "PORT" {
		t.Fatalf("LerRun = %+v %v", r, err)
	}
	os.WriteFile(filepath.Join(dir, worktreeConfigPath), []byte("[run]\n"), 0o644)
	if _, err := LerRun(dir); err == nil {
		t.Fatal("[run] sem comando deveria falhar")
	}
}
