package main

import (
	"testing"
	"time"
)

// Plano 19: o segundo podiumd na mesma pasta de dados não sobe; liberada a trava (ou morto o dono), o seguinte sobe.
func TestSegundaInstanciaNaMesmaPastaNaoSobe(t *testing.T) {
	dir := t.TempDir()
	solta, err := travarInstancia(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := travarInstancia(dir, 300*time.Millisecond); err == nil {
		t.Fatal("a segunda instância na mesma pasta deveria falhar")
	}
	if _, err := travarInstancia(t.TempDir(), 0); err != nil {
		t.Fatalf("outra pasta não pode ser afetada: %v", err)
	}
	solta()
	solta2, err := travarInstancia(dir, 0)
	if err != nil {
		t.Fatalf("depois de soltar, a próxima sobe: %v", err)
	}
	solta2()
}
