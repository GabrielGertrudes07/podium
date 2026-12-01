package hook

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func TestTranslate(t *testing.T) {
	cases := []struct {
		name, event, in string
		want            status.Event
		ok              bool
	}{
		{"prompt", "UserPromptSubmit", `{}`, status.Event{Kind: status.UserPrompt}, true},
		{"prompt com texto", "UserPromptSubmit", `{"prompt":"oi"}`, status.Event{Kind: status.UserPrompt, Prompt: "oi"}, true},
		{"ferramenta com nome", "PreToolUse", `{"tool_name":"Bash"}`, status.Event{Kind: status.PreTool, Tool: "Bash"}, true},
		{"pergunta aberta", "PreToolUse", `{"tool_name":"AskUserQuestion"}`, status.Event{Kind: status.PreTool, Tool: "AskUserQuestion"}, true},
		{"pos ferramenta", "PostToolUse", `{}`, status.Event{Kind: status.PostTool}, true},
		{"pos ferramenta falha", "PostToolUseFailure", `{}`, status.Event{Kind: status.PostTool}, true},
		{"permissão negada resolve", "PermissionDenied", `{}`, status.Event{Kind: status.PostTool}, true},
		{"pedido de permissão", "PermissionRequest", `{}`, status.Event{Kind: status.Permission}, true},
		{"notificação de permissão", "Notification", `{"notification_type":"permission_prompt"}`, status.Event{Kind: status.Permission}, true},
		{"notificação de elicitação", "Notification", `{"notification_type":"elicitation_dialog"}`, status.Event{Kind: status.Permission}, true},
		{"notificação ociosa", "Notification", `{"notification_type":"idle_prompt"}`, status.Event{Kind: status.IdlePrompt}, true},
		{"notificação de outro tipo é ignorada", "Notification", `{"notification_type":"auth_success"}`, status.Event{}, false},
		{"stop", "Stop", `{}`, status.Event{Kind: status.Stop}, true},
		{"stop com falha encerra o turno", "StopFailure", `{}`, status.Event{Kind: status.Stop}, true},
		{"stop com falha leva o erro de API (plano 42)", "StopFailure", `{"error":"server_error","error_details":"API Error: Connection lost mid-response.","last_assistant_message":"x"}`,
			status.Event{Kind: status.Stop, Err: "server_error", ErrDetail: "API Error: Connection lost mid-response."}, true},
		{"stop com falha de cota", "StopFailure", `{"error":"rate_limit"}`, status.Event{Kind: status.Stop, Err: "rate_limit"}, true},
		{"stop normal nunca leva erro", "Stop", `{"error":"server_error"}`, status.Event{Kind: status.Stop}, true},
		{"agente em segundo plano", "SubagentStart", `{"agent_id":"a1"}`, status.Event{Kind: status.SubagentStart, AgentID: "a1"}, true},
		{"fim do agente", "SubagentStop", `{"agent_id":"a1"}`, status.Event{Kind: status.SubagentStop, AgentID: "a1"}, true},
		{"session start", "SessionStart", `{}`, status.Event{Kind: status.SessionStart}, true},
		{"evento desconhecido", "Inexistente", `{}`, status.Event{}, false},
		{"session end não decide (o processo decide)", "SessionEnd", `{}`, status.Event{}, false},
		{"json quebrado vale só o nome", "Stop", `{nao é json`, status.Event{Kind: status.Stop}, true},
	}
	for _, c := range cases {
		got, ok := Translate(c.event, []byte(c.in))
		if ok != c.ok || got != c.want {
			t.Errorf("%s: Translate(%s) = %+v,%v; esperado %+v,%v", c.name, c.event, got, ok, c.want, c.ok)
		}
	}
}

