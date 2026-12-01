package store

import (
	"context"
	"testing"
)

func TestLabLigaPorSessaoEApagaComElaEIdempotente(t *testing.T) {
	ctx := context.Background()
	st := openMigrated(t)
	a, b := "lab-a", "lab-b"
	for _, id := range []string{a, b} {
		if _, _, err := st.InsertSession(ctx, newSession(id), "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if st.IsLab(ctx, a) {
		t.Fatal("sessão nova não pode nascer com laboratório (desligado por padrão)")
	}
	for i := 0; i < 2; i++ { // idempotente
		if err := st.SetLab(ctx, a, "2026-11-30T00:00:00Z"); err != nil {
			t.Fatalf("SetLab #%d: %v", i, err)
		}
	}
	if !st.IsLab(ctx, a) {
		t.Fatal("SetLab não ligou")
	}
	if st.IsLab(ctx, b) {
		t.Fatal("o laboratório vazou para outra sessão")
	}
	if err := st.SetLab(ctx, "nao-existe", "2026-11-30T00:00:00Z"); err != ErrNotFound {
		t.Fatalf("sessão inexistente: err = %v, quer ErrNotFound", err)
	}
	if st.IsLab(ctx, "nao-existe") {
		t.Fatal("sessão inexistente não pode ter laboratório")
	}
	// apaga junto com a sessão (ON DELETE CASCADE)
	if _, err := st.db.ExecContext(ctx, `DELETE FROM session WHERE id = ?`, a); err != nil {
		t.Fatal(err)
	}
	if st.IsLab(ctx, a) {
		t.Fatal("o laboratório sobreviveu à sessão apagada")
	}
}
