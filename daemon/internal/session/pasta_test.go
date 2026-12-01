package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Plano 13: create_folder cria a pasta nova só dentro do home e recusa o resto com mensagem clara.
func TestCreateFolder(t *testing.T) {
	t.Parallel()
	type caso struct {
		nome      string
		prepara   func(t *testing.T, home, fora string) (folder string, worktree bool)
		wantErr   string                         // trecho da mensagem; vazio = deve criar
		naoExiste func(home, fora string) string // caminho que NÃO pode existir depois de uma recusa
	}
	casos := []caso{
		{nome: "cria pasta nova com ancestrais", prepara: func(t *testing.T, home, _ string) (string, bool) {
			return filepath.Join(home, "a", "b", "c"), false
		}},
		{nome: "já existe: abre sem mexer", prepara: func(t *testing.T, home, _ string) (string, bool) {
			p := filepath.Join(home, "existente")
			must(t, os.MkdirAll(p, 0o755))
			must(t, os.WriteFile(filepath.Join(p, "antigo.txt"), []byte("x"), 0o644))
			return p, false
		}},
		{nome: "til expande para o home", prepara: func(t *testing.T, _, _ string) (string, bool) {
			return "~/projeto-novo", false
		}},
		{nome: "link simbólico para dentro do home é aceito", prepara: func(t *testing.T, home, _ string) (string, bool) {
			must(t, os.MkdirAll(filepath.Join(home, "real"), 0o755))
			must(t, os.Symlink(filepath.Join(home, "real"), filepath.Join(home, "atalho")))
			return filepath.Join(home, "atalho", "nova"), false
		}},
		{nome: "fora do home", wantErr: "dentro da pasta pessoal",
			prepara:   func(t *testing.T, _, fora string) (string, bool) { return filepath.Join(fora, "nova"), false },
			naoExiste: func(_, fora string) string { return filepath.Join(fora, "nova") }},
		{nome: "é arquivo", wantErr: "é um arquivo", prepara: func(t *testing.T, home, _ string) (string, bool) {
			p := filepath.Join(home, "arq.txt")
			must(t, os.WriteFile(p, []byte("x"), 0o644))
			return p, false
		}},
		{nome: "dentro de um arquivo", wantErr: "é um arquivo", prepara: func(t *testing.T, home, _ string) (string, bool) {
			p := filepath.Join(home, "arq.txt")
			must(t, os.WriteFile(p, []byte("x"), 0o644))
			return filepath.Join(p, "sub"), false
		}},
		{nome: "../ escapa do home", wantErr: "dentro da pasta pessoal",
			prepara:   func(t *testing.T, home, _ string) (string, bool) { return home + "/../escapou-do-home", false },
			naoExiste: func(home, _ string) string { return filepath.Join(filepath.Dir(home), "escapou-do-home") }},
		{nome: "../ fundo escapa do home", wantErr: "dentro da pasta pessoal",
			prepara:   func(t *testing.T, home, _ string) (string, bool) { return home + "/a/../../escapou2", false },
			naoExiste: func(home, _ string) string { return filepath.Join(filepath.Dir(home), "escapou2") }},
		{nome: "link simbólico para fora do home", wantErr: "dentro da pasta pessoal",
			prepara: func(t *testing.T, home, fora string) (string, bool) {
				must(t, os.Symlink(fora, filepath.Join(home, "saida")))
				return filepath.Join(home, "saida", "nova"), false
			},
			naoExiste: func(_, fora string) string { return filepath.Join(fora, "nova") }},
		{nome: "link simbólico quebrado", wantErr: "link quebrado",
			prepara: func(t *testing.T, home, fora string) (string, bool) {
				must(t, os.Symlink(filepath.Join(fora, "nao-existe"), filepath.Join(home, "quebrado")))
				return filepath.Join(home, "quebrado", "x"), false
			},
			naoExiste: func(_, fora string) string { return filepath.Join(fora, "nao-existe") }},
		{nome: "caminho relativo", wantErr: "absoluto",
			prepara: func(t *testing.T, _, _ string) (string, bool) { return "nova", false }},
		{nome: "worktree em pasta nova", wantErr: "worktree exige um repositório git",
			prepara:   func(t *testing.T, home, _ string) (string, bool) { return filepath.Join(home, "nova-wt"), true },
			naoExiste: func(home, _ string) string { return filepath.Join(home, "nova-wt") }},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			home, fora := t.TempDir(), t.TempDir()
			m, _, _, _ := newMgr(t, "cat", func(o *Options) { o.Home = home })
			folder, wt := c.prepara(t, home, fora)
			r := req(folder)
			r.CreateFolder, r.Worktree = true, wt
			s, _, err := m.Create(context.Background(), r, "", "")
			if c.wantErr != "" {
				var inv *InvalidError
				if !errors.As(err, &inv) || !strings.Contains(inv.Msg, c.wantErr) {
					t.Fatalf("erro = %v, queria InvalidError com %q", err, c.wantErr)
				}
				if c.naoExiste != nil {
					if _, err := os.Lstat(c.naoExiste(home, fora)); err == nil {
						t.Fatalf("a pasta recusada foi criada: %s", c.naoExiste(home, fora))
					}
				}
				if l, _ := m.List(context.Background(), Filter{}); len(l) != 0 {
					t.Fatalf("recusa abriu sessão: %d", len(l))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			st, err := os.Stat(s.Folder)
			if err != nil || !st.IsDir() {
				t.Fatalf("pasta %q não existe depois de abrir: %v", s.Folder, err)
			}
			if _, err := os.Stat(filepath.Join(s.Folder, ".git")); err == nil {
				t.Fatal("create_folder não pode fazer git init")
			}
			if strings.HasPrefix(s.Folder, "~") {
				t.Fatalf("folder ficou com til: %q", s.Folder)
			}
			if c.nome == "já existe: abre sem mexer" {
				if _, err := os.Stat(filepath.Join(s.Folder, "antigo.txt")); err != nil {
					t.Fatal("mexeu na pasta existente")
				}
			}
		})
	}
}

// Repetir (com ou sem Idempotency-Key) não falha nem duplica: a pasta já criada vira "já existe".
func TestCreateFolderIdempotente(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	m, _, _, _ := newMgr(t, "cat", func(o *Options) { o.Home = home })
	r := req(filepath.Join(home, "nova"))
	r.CreateFolder = true
	ctx := context.Background()
	a, existed, err := m.Create(ctx, r, "chave-1", "h")
	if err != nil || existed {
		t.Fatalf("primeira: %v existed=%v", err, existed)
	}
	b, existed, err := m.Create(ctx, r, "chave-1", "h")
	if err != nil || !existed || b.ID != a.ID {
		t.Fatalf("repetição com a mesma chave: %v existed=%v id=%s/%s", err, existed, b.ID, a.ID)
	}
	if _, _, err := m.Create(ctx, r, "", ""); err != nil {
		t.Fatalf("segunda sessão na mesma pasta: %v", err)
	}
}

// Sem create_folder nada muda: pasta inexistente continua 400, e nada é criado.
func TestCreateSemCreateFolderNaoCria(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	m, _, _, _ := newMgr(t, "cat", func(o *Options) { o.Home = home })
	p := filepath.Join(home, "nova")
	_, _, err := m.Create(context.Background(), req(p), "", "")
	var inv *InvalidError
	if !errors.As(err, &inv) {
		t.Fatalf("erro = %v, queria InvalidError", err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("criou a pasta sem create_folder")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
