package cost

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
)

// nameAcc junta, durante a leitura de um arquivo, o que as transcrições dizem sobre o nome da sessão.
type nameAcc struct{ custom, ai, prompt string }

// names é o que um arquivo trouxe de nomes, por session_ref (um arquivo costuma ter uma sessão só).
type names struct {
	m          map[string]*nameAcc
	promptDone bool // 1º pedido já guardado (ou arquivo que não o tem): para de interpretar linhas de usuário
}

func (n *names) acc(ref string) *nameAcc {
	if n.m == nil {
		n.m = map[string]*nameAcc{}
	}
	a := n.m[ref]
	if a == nil {
		a = &nameAcc{}
		n.m[ref] = a
	}
	return a
}

var (
	markTitle = []byte(`-title"`)
	markUser  = []byte(`"type":"user"`)
)

const promptMax = 60

// scanClaude lê uma linha de transcrição do Claude atrás de nomes. Só interpreta JSON de linhas candidatas.
func (n *names) scanClaude(line []byte) {
	switch {
	case bytes.Contains(line, markTitle):
		var raw struct {
			Type        string `json:"type"`
			CustomTitle string `json:"customTitle"`
			AITitle     string `json:"aiTitle"`
			SessionID   string `json:"sessionId"`
		}
		if json.Unmarshal(line, &raw) != nil || raw.SessionID == "" {
			return
		}
		switch raw.Type {
		case "custom-title":
			if t := strings.TrimSpace(raw.CustomTitle); t != "" {
				n.acc(raw.SessionID).custom = t
			}
		case "ai-title":
			if t := strings.TrimSpace(raw.AITitle); t != "" {
				n.acc(raw.SessionID).ai = t
			}
		}
	case !n.promptDone && bytes.Contains(line, markUser):
		var d struct {
			Type        string `json:"type"`
			SessionID   string `json:"sessionId"`
			IsSidechain bool   `json:"isSidechain"`
			IsMeta      bool   `json:"isMeta"`
			Message     struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &d) != nil || d.Type != "user" || d.IsSidechain || d.IsMeta || d.SessionID == "" {
			return
		}
		if p := cleanPrompt(contentText(d.Message.Content)); p != "" {
			n.acc(d.SessionID).prompt = p
			n.promptDone = true
		}
	}
}

// scanCodex lê o 1º pedido do usuário no rollout do Codex (mensagem de papel user; as instruções do AGENTS.md e o
// contexto do ambiente não contam).
func (n *names) scanCodex(line []byte, ref string) {
	if n.promptDone || ref == "" || !bytes.Contains(line, []byte(`"role":"user"`)) {
		return
	}
	var d struct {
		Type    string `json:"type"`
		Payload struct {
			Type    string          `json:"type"`
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &d) != nil || d.Type != "response_item" || d.Payload.Type != "message" || d.Payload.Role != "user" {
		return
	}
	txt := contentText(d.Payload.Content)
	if strings.HasPrefix(strings.TrimSpace(txt), "# AGENTS.md") {
		return
	}
	if p := cleanPrompt(txt); p != "" {
		n.acc(ref).prompt = p
		n.promptDone = true
	}
}

// contentText devolve o texto de um content que é string ou lista de blocos (1º bloco de texto).
func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		for _, b := range blocks {
			if (b.Type == "text" || b.Type == "input_text") && strings.TrimSpace(b.Text) != "" {
				return b.Text
			}
		}
	}
	return ""
}

// cleanPrompt devolve o começo do pedido em uma linha (até promptMax caracteres) ou "" se for texto de sistema
// (começa com "<": caveat, system-reminder, comando, notificação de tarefa).
func cleanPrompt(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || strings.HasPrefix(s, "<") || strings.HasPrefix(s, "Caveat:") {
		return ""
	}
	r := []rune(s)
	if len(r) > promptMax {
		return strings.TrimSpace(string(r[:promptMax])) + "…"
	}
	return s
}

// flush grava os nomes achados: custom/ai valem o último visto; o 1º pedido só entra se ainda não houver um.
func (n *names) flush(tx *sql.Tx) error {
	for ref, a := range n.m {
		if a.custom == "" && a.ai == "" && a.prompt == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO cost_name(session_ref,custom,ai,prompt) VALUES (?,?,?,?)
			ON CONFLICT(session_ref) DO UPDATE SET
			  custom=CASE WHEN excluded.custom<>'' THEN excluded.custom ELSE cost_name.custom END,
			  ai=CASE WHEN excluded.ai<>'' THEN excluded.ai ELSE cost_name.ai END,
			  prompt=CASE WHEN cost_name.prompt='' THEN excluded.prompt ELSE cost_name.prompt END`,
			ref, a.custom, a.ai, a.prompt); err != nil {
			return err
		}
	}
	return nil
}

// newNames prepara a leitura de nomes de um arquivo: sem pedido a procurar se a sessão do arquivo já o tem no banco
// (a leitura é incremental) ou se é transcrição de subagente (agent-*.jsonl).
func newNames(db *sql.DB, path, agent string) *names {
	n := &names{}
	base := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if agent == "claude" {
		if strings.HasPrefix(base, "agent-") {
			n.promptDone = true
			return n
		}
		var p string
		if err := db.QueryRow(`SELECT prompt FROM cost_name WHERE session_ref=?`, base).Scan(&p); err == nil && p != "" {
			n.promptDone = true
		}
	}
	return n
}
