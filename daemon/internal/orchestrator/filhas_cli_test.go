package orchestrator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 29, item C: a mãe sem ferramentas MCP lê os avisos pelo comando `podiumd filhas`, que usa o mesmo
// token de escopo e a mesma rota do esperar_filhas.

func TestFilhasAgoraLeAvisosDoDaemonSemMCP(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.RequestURI()+" auth="+r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(api.ChildEventList{Cursor: 7, Events: []api.ChildEvent{
			{ID: 7, Kind: "child_state", ChildID: "f1", Title: "PLANO 28", From: "ativa", To: "encerrada", StoppedReason: "concluido", At: "2026-11-29T04:00:00Z"}}})
	}))
	defer srv.Close()
	m := &MCP{Cfg: Config{API: srv.URL, Token: "pst_abcdef012345", Parent: "mae1"}, HTTP: srv.Client()}

	txt, err := m.FilhasAgora(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(txt, "PLANO 28") || !strings.Contains(txt, "concluido") || !strings.Contains(txt, "DADO") {
		t.Errorf("texto sem título/motivo/aviso de dado: %q", txt)
	}
	if len(got) != 1 || got[0] != "GET /v1/sessions/mae1/child-events?limit=50 auth=Bearer pst_abcdef012345" {
		t.Errorf("chamada = %v (sem desde deve consumir; sem peek)", got)
	}
	d := int64(3)
	if _, err := m.FilhasAgora(context.Background(), &d); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got[1], "peek=1&after=3") {
		t.Errorf("com desde deve reler sem consumir: %s", got[1])
	}
}

func TestFilhasAgoraSemEventosDiz(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.ChildEventList{Cursor: 4})
	}))
	defer srv.Close()
	m := &MCP{Cfg: Config{API: srv.URL, Token: "pst_abcdef012345", Parent: "m"}, HTTP: srv.Client()}
	txt, err := m.FilhasAgora(context.Background(), nil)
	if err != nil || !strings.Contains(txt, "nenhum evento novo") || !strings.Contains(txt, "4") {
		t.Fatalf("txt=%q err=%v", txt, err)
	}
}

func TestFilhasHintTemOComandoExatoEOCaminhoDoConfig(t *testing.T) {
	dir := t.TempDir()
	i := &Injector{Dir: dir, Exe: "/Applications/Podium/podiumd", Scopes: NewScopes(0)}
	h := i.FilhasHint("sessao-1")
	want := "/Applications/Podium/podiumd filhas --config " + filepath.Join(dir, "mcp", "sessao-1.json")
	if h != want {
		t.Fatalf("hint = %q, quer %q", h, want)
	}
	if strings.Contains(h, "pst_") {
		t.Error("o comando não pode carregar o token")
	}
	if _, err := os.Stat(i.ConfigPath("sessao-1")); err == nil {
		t.Error("ConfigPath não deve criar arquivo")
	}
}
