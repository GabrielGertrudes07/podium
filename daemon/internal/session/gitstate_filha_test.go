package session

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
)

// Defeito nomeado: remover o worktree por baixo de uma sessão filha que ainda trabalha dentro dele.
func TestWorktreeComSessaoFilhaAbertaNaPastaNaoSai(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, repo := mgrGit(t, "cat")
	pai, _, err := m.Create(ctx, comWorktree(repo, "pai"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	filha := req(pai.Folder)
	filha.Title = "filha"
	f, _, err := m.Create(ctx, filha, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.End(ctx, pai.ID); err != nil {
		t.Fatal(err)
	}
	var nr *git.NotRemovableError
	if _, err := m.RemoveWorktree(ctx, pai.ID, true); !errors.As(err, &nr) || !strings.Contains(err.Error(), "filha") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(pai.Folder); err != nil {
		t.Fatal("removeu o worktree com sessão filha aberta")
	}
	if err := m.End(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	if res, err := m.RemoveWorktree(ctx, pai.ID, true); err != nil || !res.Removed {
		t.Fatalf("depois de encerrar a filha: %+v %v", res, err)
	}
}
