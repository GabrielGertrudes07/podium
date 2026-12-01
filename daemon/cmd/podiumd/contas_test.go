package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/accounts"
)

func sh(t *testing.T, be contasAPI, args ...string) (int, string, string) {
	t.Helper()
	var out, errw bytes.Buffer
	code := runAccountsCmd(be, "teste", args, &out, &errw)
	return code, out.String(), errw.String()
}

// CLI sem o daemon: grava direto no accounts.json; pasta padrão, pasta própria, listar, renomear, remover.
func TestCLIContasAddListRenameRemoveDireto(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dados := filepath.Join(home, "dados")
	reg, err := accounts.OpenRegistry(accounts.DefaultPath(dados))
	if err != nil {
		t.Fatal(err)
	}
	be := contasLocal{&accounts.Service{Reg: reg, DataDir: dados}}

	if code, out, _ := sh(t, be, "list"); code != 0 || !strings.Contains(out, "nenhuma conta") {
		t.Fatalf("lista vazia: %d %q", code, out)
	}
	if code, out, e := sh(t, be, "add", "--name", "Pessoal", "--provider", "claude"); code != 0 || !strings.Contains(out, "pessoal") {
		t.Fatalf("add padrão: %d %q %q", code, out, e)
	}
	if code, _, e := sh(t, be, "add", "--name", "Trabalho", "--provider", "claude", "--own-folder"); code != 0 {
		t.Fatalf("add própria: %d %q", code, e)
	}
	if st, err := os.Stat(filepath.Join(dados, "contas", "trabalho")); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("pasta própria: %v %v", st, err)
	}
	if code, _, e := sh(t, be, "add", "--name", "pessoal", "--provider", "codex"); code != 1 || !strings.Contains(e, "já existe") {
		t.Fatalf("nome repetido deve falhar com mensagem: %d %q", code, e)
	}
	if code, _, _ := sh(t, be, "add", "--provider", "claude"); code != 1 {
		t.Fatal("sem --name deve falhar")
	}
	if code, out, _ := sh(t, be, "list"); code != 0 || strings.Count(out, "\n") != 2 || !strings.Contains(out, "pasta=own") {
		t.Fatalf("lista: %q", out)
	}
	if code, out, _ := sh(t, be, "rename", "trabalho", "Trampo"); code != 0 || !strings.Contains(out, "Trampo") {
		t.Fatalf("rename: %d %q", code, out)
	}
	if code, _, e := sh(t, be, "remove", "fantasma"); code != 1 || !strings.Contains(e, "não encontrada") {
		t.Fatalf("remover inexistente: %d %q", code, e)
	}
	if code, out, _ := sh(t, be, "remove", "trabalho"); code != 0 || !strings.Contains(out, "não foi apagada") {
		t.Fatalf("remove: %d %q", code, out)
	}
	if code, _, _ := sh(t, be, "remove"); code != 2 {
		t.Fatal("remove sem id é erro de uso")
	}
	var out, errw bytes.Buffer
	if runAccounts([]string{"xyz"}, &out, &errw) != 2 || !strings.Contains(errw.String(), "uso:") {
		t.Error("comando desconhecido deve mostrar o uso")
	}
}

// CLI com o daemon no ar: vai pela API, então a trava de sessão viva (409) vale e a mensagem do daemon chega ao terminal.
func TestCLIContasPelaAPIDoDaemon(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dados := filepath.Join(home, "dados")
	reg, _ := accounts.OpenRegistry(accounts.DefaultPath(dados))
	svc := &accounts.Service{Reg: reg, DataDir: dados}
	mux := http.NewServeMux()
	accounts.RegisterRoutes(mux, svc)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	be := contasHTTP{base: ts.URL, token: "x", cli: ts.Client()}

	if code, _, e := sh(t, be, "add", "--name", "Via API", "--provider", "codex", "--own-folder"); code != 0 {
		t.Fatalf("add pela API: %d %q", code, e)
	}
	if _, ok := reg.Get("via-api"); !ok {
		t.Fatal("a conta deve existir no registro do daemon na hora")
	}
	svc.Live = func(context.Context) (map[string]int, error) { return map[string]int{"via-api": 3}, nil }
	if code, _, e := sh(t, be, "remove", "via-api"); code != 1 || !strings.Contains(e, "3 sessão") {
		t.Fatalf("remover com sessão viva: %d %q", code, e)
	}
	svc.Live = nil
	if code, _, e := sh(t, be, "remove", "via-api"); code != 0 {
		t.Fatalf("remover: %d %q", code, e)
	}
}
