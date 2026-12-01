package store

import (
	"context"
	"testing"
)

func TestConectoresLigadosCRUDEIsolamentoPorSessao(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	a, b := "sa", "sb"
	for _, id := range []string{a, b} {
		if _, _, err := s.InsertSession(ctx, newSession(id), "", ""); err != nil {
			t.Fatal(err)
		}
	}
	c1 := ConectorLigado{ID: "usuario-github-aaaaaa", Nome: "github", Origem: "usuario", Tipo: "remoto", Ref: "0123456789abcdef"}
	c2 := ConectorLigado{ID: "projeto-banco-bbbbbb", Nome: "banco", Origem: "projeto", Tipo: "stdio"}
	if got, err := s.ConectoresLigados(ctx, a); err != nil || len(got) != 0 {
		t.Fatalf("sessão nova devia ter tudo desligado: %v %v", got, err)
	}
	for _, c := range []ConectorLigado{c1, c2, c1} { // ligar de novo é idempotente (upsert)
		if err := s.LigarConector(ctx, a, c, Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.LigarConector(ctx, b, c1, Now()); err != nil {
		t.Fatal(err)
	}
	got, _ := s.ConectoresLigados(ctx, a)
	if len(got) != 2 {
		t.Fatalf("a: %v", got)
	}
	if c, ok, _ := s.ConectorLigadoDe(ctx, a, c2.ID); !ok || c != c2 {
		t.Errorf("ConectorLigadoDe = %+v %v", c, ok)
	}
	if ok, err := s.DesligarConector(ctx, a, c1.ID); err != nil || !ok {
		t.Fatalf("desligar: %v %v", ok, err)
	}
	if ok, _ := s.DesligarConector(ctx, a, c1.ID); ok {
		t.Error("desligar o que já está desligado devia dizer false")
	}
	if got, _ := s.ConectoresLigados(ctx, b); len(got) != 1 {
		t.Errorf("desligar na sessão a mexeu na b: %v", got)
	}
	// sessão que não existe: a chave estrangeira recusa
	if err := s.LigarConector(ctx, "nao-existe", c1, Now()); err == nil {
		t.Error("conector de sessão inexistente devia violar a chave estrangeira")
	}
	// origem fora da lista é recusada pelo CHECK
	if err := s.LigarConector(ctx, a, ConectorLigado{ID: "x-y-000000", Nome: "y", Origem: "qualquer", Tipo: "stdio"}, Now()); err == nil {
		t.Error("origem inválida devia violar o CHECK")
	}
}
