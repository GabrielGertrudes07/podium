package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/hook"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// hookFalso roda o mesmo caminho do `podiumd hook PermissionRequest`: JSON no stdin, decisão no stdout.
func hookFalso(t *testing.T, sock, sid string, in json.RawMessage) (stdout string, err error) {
	t.Helper()
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = hook.SendWait(ctx, sock, sid, "PermissionRequest", bytes.NewReader(in), &out)
	return out.String(), err
}

func sobeSocket(t *testing.T, e *env) (string, *[]status.Event, *sync.Mutex) {
	t.Helper()
	dir, err := os.MkdirTemp("", "pq")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	var mu sync.Mutex
	var seen []status.Event
	hs, err := hook.ListenGate(hook.SocketPath(dir), func(id string, ev status.Event) {
		mu.Lock()
		seen = append(seen, ev)
		mu.Unlock()
	}, e.svc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hs.Close() })
	return hook.SocketPath(dir), &seen, &mu
}

// Com Claude falso: o hook espera, o dono aprova pela fila e o stdout do hook traz a decisão "allow".
func TestHookPermissionRequestAteADecisao(t *testing.T) {
	e := newEnv(t, time.Minute)
	sock, seen, mu := sobeSocket(t, e)
	type res struct {
		out string
		err error
	}
	got := make(chan res, 1)
	go func() {
		o, err := hookFalso(t, sock, e.sid, payload("Bash", map[string]any{"command": "touch prova.txt"}))
		got <- res{o, err}
	}()
	it := esperaPendentes(t, e, 1)[0]
	if it.Command != "touch prova.txt" {
		t.Errorf("comando = %q", it.Command)
	}
	select {
	case r := <-got:
		t.Fatalf("o hook voltou antes da decisão: %+v", r)
	case <-time.After(150 * time.Millisecond): // o hook segue esperando
	}
	if _, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar); err != nil {
		t.Fatal(err)
	}
	r := <-got
	if r.err != nil || strings.TrimSpace(r.out) != `{"hookSpecificOutput":{"decision":{"behavior":"allow"},"hookEventName":"PermissionRequest"}}` {
		t.Fatalf("stdout do hook = %q err=%v", r.out, r.err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*seen) != 1 || (*seen)[0].Kind != status.Permission {
		t.Errorf("a máquina de estados deve ver o Permission: %+v", *seen)
	}
}

// O dono responde no terminal: o Claude mata o hook (a conexão cai). A fila não aprova nem nega sozinha;
// o item fecha quando o hook seguinte (PostToolUse) chega, e decidir pelo Podium nesse meio-tempo é conflito.
func TestHookMortoPeloTerminalFechaComoTerminal(t *testing.T) {
	e := newEnv(t, time.Minute)
	sock, _, _ := sobeSocket(t, e)
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"session_id": e.sid, "event": "PermissionRequest",
		"payload": payload("Bash", map[string]any{"command": "touch t.txt"})})
	if _, err := c.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
	it := esperaPendentes(t, e, 1)[0]
	c.Close() // o Claude matou o hook
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e.svc.mu.Lock()
		n := len(e.svc.waiters[it.ID])
		e.svc.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := e.svc.Decide(context.Background(), it.ID, api.DecisaoAprovar); !errors.Is(err, ErrHookGone) {
		t.Fatalf("sem hook, decidir deve ser conflito: %v", err)
	}
	if err := hook.Send(context.Background(), sock, e.sid, "PostToolUse", bytes.NewReader(payload("Bash", map[string]any{"command": "touch t.txt"}))); err != nil {
		t.Fatal(err)
	}
	got, _ := e.svc.Get(context.Background(), it.ID)
	if got.Status != api.QueueAprovado || got.Reason != MotivoTerminal {
		t.Errorf("item = %+v", got)
	}
}

// Daemon fora do ar: o hook não trava o agente (erro rápido, stdout vazio => o terminal pergunta).
func TestHookSemDaemonNaoImprimeDecisao(t *testing.T) {
	out, err := hookFalso(t, "/tmp/podium-socket-que-nao-existe.sock", "s1", json.RawMessage(`{"tool_name":"Bash"}`))
	if err == nil || out != "" {
		t.Errorf("out=%q err=%v", out, err)
	}
}
