package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/search"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 243: sessão parada cuja transcrição não mudou não pode ser aberta de novo na passada seguinte.
func TestIndexarPulaSessaoParadaSemMudanca(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	x := store.Session{ID: "s1", Title: "t", Area: "pessoal", Agent: api.AgentClaude, Model: "m", Effort: "low", Account: "a", Folder: "/tmp", Status: api.StatusParada}
	if _, _, err := st.InsertSession(ctx, x, "", ""); err != nil {
		t.Fatal(err)
	}
	arq := filepath.Join(t.TempDir(), "c.jsonl")
	os.WriteFile(arq, []byte(`{"type":"user","uuid":"u1","message":{"role":"user","content":"oi"}}`+"\n"), 0o600)
	chamadas := 0
	c := &custo{ix: &search.Indexador{Store: st, Mask: func(s string) string { return s }, Transcript: func(store.Session) string { chamadas++; return arq }}}
	c.Indexar(ctx) // 1ª: Stat do coletor + Transcript dentro do Indexar
	antes := chamadas
	c.Indexar(ctx) // 2ª sem mudança: só o Transcript do coletor; Indexar nem é chamado
	if chamadas-antes != 1 {
		t.Fatalf("2ª passada chamou Transcript %d vezes, quer 1 (Indexar não deveria rodar)", chamadas-antes)
	}
	os.WriteFile(arq, []byte(`{"type":"user","uuid":"u1","message":{"role":"user","content":"oi"}}`+"\n"+`{"type":"user","uuid":"u2","message":{"role":"user","content":"de novo"}}`+"\n"), 0o600)
	antes = chamadas
	c.Indexar(ctx)
	if chamadas-antes != 2 {
		t.Fatalf("transcrição mudou e não foi reindexada (chamadas=%d)", chamadas-antes)
	}
}
