package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Plano 11: o arquivo gravado em .podium/artifacts/ (caminho da instrução) é detectado; fora da pasta da sessão, não
// (decisão: não ler arquivo fora da pasta, nem o que o agente "gravou" por Write em outro lugar, para não expor arquivo alheio).
func TestArtifactEventoCaminhoDaInstrucao(t *testing.T) {
	t.Parallel()
	dir, fora := t.TempDir(), t.TempDir()
	dentro := filepath.Join(dir, ".podium", "artifacts", "fluxo.html")
	outro := filepath.Join(fora, "fluxo.html")
	for _, p := range []string{dentro, outro} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("<h1>oi</h1>"), 0o644)
	}
	cases := []struct {
		nome, path string
		quer       bool
	}{{"na pasta de artifacts", dentro, true}, {"fora da pasta da sessão", outro, false}}
	for _, c := range cases {
		t.Run(c.nome, func(t *testing.T) {
			ev := artifactEvento(dir, c.path, map[string]*artEstado{})
			if (ev != nil) != c.quer {
				t.Fatalf("evento = %v, quer %v", ev, c.quer)
			}
		})
	}
}

// Plano 27: o que o agente grava em .podium/artifacts/ é um artifact pedido de propósito (a instrução manda gravar ali): vai
// sempre ao painel, qualquer que seja o tamanho ou o tipo. Antes, um gráfico pequeno virava cartão no meio da conversa e o
// painel nunca abria ("nem se fala"). Arquivo de prévia em outro lugar da pasta (imagem do projeto, README) segue o critério de tamanho.
func TestArtifactDaInstrucaoVaiAoPainel(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cases := []struct {
		nome, rel, conteudo, quer string
	}{
		{"html pequeno em artifacts", ".podium/artifacts/grafico.html", "<h1>oi</h1><script>1</script>", "panel"},
		{"markdown curto em artifacts", ".podium/artifacts/resumo.md", "# Café\n", "panel"},
		{"svg pequeno em artifacts", ".podium/artifacts/logo.svg", "<svg xmlns='http://www.w3.org/2000/svg'/>", "panel"},
		{"html pequeno fora de artifacts", "docs/pagina.html", "<h1>oi</h1>", "inline"},
		{"markdown curto fora de artifacts", "LEIAME.md", "# oi\n", "inline"},
		{"pasta parecida não conta", ".podium/artifacts-velhos/a.html", "<h1>oi</h1>", "inline"},
	}
	for _, c := range cases {
		t.Run(c.nome, func(t *testing.T) {
			p := filepath.Join(dir, c.rel)
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(c.conteudo), 0o644)
			ev := artifactEvento(dir, p, map[string]*artEstado{})
			if ev == nil {
				t.Fatal("sem evento")
			}
			if ev.SizeClass != c.quer {
				t.Fatalf("size_class = %q, quer %q", ev.SizeClass, c.quer)
			}
		})
	}
}

// Plano 27: `cd <pasta> && cat > a.html` — o relativo vale a partir da pasta do `cd`, não da sessão. Chutar a raiz da sessão
// criava um artifact fantasma (arquivo de outra rodada com o mesmo nome); o que mudou de verdade a varredura da pasta enxerga.
func TestArquivosGravadosRelativoDepoisDeCdNaoChuta(t *testing.T) {
	t.Parallel()
	dir := "/sessao"
	cases := []struct {
		nome, cmd string
		quer      []string
	}{
		{"relativo simples", "cat > a.html <<EOF\nx\nEOF", []string{"/sessao/a.html"}},
		{"cd antes do relativo", "mkdir -p .podium/artifacts && cd .podium/artifacts && cat > a.html <<EOF\nx\nEOF", nil},
		{"cd e absoluto", "cd /tmp && cat > /sessao/.podium/artifacts/a.html <<EOF\nx\nEOF", []string{"/sessao/.podium/artifacts/a.html"}},
		{"palavra terminada em cd não conta", "echo abcd > a.html", []string{"/sessao/a.html"}},
	}
	for _, c := range cases {
		t.Run(c.nome, func(t *testing.T) {
			in, _ := json.Marshal(map[string]string{"command": c.cmd})
			got := arquivosGravados("Bash", in, dir)
			if !slices.Equal(got, c.quer) {
				t.Fatalf("got %v, quer %v", got, c.quer)
			}
		})
	}
}
