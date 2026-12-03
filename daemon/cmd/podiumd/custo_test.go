package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
	"github.com/GabrielGertrudes07/podium/daemon/internal/server"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

type shLauncher struct{}

func (shLauncher) Command(s session.Spec) (session.Command, error) {
	return session.Command{Path: "/bin/sh", Args: []string{"-c", "cat"}, Dir: s.Session.Folder}, nil
}

// Do arquivo de transcrição ao JSON da API: coletor → vínculo → custo na sessão → rota com token.
// Valores calculados à mão (sonnet-5-5: in 2, out 10, cache_write_5m 2.5, cache_read 0.1 US$/Mtok):
// 1000·2 + 500·10 + 10000·0,1 + 2000·2,5 = 2000+5000+1000+5000 = 13000 µUS$ = US$ 0,013;
// contexto = in + cache_read + cache_write = 1000+10000+2000 = 13000 tokens.
func TestCustoPonteAPontaDaTranscricaoAteARota(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	cus, err := abrirCusto(dir, st) // mesmo mesa.db, segunda conexão, migrations 0600+ sobre as do daemon
	if err != nil {
		t.Fatal(err)
	}
	defer cus.Close()
	mgr := session.New(st, session.Options{Launcher: shLauncher{}, OnLink: cus.Link, StopGrace: time.Second})
	defer mgr.Shutdown()

	work := t.TempDir()
	s, _, err := mgr.Create(ctx, api.CreateSessionRequest{Title: "tarefa", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: work}, "", "")
	if err != nil {
		t.Fatal(err)
	}

	root := filepath.Join(t.TempDir(), "projects")
	_ = os.MkdirAll(filepath.Join(root, "p"), 0o755)
	linha := `{"type":"assistant","uuid":"u1","sessionId":"` + s.ID + `","timestamp":"2026-11-28T12:00:00.000Z","cwd":"/p","isSidechain":false,` +
		`"message":{"model":"claude-sonnet-5-5","usage":{"input_tokens":1000,"output_tokens":500,"cache_read_input_tokens":10000,"cache_creation_input_tokens":2000,` +
		`"cache_creation":{"ephemeral_5m_input_tokens":2000,"ephemeral_1h_input_tokens":0}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(root, "p", s.ID+".jsonl"), []byte(linha), 0o644); err != nil {
		t.Fatal(err)
	}
	prices, err := cost.DefaultPrices()
	if err != nil {
		t.Fatal(err)
	}
	col := &cost.Collector{Store: cus.cs, Prices: prices, ClaudeRoots: []string{root}}
	ch, cancel := mgr.Events()
	defer cancel()

	cus.Passada(ctx, col, mgr)
	cus.Passada(ctx, col, mgr) // repetir a passada não soma de novo

	got, _ := mgr.Get(ctx, s.ID)
	if got.CostUSD != 0.013 || got.ContextTokens != 13000 {
		t.Fatalf("sessão: cost=%v contexto=%v, quer 0,013 e 13000", got.CostUSD, got.ContextTokens)
	}
	select {
	case e := <-ch:
		if e.Type != api.EventCostUpdated {
			t.Errorf("evento %q, quer cost.updated", e.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("cost.updated não publicado")
	}

	h := server.New(mgr, server.Options{Token: "tok", MountExtra: cus.Mount}).Handler()
	do := func(path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("/v1/cost/sessions/"+s.ID, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("rota de custo sem token: %d, quer 401", w.Code)
	}
	if w := do("/v1/cost/summary", "errado"); w.Code != http.StatusUnauthorized {
		t.Errorf("rota de custo com token errado: %d, quer 401", w.Code)
	}
	w := do("/v1/cost/sessions/"+s.ID, "tok")
	if w.Code != 200 {
		t.Fatalf("custo da sessão: %d %s", w.Code, w.Body)
	}
	var sc api.SessionCost
	if err := json.Unmarshal(w.Body.Bytes(), &sc); err != nil || sc.TotalUSD != 0.013 {
		t.Errorf("total_usd = %v (err %v), quer 0,013: %s", sc.TotalUSD, err, w.Body)
	}
	if w := do("/v1/cost/sessions/nao-existe", "tok"); w.Code != 404 {
		t.Errorf("sessão desconhecida: %d, quer 404", w.Code)
	}
	if w := do("/v1/cost/summary?days=0", "tok"); w.Code != 400 {
		t.Errorf("days=0: %d, quer 400", w.Code)
	}
	// rotas de outros planos continuam 501
	if w := do("/v1/queue", "tok"); w.Code != http.StatusNotImplemented {
		t.Errorf("fila: %d, quer 501", w.Code)
	}
}

func TestIntervaloCusto(t *testing.T) {
	for _, c := range []struct {
		vivas int
		want  time.Duration
	}{{0, 5 * time.Minute}, {1, time.Minute}, {7, time.Minute}} {
		if got := intervaloCusto(c.vivas); got != c.want {
			t.Errorf("vivas=%d: %v, quero %v", c.vivas, got, c.want)
		}
	}
}
