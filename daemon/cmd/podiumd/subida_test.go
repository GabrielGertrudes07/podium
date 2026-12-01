package main

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestMain: com PODIUM_TESTE_SUBPROC=daemon este binário vira um podiumd de verdade (o teste de subida simultânea o lança duas vezes).
func TestMain(m *testing.M) {
	if os.Getenv("PODIUM_TESTE_SUBPROC") == "daemon" {
		esperaTrava = 300 * time.Millisecond
		os.Args = []string{"podiumd"}
		main()
		return
	}
	os.Exit(m.Run())
}

type subida struct {
	cmd  *exec.Cmd
	saiu chan error
	log  *bytes.Buffer
}

func lancar(t *testing.T, dir, addr string) *subida {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := &subida{cmd: exec.Command(exe), saiu: make(chan error, 1), log: &bytes.Buffer{}}
	s.cmd.Env = append(os.Environ(), "PODIUM_TESTE_SUBPROC=daemon", "PODIUM_DATA_DIR="+dir, "PODIUM_ADDR="+addr, "PODIUM_CHAT=0")
	s.cmd.Stdout, s.cmd.Stderr = s.log, s.log
	if err := s.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { s.saiu <- s.cmd.Wait() }()
	t.Cleanup(func() { _ = s.cmd.Process.Signal(syscall.SIGKILL) })
	return s
}

func socketAtende(path string) bool {
	c, err := net.DialTimeout("unix", path, 500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// Plano 28: duas subidas simultâneas na MESMA pasta. A trava vem antes de socket, banco e porta: a perdedora sai sem efeito colateral
// e o socket de hooks da vencedora continua exatamente o mesmo (mesmo inode) e aceitando conexões. Incidente de 30/11: a segunda
// instância apagava e recriava o hook.sock do daemon vivo.
func TestDuasSubidasSimultaneasSoUmaTocaNoSocket(t *testing.T) {
	if testing.Short() {
		t.Skip("sobe dois processos")
	}
	dir, err := os.MkdirTemp("/tmp", "pd") // curto: sun_path tem 104 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	sock := filepath.Join(dir, "hook.sock")

	a, b := lancar(t, dir, addr), lancar(t, dir, addr)

	// a perdedora sai sozinha, com o motivo; a vencedora segue viva
	var perdedora, vencedora *subida
	select {
	case err := <-a.saiu:
		perdedora, vencedora = a, b
		if err == nil {
			t.Fatalf("a saiu com sucesso: %s", a.log)
		}
	case err := <-b.saiu:
		perdedora, vencedora = b, a
		if err == nil {
			t.Fatalf("b saiu com sucesso: %s", b.log)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("nenhuma saiu em 20 s:\nA: %s\nB: %s", a.log, b.log)
	}
	if !bytes.Contains(perdedora.log.Bytes(), []byte("já há um podiumd")) {
		t.Errorf("a perdedora não explicou: %s", perdedora.log)
	}

	deadline := time.Now().Add(15 * time.Second)
	for !socketAtende(sock) {
		if time.Now().After(deadline) {
			t.Fatalf("o socket da vencedora não atende:\n%s", vencedora.log)
		}
		time.Sleep(50 * time.Millisecond)
	}
	fi1, err := os.Stat(sock)
	if err != nil {
		t.Fatal(err)
	}
	st1 := fi1.Sys().(*syscall.Stat_t)
	// a perdedora já morreu; mais uma subida tardia também não pode tocar no socket
	c := lancar(t, dir, addr)
	select {
	case err := <-c.saiu:
		if err == nil {
			t.Fatalf("a terceira subida saiu com sucesso: %s", c.log)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("a terceira subida não saiu: %s", c.log)
	}
	time.Sleep(500 * time.Millisecond)
	fi2, err := os.Stat(sock)
	if err != nil {
		t.Fatalf("o socket sumiu: %v", err)
	}
	if st2 := fi2.Sys().(*syscall.Stat_t); st1.Ino != st2.Ino {
		t.Fatalf("o hook.sock foi recriado (inode %d -> %d): a segunda instância tocou nele", st1.Ino, st2.Ino)
	}
	if !socketAtende(sock) {
		t.Fatal("o socket da vencedora parou de atender")
	}
	// o hook.sock atende antes de o HTTP abrir (o listener é a última etapa da subida): espera o HTTP com prazo em vez de uma única tentativa
	var resp *http.Response
	var herr error
	for fim := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://%s/healthz", addr), nil)
		resp, herr = http.DefaultClient.Do(req)
		cancel()
		if (herr == nil && resp.StatusCode == 200) || time.Now().After(fim) {
			break
		}
		if herr == nil {
			resp.Body.Close()
		}
	}
	if herr != nil || resp.StatusCode != 200 {
		t.Fatalf("a vencedora não responde no HTTP: %v\n%s", herr, vencedora.log.String())
	}
	resp.Body.Close()
}
