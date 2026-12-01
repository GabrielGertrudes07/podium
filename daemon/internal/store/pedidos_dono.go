package store

import (
	"context"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// PendingOwnerKinds (plano 19) devolve os tipos (sem repetir, na ordem de criação) dos itens pendentes da sessão que prendem uma
// ferramenta dela à espera do dono sem passar por hook (api.QueueKindsPrendemSessao). Vazio = nada prende a sessão.
func (s *Store) PendingOwnerKinds(ctx context.Context, sessionID string) ([]string, error) {
	ks := api.QueueKindsPrendemSessao
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ks)), ",")
	args := []any{sessionID}
	for _, k := range ks {
		args = append(args, k)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT kind FROM queue_item WHERE session_id=? AND status='pendente' AND kind IN (`+marks+`) ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	seen := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out, rows.Err()
}
