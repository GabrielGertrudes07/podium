package session

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Plano de otimização 01: o cronômetro por etapa de List. Defeitos nomeados: ligado sem registrar
// alguma etapa (a sonda não apontaria o culpado); desligado vazando log a cada poll de 3 s.

func capturaLog(t *testing.T) *[]string {
	t.Helper()
	var mu sync.Mutex
	var linhas []string
	old := listTimingLog
	listTimingLog = func(f string, a ...any) {
		mu.Lock()
		linhas = append(linhas, fmt.Sprintf(f, a...))
		mu.Unlock()
	}
	t.Cleanup(func() { listTimingLog = old })
	return &linhas
}

func TestListTimingLigadoRegistraTodasAsEtapas(t *testing.T) {
	linhas := capturaLog(t)
	t.Setenv("PODIUM_LIST_TIMING", "1")
	m, _, _, dir := newMgr(t, "cat", nil)
	novaOrq(t, m, dir)

	if _, err := m.List(context.Background(), Filter{}); err != nil {
		t.Fatal(err)
	}
	if len(*linhas) != 1 {
		t.Fatalf("queria 1 linha de log por List, veio %d: %v", len(*linhas), *linhas)
	}
	l := (*linhas)[0]
	for _, campo := range []string{"total=", "list_sessions=", "agregados=", "filtro=", "git=", "pool_espera="} {
		if !strings.Contains(l, campo) {
			t.Errorf("log sem %q: %s", campo, l)
		}
	}
	if strings.Contains(l, dir) {
		t.Errorf("log não pode trazer caminhos: %s", l)
	}
}

func TestListTimingDesligadoNaoLoga(t *testing.T) {
	linhas := capturaLog(t)
	t.Setenv("PODIUM_LIST_TIMING", "")
	m, _, _, dir := newMgr(t, "cat", nil)
	novaOrq(t, m, dir)

	if _, err := m.List(context.Background(), Filter{}); err != nil {
		t.Fatal(err)
	}
	if len(*linhas) != 0 {
		t.Fatalf("desligado não deve logar, logou: %v", *linhas)
	}
}

func TestListTimerDesligadoEhNil(t *testing.T) {
	if newListTimer(false, nil) != nil {
		t.Fatal("desligado deve devolver nil (sem custo)")
	}
	var nilT *listTimer
	nilT.etapa("x") // não pode entrar em pânico
	nilT.fim()
}
