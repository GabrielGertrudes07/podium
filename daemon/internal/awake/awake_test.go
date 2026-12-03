package awake

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type fakeProc struct{ stops int }

func (f *fakeProc) Stop() { f.stops++ }

func TestKeeper(t *testing.T) {
	// defeito nomeado: o Mac dormir com sessão ativa (ou ficar acordado para sempre sem nenhuma)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	ativas := 0
	var errContar error
	starts := 0
	p := &fakeProc{}
	k := &Keeper{
		Active: func(context.Context) (int, error) { return ativas, errContar },
		Start:  func() (Proc, error) { starts++; return p, nil },
		Grace:  time.Minute,
		Now:    func() time.Time { return now },
	}
	ctx := context.Background()
	passos := []struct {
		nome       string
		ativas     int
		err        error
		avanca     time.Duration
		segurando  bool
		starts, st int
	}{
		{"sem sessão ativa não liga", 0, nil, 0, false, 0, 0},
		{"sessão ativa liga", 2, nil, 0, true, 1, 0},
		{"mais um tick ativo não liga de novo", 1, nil, time.Second, true, 1, 0},
		{"zerou: dentro da folga continua ligado", 0, nil, time.Second, true, 1, 0},
		{"erro ao contar não desliga", 0, errors.New("banco"), 2 * time.Minute, true, 1, 0},
		{"voltou a ficar ativa dentro da folga zera a espera", 1, nil, time.Second, true, 1, 0},
		{"zerou de novo: reinicia a contagem da folga", 0, nil, 30 * time.Second, true, 1, 0},
		{"folga vencida desliga", 0, nil, time.Minute, false, 1, 1},
		{"sem sessão e já desligado: nada a fazer", 0, nil, time.Minute, false, 1, 1},
	}
	for _, s := range passos {
		ativas, errContar = s.ativas, s.err
		now = now.Add(s.avanca)
		k.Tick(ctx)
		if k.Holding() != s.segurando || starts != s.starts || p.stops != s.st {
			t.Fatalf("%s: segurando=%v starts=%d stops=%d; esperado %v/%d/%d", s.nome, k.Holding(), starts, p.stops, s.segurando, s.starts, s.st)
		}
	}
}

func TestKeeperFalhaAoIniciarTentaDeNovo(t *testing.T) {
	falha := true
	k := &Keeper{
		Active: func(context.Context) (int, error) { return 1, nil },
		Start: func() (Proc, error) {
			if falha {
				return nil, errors.New("sem caffeinate")
			}
			return &fakeProc{}, nil
		},
		Grace: time.Minute,
	}
	k.Tick(context.Background())
	if k.Holding() {
		t.Fatal("não deveria estar segurando após falha")
	}
	falha = false
	k.Tick(context.Background())
	if !k.Holding() {
		t.Fatal("deveria ligar no tick seguinte")
	}
	k.Close()
	if k.Holding() {
		t.Fatal("Close deve soltar")
	}
}

type fakeVivo struct {
	fakeProc
	saiu chan struct{}
}

func (f *fakeVivo) Exited() <-chan struct{} { return f.saiu }

func TestKeeperReligaQuandoOCaffeinateMorreSozinho(t *testing.T) {
	// defeito nomeado: o caffeinate -i morre (kill externo) e o Keeper segue achando que segura o Mac: nunca sobe outro
	var procs []*fakeVivo
	k := &Keeper{
		Active: func(context.Context) (int, error) { return 1, nil },
		Start: func() (Proc, error) {
			p := &fakeVivo{saiu: make(chan struct{})}
			procs = append(procs, p)
			return p, nil
		},
		Grace: time.Minute,
	}
	ctx := context.Background()
	k.Tick(ctx)
	k.Tick(ctx)
	if len(procs) != 1 {
		t.Fatalf("processo vivo não pode ser religado: %d starts", len(procs))
	}
	close(procs[0].saiu) // morreu sozinho
	k.Tick(ctx)
	if len(procs) != 2 || !k.Holding() {
		t.Fatalf("deveria religar com sessão ativa: starts=%d segurando=%v", len(procs), k.Holding())
	}
	if procs[0].stops != 0 {
		t.Fatal("não se manda Stop em processo que já saiu")
	}
}

func TestKeeperProcessoMortoSemSessaoAtivaNaoReliga(t *testing.T) {
	ativas := 1
	var p *fakeVivo
	starts := 0
	k := &Keeper{
		Active: func(context.Context) (int, error) { return ativas, nil },
		Start: func() (Proc, error) {
			starts++
			p = &fakeVivo{saiu: make(chan struct{})}
			return p, nil
		},
		Grace: time.Minute,
	}
	ctx := context.Background()
	k.Tick(ctx)
	close(p.saiu)
	ativas = 0
	k.Tick(ctx)
	if k.Holding() || starts != 1 {
		t.Fatalf("sem sessão ativa não religa e não finge que segura: segurando=%v starts=%d", k.Holding(), starts)
	}
}

func TestKeeperAjusteDesligado(t *testing.T) {
	// defeito nomeado: o ajuste "Manter o Mac acordado" desligado e o caffeinate continuar segurando o Mac com sessão ativa
	p := &fakeProc{}
	starts := 0
	ligado := true
	var errStart error
	k := &Keeper{
		Active:  func(context.Context) (int, error) { return 2, nil },
		Start:   func() (Proc, error) { starts++; return p, errStart },
		Grace:   time.Minute,
		Enabled: func(context.Context) bool { return ligado },
	}
	ctx := context.Background()
	k.Tick(ctx)
	if e := k.Estado(ctx); !e.Ligado || !e.Rodando || e.Ativas != 2 {
		t.Fatalf("ligado com sessões ativas: %+v", e)
	}
	ligado = false
	k.Tick(ctx) // solta na hora, sem esperar a folga
	if k.Holding() || p.stops != 1 {
		t.Fatalf("desligado: holding=%v stops=%d, quero solto e 1 stop", k.Holding(), p.stops)
	}
	k.Tick(ctx)
	if starts != 1 {
		t.Fatalf("desligado não pode subir outro caffeinate: starts=%d", starts)
	}
	if e := k.Estado(ctx); e.Ligado || e.Rodando {
		t.Fatalf("estado desligado: %+v", e)
	}
	ligado, errStart = true, errors.New("sem permissão")
	k.Tick(ctx)
	if e := k.Estado(ctx); e.Rodando || e.Erro == "" {
		t.Fatalf("falha ao subir deve aparecer no estado: %+v", e)
	}
}

func TestEstadoNaoTravaOTickEnquantoLeOAjuste(t *testing.T) {
	// defeito nomeado: Estado() lia o ajuste (SQLite) com k.mu travado e um GET lento segurava o Tick
	entrou, solta := make(chan struct{}), make(chan struct{})
	var lidas atomic.Int32
	k := &Keeper{
		Active: func(context.Context) (int, error) { return 1, nil },
		Start:  func() (Proc, error) { return &fakeProc{}, nil },
		Grace:  time.Minute,
		Enabled: func(context.Context) bool {
			if lidas.Add(1) == 1 { // só a 1ª leitura (a do Estado) fica presa
				close(entrou)
				<-solta
			}
			return true
		},
	}
	ctx := context.Background()
	feito := make(chan struct{})
	go func() { k.Estado(ctx); close(feito) }()
	<-entrou
	tick := make(chan struct{})
	go func() { k.Tick(ctx); close(tick) }()
	select {
	case <-tick:
	case <-time.After(2 * time.Second):
		t.Fatal("Tick ficou preso atrás do Estado lento")
	}
	close(solta)
	<-feito
}
