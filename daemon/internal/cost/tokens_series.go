package cost

import (
	"context"
	"database/sql"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 39: série de tokens do Dashboard. Um ponto por dia local (America/Sao_Paulo) ou, com days=1 ("Hoje"), um por
// hora local, da 0h até a hora atual. Os buracos viram pontos com zeros (a linha cai a zero em vez de sumir).
// Lê o mesmo cost_message do resumo, com o mesmo filtro de conta; a hora UTC (substr(ts,1,13)) vira dia/hora local aqui.

// granularidade: "Hoje" (1 dia) é por hora; o resto, por dia.
func granularidade(days int) string {
	if days == 1 {
		return "hour"
	}
	return "day"
}

const tokensSeriesCols = `substr(m.ts,1,13), ` + acctExpr + `, m.model, SUM(m.tokens_in), SUM(m.cache_read), SUM(m.cache_write_5m+m.cache_write_1h), SUM(m.tokens_out)`

func (s *Service) tokensSeries(ctx context.Context, days int, winStart, now time.Time, e escopo) (api.CostTokenSeries, error) {
	loc := s.loc()
	gran := granularidade(days)
	hora := gran == "hour"
	layout := "2006-01-02"
	if hora {
		layout = "2006-01-02T15"
	}
	out := api.CostTokenSeries{Granularity: gran, Points: []api.CostTokenPoint{}}
	idx := map[string]int{}
	novo := func(t string) {
		idx[t] = len(out.Points)
		out.Points = append(out.Points, api.CostTokenPoint{T: t, ByAccount: map[string]int64{}, ByModel: map[string]int64{}})
	}
	// esqueleto: todos os pontos do período, mesmo sem uso
	if hora {
		for t := winStart; !t.After(now); t = t.Add(time.Hour) {
			novo(t.In(loc).Format(layout))
		}
	} else {
		for i := days - 1; i >= 0; i-- {
			novo(s.dayStart(now, i).Format(layout))
		}
	}
	rows, err := s.Store.reader().QueryContext(ctx, `SELECT `+tokensSeriesCols+` FROM `+e.from+` WHERE m.ts>=?`+e.and+` GROUP BY 1, 2, 3`, e.args(tsStr(winStart))...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var h, model string
		var ac sql.NullString
		var in, cr, cw, o int64
		if err := rows.Scan(&h, &ac, &model, &in, &cr, &cw, &o); err != nil {
			return out, err
		}
		u, err := time.Parse("2006-01-02T15", h)
		if err != nil {
			continue // hora ilegível não entra (o coletor grava sempre UTC)
		}
		i, ok := idx[u.In(loc).Format(layout)]
		if !ok {
			continue // fora do esqueleto (ex.: mensagem no futuro)
		}
		p := &out.Points[i]
		p.ByType.Input += in
		p.ByType.CacheRead += cr
		p.ByType.CacheWrite += cw
		p.ByType.Output += o
		total := in + cr + cw + o
		p.ByAccount[accountKey(ac)] += total
		p.ByModel[model] += total
	}
	return out, rows.Err()
}
