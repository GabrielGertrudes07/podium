package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/server"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 29, ponta a ponta com o servidor HTTP real (rotas + Guard + token de escopo) e processos de verdade
// (cat no PTY): a filha reporta concluida pela rota → o daemon a encerra e acorda a mãe com uma linha no prompt
// → a mãe, "sem MCP", lê os avisos pelo comando `podiumd filhas --config <arquivo>` do próprio aviso.
func TestPlano29FilhaConcluidaFechaEMaeAcordadaPontaAPonta(t *testing.T) {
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
	scopes := orchestrator.NewScopes(0)
	inj := &orchestrator.Injector{Dir: dir, Exe: "podiumd", Scopes: scopes}
	if err := inj.CleanDir(); err != nil {
		t.Fatal(err)
	}
	mgr := session.New(st, session.Options{Launcher: shLauncher{}, StopGrace: time.Second,
		ConcluirGrace: 150 * time.Millisecond, PushDebounce: 100 * time.Millisecond, PushHint: inj.FilhasHint})
	defer mgr.Shutdown()
	const master = "mestre-de-teste"
	srv := httptest.NewServer(server.New(mgr, server.Options{Token: master,
		Auth: func(next http.Handler) http.Handler { return orchestrator.Guard(master, scopes, mgr, next) }}).Handler())
	defer srv.Close()
	inj.APIURL = srv.URL

	work := t.TempDir()
	rq := api.CreateSessionRequest{Title: "PLANO 99 - mãe", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: work, Orchestrator: true}
	mae, _, err := mgr.Create(ctx, rq, "", "")
	if err != nil {
		t.Fatal(err)
	}
	rq.Orchestrator, rq.Title, rq.ParentID = false, "PLANO 99 - filha", &mae.ID
	filha, _, err := mgr.Create(ctx, rq, "", "")
	if err != nil {
		t.Fatal(err)
	}
	// o que o Injector.Prepare faz ao lançar: token de escopo + arquivo de config (aqui sem o MCP real)
	tokMae, tokFilha := scopes.Issue(mae.ID), scopes.IssueFilha(filha.ID)
	cfg, _ := json.Marshal(orchestrator.Config{API: srv.URL, Token: tokMae, Parent: mae.ID})
	if err := os.WriteFile(inj.ConfigPath(mae.ID), cfg, 0o600); err != nil {
		t.Fatal(err)
	}

	mgr.Apply(ctx, filha.ID, status.Event{Kind: status.UserPrompt}) // a filha trabalha
	body, _ := json.Marshal(api.ReportRequest{Etapa: "tudo pronto", PR: "7", Testes: "SEGREDO-NO-RELATORIO", Concluida: true})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions/"+filha.ID+"/report", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tokFilha)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode >= 300 {
		t.Fatalf("POST report: %v %v", err, resp)
	}
	resp.Body.Close()
	mgr.Apply(ctx, filha.ID, status.Event{Kind: status.Stop}) // termina o turno

	// 1) a filha se encerra sozinha, com o motivo
	deadline := time.Now().Add(5 * time.Second)
	var fin api.Session
	for time.Now().Before(deadline) {
		fin, _ = mgr.Get(ctx, filha.ID)
		if fin.Status == "encerrada" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if fin.Status != "encerrada" || fin.StoppedReason != "concluido" || fin.EndedAt == nil {
		t.Fatalf("filha = %s / %q; quer encerrada / concluido", fin.Status, fin.StoppedReason)
	}

	// 2) a mãe recebe UMA linha [Podium] no prompt, com o comando exato e sem o relato da filha
	p, err := mgr.Attach(ctx, mae.ID)
	if err != nil {
		t.Fatal(err)
	}
	var out string
	for time.Now().Before(deadline) {
		snap, sub := p.Subscribe()
		sub.Close()
		out = string(snap)
		if strings.Contains(out, "filhas --config") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(out, "[Podium]") || !strings.Contains(out, "PLANO 99 - filha") || !strings.Contains(out, "concluída") {
		t.Fatalf("a mãe não foi acordada como esperado: %q", out)
	}
	if strings.Contains(out, "SEGREDO") {
		t.Fatalf("o aviso vazou o relato da filha: %q", out)
	}

	// 3) "sem MCP": o comando do aviso lê os mesmos eventos
	m := regexp.MustCompile(`filhas --config (\S+\.json)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("o aviso não traz o comando exato: %q", out)
	}
	var so, se bytes.Buffer
	if code := runFilhas([]string{"--config", m[1]}, &so, &se); code != 0 {
		t.Fatalf("podiumd filhas saiu %d: %s", code, se.String())
	}
	got := so.String()
	if !strings.Contains(got, "PLANO 99 - filha") || !strings.Contains(got, "concluido") || !strings.Contains(got, "AVISOS_DAS_EXECUTORAS") {
		t.Fatalf("podiumd filhas não mostrou o encerramento por conclusão: %s", got)
	}
	if strings.Contains(got, tokMae) || strings.Contains(out, tokMae) {
		t.Fatal("o token vazou")
	}
	// ler de novo sem --desde: o cursor avançou, não há nada novo
	so.Reset()
	if code := runFilhas([]string{"--config", m[1]}, &so, &se); code != 0 || !strings.Contains(so.String(), "nenhum evento novo") {
		t.Fatalf("segunda leitura: %d %q", code, so.String())
	}
}
