package server

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// GET /v1/sessions/{id}/git/diff: resumo sem linhas, linhas por arquivo, segredo sem conteúdo, entrada inválida 400, pasta fora de git 404.
func TestGitDiffPelaAPI(t *testing.T) {
	e, repo := setupGit(t)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\nnovo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("TOKEN=segredo-xyz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "-f", ".env")
	body, _ := json.Marshal(api.CreateSessionRequest{Title: "diff", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: repo})
	code, _, b := e.do("POST", "/v1/sessions", string(body))
	if code != 201 {
		t.Fatalf("create = %d %s", code, b)
	}
	var s api.Session
	_ = json.Unmarshal(b, &s)

	code, _, b = e.do("GET", "/v1/sessions/"+s.ID+"/git/diff", "")
	var lista api.DiffSessao
	_ = json.Unmarshal(b, &lista)
	if code != 200 || lista.Total != 2 || len(lista.Arquivos) != 2 || lista.Arquivos[0].Linhas != nil {
		t.Fatalf("lista = %d %s", code, b)
	}
	if strings.Contains(string(b), "segredo-xyz") {
		t.Fatalf("conteúdo de .env vazou: %s", b)
	}
	code, _, b = e.do("GET", "/v1/sessions/"+s.ID+"/git/diff?arquivo="+url.QueryEscape("a.txt"), "")
	var um api.DiffSessao
	_ = json.Unmarshal(b, &um)
	if code != 200 || len(um.Arquivos) != 1 || len(um.Arquivos[0].Linhas) == 0 {
		t.Fatalf("um = %d %s", code, b)
	}
	code, _, b = e.do("GET", "/v1/sessions/"+s.ID+"/git/diff?arquivo="+url.QueryEscape(".env"), "")
	if code != 200 || strings.Contains(string(b), "segredo-xyz") || !strings.Contains(string(b), `"omitido":"segredo"`) {
		t.Fatalf("env = %d %s", code, b)
	}
	for _, ruim := range []string{"--output=/tmp/x", "/etc/passwd", "../x", "a/../b", "..", "a/..", `a\..\b`, ":(glob)**", ":!a.txt", ":/x", ":(top).env", "a\x00b"} {
		if code, _, b = e.do("GET", "/v1/sessions/"+s.ID+"/git/diff?arquivo="+url.QueryEscape(ruim), ""); code != 400 {
			t.Errorf("arquivo %q = %d %s, quero 400", ruim, code, b)
		}
	}
	if code, _, _ = e.do("GET", "/v1/sessions/nao-existe/git/diff", ""); code != 404 {
		t.Errorf("sessão inexistente = %d", code)
	}
	body, _ = json.Marshal(api.CreateSessionRequest{Title: "sem git", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: t.TempDir()})
	code, _, b = e.do("POST", "/v1/sessions", string(body))
	var fora api.Session
	_ = json.Unmarshal(b, &fora)
	if code != 201 {
		t.Fatalf("create fora = %d %s", code, b)
	}
	if code, _, b = e.do("GET", "/v1/sessions/"+fora.ID+"/git/diff", ""); code != 404 {
		t.Errorf("fora de git = %d %s", code, b)
	}
}
