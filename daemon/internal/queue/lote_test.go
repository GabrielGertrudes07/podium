package queue

import (
	"context"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Permissão da integradora de um lote parada há mais de 10 min sobe ao topo; com menos de 10 min, ou de outra sessão, fica na ordem.
func TestPermissaoDaIntegradoraParadaHaMaisDe10MinSobeAoTopo(t *testing.T) {
	e := newEnv(t, time.Hour)
	ctx := context.Background()
	integ := newSession(t, e.st)
	if err := e.st.LinkEffortSession(ctx, store.EffortSession{SessionID: integ, EffortID: "ef", Papel: "revisar", CreatedAt: store.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.VincularLote(ctx, "ef", 1, integ); err != nil {
		t.Fatal(err)
	}
	velho, _, _ := e.svc.Enqueue(ctx, e.sid, req("touch velho.txt"))
	daInteg, _, _ := e.svc.Enqueue(ctx, integ, req("touch integ.txt"))
	outro, _, _ := e.svc.Enqueue(ctx, e.sid, req("touch outro.txt"))
	ids := func() []string {
		l, _ := e.svc.List(ctx, nil)
		var out []string
		for _, it := range l {
			out = append(out, it.ID)
		}
		return out
	}
	if g := ids(); g[0] != velho.ID {
		t.Fatalf("com menos de 10 min a ordem é a de chegada: %v", g)
	}
	antigo := time.Now().UTC().Add(-11 * time.Minute).Format(time.RFC3339)
	if _, err := e.st.DB().ExecContext(ctx, `UPDATE queue_item SET created_at=? WHERE id=?`, antigo, daInteg.ID); err != nil {
		t.Fatal(err)
	}
	if g := ids(); len(g) != 3 || g[0] != daInteg.ID || g[1] != velho.ID || g[2] != outro.ID {
		t.Fatalf("a permissão da integradora (11 min) devia ir ao topo, o resto na ordem: %v", g)
	}
	// o mesmo atraso numa sessão comum não passa à frente
	if _, err := e.st.DB().ExecContext(ctx, `UPDATE queue_item SET created_at=? WHERE id=?`, antigo, outro.ID); err != nil {
		t.Fatal(err)
	}
	if g := ids(); g[0] != daInteg.ID || g[1] != outro.ID || g[2] != velho.ID { // só a ordem por data muda; a integradora continua na frente
		t.Fatalf("ordem: %v", g)
	}
}
