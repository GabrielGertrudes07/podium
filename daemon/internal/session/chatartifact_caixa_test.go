package session

import (
	"os"
	"path/filepath"
	"testing"
)

// Defeito nomeado (plano 89): pasta da sessão registrada em minúsculas, arquivo gravado com a caixa real do disco (APFS não
// diferencia): o evento `artifact` não saía e o painel lateral ficava vazio.
func TestArtifactEventoComPastaDeCaixaDiferente(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(base, "Projetos", "Pessoal", "teste")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "projetos")); err != nil {
		t.Skip("sistema de arquivos diferencia maiúsculas de minúsculas")
	}
	arq := filepath.Join(real, "fluxo.html")
	if err := os.WriteFile(arq, []byte("<p>oi</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	registrada := filepath.Join(base, "projetos", "pessoal", "teste")
	ev := artifactEvento(registrada, arq, map[string]*artEstado{})
	if ev == nil || ev.Type != "html" || ev.Version != 1 {
		t.Fatalf("artifactEvento = %+v, quer evento html v1", ev)
	}
	// fora da pasta continua sem evento
	fora := filepath.Join(base, "Projetos", "Pessoal", "outra", "x.html")
	if err := os.MkdirAll(filepath.Dir(fora), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fora, []byte("<p>x</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ev := artifactEvento(registrada, fora, map[string]*artEstado{}); ev != nil {
		t.Fatalf("arquivo fora da pasta não pode virar artifact: %+v", ev)
	}
}

// Defeito nomeado (plano 89, H3): página gravada pelo Bash (heredoc/redirecionamento) não gerava evento `artifact`; mas
// comando que só LÊ ou cita um arquivo de prévia não pode gerar.
func TestArquivosGravadosCobreRedirecaoDoBash(t *testing.T) {
	t.Parallel()
	dir := "/p/sessao"
	casos := []struct {
		nome, tool, input string
		quer              []string
	}{
		{"write", "Write", `{"file_path":"/p/sessao/a.html"}`, []string{"/p/sessao/a.html"}},
		{"write sem prévia", "Write", `{"file_path":"/p/sessao/a.txt"}`, nil},
		{"heredoc", "Bash", `{"command":"cat > fluxo.html <<'EOF'\n<p>oi</p>\nEOF"}`, []string{"/p/sessao/fluxo.html"}},
		{"append absoluto", "Bash", `{"command":"echo '<svg/>' >> /p/sessao/x.svg"}`, []string{"/p/sessao/x.svg"}},
		{"tee", "Bash", `{"command":"echo oi | tee -a \"notas.md\""}`, []string{"/p/sessao/notas.md"}},
		{"dois arquivos", "Bash", `{"command":"echo a > a.html && echo b > b.md"}`, []string{"/p/sessao/a.html", "/p/sessao/b.md"}},
		{"só leitura", "Bash", `{"command":"cat README.md && ls *.html && open fluxo.html"}`, nil},
		{"redireciona para não prévia", "Bash", `{"command":"echo oi > saida.txt"}`, nil},
		{"til e variável não expandem", "Bash", `{"command":"echo a > ~/a.html; echo b > $HOME/b.html"}`, nil},
		{"outra ferramenta", "Read", `{"file_path":"/p/sessao/a.html"}`, nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := arquivosGravados(c.tool, []byte(c.input), dir)
			if len(got) != len(c.quer) {
				t.Fatalf("got %v, quer %v", got, c.quer)
			}
			for i := range got {
				if got[i] != c.quer[i] {
					t.Fatalf("got %v, quer %v", got, c.quer)
				}
			}
		})
	}
}
