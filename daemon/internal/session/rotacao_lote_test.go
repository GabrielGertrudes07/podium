package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 73e: o lote só vai para a sucessora depois de a antiga estar encerrada.

// launcherGancho roda `antes` quando a sessão nova (depois de armado) vai abrir.
type launcherGancho struct {
	Launcher
	armado bool
	antes  func()
}

func (l *launcherGancho) Command(s Spec) (Command, error) {
	if l.armado && l.antes != nil {
		l.antes()
	}
	return l.Launcher.Command(s)
}

func prepararRotacaoComLote(t *testing.T, g *launcherGancho) (*Manager, string) {
	t.Helper()
	m, fl, st, dir := newMgr(t, roteiroSemEco, func(o *Options) {
		g.Launcher = o.Launcher
		o.Launcher = g
	})
	_ = fl
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	prontaParaRotacionar(t, m, st, f.ID, 160_000)
	esperaParada(t, m, f.ID)
	ctx := context.Background()
	n, err := st.AbrirLote(ctx, "ef-73e", "[]", "2026-01-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.VincularLote(ctx, "ef-73e", n, f.ID); err != nil {
		t.Fatal(err)
	}
	g.armado = true
	return m, f.ID
}

func donoDoLote(t *testing.T, m *Manager) string {
	t.Helper()
	ls, err := m.st.ListarLotes(context.Background(), "ef-73e")
	if err != nil || len(ls) != 1 {
		t.Fatalf("lotes: %v %v", ls, err)
	}
	return ls[0].SessaoID
}

// A antiga volta a trabalhar ANTES de a nova abrir: nada se transfere.
func TestRotacaoComAntigaQueVoltaATrabalharAntesDaNovaMantemLote(t *testing.T) {
	ctx := context.Background()
	m, id := prepararRotacaoComLote(t, &launcherGancho{})
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	l.wmu.Lock()
	res := make(chan error, 1)
	go func() { _, err := m.Rotacionar(ctx, id); res <- err }()
	waitFor(t, "a troca começar", func() bool { return m.trocaEmCurso(id) != nil })
	time.Sleep(100 * time.Millisecond)
	m.apply(ctx, id, l, status.Event{Kind: status.InputSent})
	l.wmu.Unlock()
	var re *RotacaoError
	if err := <-res; !errors.As(err, &re) {
		t.Fatalf("esperava RotacaoError, veio %v", err)
	}
	if got := donoDoLote(t, m); got != id {
		t.Fatalf("a antiga continua viva: o lote devia ficar com ela, está com %s", got)
	}
}

// A antiga volta a trabalhar DEPOIS de a nova abrir (aindaParada recusa): a antiga fica viva, o lote fica com ela.
func TestRotacaoComAntigaQueVoltaATrabalharDepoisDaNovaMantemLote(t *testing.T) {
	ctx := context.Background()
	var m *Manager
	var id string
	g := &launcherGancho{}
	g.antes = func() { _ = m.st.SetStatus(ctx, id, api.StatusAtiva, "", "2026-01-01T00:00:00Z") }
	m, id = prepararRotacaoComLote(t, g)
	var re *RotacaoError
	if _, err := m.Rotacionar(ctx, id); !errors.As(err, &re) {
		t.Fatalf("esperava RotacaoError, veio %v", err)
	}
	if n := len(sucessoras(t, m.st, id)); n != 1 {
		t.Fatalf("a nova devia ter aberto (sucessoras=%d): o cenário não é o da janela", n)
	}
	if got := donoDoLote(t, m); got != id {
		t.Fatalf("a antiga continua viva: o lote devia ficar com ela, está com %s", got)
	}
}

func TestRotacaoFelizPassaLoteParaSucessora(t *testing.T) {
	m, id := prepararRotacaoComLote(t, &launcherGancho{})
	res, err := m.Rotacionar(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got := donoDoLote(t, m); got != res.NewID {
		t.Fatalf("o lote devia estar na sucessora %s, está com %s", res.NewID, got)
	}
}
