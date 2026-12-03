package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 151: o subagente (ferramenta Task/Agent) do Claude grava a transcrição própria em
//
//	<pasta do projeto>/<id da conversa>/subagents/agent-<agentId>.jsonl  (+ agent-<agentId>.meta.json com "toolUseId")
//
// O toolUseId do meta é o id do tool_use Task/Agent na conversa-mãe: é assim que a linha "Subagente" do chat acha o arquivo.
// Só leitura; o caminho nasce do Transcript da sessão e de ids validados por regex.

const (
	// MaxSubagenteResposta é o teto (bytes) da resposta final devolvida.
	MaxSubagenteResposta = 4 << 10
	// MaxSubagenteArquivo é o teto de bytes lidos do jsonl do subagente.
	MaxSubagenteArquivo = 32 << 20
	maxSubagenteFerr    = 200 // ferramentas listadas
	maxSubagenteResumo  = 120
)

var (
	reToolUseID = regexp.MustCompile(`^[A-Za-z0-9_-]{4,100}$`)
	reAgentID   = regexp.MustCompile(`^[A-Za-z0-9]{4,64}$`)
)

// ErrSubagenteNaoEncontrado: sem transcrição de subagente para esse tool_use_id (sessão Codex, arquivo ausente, versão antiga).
var ErrSubagenteNaoEncontrado = errors.New("subagente sem transcrição")

type subagenteMeta struct {
	AgentType   string `json:"agentType"`
	Description string `json:"description"`
	ToolUseID   string `json:"toolUseId"`
	Finished    bool   `json:"finished"`
}

// Subagente devolve o que o subagente do Task `toolUseID` da sessão `id` fez.
func (m *Manager) Subagente(ctx context.Context, id, toolUseID string) (api.Subagente, error) {
	if !reToolUseID.MatchString(toolUseID) {
		return api.Subagente{}, &InvalidError{"tool_use_id inválido"}
	}
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.Subagente{}, err
	}
	if s.Agent != api.AgentClaude {
		return api.Subagente{}, ErrSubagenteNaoEncontrado
	}
	if m.opt.Transcript == nil {
		return api.Subagente{}, ErrSubagenteNaoEncontrado
	}
	t := m.opt.Transcript(s)
	if t == "" {
		return api.Subagente{}, ErrSubagenteNaoEncontrado
	}
	return LerSubagente(strings.TrimSuffix(t, ".jsonl")+string(filepath.Separator)+"subagents", toolUseID, m.opt.PrecoSubagente)
}

// LerSubagente procura em `dir` (a pasta subagents/) o agente cujo meta tem toolUseId e lê o jsonl dele.
func LerSubagente(dir, toolUseID string, preco func(model string, in, out, cacheRead, w5, w1 int64) (float64, bool)) (api.Subagente, error) {
	if !reToolUseID.MatchString(toolUseID) {
		return api.Subagente{}, &InvalidError{"tool_use_id inválido"}
	}
	metas, _ := filepath.Glob(filepath.Join(dir, "agent-*.meta.json"))
	for _, mp := range metas {
		base := filepath.Base(mp)
		aid := strings.TrimSuffix(strings.TrimPrefix(base, "agent-"), ".meta.json")
		if !reAgentID.MatchString(aid) {
			continue
		}
		var meta subagenteMeta
		b, err := lerArquivoSeguro(dir, mp, 64<<10)
		if err != nil || json.Unmarshal(b, &meta) != nil || meta.ToolUseID != toolUseID {
			continue
		}
		jp := filepath.Join(dir, "agent-"+aid+".jsonl")
		f, err := abrirSeguro(dir, jp)
		if err != nil {
			return api.Subagente{}, ErrSubagenteNaoEncontrado
		}
		defer f.Close()
		out := api.Subagente{ToolUseID: toolUseID, AgentID: aid, Tipo: meta.AgentType, Descricao: MaskSecrets(meta.Description),
			Terminou: meta.Finished, Ferramentas: []api.SubagenteFerramenta{}, ParteDoCusto: true}
		lerJSONLSubagente(io.LimitReader(f, MaxSubagenteArquivo), &out, preco)
		return out, nil
	}
	return api.Subagente{}, ErrSubagenteNaoEncontrado
}

// abrirSeguro abre `p` só se for arquivo comum (não link) cujo caminho real fica dentro de `dir`.
func abrirSeguro(dir, p string) (*os.File, error) {
	rd, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	rp, err := filepath.EvalSymlinks(p)
	if err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(rd, rp); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, errors.New("caminho fora da pasta do subagente")
	}
	if fi, err := os.Stat(rp); err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New("não é arquivo comum")
	}
	return os.Open(rp)
}

func lerArquivoSeguro(dir, p string, max int64) ([]byte, error) {
	f, err := abrirSeguro(dir, p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, max))
}

