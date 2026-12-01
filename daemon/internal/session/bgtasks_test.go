package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Trechos no formato real do jsonl do Claude Code 2.1.332 (planos 57 e 61, 29/11): o tool_use do Bash em
// segundo plano, o tool_result com backgroundTaskId, e a <task-notification> que entra como queue-operation.
const (
	jUseBash = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_A","name":"Bash","input":{"command":"cd /x/daemon; (gofmt -l . ; go vet ./...) > /tmp/pf.log 2>&1","description":"preflight completo","run_in_background":true}}]}}`
	jResBash = `{"type":"user","message":{"role":"user","content":[{"tool_use_id":"toolu_A","type":"tool_result","content":"Command running in background with ID: bp7rof816. Output is being written to: /tmp/x.output"}]},"toolUseResult":{"stdout":"","stderr":"","interrupted":false,"backgroundTaskId":"bp7rof816"}}`
	jNotBash = `{"type":"queue-operation","operation":"enqueue","timestamp":"2026-11-29T22:22:39.356Z","sessionId":"s","content":"<task-notification>\n<task-id>bp7rof816</task-id>\n<tool-use-id>toolu_A</tool-use-id>\n<output-file>/tmp/x.output</output-file>\n<status>completed</status>\n<summary>Background command \"preflight\" completed (exit code 0)</summary>\n</task-notification>"}`
	jUseMon  = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_M","name":"Monitor","input":{"command":"until grep -q ^fim /tmp/r.log; do sleep 5; done","description":"fim da rodada K5-K8","timeout_ms":900000,"persistent":false}}]}}`
	jResMon  = `{"type":"user","message":{"role":"user","content":[{"tool_use_id":"toolu_M","type":"tool_result","content":"Monitor started (task b4yvtv3gp, expires in 15m)."}]},"toolUseResult":{"taskId":"b4yvtv3gp","timeoutMs":900000,"persistent":false}}`
	jEvMon   = `{"type":"queue-operation","operation":"enqueue","content":"<task-notification>\n<task-id>b4yvtv3gp</task-id>\n<tool-use-id>toolu_M</tool-use-id>\n<status>completed</status>\n<summary>Monitor event: \"fim da rodada K5-K8\"</summary>\n<event>K5 ok</event>\n</task-notification>"}`
	jFimMon  = `{"type":"queue-operation","operation":"enqueue","content":"<task-notification>\n<task-id>b4yvtv3gp</task-id>\n<tool-use-id>toolu_M</tool-use-id>\n<status>completed</status>\n<summary>Monitor \"fim da rodada K5-K8\" stream ended</summary>\n</task-notification>"}`
	jStop    = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_S","name":"TaskStop","input":{"task_id":"bp7rof816"}}]}}`
	jFalha   = `{"type":"user","message":{"role":"user","content":[{"tool_use_id":"toolu_A","type":"tool_result","is_error":true,"content":"erro ao iniciar"}]},"toolUseResult":"Error: erro ao iniciar"}`
	jSemBg   = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_Z","name":"Bash","input":{"command":"ls","description":"lista"}}]}}`
	jTexto   = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"ok"}]}}`
)

// Aviso de expiração do Monitor no formato real (jsonl de 30/11): chega SEM <tool-use-id>, só com o task-id, e
// com o summary "Monitor event:" (o mesmo prefixo dos eventos comuns do Monitor, que seguem vivo).
const (
	jExpMon  = `{"type":"queue-operation","operation":"enqueue","content":"<task-notification>\n<task-id>b4yvtv3gp</task-id>\n<summary>Monitor event: \"fim da rodada K5-K8\"</summary>\n<event>[Monitor expired after 16m 40s with no events delivered. Re-arm it if you still need the watch — and widen the filter if silence was unexpected.]</event>\n</task-notification>"}`
	jExpMonU = `{"type":"user","message":{"role":"user","content":"<task-notification>\n<task-id>b4yvtv3gp</task-id>\n<summary>Monitor event: \"fim da rodada K5-K8\"</summary>\n<event>[Monitor expired after 16m 40s with no events delivered. Re-arm it if you still need the watch.]</event>\n</task-notification>"}}`
	// evento comum do Monitor identificado só pelo task-id (sem tool-use-id): o Monitor continua vivo
	jEvMonSemID = `{"type":"queue-operation","operation":"enqueue","content":"<task-notification>\n<task-id>b4yvtv3gp</task-id>\n<summary>Monitor event: \"fim da rodada K5-K8\"</summary>\n<event>K5 ok</event>\n</task-notification>"}`
	// fim do Monitor identificado só pelo task-id
	jFimMonSemID = `{"type":"queue-operation","operation":"enqueue","content":"<task-notification>\n<task-id>b4yvtv3gp</task-id>\n<status>completed</status>\n<summary>Monitor \"fim da rodada K5-K8\" stream ended</summary>\n</task-notification>"}`
)

func pendentesDe(t *testing.T, linhas ...string) []bgTask {
	t.Helper()
	s := newBgState()
	for _, l := range linhas {
		s.feed([]byte(l))
	}
	return s.pendentes()
}

// Defeito nomeado: a executora roda o preflight em segundo plano e encerra o turno; sem a notificação de fim, a
// sessão está esperando segundo plano (não "parada"); com a notificação, terminou de verdade.
func TestBgTasksTabela(t *testing.T) {
	t.Parallel()
	casos := []struct {
		nome   string
		linhas []string
		quer   int
		rotulo string
	}{
		{"Bash bg sem notificação espera", []string{jUseBash, jResBash, jTexto}, 1, "preflight completo"},
		{"Bash bg com notificação terminou", []string{jUseBash, jResBash, jNotBash}, 0, ""},
		{"a notificação chega ANTES do tool_result (corrida real)", []string{jUseBash, jNotBash, jResBash}, 0, ""},
		{"TaskStop descarta", []string{jUseBash, jResBash, jStop}, 0, ""},
		{"Bash comum (sem run_in_background) não conta", []string{jSemBg}, 0, ""},
		{"Bash bg que falhou ao iniciar não conta", []string{jUseBash, jFalha}, 0, ""},
		{"Monitor armado espera", []string{jUseMon, jResMon}, 1, "fim da rodada K5-K8"},
		{"evento do Monitor não encerra a espera", []string{jUseMon, jResMon, jEvMon}, 1, "fim da rodada K5-K8"},
		{"fim do Monitor encerra", []string{jUseMon, jResMon, jEvMon, jFimMon}, 0, ""},
		{"duas tarefas, uma termina", []string{jUseBash, jResBash, jUseMon, jResMon, jNotBash}, 1, "fim da rodada K5-K8"},
		{"Monitor expirado (aviso só com task-id) encerra", []string{jUseMon, jResMon, jExpMon}, 0, ""},
		{"Monitor expirado entregue como mensagem do usuário encerra", []string{jUseMon, jResMon, jExpMonU}, 0, ""},
		{"expiração chega ANTES do tool_result (corrida)", []string{jUseMon, jExpMon, jResMon}, 0, ""},
		{"evento comum do Monitor só com task-id não encerra", []string{jUseMon, jResMon, jEvMonSemID}, 1, "fim da rodada K5-K8"},
		{"fim do Monitor só com task-id encerra", []string{jUseMon, jResMon, jFimMonSemID}, 0, ""},
		{"aviso de tarefa desconhecida (de antes do resume) não cria pendente", []string{jNotBash, jExpMon}, 0, ""},
		{"expiração de um Monitor não derruba o outro", []string{jUseBash, jResBash, jUseMon, jResMon, jExpMon}, 1, "preflight completo"},
		{"lixo e linha cortada não derrubam", []string{"", "não é json", `{"type":"assistant","message":`, jUseBash, jResBash}, 1, "preflight completo"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := pendentesDe(t, c.linhas...)
			if len(got) != c.quer {
				t.Fatalf("pendentes = %+v, quer %d", got, c.quer)
			}
			if c.quer == 1 && got[0].Label != c.rotulo {
				t.Errorf("rótulo = %q, quer %q", got[0].Label, c.rotulo)
			}
		})
	}
}

// O rótulo nunca vaza segredo e nunca passa do limite; sem descrição, vale o começo do comando.
func TestRotuloBgMascaraSegredoELimita(t *testing.T) {
	t.Parallel()
	if r := rotuloBg("", "curl -H 'Authorization: Bearer abcdefghijklmnopqrstuvwxyz0123456789' https://x"); strings.Contains(r, "abcdefghijkl") {
		t.Errorf("vazou segredo: %q", r)
	}
	if r := rotuloBg("", strings.Repeat("a", 500)); len([]rune(r)) > maxBgLabel {
		t.Errorf("rótulo com %d runas, teto %d", len([]rune(r)), maxBgLabel)
	}
	if r := rotuloBg("  preflight  ", "x"); r != "preflight" {
		t.Errorf("rótulo = %q", r)
	}
	if got := rotuloEspera([]bgTask{{Label: "preflight"}, {Label: "b"}, {Label: "c"}}); got != "preflight +2" {
		t.Errorf("rotuloEspera = %q", got)
	}
}

// A leitura é incremental: só o que foi anexado depois do processo subir; linha sem \n espera o resto; tarefa
// de um processo anterior (já no arquivo no começo) não conta, porque morreu com ele.
func TestBgTrackerIncrementalEIgnoraHistoricoAnterior(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "c.jsonl")
	if err := os.WriteFile(p, []byte(jUseBash+"\n"+jResBash+"\n"), 0o600); err != nil { // processo anterior
		t.Fatal(err)
	}
	tr := newBgTracker(func() string { return p })
	if n := len(tr.Refresh()); n != 0 {
		t.Fatalf("tarefa do processo anterior contou: %d", n)
	}
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	defer f.Close()
	meio := jUseMon[:40]
	f.WriteString(meio) // linha incompleta
	if n := len(tr.Refresh()); n != 0 {
		t.Fatalf("linha incompleta contou: %d", n)
	}
	f.WriteString(jUseMon[40:] + "\n" + jResMon + "\n")
	if got := tr.Refresh(); len(got) != 1 || got[0].Kind != "Monitor" {
		t.Fatalf("após completar a linha: %+v", got)
	}
	f.WriteString(jFimMon + "\n")
	if n := len(tr.Refresh()); n != 0 {
		t.Fatalf("depois do fim: %d", n)
	}
}

// Arquivo que ainda não existe quando o processo sobe (conversa nova) começa do zero.
func TestBgTrackerArquivoNovoComecaDoZero(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "novo.jsonl")
	tr := newBgTracker(func() string { return p })
	if n := len(tr.Refresh()); n != 0 {
		t.Fatalf("sem arquivo: %d", n)
	}
	os.WriteFile(p, []byte(jUseBash+"\n"+jResBash+"\n"), 0o600)
	if n := len(tr.Refresh()); n != 1 {
		t.Fatalf("conversa nova com tarefa: %d", n)
	}
}

// Defeito nomeado (plano 98): o Monitor expirou sem eventos e o aviso veio sem tool-use-id; a sessão ficou
// "esperando segundo plano" para sempre. Fixtures reduzidas e anonimizadas dos jsonl reais de 30/11: a sessão
// "Extrato Banco" (Monitor de 16m40s) e a "Revisão Loja MCP" (orquestradora; Monitor "placeholder" de 1s).
func TestBgMonitorExpiradoDoJsonlReal(t *testing.T) {
	t.Parallel()
	for _, nome := range []string{"monitor-expirado.jsonl", "monitor-expirado-orquestradora.jsonl"} {
		t.Run(nome, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("testdata", "bgtasks", nome))
			if err != nil {
				t.Fatal(err)
			}
			linhas := strings.Split(strings.TrimSpace(string(b)), "\n")
			s := newBgState()
			for _, l := range linhas[:2] { // armou o Monitor e recebeu o taskId
				s.feed([]byte(l))
			}
			if got := s.pendentes(); len(got) != 1 || got[0].Kind != "Monitor" {
				t.Fatalf("antes da expiração deveria haver 1 Monitor pendente: %+v", got)
			}
			for _, l := range linhas[2:] {
				s.feed([]byte(l))
			}
			if got := s.pendentes(); len(got) != 0 {
				t.Fatalf("Monitor expirado continua pendente: %+v", got)
			}
		})
	}
}

// O mesmo fluxo pelo tracker incremental (o caminho de produção, no modo chat também).
func TestBgTrackerMonitorExpira(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "c.jsonl")
	tr := newBgTracker(func() string { return p })
	f, _ := os.Create(p)
	defer f.Close()
	f.WriteString(jUseMon + "\n" + jResMon + "\n")
	if n := len(tr.Refresh()); n != 1 {
		t.Fatalf("Monitor armado: %d", n)
	}
	f.WriteString(jExpMon + "\n")
	if n := len(tr.Refresh()); n != 0 {
		t.Fatalf("depois da expiração: %d", n)
	}
}
