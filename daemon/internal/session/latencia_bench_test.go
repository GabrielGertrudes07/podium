package session

import (
	"bytes"
	"testing"
	"time"
)

// Benchmarks do caminho de saída do terminal (plano 24, item A). Rodam com
// scripts/medir-terminal.sh; sozinhos: go test -run '^$' -bench 'Eco|Ring' ./internal/session

// BenchmarkRingWrite: custo de acrescentar uma leitura típica do PTY (32 KiB) ao scrollback já cheio
// (256 KiB, o padrão do Manager). O descarte do mais antigo copia o buffer inteiro a cada escrita.
func BenchmarkRingWrite(b *testing.B) {
	r := NewRing(256 << 10)
	chunk := bytes.Repeat([]byte("x"), 32<<10)
	for i := 0; i < 16; i++ {
		r.Write(chunk)
	}
	b.SetBytes(int64(len(chunk)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Write(chunk)
	}
}

// BenchmarkRingWriteTUI: o mesmo com escritas pequenas (4 KiB, redesenho de TUI de agente).
func BenchmarkRingWriteTUI(b *testing.B) {
	r := NewRing(256 << 10)
	chunk := bytes.Repeat([]byte("x"), 4<<10)
	for i := 0; i < 64; i++ {
		r.Write(chunk)
	}
	b.SetBytes(int64(len(chunk)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Write(chunk)
	}
}

// BenchmarkEcoPTY: latência tecla→eco no daemon (Write no PTY de um `cat` até o byte chegar ao
// assinante), sem rede nem renderer. Reporta us/eco medidos pelo relógio.
func BenchmarkEcoPTY(b *testing.B) {
	p, err := StartProcess(Command{Path: "/bin/cat"}, 80, 24, 256<<10)
	if err != nil {
		b.Fatal(err)
	}
	defer p.Stop(time.Second)
	_, sub := p.Subscribe()
	defer sub.Close()
	b.ResetTimer()
	var total time.Duration
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		if _, err := p.Write([]byte("x\n")); err != nil {
			b.Fatal(err)
		}
		for got := 0; got < 6; { // eco do tty ("x\r\n") e depois o cat devolve a linha ("x\r\n")
			select {
			case c := <-sub.C:
				got += len(c)
			case <-time.After(5 * time.Second):
				b.Fatal("sem eco em 5s")
			}
		}
		total += time.Since(t0)
	}
	b.ReportMetric(float64(total.Microseconds())/float64(b.N), "us/eco")
}
