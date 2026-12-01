package git

import (
	"context"
	"database/sql"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Segurança (plano 08): nenhum comando destrutivo no código do pacote. Vale para os arquivos de produção
// (todo .go que não é _test.go): nenhuma string literal pode ser um argumento proibido, com uma única exceção
// documentada (a própria lista `proibido`, que existe para recusá-los).
func TestNenhumComandoDestrutivoNoCodigo(t *testing.T) {
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var arquivos int
	for _, e := range ents {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		arquivos++
		f, err := parser.ParseFile(fset, n, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(x ast.Node) bool {
			// a declaração da lista de proibidos não conta
			if vs, ok := x.(*ast.ValueSpec); ok && len(vs.Names) == 1 && vs.Names[0].Name == "proibido" {
				return false
			}
			bl, ok := x.(*ast.BasicLit)
			if !ok || bl.Kind != token.STRING {
				return true
			}
			s, _ := strconv.Unquote(bl.Value)
			for _, w := range strings.Fields(s) {
				w = strings.Trim(w, ",;:()")
				if proibido[w] {
					t.Errorf("%s: o argumento proibido %q aparece no código (%s)", fset.Position(bl.Pos()), w, s)
				}
			}
			return true
		})
	}
	if arquivos < 4 {
		t.Fatalf("só li %d arquivos de produção: o teste não está varrendo o pacote", arquivos)
	}
}

// Cada ação destrutiva tem um teste negativo nomeado: a lista cobre exatamente o que o plano proíbe.
func TestListaDeProibidosCobreOQueOPlanoProibe(t *testing.T) {
	for _, a := range []string{"--force", "-f", "-D", "--hard", "reset", "clean", "push", "checkout", "restore", "stash", "gc", "prune"} {
		if !proibido[a] {
			t.Errorf("%q deveria estar proibido", a)
		}
		if checkSeguro([]string{"worktree", a}) == nil {
			t.Errorf("checkSeguro deixou passar %q", a)
		}
	}
	if checkSeguro([]string{"worktree", "remove", "/x"}) != nil || checkSeguro([]string{"update-ref", "-d", "refs/heads/a", "abc"}) != nil {
		t.Error("o que o pacote precisa usar não pode ser bloqueado")
	}
}

type contaRunner struct{ n int }

func (c *contaRunner) Run(context.Context, string, string, ...string) (string, error) {
	c.n++
	return "", nil
}

// O Service nunca entrega argumento proibido ao Runner: a recusa acontece antes de executar.
func TestServiceRecusaComandoDestrutivoAntesDeExecutar(t *testing.T) {
	for _, args := range [][]string{
		{"worktree", "remove", "--force", "/x"}, {"reset", "--hard"}, {"clean", "-fd"}, {"branch", "-D", "a"},
		{"push", "--force"}, {"checkout", "main"}, {"worktree", "remove", "-f", "/x"},
	} {
		r := &contaRunner{}
		if _, err := New(Options{Run: r}).gitLocal(context.Background(), ".", args...); err == nil || r.n != 0 {
			t.Errorf("%v: err=%v execuções=%d (deveria recusar sem executar)", args, err, r.n)
		}
	}
}

// Remover com a pasta contendo trabalho: o git sem força recusa e o Podium não escala para força.
func TestRemocaoNuncaEscalaParaForca(t *testing.T) {
	repo := newRepo(t)
	f := &fakeGH{}
	s := newSvc(f, newClock())
	w, err := s.CreateWorktree(context.Background(), repo, "sem-forca")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Path, "meu-trabalho.txt"), []byte("não perder"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _ = s.RemoveWorktree(context.Background(), w)
	_ = s.Rollback(context.Background(), w)
	for _, c := range f.seen {
		for _, a := range c[1:] {
			if proibido[a] {
				t.Errorf("comando com argumento proibido executado: %v", c)
			}
		}
	}
	if b, _ := os.ReadFile(filepath.Join(w.Path, "meu-trabalho.txt")); string(b) != "não perder" {
		t.Fatal("o trabalho do worktree foi perdido")
	}
}

// ---- Store e migration 0800 ----

func novoStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mesa.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE session (id TEXT PRIMARY KEY); INSERT INTO session VALUES ('s1'),('s2')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestStoreGuardaRemoveEListaWorktrees(t *testing.T) {
	st := novoStore(t)
	ctx := context.Background()
	if _, err := st.Get(ctx, "s1"); err != ErrNoWorktree {
		t.Fatalf("sem registro: err = %v", err)
	}
	w := Worktree{Repo: "/r", Path: "/r/.claude/worktrees/a", Branch: "podium/a", BaseRef: "origin/main", BaseSHA: "abc"}
	if err := st.Put(ctx, "s1", w); err != nil {
		t.Fatal(err)
	}
	if err := st.Put(ctx, "s1", w); err == nil {
		t.Fatal("uma sessão não pode ter dois worktrees")
	}
	if err := st.Put(ctx, "inexistente", w); err == nil {
		t.Fatal("worktree de sessão que não existe deveria falhar (chave estrangeira)")
	}
	r, err := st.Get(ctx, "s1")
	if err != nil || r.Worktree != w || r.RemovedAt != nil {
		t.Fatalf("%+v %v", r, err)
	}
	act, _ := st.Active(ctx)
	if len(act) != 1 || act["s1"] != w {
		t.Fatalf("ativos: %v", act)
	}
	if err := st.MarkRemoved(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	first, _ := st.Get(ctx, "s1")
	if first.RemovedAt == nil {
		t.Fatal("removed_at vazio")
	}
	_ = st.MarkRemoved(ctx, "s1") // idempotente: mantém a primeira data
	again, _ := st.Get(ctx, "s1")
	if *again.RemovedAt != *first.RemovedAt {
		t.Fatal("a segunda remoção mudou a data")
	}
	if act, _ := st.Active(ctx); len(act) != 0 {
		t.Fatalf("removido ainda aparece como ativo: %v", act)
	}
}

func TestMigration0800SobeDesceESobeDeNovo(t *testing.T) {
	st := novoStore(t)
	count := func(q string) int {
		var n int
		if err := st.DB.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	tab := `SELECT COUNT(*) FROM sqlite_master WHERE name='session_worktree'`
	ver := `SELECT COUNT(*) FROM schema_migrations WHERE version=800`
	if count(tab) != 1 || count(ver) != 1 {
		t.Fatal("0800 não foi aplicada")
	}
	if err := st.Migrate(); err != nil { // idempotente
		t.Fatal(err)
	}
	if err := st.Down(1); err != nil {
		t.Fatal(err)
	}
	if count(tab) != 0 || count(ver) != 0 {
		t.Fatal("down não reverteu")
	}
	if err := st.Migrate(); err != nil || count(tab) != 1 {
		t.Fatalf("sobe de novo: %v", err)
	}
}

func TestMigrationsDoPlano08FicamNaFaixa0800(t *testing.T) {
	ms, err := loadMigrations()
	if err != nil || len(ms) == 0 {
		t.Fatalf("%v %d", err, len(ms))
	}
	for _, m := range ms {
		if m.version < 800 || m.version > 899 {
			t.Errorf("migration %d fora da faixa 0800–0899", m.version)
		}
	}
}
