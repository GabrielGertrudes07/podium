package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const subMeta = `{"agentType":"general-purpose","description":"Revisar o PR","toolUseId":"toolu_ABC123","finished":%s}`

func escreverSub(t *testing.T, dir, aid, finished, jsonl string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	meta := strings.Replace(subMeta, "%s", finished, 1)
	if err := os.WriteFile(filepath.Join(dir, "agent-"+aid+".meta.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent-"+aid+".jsonl"), []byte(jsonl), 0o600); err != nil {
		t.Fatal(err)
	}
}

func precoFixo(model string, in, out, cr, w5, w1 int64) (float64, bool) {
	return float64(in+out) / 1000, model == "claude-opus-5-5"
}

// jsonl escrito à mão: dois blocos da mesma mensagem (mesmo id) contam o uso uma vez.
const subJSONL = `{"type":"user","isSidechain":true,"message":{"role":"user","content":"prompt do pai"}}
{"type":"assistant","requestId":"r1","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"git diff --stat TOKEN=abcdef123456789"}}],"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":100,"cache_creation_input_tokens":7}}}
{"type":"assistant","requestId":"r1","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"t2","name":"Read","input":{"file_path":"/x/y.go","limit":50}}],"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":100,"cache_creation_input_tokens":7}}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"conteudo do arquivo secreto"}]}}
{"type":"assistant","requestId":"r2","message":{"id":"m2","model":"claude-opus-5-5","content":[{"type":"text","text":"Achado: senha=supersecreta123 vazou. ` + "FIM" + `"}],"usage":{"input_tokens":20,"output_tokens":9,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}
`

func TestLerSubagente(t *testing.T) {
	longa := strings.Repeat("é", MaxSubagenteResposta) // 2 bytes por letra: o corte tem de respeitar UTF-8
	dir := filepath.Join(t.TempDir(), "subagents")

	t.Run("ferramentas, resposta, segredo e uso sem dupla contagem", func(t *testing.T) {
		escreverSub(t, dir, "aaaa1111", "true", subJSONL)
		got, err := LerSubagente(dir, "toolu_ABC123", precoFixo)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Ferramentas) != 2 || got.Ferramentas[0].Name != "Bash" || got.Ferramentas[1].Resumo != "/x/y.go" || !got.Ferramentas[0].Falhou {
			t.Fatalf("ferramentas = %+v", got.Ferramentas)
		}
		if strings.Contains(got.Ferramentas[0].Resumo, "abcdef123456789") {
			t.Fatalf("segredo no resumo: %q", got.Ferramentas[0].Resumo)
		}
		if strings.Contains(got.Resposta, "supersecreta123") || !strings.Contains(got.Resposta, "Achado") {
			t.Fatalf("resposta = %q", got.Resposta)
		}
		if got.TokensIn != 30 || got.TokensOut != 14 || got.CacheRead != 100 || got.CacheWrite != 7 {
			t.Fatalf("uso = %+v", got)
		}
		if got.CostUSD != 0.044 || !got.Terminou || !got.ParteDoCusto || got.Tipo != "general-purpose" {
			t.Fatalf("custo/estado = %+v", got)
		}
	})
	t.Run("arquivo parcial: linha cortada no fim e subagente rodando", func(t *testing.T) {
		escreverSub(t, dir, "aaaa1111", "false", subJSONL+`{"type":"assistant","requestId":"r3","message":{"id":"m3","content":[{"type":"te`)
		got, err := LerSubagente(dir, "toolu_ABC123", nil)
		if err != nil || got.Terminou || len(got.Ferramentas) != 2 || got.CostUSD != 0 {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	})
	t.Run("resposta cortada no teto sem quebrar UTF-8", func(t *testing.T) {
		escreverSub(t, dir, "aaaa1111", "true", `{"type":"assistant","requestId":"r","message":{"id":"m","content":[{"type":"text","text":"`+longa+`"}]}}`+"\n")
		got, err := LerSubagente(dir, "toolu_ABC123", nil)
		if err != nil || !got.Cortada || len(got.Resposta) > MaxSubagenteResposta+4 || !strings.HasSuffix(got.Resposta, "…") {
			t.Fatalf("cortada=%v len=%d err=%v", got.Cortada, len(got.Resposta), err)
		}
	})
	t.Run("tool_use_id desconhecido ou malformado", func(t *testing.T) {
		if _, err := LerSubagente(dir, "toolu_OUTRO", nil); err != ErrSubagenteNaoEncontrado {
			t.Fatalf("err = %v", err)
		}
		for _, ruim := range []string{"../../etc/passwd", "a/b", "", "x y"} {
			if _, err := LerSubagente(dir, ruim, nil); err == nil || err == ErrSubagenteNaoEncontrado {
				t.Fatalf("%q devia ser inválido, err = %v", ruim, err)
			}
		}
	})
	t.Run("jsonl que é link para fora da pasta é recusado", func(t *testing.T) {
		d2 := filepath.Join(t.TempDir(), "subagents")
		escreverSub(t, d2, "bbbb2222", "true", "")
		fora := filepath.Join(t.TempDir(), "segredo.jsonl")
		if err := os.WriteFile(fora, []byte(subJSONL), 0o600); err != nil {
			t.Fatal(err)
		}
		jp := filepath.Join(d2, "agent-bbbb2222.jsonl")
		os.Remove(jp)
		if err := os.Symlink(fora, jp); err != nil {
			t.Skip("sem symlink")
		}
		if _, err := LerSubagente(d2, "toolu_ABC123", nil); err != ErrSubagenteNaoEncontrado {
			t.Fatalf("link para fora: err = %v", err)
		}
	})
	t.Run("agentId com traversal no nome do meta é ignorado", func(t *testing.T) {
		d3 := filepath.Join(t.TempDir(), "subagents")
		escreverSub(t, d3, "bb..cc", "true", subJSONL)
		if _, err := LerSubagente(d3, "toolu_ABC123", nil); err != ErrSubagenteNaoEncontrado {
			t.Fatalf("err = %v", err)
		}
	})
}
