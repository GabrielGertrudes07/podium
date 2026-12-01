package store

import (
	"context"
	"sync"
	"testing"
)

// Números de lote sequenciais por esforço, mesmo com abertura simultânea; um esforço não mexe na contagem do outro.
func TestAbrirLoteNumeraSequencialSobConcorrencia(t *testing.T) {
	s := openMigrated(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	var mu sync.Mutex
	vistos := map[int]bool{}
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := s.AbrirLote(ctx, "ef1", "[]", Now())
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			vistos[n] = true
			mu.Unlock()
		}()
	}
	wg.Wait()
	for n := 1; n <= 12; n++ {
		if !vistos[n] {
			t.Fatalf("faltou o lote %d: %v", n, vistos)
		}
	}
	if n, _ := s.AbrirLote(ctx, "ef2", "[]", Now()); n != 1 {
		t.Fatalf("outro esforço começa no 1, veio %d", n)
	}
}

func TestLoteFecharPedirMergeESegurarPR(t *testing.T) {
	s := openMigrated(t)
	ctx := context.Background()
	n, _ := s.AbrirLote(ctx, "ef1", "[]", Now())
	if _, ok, _ := s.LoteAberto(ctx, "ef1"); !ok {
		t.Fatal("o lote recém-aberto está aberto")
	}
	if p, _ := s.PedirMergeLote(ctx, "ef1", n, "abc", Now()); !p {
		t.Fatal("1º pedido de merge vale")
	}
	if p, _ := s.PedirMergeLote(ctx, "ef1", n, "abc", Now()); p {
		t.Fatal("2º pedido de merge não pode valer (idempotente)")
	}
	_ = s.FecharLote(ctx, "ef1", n, "mergeado", Now())
	_ = s.FecharLote(ctx, "ef1", n, "falhou", Now()) // não sobrescreve
	ls, _ := s.ListarLotes(ctx, "ef1")
	if len(ls) != 1 || ls[0].Resultado != "mergeado" || ls[0].SHAFinal != "abc" {
		t.Fatalf("lotes: %+v", ls)
	}
	if _, ok, _ := s.LoteAberto(ctx, "ef1"); ok {
		t.Fatal("fechado não é aberto")
	}
	if s.PRSegurado(ctx, 7) {
		t.Fatal("ninguém segurou")
	}
	_ = s.SegurarPR(ctx, 7, true)
	if !s.PRSegurado(ctx, 7) {
		t.Fatal("segurou")
	}
	_ = s.SegurarPR(ctx, 7, false)
	if s.PRSegurado(ctx, 7) {
		t.Fatal("soltou")
	}
}

// Plano 73d: a rotação passa o lote aberto para a sucessora; lote fechado não se mexe; repetir não muda; a cadeia acha a sucessora.
func TestTransferirLoteERotacao(t *testing.T) {
	s := openMigrated(t)
	ctx := context.Background()
	n, _ := s.AbrirLote(ctx, "ef1", "[]", Now())
	_ = s.VincularLote(ctx, "ef1", n, "A")
	if err := s.TransferirLote(ctx, "A", "B"); err != nil {
		t.Fatal(err)
	}
	if err := s.TransferirLote(ctx, "A", "C"); err != nil { // A já não tem lote: nada acontece
		t.Fatal(err)
	}
	if l, ok, _ := s.LoteDaSessao(ctx, "B"); !ok || l.N != n || l.FechadoEm != "" {
		t.Fatalf("o lote devia ir para B: %+v", l)
	}
	if _, ok, _ := s.LoteDaSessao(ctx, "A"); ok {
		t.Fatal("A não é mais a integradora")
	}
	_ = s.FecharLote(ctx, "ef1", n, "mergeado", Now())
	_ = s.TransferirLote(ctx, "B", "D")
	if l, ok, _ := s.LoteDaSessao(ctx, "B"); !ok || l.Resultado != "mergeado" {
		t.Fatalf("lote fechado não muda de dono: %+v", l)
	}
}
