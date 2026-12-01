package cost

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func perto(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Sonnet 5.5 no prices.json: entrada 2, escrita 5m 2,5 (1,25x), leitura 0,1 (0,05x... valor da tabela), 1h = 2x a entrada = 4.
func TestPrecosCacheFrioAMao(t *testing.T) {
	p := prices(t)
	m := "claude-sonnet-5-5"
	// 1 milhão de tokens de escrita 5m = US$ 2,50; 1h = US$ 4,00; leitura = US$ 0,10.
	if v := p.ColdCost(m, 1_000_000, 0); !perto(v, 2.5) {
		t.Errorf("escrita 5m = %v, esperado 2.5", v)
	}
	if v := p.ColdCost(m, 0, 1_000_000); !perto(v, 4) {
		t.Errorf("escrita 1h = %v, esperado 4", v)
	}
	w, c, ok := p.NextTurn(m, 100_000, 300)
	if !ok || !perto(w, 0.01) || !perto(c, 0.25) {
		t.Errorf("5m: quente=%v frio=%v ok=%v, esperado 0.01 e 0.25", w, c, ok)
	}
	_, c, _ = p.NextTurn(m, 100_000, 3600)
	if !perto(c, 0.4) {
		t.Errorf("1h: frio=%v, esperado 0.4", c)
	}
	if _, _, ok := p.NextTurn("modelo-que-nao-existe", 1000, 300); ok {
		t.Error("modelo sem preço não pode ter estimativa")
	}
}

func TestSessionCostCacheFrio(t *testing.T) {
	s := newStore(t)
	root := t.TempDir()
	write(t, filepath.Join(root, "-p", "orq.jsonl"),
		// frio: escrita 5m de 100k (>= limiar) -> 0,25
		claudeMsg("a1", "orq", "2026-11-28T14:00:00.000Z", "claude-sonnet-5-5", 10, 50, 0, 100000, 0, false),
		// quente: só leitura e escrita pequena (abaixo do limiar) -> não conta
		claudeMsg("a2", "orq", "2026-11-28T14:02:00.000Z", "claude-sonnet-5-5", 10, 50, 100000, 500, 0, false),
		// frio de 1h: 50k -> 0,2
		claudeMsg("a3", "orq", "2026-11-28T14:30:00.000Z", "claude-sonnet-5-5", 10, 50, 0, 0, 50000, false))
	if _, err := (&Collector{Store: s, Prices: prices(t), ClaudeRoots: []string{root}}).Run(); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkSession("orq", "S-orq", "", "principal", "Orq"); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Store: s, Now: func() time.Time { return time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC) }}
	sc, err := svc.SessionCost(context.Background(), "S-orq")
	if err != nil {
		t.Fatal(err)
	}
	if !perto(sc.ColdCacheUSD, 0.45) {
		t.Errorf("gasto_cache_frio = %v, esperado 0.45", sc.ColdCacheUSD)
	}
	// última mensagem: escrita 1h -> TTL 3600; contexto 50010; frio = 50010*4/1e6; quente = 50010*0,1/1e6
	if sc.CacheTTLSeconds != 3600 || sc.LastUse != "2026-11-28T14:30:00.000Z" || sc.NextTurn == nil {
		t.Fatalf("ttl=%d ultimo_uso=%q proximo=%v", sc.CacheTTLSeconds, sc.LastUse, sc.NextTurn)
	}
	if !perto(sc.NextTurn.ColdUSD, 0.20004) || !perto(sc.NextTurn.WarmUSD, 0.005001) {
		t.Errorf("proximo turno = %+v", *sc.NextTurn)
	}
	sum, err := svc.Summary(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if !perto(sum.Totals.ColdCacheUSD, 0.45) {
		t.Errorf("totals.cold_cache_usd = %v, esperado 0.45", sum.Totals.ColdCacheUSD)
	}
}

func TestColdResumePorTempoParadoETTL(t *testing.T) {
	agora := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m := "claude-sonnet-5-5"
	cas := []struct {
		nome   string
		parada string
		ctx    int64
		ttl    int
		frio   bool
		usd    float64
		desde  string
	}{
		{"parada há 1 min, TTL 5 min: quente", "2026-11-30T11:59:00Z", 100_000, 300, false, 0, ""},
		{"parada há 6 min, TTL 5 min: frio", "2026-11-30T11:54:00Z", 100_000, 300, true, 0.25, "2026-11-30T11:59:00Z"},
		{"parada há 6 min, TTL 1 h: quente", "2026-11-30T11:54:00Z", 100_000, 3600, false, 0, ""},
		{"parada há 2 h, TTL 1 h: frio a 2x", "2026-11-30T10:00:00Z", 100_000, 3600, true, 0.4, "2026-11-30T11:00:00Z"},
		{"exatamente no TTL: frio", "2026-11-30T11:55:00Z", 100_000, 300, true, 0.25, "2026-11-30T12:00:00Z"},
		{"não parada (vazio)", "", 100_000, 300, false, 0, ""},
		{"sem contexto", "2026-11-30T10:00:00Z", 0, 300, false, 0, ""},
	}
	for _, c := range cas {
		desde, usd := ColdResume(m, c.ctx, c.parada, c.ttl)
		if CacheFrio(desde, agora) != c.frio || (c.frio && desde != c.desde) || (c.frio && !perto(usd, c.usd)) {
			t.Errorf("%s: desde=%q usd=%v, esperado %q %v", c.nome, desde, usd, c.desde, c.usd)
		}
	}
	if d, u := ColdResume("modelo-que-nao-existe", 100_000, "2026-11-30T10:00:00Z", 300); d != "" || u != 0 {
		t.Errorf("modelo sem preço não pode estimar: %q %v", d, u)
	}
}
