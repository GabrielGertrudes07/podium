package codex

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Linhas no formato real do Codex 0.171.0 (campos extras cortados).
const (
	meta     = `{"timestamp":"2026-11-28T16:34:23.222Z","type":"session_meta","payload":{"id":"%s","cwd":"%s","originator":"codex-tui"}}` + "\n"
	started  = `{"type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}` + "\n"
	complete = `{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"ok"}}` + "\n"
	aborted  = `{"type":"event_msg","payload":{"type":"turn_aborted"}}` + "\n"
	call     = `{"type":"response_item","payload":{"type":"function_call","name":"shell"}}` + "\n"
	callOut  = `{"type":"response_item","payload":{"type":"function_call_output"}}` + "\n"
	ask      = `{"type":"response_item","payload":{"type":"function_call","name":"request_user_input"}}` + "\n"
)

func TestTranslate(t *testing.T) {
	cases := []struct {
		name, in string
		want     status.Event
		ok       bool
	}{
		{"turno começou", started, status.Event{Kind: status.UserPrompt}, true},
		{"turno acabou", complete, status.Event{Kind: status.Stop}, true},
		{"turno abortado", aborted, status.Event{Kind: status.Stop}, true},
		{"ferramenta", call, status.Event{Kind: status.PreTool, Tool: "shell"}, true},
		{"pergunta ao dono", ask, status.Event{Kind: status.PreTool, Tool: "request_user_input"}, true},
		{"saída de ferramenta", callOut, status.Event{Kind: status.PostTool}, true},
		{"custom tool", `{"type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch"}}`, status.Event{Kind: status.PreTool, Tool: "apply_patch"}, true},
		{"contagem de tokens não muda status", `{"type":"event_msg","payload":{"type":"token_count"}}`, status.Event{}, false},
		{"mensagem não muda status", `{"type":"response_item","payload":{"type":"message"}}`, status.Event{}, false},
		{"lixo", `não é json`, status.Event{}, false},
	}
	for _, c := range cases {
		got, ok := Translate([]byte(c.in))
		if ok != c.ok || got != c.want {
			t.Errorf("%s: %+v,%v; esperado %+v,%v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func write(t *testing.T, path, s string, appendMode bool) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	flag := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if !appendMode {
		flag = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flag, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.WriteString(s)
}

type rec struct {
	mu  sync.Mutex
	ev  []status.Kind
	ids []string
}

func (r *rec) sink(e status.Event) { r.mu.Lock(); r.ev = append(r.ev, e.Kind); r.mu.Unlock() }
func (r *rec) onID(id string)      { r.mu.Lock(); r.ids = append(r.ids, id); r.mu.Unlock() }
func (r *rec) events() []status.Kind {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]status.Kind(nil), r.ev...)
}
func (r *rec) waitEvents(t *testing.T, n int) []status.Kind {
	t.Helper()
	for i := 0; i < 300; i++ {
		if e := r.events(); len(e) >= n {
			return e
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("esperava %d eventos, vieram %v", n, r.events())
	return nil
}

func rollout(home, id string) string {
	return filepath.Join(home, "sessions", "2026", "11", "28", "rollout-2026-11-28T13-34-08-"+id+".jsonl")
}

func start(ctx context.Context, o Options) *rec {
	r := &rec{}
	o.Poll = 10 * time.Millisecond
	go Follow(ctx, o, r.sink, r.onID)
	return r
}

func TestFollowSessaoNovaAchaOArquivoPelaPastaELeDoComeco(t *testing.T) {
	home, folder := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := start(ctx, Options{Home: home, Folder: folder, Since: time.Now().Add(-time.Second)})
	time.Sleep(50 * time.Millisecond)
	// arquivo de OUTRA pasta não pode ser pego
	write(t, rollout(home, "outra"), fmt.Sprintf(meta, "outra", "/nao/e/esta")+started, false)
	// o da pasta certa nasce depois, com o primeiro turno já dentro
	write(t, rollout(home, "conv-1"), fmt.Sprintf(meta, "conv-1", folder)+started, false)
	got := r.waitEvents(t, 1)
	if got[0] != status.UserPrompt {
		t.Fatalf("eventos %v", got)
	}
	write(t, rollout(home, "conv-1"), call+callOut+complete, true)
	got = r.waitEvents(t, 4)
	want := []status.Kind{status.UserPrompt, status.PreTool, status.PostTool, status.Stop}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("eventos %v, esperado %v", got, want)
		}
	}
	if len(r.ids) != 1 || r.ids[0] != "conv-1" {
		t.Fatalf("ids %v", r.ids)
	}
}

func TestFollowResumeComecaNoFimDoArquivo(t *testing.T) {
	home, folder := t.TempDir(), t.TempDir()
	write(t, rollout(home, "conv-2"), fmt.Sprintf(meta, "conv-2", folder)+started+complete, false) // histórico
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := start(ctx, Options{Home: home, Folder: folder, KnownID: "conv-2"})
	time.Sleep(100 * time.Millisecond)
	if e := r.events(); len(e) != 0 {
		t.Fatalf("histórico não pode virar evento: %v", e)
	}
	write(t, rollout(home, "conv-2"), started, true)
	if got := r.waitEvents(t, 1); got[0] != status.UserPrompt {
		t.Fatalf("eventos %v", got)
	}
}

func TestFollowLinhaParcialEsperaAQuebraDeLinha(t *testing.T) {
	home, folder := t.TempDir(), t.TempDir()
	write(t, rollout(home, "conv-3"), fmt.Sprintf(meta, "conv-3", folder), false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := start(ctx, Options{Home: home, Folder: folder, Since: time.Now().Add(-time.Second)})
	write(t, rollout(home, "conv-3"), `{"type":"event_msg","payload":{"type":"task_sta`, true)
	time.Sleep(100 * time.Millisecond)
	if e := r.events(); len(e) != 0 {
		t.Fatalf("linha parcial virou evento: %v", e)
	}
	write(t, rollout(home, "conv-3"), `rted"}}`+"\n", true)
	if got := r.waitEvents(t, 1); got[0] != status.UserPrompt {
		t.Fatalf("eventos %v", got)
	}
}

// Duas sessões Codex na mesma pasta: cada uma segue um arquivo, sem trocar nem repetir.
func TestFollowDuasSessoesNaMesmaPastaNaoSeConfundem(t *testing.T) {
	home, folder := t.TempDir(), t.TempDir()
	write(t, rollout(home, "a"), fmt.Sprintf(meta, "a", folder)+started, false)
	ra := start(context.Background(), Options{Home: home, Folder: folder, Since: time.Now().Add(-time.Minute)})
	ra.waitEvents(t, 1)
	time.Sleep(30 * time.Millisecond)
	write(t, rollout(home, "b"), fmt.Sprintf(meta, "b", folder)+started+complete, false)
	rb := start(context.Background(), Options{Home: home, Folder: folder, Since: time.Now().Add(-time.Minute)})
	if got := rb.waitEvents(t, 2); got[1] != status.Stop {
		t.Fatalf("b: %v", got)
	}
	time.Sleep(50 * time.Millisecond)
	if e := ra.events(); len(e) != 1 {
		t.Fatalf("a recebeu eventos de b: %v", e)
	}
	ra.mu.Lock()
	rb.mu.Lock()
	defer ra.mu.Unlock()
	defer rb.mu.Unlock()
	if ra.ids[0] != "a" || rb.ids[0] != "b" {
		t.Fatalf("ids %v %v", ra.ids, rb.ids)
	}
}

func TestFollowParaQuandoOContextoAcaba(t *testing.T) {
	home, folder := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Follow(ctx, Options{Home: home, Folder: folder, Poll: 10 * time.Millisecond}, func(status.Event) {}, nil)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Follow não parou")
	}
}
