package accounts

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

// fetcherSem5h imita o provedor quando a janela de 5 h não está ativa (sem uso nas últimas 5 h): 5h sem resets_at, 7d normal.
type fetcherSem5h struct{}

func (fetcherSem5h) Fetch(context.Context, string) (cost.QuotaUsage, error) {
	r7 := t0.Add(48 * time.Hour)
	return cost.QuotaUsage{FiveHour: cost.Janela{UsedPct: 0}, SevenDay: cost.Janela{UsedPct: 12, ResetsAt: &r7}}, nil
}

// Plano 80, item 3 (conta-c): leitura BOA com a janela de 5 h sem horário de reinício. O contrato vazava 1970-01-01T00:00:00Z em
// window_5h.resets_at; o contrato manda null (campo ausente de valor é null, nunca uma data inventada).
func TestJanelaSemHorarioDeReinicioSaiNullNoJSON(t *testing.T) {
	s, _ := newSvc(t, fetcherSem5h{}, map[string]Entry{"g2": {Name: "g2", ClaudeConfigDir: "/contas/g2"}})
	a := byID(s.List(ctx()))["g2"]
	if a.Quota != api.QuotaOK {
		t.Fatalf("a leitura é boa: %+v", a)
	}
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var j struct {
		W5 struct {
			Reset *string `json:"resets_at"`
		} `json:"window_5h"`
		W7 struct {
			Reset *string `json:"resets_at"`
		} `json:"window_7d"`
	}
	if err := json.Unmarshal(b, &j); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"window_5h":{"used_pct":0,"resets_at":null}`) || j.W5.Reset != nil {
		t.Fatalf("window_5h.resets_at deveria ser null: %s", b)
	}
	if j.W7.Reset == nil || *j.W7.Reset != "2026-11-30T15:00:00Z" {
		t.Fatalf("window_7d deveria manter o horário: %s", b)
	}
}

// Conta sem leitura nenhuma (nunca houve): as duas janelas saem null; updated_at segue a convenção documentada (1970 = sem leitura).
func TestContaSemLeituraSaiComJanelasNull(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	s, _ := newSvc(t, &fakeFetcher{}, map[string]Entry{"cx": {Name: "cx", Provider: api.ProviderOpenAI, CodexHome: dir}})
	b, _ := json.Marshal(byID(s.List(ctx()))["cx"])
	if strings.Contains(string(b), `"resets_at":"1970`) || !strings.Contains(string(b), `"window_7d":{"used_pct":0,"resets_at":null}`) {
		t.Fatalf("sem leitura: janelas deveriam ser null: %s", b)
	}
}
