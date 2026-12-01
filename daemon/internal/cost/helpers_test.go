package cost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "mesa.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func prices(t *testing.T) *Prices {
	t.Helper()
	p, err := DefaultPrices()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func write(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendRaw(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

// claudeMsg monta uma linha de transcrição do Claude.
func claudeMsg(uuid, sess, ts, model string, in, out, cr, w5, w1 int, side bool) string {
	sc := "false"
	if side {
		sc = "true"
	}
	return `{"type":"assistant","uuid":"` + uuid + `","sessionId":"` + sess + `","timestamp":"` + ts + `","cwd":"/p/a","isSidechain":` + sc +
		`,"message":{"model":"` + model + `","usage":{"input_tokens":` + itoa(in) + `,"output_tokens":` + itoa(out) +
		`,"cache_read_input_tokens":` + itoa(cr) + `,"cache_creation_input_tokens":` + itoa(w5+w1) +
		`,"cache_creation":{"ephemeral_5m_input_tokens":` + itoa(w5) + `,"ephemeral_1h_input_tokens":` + itoa(w1) + `}}}}`
}

// claudeMsgReq é como claudeMsg, mas com message.id e requestId: o Claude grava uma linha por bloco da resposta,
// cada uma com uuid próprio e a mesma (message.id, requestId).
func claudeMsgReq(uuid, msgID, reqID, sess, ts, model string, in, out, cr, w5, w1 int) string {
	l := claudeMsg(uuid, sess, ts, model, in, out, cr, w5, w1, false)
	l = strings.Replace(l, `"message":{`, `"message":{"id":"`+msgID+`",`, 1)
	return strings.Replace(l, `"uuid":"`+uuid+`",`, `"uuid":"`+uuid+`","requestId":"`+reqID+`",`, 1)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func one(t *testing.T, s *Store, q string, args ...any) float64 {
	t.Helper()
	var v float64
	if err := s.DB.QueryRow(q, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}
