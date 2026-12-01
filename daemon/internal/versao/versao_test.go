package versao

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Plano 28: o daemon que roda código mais velho que o binário instalado tem de aparecer como divergente.
func TestMonitorDetectaBinarioTrocadoNoDisco(t *testing.T) {
	p := filepath.Join(t.TempDir(), "podiumd")
	if err := os.WriteFile(p, []byte("binario antigo"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := NovoMonitorDe(p)
	if m.Rodando.SHA == "" || !m.Rodando.Igual(m.Instalada()) {
		t.Fatalf("recém-iniciado deveria ser igual ao disco: rodando=%+v instalada=%+v", m.Rodando, m.Instalada())
	}
	// o instalador troca o arquivo (mv atômico): conteúdo novo, mesmo caminho
	novo := p + ".novo"
	if err := os.WriteFile(novo, []byte("binario NOVO, maior"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(novo, p); err != nil {
		t.Fatal(err)
	}
	inst := m.Instalada()
	if m.Rodando.Igual(inst) {
		t.Fatalf("o disco mudou e a versão aparece igual: rodando=%+v instalada=%+v", m.Rodando, inst)
	}
	if m.Rodando.Rotulo == inst.Rotulo || !strings.Contains(inst.Rotulo, inst.SHA[:8]) {
		t.Errorf("rótulos: rodando=%q instalada=%q", m.Rodando.Rotulo, inst.Rotulo)
	}
}

// Mesmo tamanho e mtime (cache) não escondem troca de conteúdo quando o mtime muda.
func TestMonitorCacheRecalculaQuandoMtimeMuda(t *testing.T) {
	p := filepath.Join(t.TempDir(), "podiumd")
	_ = os.WriteFile(p, []byte("aaaa"), 0o755)
	m := NovoMonitorDe(p)
	_ = os.WriteFile(p, []byte("bbbb"), 0o755) // mesmo tamanho
	futuro := time.Now().Add(time.Minute)
	_ = os.Chtimes(p, futuro, futuro)
	if m.Rodando.Igual(m.Instalada()) {
		t.Fatal("conteúdo trocado com o mesmo tamanho passou por igual")
	}
}

func TestArquivoIlegivelNaoAfirmaDiferenca(t *testing.T) {
	m := NovoMonitorDe(filepath.Join(t.TempDir(), "nao-existe"))
	if !m.Rodando.Igual(m.Instalada()) {
		t.Fatal("sem poder ler o arquivo não dá para afirmar que o daemon está velho")
	}
}
