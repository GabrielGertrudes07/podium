package cost

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Defeito nomeado (plano 244): passada sem mudança abria e consultava todos os arquivos.
func TestPassadaSemMudancaNaoAbreArquivo(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	p := filepath.Join(root, "-p-a", "s1.jsonl")
	write(t, p, claudeMsg("m1", "s1", "2026-11-28T14:00:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false))
	write(t, filepath.Join(root, "-p-a", "s2.jsonl"), claudeMsg("m2", "s2", "2026-11-28T14:00:00.000Z", "claude-sonnet-5-5", 1000, 500, 0, 0, 0, false))
	agora := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	c := &Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}, Now: func() time.Time { return agora }}

	r, err := c.Run()
	if err != nil || r.Added != 2 || c.Opens != 2 {
		t.Fatalf("1ª passada: %+v opens=%d err=%v", r, c.Opens, err)
	}
	r, _ = c.Run()
	if c.Opens != 2 || r.Files != 0 || r.Added != 0 {
		t.Fatalf("passada sem mudança abriu arquivo: opens=%d %+v", c.Opens, r)
	}

	// arquivo que cresce é relido, só ele
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(claudeMsg("m3", "s1", "2026-11-28T14:01:00.000Z", "claude-sonnet-5-5", 10, 5, 0, 0, 0, false) + "\n")
	f.Close()
	r, _ = c.Run()
	if c.Opens != 3 || r.Added != 1 {
		t.Fatalf("crescimento: opens=%d %+v", c.Opens, r)
	}

	// passada completa de segurança: depois de FullEvery abre tudo de novo (rede contra mtime+size iguais)
	agora = agora.Add(7 * time.Hour)
	c.Run()
	if c.Opens != 5 {
		t.Fatalf("passada completa deveria abrir os 2 arquivos: opens=%d", c.Opens)
	}
}
