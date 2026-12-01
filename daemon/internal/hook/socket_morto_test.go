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

// Plano 19 (ampliação): outro podiumd (teste, instalador, go run) apagou o hook.sock do daemon vivo, recriou-o e morreu sem apagar o
// arquivo: o daemon seguia ouvindo num inode órfão e todo hook falhava com "connection refused". O daemon tem de notar e recriar.
func TestSocketDeHooksMortoERecriado(t *testing.T) {
	old := ReparoIntervalo
	ReparoIntervalo = 40 * time.Millisecond
	defer func() { ReparoIntervalo = old }()
	path := filepath.Join(t.TempDir(), "h.sock")
	var mu sync.Mutex
	var got []status.Kind
	srv, err := Listen(path, func(id string, e status.Event) { mu.Lock(); got = append(got, e.Kind); mu.Unlock() })
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// o intruso: apaga o caminho, escuta nele e sai deixando o arquivo (socket sem dono)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	intruso, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	intruso.SetUnlinkOnClose(false)
	intruso.Close()
	if c, err := net.Dial("unix", path); err == nil {
		c.Close()
		t.Fatal("o socket deveria estar morto (connection refused) antes do reparo")
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		err := Send(ctx, path, "s1", "Stop", strings.NewReader(`{}`))
		cancel()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("o socket não voltou a atender: %v", err)
		}
		time.Sleep(30 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) == 0 || got[len(got)-1] != status.Stop {
		t.Fatalf("o Stop não chegou ao sink: %v", got)
	}
}
