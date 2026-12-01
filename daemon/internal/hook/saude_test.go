package hook

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 28: o prazo de detecção do socket morto vale o que o plano promete (≤ 30 s), no padrão de produção.
func TestReparoIntervaloPadraoDetectaEm30s(t *testing.T) {
	if ReparoIntervalo > 30*time.Second {
		t.Fatalf("ReparoIntervalo = %s: socket morto seria detectado depois de 30 s", ReparoIntervalo)
	}
}

func matarSocket(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	intruso, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	intruso.SetUnlinkOnClose(false)
	intruso.Close()
}

// hooks_ok e ultimo_hook_em: hook recebido aparece; socket morto e recriado conta um reparo e continua ok.
func TestSaudeDoCanalDeHooks(t *testing.T) {
	old := ReparoIntervalo
	ReparoIntervalo = 40 * time.Millisecond
	defer func() { ReparoIntervalo = old }()
	path := filepath.Join(t.TempDir(), "h.sock")
	srv, err := Listen(path, func(string, status.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if s := srv.Saude(); !s.OK || !s.UltimoHookEm.IsZero() || s.Reparos != 0 {
		t.Fatalf("saúde inicial = %+v, quer ok, sem hook, sem reparo", s)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Send(ctx, path, "s1", "Stop", strings.NewReader(`{}`)); err != nil {
		t.Fatal(err)
	}
	if s := srv.Saude(); s.UltimoHookEm.IsZero() || time.Since(s.UltimoHookEm) > 5*time.Second {
		t.Fatalf("ultimo_hook_em = %v, quer agora", s.UltimoHookEm)
	}
	matarSocket(t, path)
	deadline := time.Now().Add(3 * time.Second)
	for srv.Saude().Reparos == 0 {
		if time.Now().After(deadline) {
			t.Fatal("o vigia não recriou o socket")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s := srv.Saude(); !s.OK || s.UltimoReparo.IsZero() {
		t.Fatalf("depois do reparo = %+v, quer ok com data do reparo", s)
	}
}

// Socket morto que NÃO dá para recriar: hooks_ok=false e quem ouve (push ao dono) é avisado uma vez; quando volta, avisa de novo.
func TestSocketIrrecuperavelDerrubaHooksOKEAvisa(t *testing.T) {
	old := ReparoIntervalo
	ReparoIntervalo = 40 * time.Millisecond
	defer func() { ReparoIntervalo = old }()
	dir, err := os.MkdirTemp("/tmp", "hk") // curto: o caminho do socket unix tem limite de 103 bytes no macOS
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "h.sock")
	srv, err := Listen(path, func(string, status.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	var mu sync.Mutex
	var avisos []bool
	srv.OnSaude(func(ok bool) { mu.Lock(); avisos = append(avisos, ok); mu.Unlock() })

	// a pasta some: o socket morre e recriá-lo falha (o diretório não existe mais)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for srv.Saude().OK {
		if time.Now().After(deadline) {
			t.Fatal("hooks_ok continuou true com o socket morto e irrecuperável")
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond) // várias tentativas falhando: um aviso só
	mu.Lock()
	if len(avisos) != 1 || avisos[0] {
		t.Fatalf("avisos = %v, quer exatamente [false]", avisos)
	}
	mu.Unlock()

	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for !srv.Saude().OK {
		if time.Now().After(deadline) {
			t.Fatal("o vigia não recuperou o socket quando a pasta voltou")
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(avisos) != 2 || !avisos[1] {
		t.Fatalf("avisos = %v, quer [false true]", avisos)
	}
}
