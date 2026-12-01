package cost

import (
	"context"
	"time"
)

// Point é o custo de uma mensagem em um instante (UTC, ordena como texto).
type Point struct {
	At      time.Time
	CostUSD float64
}

// Series devolve as mensagens (instante e custo) da sessão root e de toda a árvore dela, em ordem de tempo,
// até o instante until (a consulta traz até 1 s a mais, para não depender do formato do texto; quem usa compara os instantes). Serve à linha do tempo: o custo acumulado em T é a soma dos pontos ≤ T.
// Mesma regra de árvore do SessionCost (vínculo cost_link), então os totais batem com /v1/cost/sessions/{id}.
func (s *Service) Series(ctx context.Context, root string, until time.Time) ([]Point, error) {
	rows, err := s.Store.reader().QueryContext(ctx, treeCTE+` SELECT m.ts, m.cost_usd
		FROM cost_message m JOIN cost_link l ON l.session_ref = m.session_ref
		WHERE l.session_id IN (SELECT sid FROM tree) AND m.ts <= ? ORDER BY m.ts, m.id`, root, until.UTC().Add(time.Second).Format("2006-01-02T15:04:05.000Z"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Point
	for rows.Next() {
		var p Point
		var ts string
		if err := rows.Scan(&ts, &p.CostUSD); err != nil {
			return nil, err
		}
		t, err := time.Parse(time.RFC3339Nano, ts)
		if err != nil {
			continue // linha com hora ilegível não entra na soma (o coletor grava sempre UTC)
		}
		p.At = t
		out = append(out, p)
	}
	return out, rows.Err()
}
