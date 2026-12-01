package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// maxTranscriptRead limita quanto do arquivo de sessão do agente é lido (o final dele).
const maxTranscriptRead = 8 << 20

// ConversationText lê o arquivo de sessão do Claude (jsonl) e devolve a conversa em texto: o que o
// dono pediu, o que o agente respondeu e o nome das ferramentas usadas. Pensamento e resultado de
// ferramenta ficam de fora. Segredos são mascarados. É a leitura confiável do que a executora fez;
// a tela do terminal é só repintura.
func ConversationText(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > maxTranscriptRead {
		if _, err := f.Seek(st.Size()-maxTranscriptRead, io.SeekStart); err != nil {
			return "", err
		}
	}
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue // inclui a primeira linha cortada pelo Seek
		}
		var o struct {
			Type    string `json:"type"`
			IsMeta  bool   `json:"isMeta"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &o) != nil || o.IsMeta {
			continue
		}
		who := map[string]string{"user": "Pedido", "assistant": "Agente"}[o.Type]
		if who == "" {
			continue
		}
		var s string
		if json.Unmarshal(o.Message.Content, &s) == nil {
			if t := strings.TrimSpace(s); t != "" && o.Type == "user" {
				out = append(out, who+": "+t)
			}
			continue
		}
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Name string `json:"name"`
		}
		if json.Unmarshal(o.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if t := strings.TrimSpace(b.Text); t != "" {
					out = append(out, who+": "+t)
				}
			case "tool_use":
				out = append(out, fmt.Sprintf("[ferramenta: %s]", b.Name))
			}
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return MaskSecrets(strings.Join(out, "\n")), nil
}