func TestSettingsJSON(t *testing.T) {
	b, err := SettingsJSON("/opt/meu dir/podiumd")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Type, Command string
				Async         bool
				Timeout       int
			}
		}
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	for _, ev := range Events {
		m := s.Hooks[ev]
		if len(m) != 1 || len(m[0].Hooks) != 1 {
			t.Fatalf("%s: esperado 1 hook, veio %+v", ev, m)
		}
		h := m[0].Hooks[0]
		if want := `'/opt/meu dir/podiumd' hook ` + ev; h.Type != "command" || h.Command != want {
			t.Errorf("%s: comando %q, esperado %q", ev, h.Command, want)
		}
		if h.Async {
			t.Errorf("%s: hook assíncrono pode chegar fora de ordem", ev)
		}
	}
	if !strings.Contains(string(b), "SubagentStart") {
		t.Error("falta SubagentStart")
	}
}

// ---- ponta a ponta: socket → Manager (processo falso `cat` em PTY) ----

type catLauncher struct{}

func (catLauncher) Command(s session.Spec) (session.Command, error) {
	return session.Command{Path: "/bin/cat", Dir: s.Session.Folder}, nil
}

func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "pdh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func newEnv(t *testing.T) (*session.Manager, *Server, string, string) {
	t.Helper()
	dir := shortDir(t)
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	m := session.New(st, session.Options{Launcher: catLauncher{}, StopGrace: time.Second})
	t.Cleanup(m.Shutdown)
	srv, err := Listen(SocketPath(dir), func(id string, e status.Event) { m.Apply(context.Background(), id, e) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	s, _, err := m.Create(context.Background(), api.CreateSessionRequest{Title: "t", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: dir}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return m, srv, SocketPath(dir), s.ID
}

func send(t *testing.T, sock, id, ev, body string) {
	t.Helper()
	if err := Send(context.Background(), sock, id, ev, strings.NewReader(body)); err != nil {
		t.Fatalf("Send %s: %v", ev, err)
	}
}

func st(m *session.Manager, id string) string {
	s, _ := m.Get(context.Background(), id)
	return s.Status
}

func TestEndToEndStatusPorHook(t *testing.T) {
	m, _, sock, id := newEnv(t)
	steps := []struct{ ev, body, want string }{
		{"SessionStart", `{}`, api.StatusParada},
		{"UserPromptSubmit", `{}`, api.StatusAtiva},
		{"PermissionRequest", `{}`, api.StatusPrecisaVoce},
		{"PostToolUse", `{"tool_name":"Bash"}`, api.StatusAtiva},
		{"PreToolUse", `{"tool_name":"AskUserQuestion"}`, api.StatusPrecisaVoce},
		{"PostToolUse", `{}`, api.StatusAtiva},
		{"SubagentStart", `{"agent_id":"bg1"}`, api.StatusAtiva},
		{"Stop", `{}`, api.StatusAtiva}, // turno acabou, mas o agente em segundo plano segue vivo
		{"Stop", `{}`, api.StatusAtiva}, // repetição não muda
		{"SubagentStop", `{"agent_id":"bg1"}`, api.StatusParada},
		{"SubagentStop", `{"agent_id":"bg1"}`, api.StatusParada}, // fora de ordem/duplicado
		{"EventoInventado", `{}`, api.StatusParada},
		{"Notification", `{"notification_type":"idle_prompt"}`, api.StatusParada},
	}
	for i, s := range steps {
		send(t, sock, id, s.ev, s.body) // síncrono: a confirmação só vem depois de aplicar
		if got := st(m, id); got != s.want {
			t.Fatalf("passo %d (%s): status %q, esperado %q", i, s.ev, got, s.want)
		}
	}
}

func TestSessaoDesconhecidaELinhaRuimNaoDerrubam(t *testing.T) {
	m, _, sock, id := newEnv(t)
	send(t, sock, "nao-existe", "UserPromptSubmit", `{}`)
	send(t, sock, id, "Stop", `lixo`)
	if got := st(m, id); got != api.StatusParada {
		t.Fatalf("status %q, esperado parada", got)
	}
}

func TestHookDepoisDeEncerrarNaoRessuscita(t *testing.T) {
	m, _, sock, id := newEnv(t)
	if err := m.End(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	send(t, sock, id, "UserPromptSubmit", `{}`)
	if got := st(m, id); got != api.StatusEncerrada {
		t.Fatalf("status %q, esperado encerrada", got)
	}
}

func TestSocketSoDoDono(t *testing.T) {
	_, _, sock, _ := newEnv(t)
	fi, err := os.Stat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("permissão do socket %o, esperado 600", perm)
	}
}

func TestHooksConcorrentesDeSessoesDiferentes(t *testing.T) {
	m, _, sock, id := newEnv(t)
	other, _, err := m.Create(context.Background(), api.CreateSessionRequest{Title: "t2", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: shortDir(t)}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = Send(context.Background(), sock, id, "UserPromptSubmit", strings.NewReader(`{}`))
		}()
		go func() {
			defer wg.Done()
			_ = Send(context.Background(), sock, other.ID, "Stop", strings.NewReader(`{}`))
		}()
	}
	wg.Wait()
	if st(m, id) != api.StatusAtiva || st(m, other.ID) != api.StatusParada {
		t.Fatalf("estados %q / %q", st(m, id), st(m, other.ID))
	}
}

func TestSendSemDaemonDaErroSemTravar(t *testing.T) {
	start := time.Now()
	if err := Send(context.Background(), SocketPath(shortDir(t)), "x", "Stop", strings.NewReader(`{}`)); err == nil {
		t.Fatal("esperava erro sem daemon")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("demorou demais sem daemon")
	}
}

func TestSocketComCaminhoLongoFalhaComMensagemClara(t *testing.T) {
	longo := filepath.Join(t.TempDir(), strings.Repeat("a", 100), "hook.sock")
	_, err := Listen(longo, func(string, status.Event) {})
	if err == nil || !strings.Contains(err.Error(), "longo demais") || !strings.Contains(err.Error(), "PODIUM_DATA_DIR") {
		t.Fatalf("err = %v, quer mensagem clara sobre o limite do caminho", err)
	}
	if _, serr := os.Stat(filepath.Dir(longo)); serr == nil {
		t.Error("criou a pasta de um socket que não poderia abrir")
	}
	ok := strings.Repeat("b", MaxCaminhoSocket)
	if ValidaCaminhoDoSocket(ok) != nil || ValidaCaminhoDoSocket(ok+"b") == nil {
		t.Error("o limite deveria ser exatamente MaxCaminhoSocket bytes")
	}
}

// Plano 67a: no chat o pedido de permissão vem do can_use_tool; com o hook PermissionRequest também, apareceria duas vezes na fila.
func TestSettingsJSONChatNaoTemPermissionRequestMasTemOsDemais(t *testing.T) {
	var com, sem struct{ Hooks map[string]json.RawMessage }
	b, _ := SettingsJSON("/x/podiumd")
	if err := json.Unmarshal(b, &com); err != nil {
		t.Fatal(err)
	}
	b, err := SettingsJSONChat("/x/podiumd")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &sem); err != nil {
		t.Fatal(err)
	}
	if _, ok := com.Hooks["PermissionRequest"]; !ok {
		t.Fatal("o settings do terminal precisa do PermissionRequest")
	}
	if _, ok := sem.Hooks["PermissionRequest"]; ok {
		t.Error("o settings do chat não pode registrar PermissionRequest")
	}
	if len(sem.Hooks) != len(com.Hooks)-1 {
		t.Errorf("o do chat deve ter todos os hooks menos um: %d x %d", len(sem.Hooks), len(com.Hooks))
	}
	d := t.TempDir()
	p, err := WriteSettingsChat(d, "/x/podiumd")
	if err != nil || filepath.Base(p) != "claude-hooks-chat.json" {
		t.Fatalf("WriteSettingsChat: %q %v", p, err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("modo do arquivo = %v", fi.Mode().Perm())
	}
}
