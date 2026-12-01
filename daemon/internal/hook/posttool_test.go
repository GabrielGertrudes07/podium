package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

func sockCurto(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "pdh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "h.sock")
}

func TestPostToolUseDevolveAdditionalContextSoQuandoHaAviso(t *testing.T) {
	sock := sockCurto(t)
	srv, err := Listen(sock, func(string, status.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	aviso := "grave o estado e PARE"
	srv.SetPosTool(func(id string) string {
		if id == "s1" {
			return aviso
		}
		return ""
	})
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	var out bytes.Buffer
	if err := SendWait(ctx, sock, "s1", "PostToolUse", strings.NewReader(`{"tool_name":"Bash"}`), &out); err != nil {
		t.Fatal(err)
	}
	var r struct {
		H struct {
			Evento string `json:"hookEventName"`
			Ctx    string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || r.H.Evento != "PostToolUse" || r.H.Ctx != aviso {
		t.Fatalf("saída = %q (%v)", out.String(), err)
	}

	// sem aviso: stdout vazio
	out.Reset()
	_ = SendWait(ctx, sock, "s2", "PostToolUse", strings.NewReader(`{}`), &out)
	if out.Len() != 0 {
		t.Fatalf("sem aviso imprimiu %q", out.String())
	}
	// outro evento nunca imprime, mesmo com aviso
	out.Reset()
	_ = SendWait(ctx, sock, "s1", "PreToolUse", strings.NewReader(`{}`), &out)
	if out.Len() != 0 {
		t.Fatalf("PreToolUse imprimiu %q", out.String())
	}
}

// Regressão: o PermissionRequest continua devolvendo a decisão do gate.
func TestPermissionRequestContinuaIgual(t *testing.T) {
	sock := sockCurto(t)
	srv, err := ListenGate(sock, func(string, status.Event) {}, gateFixo{`{"decisao":"x"}`})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	srv.SetPosTool(func(string) string { return "nao deve aparecer" })
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := SendWait(ctx, sock, "s1", "PermissionRequest", strings.NewReader(`{}`), &out); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != `{"decisao":"x"}` {
		t.Fatalf("saída = %q", out.String())
	}
}

type gateFixo struct{ linha string }

func (g gateFixo) Permission(context.Context, string, json.RawMessage) string { return g.linha }
func (g gateFixo) Observed(string, string)                                    {}

// Daemon que aceita e nunca responde: o hook sai dentro do prazo, sem imprimir nada.
func TestPostToolUseSemRespostaSaiVazio(t *testing.T) {
	sock := sockCurto(t)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close() // segura sem responder
		}
	}()
	var out bytes.Buffer
	ini := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_ = SendWait(ctx, sock, "s1", "PostToolUse", strings.NewReader(`{}`), &out)
	if out.Len() != 0 || time.Since(ini) > 4500*time.Millisecond {
		t.Fatalf("saída %q em %v", out.String(), time.Since(ini))
	}
}

// Achado média 2 do PR 195: PostToolUse de subagente (agent_id) não recebe nem consome o aviso.
func TestPostToolUseDeSubagenteNaoRecebeNemConsomeOAviso(t *testing.T) {
	sock := sockCurto(t)
	srv, err := Listen(sock, func(string, status.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	chamou := false
	srv.SetPosTool(func(string) string { chamou = true; return "aviso" })
	confirmou := 0
	srv.SetPosToolConfirma(func(string) { confirmou++ })
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var out bytes.Buffer
	if err := SendWait(ctx, sock, "s1", "PostToolUse", strings.NewReader(`{"tool_name":"Bash","agent_id":"a1"}`), &out); err != nil {
		t.Fatal(err)
	}
	if chamou || out.Len() != 0 {
		t.Fatalf("subagente: chamou=%v saída=%q", chamou, out.String())
	}
	// a sessão principal (sem agent_id) recebe e a entrega é confirmada
	if err := SendWait(ctx, sock, "s1", "PostToolUse", strings.NewReader(`{"tool_name":"Bash"}`), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "aviso") || confirmou != 1 {
		t.Fatalf("principal: saída=%q confirmou=%d", out.String(), confirmou)
	}
}
