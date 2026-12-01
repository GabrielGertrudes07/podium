package git

import (
	"context"
	"slices"
	"testing"
)

// Defeito nomeado: nome de branch começando com "-" virava opção do `gh pr view`.
func TestGhPrViewNuncaRecebeBranchComoOpcao(t *testing.T) {
	repo := newRepo(t)
	f := &fakeGH{}
	s := newSvc(f, newClock())
	ctx := context.Background()

	// branch comum: "--" vem antes dela
	_, _ = s.loadPR(ctx, repo, "podium/ok")
	var achou bool
	for _, c := range f.seen {
		if c[0] != "gh" {
			continue
		}
		achou = true
		i, j := slices.Index(c, "--"), slices.Index(c, "podium/ok")
		if i < 0 || j < 0 || i > j {
			t.Fatalf("faltou o -- antes da branch: %v", c)
		}
	}
	if !achou {
		t.Fatal("o gh não foi chamado")
	}

	// branch que começa com "-": nem chega ao gh
	antes := f.ghCalls()
	pr, err := s.loadPR(ctx, repo, "--web")
	if pr != nil || err == nil {
		t.Fatalf("branch com - devia ser recusada: %v %v", pr, err)
	}
	if f.ghCalls() != antes {
		t.Fatal("chamou o gh com branch suspeita")
	}
}
