package main

import (
	"os"
	"time"
)

// guardaPai chama sai quando o processo pai muda (morreu e o init adotou o filho). Plano 249: o
// `podiumd --fake` de e2e não pode sobreviver ao runner. Só vale com PODIUM_FAKE_SAI_COM_PAI=1.
func guardaPai(ppidInicial int, getppid func() int, cada time.Duration, sai func()) {
	t := time.NewTicker(cada)
	defer t.Stop()
	for range t.C {
		if getppid() != ppidInicial {
			sai()
			return
		}
	}
}

func fakeSaiComPai() {
	if os.Getenv("PODIUM_FAKE_SAI_COM_PAI") != "1" {
		return
	}
	go guardaPai(os.Getppid(), os.Getppid, time.Second, func() { os.Exit(0) })
}
