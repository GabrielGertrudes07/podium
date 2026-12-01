package main

import (
	"bytes"
	"os"
	"testing"
)

func TestPrecosImprimeATabelaEmbutida(t *testing.T) {
	esperado, err := os.ReadFile("../../internal/cost/prices.json")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if code := runPrecos(&b); code != 0 {
		t.Fatalf("saiu %d", code)
	}
	if !bytes.Equal(b.Bytes(), esperado) {
		t.Fatal("saída difere do prices.json embutido")
	}
}

func TestPrecosNaoCriaNadaEmDisco(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PODIUM_DATA_DIR", "")
	t.Setenv("HOME", dir)
	var b bytes.Buffer
	runPrecos(&b)
	ents, _ := os.ReadDir(dir)
	if len(ents) != 0 {
		t.Fatalf("criou %d itens em disco", len(ents))
	}
}
