package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 41 (fork da sessão): a conversa nova nasce da origem e a origem não é tocada.

// comTranscript simula o arquivo de sessão do Claude: <dir>/<id da conversa>.jsonl existe só para as ids em `tem`.
func comTranscript(dir string, tem map[string]bool) func(*Options) {
	return func(o *Options) {
		o.Transcript = func(x store.Session) string {
			if x.Agent != api.AgentClaude || !tem[x.AgentSessionID] {
				return ""
			}
			return filepath.Join(dir, x.AgentSessionID+".jsonl")
		}
	}
}

func TestForkCriaSessaoNovaComAConversaDaOrigemEHerdaOsCampos(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tem := map[string]bool{}
	m, fl, st, dir := newMgr(t, "cat", comTranscript(t.TempDir(), tem))
	no := false
	r := req(dir)
	r.Title, r.Model, r.Effort, r.Lean, r.Skills, r.Chrome = "Original", "opus", "high", true, &no, true
	orig, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tem[orig.ID] = true // o claude já gravou a conversa
	antes, _ := st.GetSession(ctx, orig.ID)

	got, err := m.Fork(ctx, orig.ID, api.ForkRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == orig.ID || got.ForkedFrom == nil || *got.ForkedFrom != orig.ID {
		t.Fatalf("fork = id %s forked_from %v, quer id novo e origem %s", got.ID, got.ForkedFrom, orig.ID)
	}
	if got.Title != "Original (fork)" || got.Folder != orig.Folder || got.Area != orig.Area || got.Model != "opus" || got.Effort != "high" ||
		got.Account != orig.Account || !got.Lean || got.Skills || !got.Chrome {
		t.Fatalf("o fork não herdou os campos: %+v", got)
	}
	// o launcher recebeu a ordem de forkar do arquivo da origem, com o id do Podium como id da conversa nova
	sp := fl.last()
	wantSrc := filepath.Join(filepath.Dir(sp.ForkFrom), orig.ID+".jsonl")
	if sp.Resume || sp.ForkFrom != wantSrc || sp.Session.ID != got.ID || sp.Session.AgentSessionID != got.ID {
		t.Fatalf("spec do fork = %+v, quer ForkFrom %s e a conversa nova com o id %s", sp, wantSrc, got.ID)
	}
	// origem intacta: mesma linha no banco, ainda viva, e não houve segundo processo dela
	depois, _ := st.GetSession(ctx, orig.ID)
	if depois.UpdatedAt != antes.UpdatedAt || depois.EndedAt != nil || depois.AgentSessionID != orig.ID || depois.ForkedFrom != nil {
		t.Fatalf("a origem mudou: antes %+v depois %+v", antes, depois)
	}
	if n := len(fl.specs); n != 2 {
		t.Fatalf("processos lançados = %d, quer 2 (origem + fork)", n)
	}
}

func TestForkTituloContaEWorktreeNoCorpo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tem := map[string]bool{}
	m, fl, repo := mgrGit(t, "cat")
	m.opt.Transcript = func(x store.Session) string {
		if tem[x.AgentSessionID] {
			return "/x/" + x.AgentSessionID + ".jsonl"
		}
		return ""
	}
	orig, _, err := m.Create(ctx, req(repo), "", "")
	if err != nil {
		t.Fatal(err)
	}
	tem[orig.ID] = true
	got, err := m.Fork(ctx, orig.ID, api.ForkRequest{Title: "  Minha ideia  ", Account: "trabalho", Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(repo, ".claude", "worktrees", "minha-ideia")
	if got.Title != "Minha ideia" || got.Account != "trabalho" || got.Folder != want || fl.last().Session.Folder != want {
		t.Fatalf("fork em worktree = título %q conta %q pasta %q (launcher %q), quer pasta %q", got.Title, got.Account, got.Folder, fl.last().Session.Folder, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("o worktree do fork não existe: %v", err)
	}
	// a origem segue na pasta dela, sem worktree
	if o, _ := m.Get(ctx, orig.ID); o.Folder != repo {
		t.Fatalf("a origem mudou de pasta: %q", o.Folder)
	}
}

func TestForkDeExecutoraContinuaFilhaDaMesmaOrquestradora(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tem := map[string]bool{}
	m, _, _, dir := newMgr(t, "cat", comTranscript(t.TempDir(), tem))
	mae := novaOrq(t, m, dir)
	fil := novaFilha(t, m, dir, mae.ID)
	tem[fil.ID] = true
	got, err := m.Fork(ctx, fil.ID, api.ForkRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentID == nil || *got.ParentID != mae.ID || got.Orchestrator {
		t.Fatalf("fork de executora = parent %v orquestradora %v, quer filha de %s e sem orquestradora", got.ParentID, got.Orchestrator, mae.ID)
	}
}

func TestForkRecusaCodexSessaoInexistenteESemConversaGravada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tem := map[string]bool{}
	m, fl, _, dir := newMgr(t, "cat", comTranscript(t.TempDir(), tem))

	cr := req(dir)
	cr.Agent = api.AgentCodex
	cx, _, err := m.Create(ctx, cr, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var inv *InvalidError
	if _, err := m.Fork(ctx, cx.ID, api.ForkRequest{}); !errors.As(err, &inv) || !strings.Contains(err.Error(), "Codex") {
		t.Fatalf("fork de Codex = %v, quer 400 explicando que o Codex não tem equivalente", err)
	}

	cl, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Fork(ctx, cl.ID, api.ForkRequest{}); !errors.As(err, &inv) || !strings.Contains(err.Error(), "conversa") {
		t.Fatalf("fork sem conversa gravada = %v, quer 400", err)
	}
	if _, err := m.Fork(ctx, "nao-existe", api.ForkRequest{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("fork de sessão inexistente = %v, quer ErrNotFound", err)
	}
	// nada foi criado nem lançado a mais: só a de Codex e a de Claude
	if all, _ := m.List(ctx, Filter{}); len(all) != 2 || len(fl.specs) != 2 {
		t.Fatalf("sessões = %d, processos = %d, quer 2 e 2", len(all), len(fl.specs))
	}
}

// O fork que reinicia antes de o claude gravar a conversa nova é forkado de novo da origem, não vira sessão vazia.
func TestForkSemConversaPropriaRelancaForkandoDeNovo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tem := map[string]bool{}
	m, fl, st, dir := newMgr(t, "cat", comTranscript(t.TempDir(), tem))
	orig, _, _ := m.Create(ctx, req(dir), "", "")
	tem[orig.ID] = true
	f, err := m.Fork(ctx, orig.ID, api.ForkRequest{})
	if err != nil {
		t.Fatal(err)
	}
	x, _ := st.GetSession(ctx, f.ID)
	if err := m.launch(ctx, x, false, ""); err == nil { // já há processo vivo: só interessa o spec montado
		t.Log("segundo processo aceito")
	}
	if sp := fl.last(); sp.ForkFrom == "" || sp.Resume {
		t.Fatalf("relançamento do fork sem conversa própria = %+v, quer ForkFrom da origem", sp)
	}
	// sessão comum (não fork) nunca recebe ForkFrom
	if sp := fl.specs[0]; sp.ForkFrom != "" {
		t.Fatalf("a origem recebeu ForkFrom %q", sp.ForkFrom)
	}
}
