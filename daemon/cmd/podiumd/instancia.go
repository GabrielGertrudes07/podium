package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// travarInstancia (plano 19) garante um único podiumd por pasta de dados. Sem isso, um segundo processo (teste que ignora
// PODIUM_DATA_DIR, `go run`, instalador, reinício sobreposto) apagava o hook.sock do daemon vivo, recriava-o e morria sem apagar o
// arquivo: todo hook passava a falhar e as sessões ficavam "ativas" para sempre. O flock cai sozinho quando o processo morre
// (inclusive por kill -9). `espera` cobre o reinício do launchd, em que o processo antigo ainda está saindo.
func travarInstancia(dir string, espera time.Duration) (func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "podiumd.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	fim := time.Now().Add(espera)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			_ = f.Truncate(0)
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(fim) {
			f.Close()
			return nil, fmt.Errorf("já há um podiumd usando %s (pid em podiumd.lock): este não sobe, para não apagar o socket de hooks do que está vivo (%v)", dir, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
