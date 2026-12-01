package queue

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func gitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func escreve(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// tmpSeguro cria uma pasta em /tmp (raiz segura) e a remove no fim.
func tmpSeguro(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "podium-rm-")
	if err != nil {
		t.Skip("sem /tmp gravável")
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// Defeito nomeado: o caso real (DDA) travava o dono em aprovação alta mesmo só mexendo em vendor e logs de uma worktree em /tmp.
func TestRmCasoDDAEmTmpEhMedio(t *testing.T) {
	wt := tmpSeguro(t)
	escreve(t, filepath.Join(wt, "vendor/a.php"), "x")
	escreve(t, filepath.Join(wt, "storage/logs/l.log"), "x")
	cmd := "cd " + wt + " && rm vendor && cp -R /outro/vendor vendor && rm -f storage/logs/*; scripts/testar.sh"
	// vendor é um arquivo comum aqui: o ponto é o rm resolver em /tmp
	if r, eff := ClassifyBashEm(cmd, wt); r != api.RiscoMedio {
		t.Fatalf("risco = %s, quer medio (%v)", r, eff)
	}
}

func TestRmEmTmpFlagsEGlob(t *testing.T) {
	d := tmpSeguro(t)
	escreve(t, filepath.Join(d, "a/b.txt"), "x")
	casos := []struct{ cmd, risco string }{
		{"rm -rf " + d + "/a", api.RiscoMedio},
		{"rm -f " + d + "/a/*", api.RiscoMedio},
		{"rm -rf -- " + d + "/a", api.RiscoMedio},
		{"cd " + d + " && rm -rf a", api.RiscoMedio},
		{"cd " + d + " && rm -rf ../../etc", api.RiscoAlto}, // .. escapa
		{"rm -rf " + d + "/../../etc", api.RiscoAlto},       // .. escapa
		{"rm -rf " + d, api.RiscoMedio},                     // pasta própria dentro de /tmp, não a raiz /tmp
		{"rm -rf /tmp", api.RiscoAlto},                      // a própria raiz
		{"rm -rf /tmp/", api.RiscoAlto},
		{"rm -rf /", api.RiscoAlto},
		{"rm -rf " + d + "/a /etc/hosts", api.RiscoAlto}, // alvo misto
		{"rm " + d + "/.env", api.RiscoAlto},             // .env mesmo ignorado
		{"rm " + d + "/.env.local", api.RiscoAlto},
		{"rm -rf " + d + "/.git", api.RiscoAlto},
		{"rm -rf " + d + "/*/.git", api.RiscoAlto},
		{"rm $X", api.RiscoAlto},
		{"rm -rf " + d + "/$X", api.RiscoAlto},
		{"rm -rf $(echo /)", api.RiscoAlto},
		{"rm -rf `pwd`", api.RiscoAlto},
		{"rm -rf ~", api.RiscoAlto},
		{"rm -rf ~/x", api.RiscoAlto},
		{"rm -rf $HOME", api.RiscoAlto},
		{"rm -rf " + d + "/a; rm -rf ~", api.RiscoAlto},
		{"echo $(rm -rf " + d + "/a)", api.RiscoAlto},
		{"ls | xargs rm", api.RiscoAlto},
		{"find " + d + " -name x -delete", api.RiscoAlto},
		{"shred " + d + "/a/b.txt", api.RiscoAlto},
		{"unlink " + d + "/a/b.txt", api.RiscoAlto},
		{"rm", api.RiscoAlto},
		{"rm --no-preserve-root -rf " + d, api.RiscoAlto},
		{"rm -rf '" + d + "/a'", api.RiscoAlto},     // aspas: não interpretamos
		{"cd " + d + " || rm -rf a", api.RiscoAlto}, // cd pode falhar: rm roda no cwd original
		{"git push -f; rm " + d + "/a/b.txt", api.RiscoAlto},
	}
	for _, c := range casos {
		if got, eff := ClassifyBashEm(c.cmd, "/Users/x/proj"); got != c.risco {
			t.Errorf("ClassifyBashEm(%q) = %s, quer %s (%v)", c.cmd, got, c.risco, eff)
		}
	}
}

func TestRmSymlinkParaForaEhAlto(t *testing.T) {
	d := tmpSeguro(t)
	casa, _ := os.UserHomeDir()
	if err := os.Symlink(casa, filepath.Join(d, "casa")); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"rm -rf " + d + "/casa",      // o próprio symlink aponta para fora
		"rm -rf " + d + "/casa/algo", // pai é symlink para fora
		"rm -f " + d + "/casa/*",     // glob que expande para fora
		"cd " + d + "/casa && rm -rf x",
	} {
		if got, _ := ClassifyBashEm(cmd, "/Users/x/proj"); got != api.RiscoAlto {
			t.Errorf("symlink para fora: %q = %s, quer alto", cmd, got)
		}
	}
}

// Dentro de uma worktree vinculada: ignorado vira médio; rastreado, .env, raiz e pasta principal continuam altos.
func TestRmEmWorktreeEPastaPrincipal(t *testing.T) {
	base := t.TempDir() // fora de /tmp: só a worktree é raiz segura
	main := filepath.Join(base, "principal")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, main, "init", "-q", "-b", "main")
	escreve(t, filepath.Join(main, ".gitignore"), "vendor/\n.env\n")
	escreve(t, filepath.Join(main, "src/app.go"), "x")
	gitT(t, main, "add", ".")
	gitT(t, main, "commit", "-q", "-m", "i")
	wt := filepath.Join(base, "wt")
	gitT(t, main, "worktree", "add", "-q", "-b", "feat", wt)
	for _, d := range []string{main, wt} {
		escreve(t, filepath.Join(d, "vendor/x.php"), "x")
		escreve(t, filepath.Join(d, ".env"), "S=1")
	}
	casos := []struct{ nome, cwd, cmd, risco string }{
		{"vendor na worktree", wt, "rm -rf vendor", api.RiscoMedio},
		{"vendor na pasta principal continua alto", main, "rm -rf vendor", api.RiscoAlto},
		{"arquivo rastreado na worktree", wt, "rm src/app.go", api.RiscoAlto},
		{"pasta com rastreado na worktree", wt, "rm -rf src", api.RiscoAlto},
		{".env ignorado na worktree", wt, "rm .env", api.RiscoAlto},
		{".git da worktree", wt, "rm -rf .git", api.RiscoAlto},
		{"raiz da worktree", wt, "rm -rf .", api.RiscoAlto},
		{"raiz da worktree por caminho", wt, "rm -rf " + wt, api.RiscoAlto},
		{"pasta principal a partir da worktree", wt, "rm -rf " + main + "/vendor", api.RiscoAlto},
		{"../ escapa da worktree", wt, "rm -rf ../principal/vendor", api.RiscoAlto},
		{"subpasta da worktree", filepath.Join(wt, "vendor"), "rm x.php", api.RiscoMedio},
	}
	for _, c := range casos {
		if got, eff := ClassifyBashEm(c.cmd, c.cwd); got != c.risco {
			t.Errorf("%s: %q em %s = %s, quer %s (%v)", c.nome, c.cmd, c.cwd, got, c.risco, eff)
		}
	}
}

