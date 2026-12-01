package cost

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tc(ts string, p5, p7 any, extra string) string {
	j := func(v any) string {
		if v == nil {
			return "null"
		}
		return v.(string)
	}
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"limit_id":"codex","primary":%s,"secondary":%s%s}}}`, ts, j(p5), j(p7), extra) + "\n"
}

func janela(pct float64, min int, reset int64) string {
	return fmt.Sprintf(`{"used_percent":%v,"window_minutes":%d,"resets_at":%d}`, pct, min, reset)
}

func rollout(t *testing.T, home, name, conteudo string, mod time.Time) {
	t.Helper()
	d := filepath.Join(home, "sessions", "2026", "11", "29")
	os.MkdirAll(d, 0o755)
	p := filepath.Join(d, name)
	if err := os.WriteFile(p, []byte(conteudo), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(p, mod, mod)
}

func TestCotaCodexDosRollouts(t *testing.T) {
	now := time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC)
	f5 := now.Add(2 * time.Hour).Unix()
	f7 := now.Add(48 * time.Hour).Unix()
	pass := now.Add(-time.Hour).Unix()
	ruim := `{"type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":` + "\n" // linha inválida

	casos := []struct {
		nome   string
		arqs   map[string]string // nome -> conteúdo; mod = now - ordem alfabética invertida (z mais novo)
		ok     bool
		p5, p7 float64
		stale  bool
		at     string
	}{
		{"sem rate_limits", map[string]string{"rollout-a.jsonl": `{"type":"event_msg","payload":{"type":"token_count","info":null}}` + "\n"}, false, 0, 0, false, ""},
		{"só primary", map[string]string{"rollout-a.jsonl": tc("2026-11-29T14:00:00Z", janela(24, 300, f5), nil, "")}, true, 24, 0, false, "2026-11-29T14:00:00Z"},
		{"janela decidida por window_minutes, não pela posição", map[string]string{"rollout-a.jsonl": tc("2026-11-29T14:00:00Z", janela(40, 10080, f7), janela(24, 300, f5), "")}, true, 24, 40, false, "2026-11-29T14:00:00Z"},
		{"janela já resetada vale 0% e marca dado antigo", map[string]string{"rollout-a.jsonl": tc("2026-11-29T10:00:00Z", janela(80, 300, pass), janela(40, 10080, f7), "")}, true, 0, 40, true, "2026-11-29T10:00:00Z"},
		{"linha inválida e arquivo truncado: usa a última boa", map[string]string{"rollout-a.jsonl": tc("2026-11-29T13:00:00Z", janela(10, 300, f5), janela(20, 10080, f7), "") + ruim + `{"timestamp":"2026-11-29T14:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_`}, true, 10, 20, false, "2026-11-29T13:00:00Z"},
		{"várias sessões: a mais nova vence", map[string]string{
			"rollout-a.jsonl": tc("2026-11-29T09:00:00Z", janela(5, 300, f5), janela(6, 10080, f7), ""),
			"rollout-z.jsonl": tc("2026-11-29T14:30:00Z", janela(33, 300, f5), janela(44, 10080, f7), ""),
		}, true, 33, 44, false, "2026-11-29T14:30:00Z"},
		{"sessão nova sem leitura não esconde a leitura da antiga", map[string]string{
			"rollout-a.jsonl": tc("2026-11-29T09:00:00Z", janela(5, 300, f5), janela(6, 10080, f7), ""),
			"rollout-z.jsonl": `{"type":"session_meta","payload":{"id":"x"}}` + "\n",
		}, true, 5, 6, false, "2026-11-29T09:00:00Z"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			home := t.TempDir()
			names := make([]string, 0)
			for n := range c.arqs {
				names = append(names, n)
			}
			for _, n := range names {
				// z mais novo que a: mod cresce com a ordem alfabética
				rollout(t, home, n, c.arqs[n], now.Add(-time.Duration(100-int(n[len("rollout-")]-'a'))*time.Minute))
			}
			r, ok := ReadCodexQuota(home, now)
			if ok != c.ok {
				t.Fatalf("ok=%v, esperava %v", ok, c.ok)
			}
			if !ok {
				return
			}
			if r.Usage.FiveHour.UsedPct != c.p5 || r.Usage.SevenDay.UsedPct != c.p7 || r.Stale != c.stale || r.At.Format(time.RFC3339) != c.at {
				t.Fatalf("leitura %+v, esperava 5h=%v 7d=%v stale=%v at=%s", r, c.p5, c.p7, c.stale, c.at)
			}
			if c.stale && r.Usage.FiveHour.ResetsAt != nil {
				t.Fatalf("janela resetada não deve manter resets_at no passado")
			}
		})
	}
}

// Arquivo grande: só o fim é lido; a linha cortada no começo da leitura é ignorada.
func TestCotaCodexLeSoOFimDoArquivo(t *testing.T) {
	now := time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC)
	home := t.TempDir()
	f5 := now.Add(time.Hour).Unix()
	enchimento := strings.Repeat(`{"type":"response_item","payload":{"type":"message","x":"`+strings.Repeat("a", 900)+`"}}`+"\n", 700) // ~630 KB
	rollout(t, home, "rollout-a.jsonl", tc("2026-11-29T01:00:00Z", janela(99, 300, f5), nil, "")+enchimento+tc("2026-11-29T14:00:00Z", janela(7, 300, f5), nil, ""), now)
	r, ok := ReadCodexQuota(home, now)
	if !ok || r.Usage.FiveHour.UsedPct != 7 {
		t.Fatalf("esperava a leitura do fim (7%%): %+v %v", r, ok)
	}
}
