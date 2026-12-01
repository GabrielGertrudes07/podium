package store

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
)

// Plano 94, item D: a caixa de pedidos no banco.

func esforcoComMae(t *testing.T, s *Store, mae, ef string) {
	t.Helper()
	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := Now()
	if _, _, err := s.InsertSession(ctx, Session{ID: mae, Title: "m", Area: "pessoal", Agent: "claude", Model: "sonnet", Effort: "high", Account: "a",
		Folder: t.TempDir(), Status: "parada", Orchestrator: true, CreatedAt: now, UpdatedAt: now}, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InsertEffort(ctx, Effort{ID: ef, OrchestratorID: mae, Slug: ef, Title: ef, State: "executando", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
}

func TestPedidoDonoClientIDNaoDuplicaEPendentesSeguemOEsforco(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	esforcoComMae(t, s, "mae1", "ef1")
	a, dup, err := s.AddPedidoDono(ctx, "ef1", "a", "k1", "2026-11-30T10:00:00Z")
	if err != nil || dup || a.Estado != PedidoPendente {
		t.Fatalf("a = %+v dup=%v %v", a, dup, err)
	}
	b, dup, err := s.AddPedidoDono(ctx, "ef1", "a de novo", "k1", "2026-11-30T10:00:05Z")
	if err != nil || !dup || b.ID != a.ID || b.Texto != "a" {
		t.Errorf("mesmo client_id devia devolver o existente: %+v dup=%v %v", b, dup, err)
	}
	if _, dup, _ := s.AddPedidoDono(ctx, "ef1", "x", "", "2026-11-30T10:01:00Z"); dup {
		t.Error("sem client_id nunca é duplicata")
	}
	if _, dup, _ := s.AddPedidoDono(ctx, "ef1", "x", "", "2026-11-30T10:02:00Z"); dup {
		t.Error("sem client_id nunca é duplicata")
	}
	ps, _ := s.PedidosPendentesDaMae(ctx, "mae1")
	if len(ps) != 3 || ps[0].ID != a.ID {
		t.Fatalf("pendentes da mãe = %+v", ps)
	}
	// a rotação troca a mãe do esforço: os pendentes vão junto, sem copiar nada
	esforcoMae2 := "mae2"
	now := Now()
	if _, _, err := s.InsertSession(ctx, Session{ID: esforcoMae2, Title: "m2", Area: "pessoal", Agent: "claude", Model: "sonnet", Effort: "high", Account: "a",
		Folder: t.TempDir(), Status: "parada", Orchestrator: true, CreatedAt: now, UpdatedAt: now}, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.TransferEfforts(ctx, "mae1", esforcoMae2, now); err != nil {
		t.Fatal(err)
	}
	if ps, _ := s.PedidosPendentesDaMae(ctx, "mae1"); len(ps) != 0 {
		t.Errorf("a antiga não devia mais ter pendentes: %+v", ps)
	}
	if ps, _ := s.PedidosPendentesDaMae(ctx, "mae2"); len(ps) != 3 {
		t.Errorf("a nova devia herdar os 3 pendentes: %+v", ps)
	}
}

// Entregue uma vez: duas entregas concorrentes do mesmo pedido, só uma vence.
func TestEntregarPedidosConcorrenteSoUmVence(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	esforcoComMae(t, s, "mae1", "ef1")
	p, _, _ := s.AddPedidoDono(ctx, "ef1", "uma vez só", "", Now())
	var vitorias, mudados atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := s.EntregarPedidos(ctx, []int64{p.ID}, "mae1", Now())
			if err != nil {
				t.Error(err)
			}
			mudados.Add(int32(n))
			if n == 1 {
				vitorias.Add(1)
			}
		}()
	}
	wg.Wait()
	if vitorias.Load() != 1 || mudados.Load() != 1 {
		t.Errorf("vitórias=%d mudados=%d, devia ser 1 e 1", vitorias.Load(), mudados.Load())
	}
	got, _ := s.PedidoPorID(ctx, p.ID)
	if got.Estado != PedidoEntregue || got.EntregueA != "mae1" || got.EntregueEm == "" {
		t.Errorf("pedido = %+v", got)
	}
	if ps, _ := s.PedidosPendentesDaMae(ctx, "mae1"); len(ps) != 0 {
		t.Errorf("entregue não é mais pendente: %+v", ps)
	}
	// a digitação falhou depois da marcação: reabre (só o que foi entregue àquela mãe)
	if err := s.ReabrirPedidos(ctx, []int64{p.ID}, "outra"); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.PedidoPorID(ctx, p.ID); got.Estado != PedidoEntregue {
		t.Error("reabrir por outra mãe não pode desfazer a entrega")
	}
	if err := s.ReabrirPedidos(ctx, []int64{p.ID}, "mae1"); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.PedidoPorID(ctx, p.ID); got.Estado != PedidoPendente || got.EntregueEm != "" {
		t.Errorf("reabrir devia voltar a pendente: %+v", got)
	}
}

func TestVerificacaoUmaPorChaveEUltimaDoPlano(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	esforcoComMae(t, s, "mae1", "ef1")
	_, novo, err := s.AddVerificacao(ctx, Verificacao{SessionID: "x", EffortID: "ef1", PlanN: 1, Chave: "k1", Status: "falhou", Data: `{"status":"falhou"}`, At: "2026-11-30T10:00:00Z"})
	if err != nil || !novo {
		t.Fatalf("novo=%v %v", novo, err)
	}
	if _, novo, _ = s.AddVerificacao(ctx, Verificacao{SessionID: "x", EffortID: "ef1", PlanN: 1, Chave: "k1", Status: "passou", At: "2026-11-30T10:05:00Z"}); novo {
		t.Error("a mesma chave não grava duas vezes")
	}
	s.AddVerificacao(ctx, Verificacao{SessionID: "x", EffortID: "ef1", PlanN: 1, Chave: "k2", Status: "passou", Data: `{"status":"passou"}`, At: "2026-11-30T11:00:00Z"})
	v, err := s.UltimaVerificacaoDoPlano(ctx, "ef1", 1)
	if err != nil || v.Chave != "k2" || v.Status != "passou" {
		t.Errorf("a última devia ser a k2: %+v %v", v, err)
	}
}