// resumoFerramenta é o resumo curto do input: comando, caminho ou padrão, nunca o conteúdo lido/escrito.
func resumoFerramenta(name string, input json.RawMessage) string {
	var in map[string]json.RawMessage
	if json.Unmarshal(input, &in) != nil {
		return ""
	}
	str := func(k string) string {
		var s string
		_ = json.Unmarshal(in[k], &s)
		return s
	}
	var r string
	switch name {
	case "Bash":
		r = str("command")
	case "Read", "Write", "Edit", "MultiEdit", "NotebookEdit":
		r = str("file_path")
	case "Grep", "Glob":
		r = str("pattern")
	case "WebFetch":
		r = str("url")
	case "WebSearch":
		r = str("query")
	case "Task", "Agent":
		r = str("description")
	default:
		for _, k := range []string{"description", "file_path", "path", "command", "query", "url"} {
			if r = str(k); r != "" {
				break
			}
		}
	}
	r = strings.Join(strings.Fields(r), " ")
	if utf8.RuneCountInString(r) > maxSubagenteResumo {
		r = string([]rune(r)[:maxSubagenteResumo]) + "…"
	}
	return MaskSecrets(r)
}

func cortarUTF8(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	s = s[:max]
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s + "…", true
}

// lerJSONLSubagente alimenta `out` com ferramentas, resposta final e uso. Tolera arquivo parcial (subagente rodando).
func lerJSONLSubagente(r io.Reader, out *api.Subagente, preco func(model string, in, o, cr, w5, w1 int64) (float64, bool)) {
	type uso struct{ in, out, cr, w5, w1 int64 }
	vistas := map[string]bool{}
	ferrIdx := map[string]int{} // tool_use id -> índice em out.Ferramentas
	br := bufio.NewReaderSize(r, 64<<10)
	var ultimoTexto string
	modelos := map[string]uso{}
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 && bytes.HasPrefix(bytes.TrimSpace(line), []byte("{")) &&
			(bytes.Contains(line, []byte(`"type":"assistant"`)) || bytes.Contains(line, []byte(`"tool_result"`))) {
			var o struct {
				Type      string `json:"type"`
				RequestID string `json:"requestId"`
				Message   struct {
					ID      string          `json:"id"`
					Model   string          `json:"model"`
					Content json.RawMessage `json:"content"`
					Usage   *struct {
						In  int64 `json:"input_tokens"`
						Out int64 `json:"output_tokens"`
						CR  int64 `json:"cache_read_input_tokens"`
						CW  int64 `json:"cache_creation_input_tokens"`
						CC  *struct {
							H1 int64 `json:"ephemeral_1h_input_tokens"`
							M5 int64 `json:"ephemeral_5m_input_tokens"`
						} `json:"cache_creation"`
					} `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &o) == nil {
				var blocos []struct {
					Type      string          `json:"type"`
					ID        string          `json:"id"`
					Name      string          `json:"name"`
					Text      string          `json:"text"`
					Input     json.RawMessage `json:"input"`
					ToolUseID string          `json:"tool_use_id"`
					IsError   bool            `json:"is_error"`
				}
				_ = json.Unmarshal(o.Message.Content, &blocos) // content string (prompt) não interessa
				switch o.Type {
				case "assistant":
					chave := o.Message.ID + ":" + o.RequestID
					if u := o.Message.Usage; u != nil && o.Message.ID != "" && !vistas[chave] {
						vistas[chave] = true // uma linha por bloco, mesmo message.id: conta o uso uma vez
						w5, w1 := u.CW, int64(0)
						if u.CC != nil {
							w5, w1 = u.CC.M5, u.CC.H1
						}
						a := modelos[o.Message.Model]
						a.in += u.In
						a.out += u.Out
						a.cr += u.CR
						a.w5 += w5
						a.w1 += w1
						modelos[o.Message.Model] = a
						if out.Modelo == "" {
							out.Modelo = o.Message.Model
						}
					}
					for _, b := range blocos {
						switch b.Type {
						case "tool_use":
							if len(out.Ferramentas) < maxSubagenteFerr {
								ferrIdx[b.ID] = len(out.Ferramentas)
								out.Ferramentas = append(out.Ferramentas, api.SubagenteFerramenta{
									Name: b.Name, Resumo: resumoFerramenta(b.Name, b.Input), Ordem: len(out.Ferramentas) + 1})
							}
						case "text":
							if strings.TrimSpace(b.Text) != "" {
								ultimoTexto = b.Text
							}
						}
					}
				case "user":
					for _, b := range blocos {
						if b.Type == "tool_result" && b.IsError {
							if i, ok := ferrIdx[b.ToolUseID]; ok {
								out.Ferramentas[i].Falhou = true
							}
						}
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	for model, u := range modelos {
		out.TokensIn += u.in
		out.TokensOut += u.out
		out.CacheRead += u.cr
		out.CacheWrite += u.w5 + u.w1
		if preco != nil {
			if c, ok := preco(model, u.in, u.out, u.cr, u.w5, u.w1); ok {
				out.CostUSD += c
			}
		}
	}
	out.Resposta, out.Cortada = cortarUTF8(MaskSecrets(ultimoTexto), MaxSubagenteResposta)
}
