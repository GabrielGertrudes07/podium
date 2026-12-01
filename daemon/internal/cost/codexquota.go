package cost

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Limites da leitura local da cota do Codex: só os rollouts mais novos e só o fim de cada arquivo.
const (
	codexMaxArquivos = 20
	codexMaxBytes    = 512 << 10
)

// CodexReading é a cota da conta Codex lida do rollout mais recente.
type CodexReading struct {
	Usage QuotaUsage
	At    time.Time // quando o Codex gravou a leitura (idade do dado)
	Stale bool      // alguma janela já reiniciou desde a leitura: vale 0% (dado antigo)
}

type codexJanela struct {
	UsedPct       float64 `json:"used_percent"`
	WindowMinutes int     `json:"window_minutes"`
	ResetsAt      int64   `json:"resets_at"`
}

type codexLinha struct {
	Timestamp string `json:"timestamp"`
	Payload   struct {
		Type       string `json:"type"`
		RateLimits *struct {
			Primary   *codexJanela `json:"primary"`
			Secondary *codexJanela `json:"secondary"`
		} `json:"rate_limits"`
	} `json:"payload"`
}

// ReadCodexQuota acha o `rate_limits` mais recente nos rollouts de CODEX_HOME (padrão ~/.codex).
// Sem rede e sem segredo. ok=false: nenhum rollout tem leitura de cota.
// A janela é decidida por window_minutes (≤ 600 → 5 h; ≥ 7000 → 7 d), nunca pela posição.
func ReadCodexQuota(home string, now time.Time) (CodexReading, bool) {
	if home == "" {
		d, err := os.UserHomeDir()
		if err != nil {
			return CodexReading{}, false
		}
		home = filepath.Join(d, ".codex")
	}
	m, _ := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*.jsonl"))
	type arq struct {
		p   string
		mod time.Time
	}
	var fs []arq
	for _, p := range m {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			fs = append(fs, arq{p, fi.ModTime()})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].mod.After(fs[j].mod) })
	if len(fs) > codexMaxArquivos {
		fs = fs[:codexMaxArquivos]
	}
	var best CodexReading
	found := false
	for _, f := range fs {
		if found && !f.mod.After(best.At) {
			break // os demais são mais antigos que a leitura já achada
		}
		if r, ok := codexUltimaLeitura(f.p, f.mod); ok && (!found || r.At.After(best.At)) {
			best, found = r, true
		}
	}
	if !found {
		return CodexReading{}, false
	}
	for _, w := range []*Janela{&best.Usage.FiveHour, &best.Usage.SevenDay} {
		if w.ResetsAt != nil && !w.ResetsAt.After(now) {
			w.UsedPct, w.ResetsAt = 0, nil
			best.Stale = true
		}
	}
	return best, true
}

// codexUltimaLeitura lê o fim do arquivo e devolve a última linha token_count com rate_limits válido.
func codexUltimaLeitura(path string, mod time.Time) (CodexReading, bool) {
	f, err := os.Open(path)
	if err != nil {
		return CodexReading{}, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return CodexReading{}, false
	}
	off := int64(0)
	if fi.Size() > codexMaxBytes {
		off = fi.Size() - codexMaxBytes
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return CodexReading{}, false
	}
	var last CodexReading
	ok := false
	br := bufio.NewReaderSize(f, 64<<10)
	first := off > 0 // a 1ª linha lida pode estar cortada no meio
	for {
		raw, err := br.ReadBytes('\n')
		if len(raw) > 0 && !first && bytes.Contains(raw, []byte(`"rate_limits"`)) {
			if r, good := codexParse(raw, mod); good {
				last, ok = r, true
			}
		}
		first = false
		if err != nil {
			break
		}
	}
	return last, ok
}

func codexParse(raw []byte, mod time.Time) (CodexReading, bool) {
	var l codexLinha
	if json.Unmarshal(raw, &l) != nil || l.Payload.Type != "token_count" || l.Payload.RateLimits == nil {
		return CodexReading{}, false
	}
	r := CodexReading{At: mod}
	if t, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil {
		r.At = t
	}
	got := false
	for _, w := range []*codexJanela{l.Payload.RateLimits.Primary, l.Payload.RateLimits.Secondary} {
		if w == nil {
			continue
		}
		j := Janela{UsedPct: w.UsedPct}
		if w.ResetsAt > 0 {
			t := time.Unix(w.ResetsAt, 0).UTC()
			j.ResetsAt = &t
		}
		switch {
		case w.WindowMinutes > 0 && w.WindowMinutes <= 600:
			r.Usage.FiveHour, got = j, true
		case w.WindowMinutes >= 7000:
			r.Usage.SevenDay, got = j, true
		}
	}
	return r, got
}
