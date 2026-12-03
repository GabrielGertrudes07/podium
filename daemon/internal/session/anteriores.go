package session

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// anterioresMax limita a cadeia (e protege de ciclo no banco): ninguém troca de sessão 50 vezes na mesma conversa.
const anterioresMax = 50

// Anteriores (plano 199) devolve a cadeia de sessões que id continua (renewed_from encadeado), da mais antiga para a mais próxima.
// SÓ LEITURA do banco e do arquivo de transcrição: não escreve em sessão nenhuma e não manda nada ao agente (o resumo de retomada
// da rotação é outro caminho, rotacao.go). Elo cuja sessão sumiu do banco entra com disponivel=false e encerra a cadeia.
func (m *Manager) Anteriores(ctx context.Context, id string) ([]api.SessionAnterior, error) {
	cur, err := m.st.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	var rev []api.SessionAnterior // da mais próxima para a mais antiga
	vistos := map[string]bool{cur.ID: true}
	for cur.RenewedFrom != nil && len(rev) < anterioresMax {
		prevID := *cur.RenewedFrom
		if vistos[prevID] {
			break
		}
		vistos[prevID] = true
		it := api.SessionAnterior{ID: prevID, ParaID: cur.ID, ParaTitle: cur.Title, TrocouEm: cur.CreatedAt, Motivo: api.TrocaRenovada}
		prev, err := m.st.GetSession(ctx, prevID)
		if errors.Is(err, store.ErrNotFound) {
			rev = append(rev, it) // sumiu: o divisor aparece, o histórico não
			break
		}
		if err != nil {
			return nil, err
		}
		it.Title = prev.Title
		if strings.HasPrefix(prev.EndReason, motivoRotacao) {
			it.Motivo = api.TrocaContexto
		}
		it.Disponivel = m.transcricaoLegivel(prev)
		rev = append(rev, it)
		cur = prev
	}
	out := make([]api.SessionAnterior, 0, len(rev))
	for i := len(rev) - 1; i >= 0; i-- {
		out = append(out, rev[i])
	}
	return out, nil
}

// transcricaoLegivel diz se ChatHistoryEnded consegue ler a conversa de x (chat do Claude com o arquivo de sessão no disco).
func (m *Manager) transcricaoLegivel(x store.Session) bool {
	if x.Mode != api.ModeChat || m.opt.Transcript == nil || x.Agent != api.AgentClaude {
		return false
	}
	p := m.opt.Transcript(x)
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}
