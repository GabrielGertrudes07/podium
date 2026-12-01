package ciclo

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 30, 10, 5, 0, 0, time.UTC)

func TestCoordenarAcrescentaComDataESemDuplicarAUltimaLinha(t *testing.T) {
	dir := t.TempDir()
	casos := []struct {
		nome, texto string
		quando      time.Time
		novo        bool
	}{
		{"primeira linha", "plano 1 aberto", t0, true},
		{"mesma linha em seguida (outra hora) não duplica", "plano 1 aberto", t0.Add(time.Hour), false},
		{"outra linha entra", "plano 2 aberto", t0.Add(2 * time.Hour), true},
		{"a primeira de novo depois de outra entra (só a última conta)", "plano 1 aberto", t0.Add(3 * time.Hour), true},
		{"texto de várias linhas", "a\nb", t0.Add(4 * time.Hour), true},
		{"as várias linhas repetidas não duplicam", "a\nb", t0.Add(5 * time.Hour), false},
	}
	for _, c := range casos {
		_, novo, err := Coordenar(dir, c.texto, c.quando)
		if err != nil || novo != c.novo {
			t.Errorf("%s: novo=%v err=%v, queria novo=%v", c.nome, novo, err, c.novo)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, NomeCoordenacao))
	want := "- 2026-11-30 10:05Z plano 1 aberto\n- 2026-11-30 12:05Z plano 2 aberto\n- 2026-11-30 13:05Z plano 1 aberto\n- 2026-11-30 14:05Z a\n  b\n"
	if string(b) != want {
		t.Fatalf("COORDENACAO.md =\n%q\nqueria\n%q", b, want)
	}
}

func TestCoordenarNaoSegueSymlink(t *testing.T) {
	dir, fora := t.TempDir(), t.TempDir()
	alvo := filepath.Join(fora, "segredo.txt")
	if err := os.WriteFile(alvo, []byte("intacto\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(alvo, filepath.Join(dir, NomeCoordenacao)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Coordenar(dir, "tentativa", t0); err == nil {
		t.Fatal("seguiu o link simbólico em vez de recusar")
	}
	if b, _ := os.ReadFile(alvo); string(b) != "intacto\n" {
		t.Fatalf("o arquivo de fora foi alterado: %q", b)
	}
}

func TestCoordenarSimultaneoNaoDuplica(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _, _ = Coordenar(dir, "mesma linha", t0) }()
	}
	wg.Wait()
	b, _ := os.ReadFile(filepath.Join(dir, NomeCoordenacao))
	if n := strings.Count(string(b), "mesma linha"); n != 1 {
		t.Fatalf("%d linhas iguais, queria 1:\n%s", n, b)
	}
}
