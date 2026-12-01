package store

import (
	"context"
	"encoding/json"
	"strings"
)

// LastReportedPR devolve o PR que a filha informou no relato mais recente que trouxe um (reportar_status pr=...). "" = nenhum.
// É o que ela DISSE; quem precisa de certeza confirma no gh.
func (s *Store) LastReportedPR(ctx context.Context, childID string) (string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM child_event WHERE child_id = ? AND kind = 'child_report' ORDER BY id DESC LIMIT 50`, childID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return "", err
		}
		var ev struct {
			Report *struct {
				PR string `json:"pr"`
			} `json:"report"`
		}
		if json.Unmarshal([]byte(data), &ev) == nil && ev.Report != nil && strings.TrimSpace(ev.Report.PR) != "" {
			return strings.TrimSpace(ev.Report.PR), nil
		}
	}
	return "", rows.Err()
}
