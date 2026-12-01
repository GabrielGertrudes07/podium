package cost

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// ColdWriteThreshold é o limiar (tokens de escrita de cache, 5 min + 1 h, numa mensagem) a partir do qual o
// turno conta como "cache frio": o cache expirou ou mudou e o contexto foi regravado.
const ColdWriteThreshold = 20000

// ColdCost é o custo em US$ só da parte de escrita de cache de um turno frio (5 min 1,25x; 1 h 2x da entrada).
func (p *Prices) ColdCost(model string, w5m, w1h int64) float64 {
	v, _ := p.Cost(model, Usage{CacheWrite5m: w5m, CacheWrite1h: w1h})
	return v
}

// NextTurn estima o custo do próximo turno só de contexto: quente = reler tudo (0,1x); frio = regravar tudo
// (5 min 1,25x ou 1 h 2x). ok=false sem preço.
func (p *Prices) NextTurn(model string, ctxTokens int64, ttlSeconds int) (warm, cold float64, ok bool) {
	warm, ok = p.Cost(model, Usage{CacheRead: ctxTokens})
	if !ok {
		return 0, 0, false
	}
	if ttlSeconds >= 3600 {
		cold, _ = p.Cost(model, Usage{CacheWrite1h: ctxTokens})
	} else {
		cold, _ = p.Cost(model, Usage{CacheWrite5m: ctxTokens})
	}
	return round6(warm), round6(cold), true
}

// coldSum soma o gasto de cache frio das linhas (model, escrita 5m, escrita 1h) já agrupadas por modelo.
func (s *Service) coldSum(ctx context.Context, q string, args ...any) (float64, error) {
	rows, err := s.Store.reader().QueryContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var total float64
	for rows.Next() {
		var model string
		var w5, w1 int64
		if err := rows.Scan(&model, &w5, &w1); err != nil {
			return 0, err
		}
		total += s.precos().ColdCost(model, w5, w1)
	}
	return round6(total), rows.Err()
}

const coldWhere = ` (m.cache_write_5m+m.cache_write_1h)>=` + "20000"

// sessionCold preenche os campos de cache frio de SessionCost (a árvore inteira para o gasto; a sessão principal para a estimativa).
func (s *Service) sessionCold(ctx context.Context, id string, res *api.SessionCost) error {
	v, err := s.coldSum(ctx, treeCTE+` SELECT m.model, SUM(m.cache_write_5m), SUM(m.cache_write_1h) FROM cost_message m JOIN cost_link l ON l.session_ref=m.session_ref
		WHERE l.session_id IN (SELECT sid FROM tree) AND`+coldWhere+` GROUP BY m.model`, id)
	if err != nil {
		return err
	}
	res.ColdCacheUSD = v
	var ts, model string
	var ctxTok, w5, w1 int64
	err = s.Store.reader().QueryRowContext(ctx, `SELECT m.ts, m.model, m.tokens_in+m.cache_read+m.cache_write_5m+m.cache_write_1h, m.cache_write_5m, m.cache_write_1h
		FROM cost_message m JOIN cost_link l ON l.session_ref=m.session_ref WHERE l.session_id=? AND m.sidechain=0 ORDER BY m.ts DESC LIMIT 1`, id).Scan(&ts, &model, &ctxTok, &w5, &w1)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	res.LastUse = ts
	res.CacheTTLSeconds = 300
	if w1 > 0 && w5 == 0 {
		res.CacheTTLSeconds = 3600
	}
	if w, c, ok := s.precos().NextTurn(model, ctxTok, res.CacheTTLSeconds); ok {
		res.NextTurn = &api.NextTurnEstimate{WarmUSD: w, ColdUSD: c}
	}
	return nil
}

func (s *Service) precos() *Prices {
	if s.Prices != nil {
		return s.Prices
	}
	p, err := DefaultPrices()
	if err != nil {
		return &Prices{Cache1h: 2, Modelos: map[string]Price{}}
	}
	return p
}

// DefaultCacheTTLSeconds é o TTL padrão do cache de prompt (5 min). O 1 h (TTL estendido) só se sabe pelo uso medido
// (SessionCost.CacheTTLSeconds); a estimativa por sessão na lista usa o padrão.
const DefaultCacheTTLSeconds = 300

var (
	precosPadraoOnce sync.Once
	precosPadrao     *Prices
)

// ColdResume dá o instante em que o cache de uma sessão parada esfria (parada + TTL, RFC 3339 UTC) e o custo estimado de
// retomá-la depois disso (contexto regravado como escrita de cache). Valem desde que a sessão para: quem mostra decide pelo
// relógio se já esfriou (HaEsfriado). Tudo vazio/0 quando não está parada, sem contexto ou sem preço do modelo.
func ColdResume(model string, ctxTokens int64, stoppedAt string, ttlSeconds int) (frioDesde string, usd float64) {
	if stoppedAt == "" || ctxTokens <= 0 || ttlSeconds <= 0 {
		return "", 0
	}
	t, err := time.Parse(time.RFC3339, stoppedAt)
	if err != nil {
		return "", 0
	}
	precosPadraoOnce.Do(func() { precosPadrao, _ = DefaultPrices() })
	if precosPadrao == nil {
		return "", 0
	}
	_, cold, ok := precosPadrao.NextTurn(model, ctxTokens, ttlSeconds)
	if !ok {
		return "", 0
	}
	return t.Add(time.Duration(ttlSeconds) * time.Second).UTC().Format(time.RFC3339), cold
}

// CacheFrio diz se o instante frioDesde (de ColdResume) já passou em now; vazio = não.
func CacheFrio(frioDesde string, now time.Time) bool {
	t, err := time.Parse(time.RFC3339, frioDesde)
	return err == nil && !now.Before(t)
}
