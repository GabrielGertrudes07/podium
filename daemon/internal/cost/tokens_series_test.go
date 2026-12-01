package cost

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 39: série de tokens do Dashboard. "Agora" = 28/11/2026 12:00 em São Paulo (15:00Z). Valores escritos à mão.
// Mensagens (tokens: in/out/cache lido/cache escrito 5m+1h):
//
//	27/11 11:00 local  principal  sonnet  1000/500        (p2)
//	28/11 02:30Z = 27/11 23:30 local (fuso!)  principal  sonnet  10/20/300/40+50  (p3)
//	28/11 11:00 local  principal sonnet, trabalho opus, sem conta sonnet, codex gpt-5.1-codex: 1000/500 cada
func cenarioSerie(t *testing.T) *cenarioContas {
	t.Helper()
	c := novoCenarioContas(t)
	write(t, filepath.Join(c.pa, "-p-a", "sp3.jsonl"),
		claudeMsg("p3", "sp3", "2026-11-28T02:30:00.000Z", "claude-sonnet-5-5", 10, 20, 300, 40, 50, false))
	c.cadastraTodas()
	c.passada(t)
	return c
}

func pontoDe(t *testing.T, s api.CostTokenSeries, tt string) api.CostTokenPoint {
	t.Helper()
	for _, p := range s.Points {
		if p.T == tt {
			return p
		}
	}
	t.Fatalf("ponto %q não existe na série (%d pontos)", tt, len(s.Points))
	return api.CostTokenPoint{}
}

func TestTokensSeriePorDia(t *testing.T) {
	c := cenarioSerie(t)
	sum, err := c.svc.Summary(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	ts := sum.TokensSeries
	if ts.Granularity != "day" || len(ts.Points) != 30 {
		t.Fatalf("granularidade=%q pontos=%d, esperado day e 30", ts.Granularity, len(ts.Points))
	}
	if ts.Points[0].T != "2026-10-30" || ts.Points[29].T != "2026-11-28" {
		t.Errorf("extremos %q..%q, esperado 2026-10-30..2026-11-28 (do mais antigo ao de hoje)", ts.Points[0].T, ts.Points[29].T)
	}
	casos := []struct {
		nome string
		dia  string
		tipo api.CostTokenTypes
		conta,
		modelo map[string]int64
	}{
		// 27/11: p2 (1000/500) + p3 (23:30 local, que no UTC já é 28/11: o fuso decide o dia)
		{"27/11 com a mensagem das 23:30 locais", "2026-11-27", api.CostTokenTypes{Input: 1010, CacheRead: 300, CacheWrite: 90, Output: 520},
			map[string]int64{"principal": 1920}, map[string]int64{"claude-sonnet-5-5": 1920}},
		// 28/11: 4 mensagens de 1000/500
		{"28/11 quatro contas", "2026-11-28", api.CostTokenTypes{Input: 4000, Output: 2000},
			map[string]int64{"principal": 1500, "trabalho": 1500, NoAccount: 1500, "codex": 1500},
			map[string]int64{"claude-sonnet-5-5": 3000, "claude-opus-5-5": 1500, "gpt-5.1-codex": 1500}},
		// dia sem uso = zeros (e mapas vazios, nunca nulos)
		{"dia sem uso", "2026-11-26", api.CostTokenTypes{}, map[string]int64{}, map[string]int64{}},
	}
	for _, k := range casos {
		t.Run(k.nome, func(t *testing.T) {
			p := pontoDe(t, ts, k.dia)
			if p.ByType != k.tipo {
				t.Errorf("por tipo = %+v, esperado %+v", p.ByType, k.tipo)
			}
			if p.ByAccount == nil || p.ByModel == nil {
				t.Fatalf("mapas nulos: by_account=%v by_model=%v (o contrato manda objeto vazio)", p.ByAccount, p.ByModel)
			}
			igual(t, "by_account", p.ByAccount, k.conta)
			igual(t, "by_model", p.ByModel, k.modelo)
		})
	}
}

func TestTokensSeriePorHoraEmHoje(t *testing.T) {
	c := cenarioSerie(t)
	sum, err := c.svc.Summary(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	ts := sum.TokensSeries
	// 00h..12h locais (agora = 12:00): 13 pontos; a mensagem das 23:30 de ontem fica de fora
	if ts.Granularity != "hour" || len(ts.Points) != 13 || ts.Points[0].T != "2026-11-28T00" || ts.Points[12].T != "2026-11-28T12" {
		t.Fatalf("granularidade=%q pontos=%d (%v), esperado hour e 13 de 00 a 12", ts.Granularity, len(ts.Points), ts.Points)
	}
	h := pontoDe(t, ts, "2026-11-28T11")
	if want := (api.CostTokenTypes{Input: 4000, Output: 2000}); h.ByType != want {
		t.Errorf("11h por tipo = %+v, esperado %+v", h.ByType, want)
	}
	igual(t, "11h por conta", h.ByAccount, map[string]int64{"principal": 1500, "trabalho": 1500, NoAccount: 1500, "codex": 1500})
	if z := pontoDe(t, ts, "2026-11-28T05"); z.ByType != (api.CostTokenTypes{}) || len(z.ByAccount) != 0 {
		t.Errorf("hora sem uso deveria ser zero, veio %+v", z)
	}
	// a soma da série de "Hoje" bate com tokens_today
	var soma int64
	for _, p := range ts.Points {
		soma += p.ByType.Input + p.ByType.CacheRead + p.ByType.CacheWrite + p.ByType.Output
	}
	if soma != sum.Totals.TokensToday {
		t.Errorf("soma da série %d != tokens_today %d", soma, sum.Totals.TokensToday)
	}
}

func TestTokensSerieSegueFiltroDeConta(t *testing.T) {
	c := cenarioSerie(t)
	sum, err := c.svc.SummaryFor(context.Background(), 30, "trabalho")
	if err != nil {
		t.Fatal(err)
	}
	p := pontoDe(t, sum.TokensSeries, "2026-11-28")
	igual(t, "by_account filtrado", p.ByAccount, map[string]int64{"trabalho": 1500})
	igual(t, "by_model filtrado", p.ByModel, map[string]int64{"claude-opus-5-5": 1500})
	if p27 := pontoDe(t, sum.TokensSeries, "2026-11-27"); p27.ByType != (api.CostTokenTypes{}) {
		t.Errorf("a conta trabalho não usou em 27/11, veio %+v", p27.ByType)
	}
}

func igual(t *testing.T, nome string, got, want map[string]int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s = %v, esperado %v", nome, got, want)
		return
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, esperado %v", nome, got, want)
			return
		}
	}
}
