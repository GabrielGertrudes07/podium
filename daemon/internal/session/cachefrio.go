package session

import (
	"context"
	"encoding/json"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// registraRetomadaFria (plano 24) grava no histórico da sessão que ela foi acordada com o cache frio e quanto isso custou
// (estimativa), para medir. Só registra; a mensagem segue igual (avisos da mãe etc. não mudam).
func (m *Manager) registraRetomadaFria(ctx context.Context, x store.Session) {
	desde, usd := cost.ColdResume(x.Model, x.ContextTokens, x.StoppedAt, cost.DefaultCacheTTLSeconds)
	if !cost.CacheFrio(desde, time.Now()) {
		return
	}
	d, _ := json.Marshal(map[string]any{"cache_frio_desde": desde, "context_tokens": x.ContextTokens, "custo_estimado_usd": usd})
	_ = m.st.AddEvent(ctx, x.ID, "retomada_cache_frio", string(d), store.Now())
}