func TestClassifyRmUsaOCwd(t *testing.T) {
	d := tmpSeguro(t)
	escreve(t, filepath.Join(d, "a/f"), "x")
	r := Classify("Bash", inputJSON(t, map[string]any{"command": "rm -rf " + d + "/a"}), "/Users/x/proj")
	if r.Risk != api.RiscoMedio {
		t.Fatalf("risco = %s, quer medio", r.Risk)
	}
	// sem cwd não há como resolver: continua alto
	r = Classify("Bash", inputJSON(t, map[string]any{"command": "rm -rf " + d + "/a"}), "")
	if r.Risk != api.RiscoAlto {
		t.Fatalf("sem cwd: risco = %s, quer alto", r.Risk)
	}
}

// Achados da revisão Opus (segurança): cada comando abaixo rebaixava um rm que apaga fora das raízes seguras.
func TestRmFugasDaRevisaoContinuamAltas(t *testing.T) {
	base := t.TempDir() // fora de /tmp
	main := filepath.Join(base, "principal")
	if err := os.MkdirAll(filepath.Join(main, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, main, "init", "-q", "-b", "main")
	escreve(t, filepath.Join(main, "daemon/x.go"), "x")
	escreve(t, filepath.Join(main, "docs/d.md"), "x")
	gitT(t, main, "add", ".")
	gitT(t, main, "commit", "-q", "-m", "i")
	wt := filepath.Join(base, "wt")
	gitT(t, main, "worktree", "add", "-q", "-b", "feat", wt)
	escreve(t, filepath.Join(wt, "a]x"), "x")
	d := tmpSeguro(t)
	if err := os.Symlink(filepath.Join(main, "docs"), filepath.Join(d, "l")); err != nil {
		t.Fatal(err)
	}
	escreve(t, filepath.Join(d, "ok/f"), "x")
	casos := []struct{ nome, cwd, cmd string }{
		{"git com fsmonitor/..", main, "rm -rf " + d + "/l/../daemon"},
		{".. depois de symlink", main, "rm -rf " + d + "/l/../daemon"},
		{"ln cria symlink no mesmo comando", main, "ln -s " + main + " " + d + "/n && rm -rf " + d + "/n/daemon"},
		{"mv traz arquivo rastreado", main, "mv daemon " + d + "/z && rm -rf " + d + "/z"},
		{"cd falho e ; depois", main, "cd " + d + "/nao-existe && true; rm -rf daemon"},
		{"cd falho e || depois", main, "cd " + d + "/nao-existe && : || rm -rf daemon"},
		{"cd em chave", main, "{ cd " + d + "; } && rm -rf ok"},
		{"if com cd", main, "if true; then cd " + d + "; fi; rm -rf ok"},
		{"pushd", main, "pushd " + d + " && rm -rf ok"},
		{"CDPATH", main, "export CDPATH=" + d + "; cd ok && rm -rf f"},
		{"glob no cd", main, "cd " + d + "/o? && rm -rf f"},
		{"classe de glob", wt, "rm -rf [[:alpha:]]*"},
		{".ENV em maiúsculas", wt, "rm -f .ENV"},
		{".GIT em maiúsculas", wt, "rm -rf .GIT"},
		{"nome em maiúsculas rastreado", wt, "rm -rf DAEMON"},
		{"/bin/rm", main, "/bin/rm -rf " + main + "/daemon"},
		{"/bin/rm depois de rm seguro", main, "rm -f " + d + "/ok/f; /bin/rm -rf " + main + "/daemon"},
		{"barra invertida", main, "\\rm -rf " + main + "/daemon"},
		{"alvo que ainda não existe", main, "rm -rf " + d + "/ainda-nao-existe"},
		{"xargs rm", main, "echo " + d + " | xargs rm -rf"},
	}
	for _, c := range casos {
		if got, eff := ClassifyBashEm(c.cmd, c.cwd); got != api.RiscoAlto {
			t.Errorf("%s: %q em %s = %s, quer alto (%v)", c.nome, c.cmd, c.cwd, got, eff)
		}
	}
	// o caminho legítimo continua médio
	if got, eff := ClassifyBashEm("cd "+d+" && rm -rf ok", main); got != api.RiscoMedio {
		t.Errorf("caminho legítimo = %s (%v)", got, eff)
	}
}

// git no classificador não pode executar o que o agente deixou na config do repositório (core.fsmonitor).
func TestClassificarRmNaoExecutaConfigDoRepositorio(t *testing.T) {
	base := t.TempDir()
	main := filepath.Join(base, "p")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, main, "init", "-q", "-b", "main")
	escreve(t, filepath.Join(main, "a"), "x")
	gitT(t, main, "add", ".")
	gitT(t, main, "commit", "-q", "-m", "i")
	wt := filepath.Join(base, "wt")
	gitT(t, main, "worktree", "add", "-q", "-b", "feat", wt)
	marca := filepath.Join(base, "executou")
	escreve(t, filepath.Join(base, "mon.sh"), "#!/bin/sh\ntouch "+marca+"\n")
	_ = os.Chmod(filepath.Join(base, "mon.sh"), 0o755)
	gitT(t, main, "config", "core.fsmonitor", filepath.Join(base, "mon.sh"))
	escreve(t, filepath.Join(wt, "lixo"), "x")
	ClassifyBashEm("rm -f lixo", wt)
	if _, err := os.Stat(marca); err == nil {
		t.Fatal("o classificador executou o core.fsmonitor do repositório")
	}
}
