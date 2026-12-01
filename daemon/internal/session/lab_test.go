package session

import (
	"context"
	"testing"
)

// Plano 23: a opção de laboratório de tokens é desligada por padrão e só vale para quem pediu (lab=true) numa sessão Claude;
// o Codex a ignora. A rotação e o fork herdam a opção (o resume lê a tabela a cada lançamento).
func TestCriarSessaoComLaboratorioDeTokens(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)

	sem, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if st.IsLab(ctx, sem.ID) {
		t.Fatal("sessão sem lab=true nasceu com laboratório (deveria ser desligado por padrão)")
	}

	r := req(dir)
	r.Lab = true
	com, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !st.IsLab(ctx, com.ID) {
		t.Fatal("lab=true não ficou registrado")
	}
	if st.IsLab(ctx, sem.ID) {
		t.Fatal("o laboratório vazou para a outra sessão")
	}

	// o Codex não tem esses itens: a opção não é gravada
	rc := req(dir)
	rc.Agent, rc.Lab = "codex", true
	cx, _, err := m.Create(ctx, rc, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if st.IsLab(ctx, cx.ID) {
		t.Error("sessão Codex gravou a opção de laboratório")
	}
}
