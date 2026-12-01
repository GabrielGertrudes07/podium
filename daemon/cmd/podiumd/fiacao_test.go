package main

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// Defeito nomeado: a lista de serviços iniciar fora da ordem declarada ou a parada não esperar o serviço marcado
// (scripts de funcionário sobreviveriam ao daemon).
func TestIniciarServicosOrdemEEsperaSoDosMarcados(t *testing.T) {
	var ordem []string
	liberou := make(chan struct{})
	terminou := make(chan string, 3)
	ctx, cancel := context.WithCancel(context.Background())
	lista := []Servico{
		{Nome: "a", Run: func(ctx context.Context) { <-ctx.Done() }},
		{Nome: "b", Aguardar: true, Run: func(ctx context.Context) { <-ctx.Done(); <-liberou; terminou <- "b" }},
		{Nome: "c", Run: func(ctx context.Context) { <-ctx.Done() }},
	}
	esperar := iniciarServicos(ctx, lista, func(n string) { ordem = append(ordem, n) })
	if want := []string{"a", "b", "c"}; !reflect.DeepEqual(ordem, want) {
		t.Fatalf("ordem de início = %v, quero %v", ordem, want)
	}
	cancel()
	feito := make(chan struct{})
	go func() { esperar(); close(feito) }()
	select {
	case <-feito:
		t.Fatal("esperar voltou antes do serviço Aguardar terminar")
	case <-time.After(50 * time.Millisecond):
	}
	close(liberou)
	select {
	case <-feito:
	case <-time.After(2 * time.Second):
		t.Fatal("esperar não voltou depois do serviço terminar")
	}
	if got := <-terminou; got != "b" {
		t.Fatalf("terminou = %q", got)
	}
}

func TestIniciarServicosNaoEsperaOsNaoMarcados(t *testing.T) {
	ctx := context.Background() // nunca cancelado: o serviço não marcado não pode segurar a parada
	esperar := iniciarServicos(ctx, []Servico{{Nome: "solto", Run: func(ctx context.Context) { <-ctx.Done() }}}, nil)
	feito := make(chan struct{})
	go func() { esperar(); close(feito) }()
	select {
	case <-feito:
	case <-time.After(time.Second):
		t.Fatal("esperar travou em serviço sem Aguardar")
	}
}
