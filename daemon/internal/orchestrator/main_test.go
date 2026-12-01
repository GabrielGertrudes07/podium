package orchestrator

import (
	"os"
	"testing"
)

// Os testes não dependem da máquina de quem roda: sem skill de orquestração no HOME, o texto da orquestradora traz o método do Podium
// (a detecção da skill do usuário tem teste próprio, com HOME explícito).
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "podium-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
