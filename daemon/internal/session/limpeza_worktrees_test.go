package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Plano 63, item E: limpeza automática dos worktrees de sessões encerradas. Cada caso nomeia o defeito que pega.
func TestLimpezaDeWorktreesEncerrados(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, repo := mgrGit(t, "cat")
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("bin/\ndist/\n.env\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh(t, repo, "add", ".gitignore")
	sh(t, repo, "commit", "-m", "gitignore")

	novo := func(titulo string) (id, dir string) {
		s, _, err := m.Create(ctx, comWorktree(repo, titulo), "", "")
		if err != nil {
			t.Fatal(err)
		}
		return s.ID, s.Folder
	}
	escreve := func(dir, nome string) {
		t.Helper()
		p := filepath.Join(dir, nome)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	existe := func(dir string) bool { _, err := os.Stat(dir); return err == nil }

	limpoID, limpoDir := novo("limpo")
	buildID, buildDir := novo("so build")
	sujoID, sujoDir := novo("sujo")
	commitID, commitDir := novo("commit fora de PR")
	envID, envDir := novo("com env")
	_, vivoDir := novo("sessao viva")

	escreve(buildDir, "bin/podiumd") // saída de build ignorada: descartável
	escreve(buildDir, "dist/x.js")
	escreve(sujoDir, "alteracao.txt") // não commitada: fica
	escreve(commitDir, "feature.txt")
	sh(t, commitDir, "add", ".")
	sh(t, commitDir, "commit", "-m", "trabalho sem PR mergeado")
	escreve(envDir, ".env") // ignorado que pode ser a única cópia: fica

	for _, id := range []string{limpoID, buildID, sujoID, commitID, envID} {
		if err := m.End(ctx, id); err != nil {
			t.Fatal(err)
		}
	}

	tenta := map[string]time.Time{}
	removidos := m.LimparWorktreesEncerrados(ctx, tenta, time.Hour)

	if len(removidos) != 2 {
		t.Fatalf("removidos = %v, quer só o limpo e o que tinha só build", removidos)
	}
	if existe(limpoDir) || existe(buildDir) {
		t.Error("worktree limpo (ou só com saída de build ignorada como bin/) não foi removido")
	}
	for nome, dir := range map[string]string{"alteração não commitada": sujoDir, "commit fora de PR": commitDir, ".env ignorado": envDir, "sessão viva": vivoDir} {
		if !existe(dir) {
			t.Errorf("apagou o worktree com %s", nome)
		}
	}
	// o trabalho não mergeado segue com a branch (nada foi perdido)
	if out := sh(t, repo, "branch", "--list", "podium/commit-fora-de-pr"); out == "" {
		t.Error("apagou a branch com commits fora do PR")
	}
	if _, ok := tenta[sujoID]; !ok {
		t.Error("recusado deveria entrar no recuo (cada tentativa faz fetch e consulta o gh)")
	}

	// recuo: enquanto não vence, nem reavalia; vencido, reavalia e continua sem apagar
	if r := m.LimparWorktreesEncerrados(ctx, tenta, time.Hour); len(r) != 0 {
		t.Errorf("segunda passada removeu %v", r)
	}
	// o dono commita e a sessão deixa de estar suja: com o recuo zerado, a próxima passada o leva
	// (commitado e sem PR mergeado continua fora: só "mergeado" libera)
	tenta[sujoID] = time.Time{}
	if r := m.LimparWorktreesEncerrados(ctx, tenta, time.Hour); len(r) != 0 || !existe(sujoDir) {
		t.Errorf("com alteração ainda pendente nada deveria sair: %v", r)
	}
}
