package main

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestGuardaPaiSaiQuandoPaiMuda(t *testing.T) {
	var pai atomic.Int64
	pai.Store(100)
	saiu := make(chan struct{})
	go guardaPai(100, func() int { return int(pai.Load()) }, 5*time.Millisecond, func() { close(saiu) })
	select {
	case <-saiu:
		t.Fatal("saiu com o pai vivo")
	case <-time.After(30 * time.Millisecond):
	}
	pai.Store(1)
	select {
	case <-saiu:
	case <-time.After(time.Second):
		t.Fatal("não saiu depois que o pai morreu")
	}
}
