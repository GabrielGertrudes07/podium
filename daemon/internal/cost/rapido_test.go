package cost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func rotaSummary(t *testing.T, svc *Service) (api.CostSummary, time.Duration, int) {
	t.Helper()
	mux := http.NewServeMux()
	RegisterRoutes(mux, svc)
	t0 := time.Now()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/cost/summary", nil))
	var out api.CostSummary
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out, time.Since(t0), rec.Code
}

// Defeito nomeado (plano 12, A): o dashboard ficava em "Carregando custo…" porque a rota esperava
// o banco sem limite. A rota responde em < 2 s mesmo com a consulta presa, e diz que está importando.
func TestSummaryResponde200MesmoComConsultaPresa(t *testing.T) {
	svc := &Service{Store: newStore(t), SummaryTimeout: 200 * time.Millisecond}
	svc.summaryFn = func(ctx context.Context, days int) (api.CostSummary, error) {
		<-ctx.Done() // consulta presa (lock, disco lento)
		return api.CostSummary{}, ctx.Err()
	}
	out, d, code := rotaSummary(t, svc)
	if code != 200 {
		t.Fatalf("status = %d, quero 200 com resposta parcial", code)
	}
	if d > 2*time.Second {
		t.Fatalf("levou %v, quero < 2 s", d)
	}
	if !out.Importing {
		t.Fatal("resposta parcial deve vir com importing=true")
	}
	if len(out.ByDay) != 30 || out.BySession == nil || out.Alerts == nil {
		t.Fatalf("resposta parcial deve ter 30 dias e listas vazias (não null): %+v", out)
	}
}

// Com um resumo bom anterior, a resposta parcial é esse resumo (não zeros), marcado como importando.
func TestSummaryPresoDevolveUltimoResumoBom(t *testing.T) {
	svc := &Service{Store: newStore(t), SummaryTimeout: 200 * time.Millisecond, CacheTTL: time.Millisecond}
	bom := true
	svc.summaryFn = func(ctx context.Context, days int) (api.CostSummary, error) {
		if bom {
			return api.CostSummary{Totals: api.CostTotals{TodayUSD: 12.5}, ByDay: []api.CostDay{}, ByModel: []api.CostRow{}, BySession: []api.CostRow{}, Alerts: []api.CostAlert{}}, nil
		}
		<-ctx.Done()
		return api.CostSummary{}, ctx.Err()
	}
	if out, _, _ := rotaSummary(t, svc); out.Totals.TodayUSD != 12.5 || out.Importing {
		t.Fatalf("1ª chamada: %+v", out)
	}
	bom = false
	time.Sleep(10 * time.Millisecond) // o cache vence (CacheTTL) e a rota tenta recalcular
	out, _, code := rotaSummary(t, svc)
	if code != 200 || out.Totals.TodayUSD != 12.5 || !out.Importing {
		t.Fatalf("2ª chamada deveria devolver o último resumo bom com importing=true: code=%d %+v", code, out)
	}
}

// Coleta em andamento: a resposta normal sai com importing=true para o cliente avisar "importando".
func TestSummaryMarcaImportandoEnquantoColeta(t *testing.T) {
	run := true
	svc := &Service{Store: newStore(t), Importing: func() bool { return run }}
	if out, _, code := rotaSummary(t, svc); code != 200 || !out.Importing {
		t.Fatalf("durante a coleta: code=%d importing=%v", code, out.Importing)
	}
	run = false
	if out, _, _ := rotaSummary(t, svc); out.Importing {
		t.Fatal("sem coleta, importing deve ser false")
	}
}

// Defeito nomeado (plano 12, A, achado na verificação com dados reais): o cálculo levava mais que o
// SummaryTimeout, a rota o cancelava e o cache nunca esquentava — o dashboard mostrava zeros para sempre.
// Agora o cálculo continua em segundo plano: a 1ª chamada é parcial (< 2 s) e as seguintes trazem os números.
func TestSummaryLentoTerminaEmSegundoPlanoEPreencheOCache(t *testing.T) {
	svc := &Service{Store: newStore(t), SummaryTimeout: 100 * time.Millisecond}
	var chamadas atomic.Int32
	svc.summaryFn = func(ctx context.Context, days int) (api.CostSummary, error) {
		chamadas.Add(1)
		select {
		case <-time.After(500 * time.Millisecond): // mais lento que o SummaryTimeout
		case <-ctx.Done():
			return api.CostSummary{}, ctx.Err()
		}
		return api.CostSummary{Totals: api.CostTotals{TodayUSD: 162}, ByDay: []api.CostDay{}, ByModel: []api.CostRow{}, BySession: []api.CostRow{}, Alerts: []api.CostAlert{}}, nil
	}
	out, d, code := rotaSummary(t, svc)
	if code != 200 || d > 2*time.Second || !out.Importing || out.Totals.TodayUSD != 0 {
		t.Fatalf("1ª chamada deve ser parcial e rápida: code=%d d=%v %+v", code, d, out)
	}
	rotaSummary(t, svc) // durante o cálculo: divide a mesma execução, não dispara outra
	prazo := time.Now().Add(3 * time.Second)
	for {
		out, _, _ = rotaSummary(t, svc)
		if out.Totals.TodayUSD == 162 && !out.Importing {
			break
		}
		if time.Now().After(prazo) {
			t.Fatalf("o cálculo lento nunca chegou ao cache: %+v", out)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if n := chamadas.Load(); n != 1 {
		t.Fatalf("o cálculo rodou %d vezes; chamadas durante o cálculo devem dividir a mesma execução", n)
	}
}

// A leitura não usa a conexão de escrita (busy_timeout de 30 s): com o lock de escrita preso, responde logo.
func TestSummaryNaoEsperaLockDeEscrita(t *testing.T) {
	s := newStore(t)
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO cost_meta(k,v) VALUES('x','1') ON CONFLICT(k) DO UPDATE SET v='1'`); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Store: s}
	if _, d, code := rotaSummary(t, svc); code != 200 || d > 2*time.Second {
		t.Fatalf("code=%d d=%v", code, d)
	}
}
