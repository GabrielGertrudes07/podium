package git

import (
	"sync/atomic"
	"testing"
	"time"
)

// Defeito (Plano 02): com o TTL vencido, a lista esperava o `git status` inteiro (até 2 s com a máquina carregada).
// Esperado: valor vencido sai na hora e a releitura roda em segundo plano.
func TestDoStaleDevolveVencidoSemEsperarARecarga(t *testing.T) {
	agora := time.Unix(1000, 0)
	c := newCache[int](func() time.Time { return agora })
	if v, err := c.do("k", 30*time.Second, 30*time.Second, func() (int, error) { return 1, nil }); v != 1 || err != nil {
		t.Fatalf("carga inicial: %v %v", v, err)
	}
	agora = agora.Add(31 * time.Second) // vence

	solta := make(chan struct{})
	var cargas atomic.Int32
	lento := func() (int, error) { cargas.Add(1); <-solta; return 2, nil }

	saiu := make(chan int, 1)
	go func() { v, _ := c.doStale("k", 30*time.Second, 30*time.Second, lento); saiu <- v }()
	select {
	case v := <-saiu:
		if v != 1 {
			t.Fatalf("esperava o valor vencido 1, veio %d", v)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("doStale esperou a recarga lenta com valor vencido disponível")
	}
	// segunda chamada durante a recarga não dispara outra carga
	if v, _ := c.doStale("k", 30*time.Second, 30*time.Second, lento); v != 1 {
		t.Fatalf("2ª chamada: esperava 1, veio %d", v)
	}
	close(solta)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if v, _ := c.doStale("k", 30*time.Second, 30*time.Second, lento); v == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a recarga em segundo plano não atualizou o cache")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := cargas.Load(); n != 1 {
		t.Fatalf("esperava 1 carga em segundo plano, houve %d", n)
	}
}

func TestDoStaleSemValorAindaEspera(t *testing.T) {
	c := newCache[int](time.Now)
	v, err := c.doStale("k", time.Minute, time.Minute, func() (int, error) { return 7, nil })
	if v != 7 || err != nil {
		t.Fatalf("primeira leitura precisa esperar a carga: %v %v", v, err)
	}
}
