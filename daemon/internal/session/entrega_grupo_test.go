package session

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Plano 253 (correção do 195): no timeout da conferência, rodarEntrega tem de matar o grupo todo. Sem Setpgid, o neto (sleep) sobrevive
// ao `sh` morto e, segurando o pipe de saída, ainda prende a chamada até ele terminar.
func TestRodarEntregaNoTimeoutMataOsNetos(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "neto.pid")
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	ini := time.Now()
	_, cod, _ := rodarEntrega(ctx, dir, []string{"sh", "-c", "sleep 60 & echo $! > neto.pid; wait"})
	dur := time.Since(ini)
	if cod == 0 {
		t.Errorf("o timeout devia dar código != 0, deu %d", cod)
	}
	if dur > 5*time.Second {
		t.Errorf("rodarEntrega demorou %v depois do timeout de 400ms: o neto segurou o pipe", dur)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("o neto não gravou o pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	morreu := false
	for i := 0; i < 20; i++ {
		if err := syscall.Kill(pid, 0); err != nil {
			morreu = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !morreu {
		t.Errorf("o neto (pid %d) sobreviveu ao timeout: o grupo de processos não foi morto", pid)
	}
}
