// Package search indexa o texto das conversas (plano 147): só o que o dono escreveu e a resposta final do agente em cada turno,
// lido do jsonl da sessão, mascarado e gravado no índice FTS5 (migration 9970). Nunca saída de ferramenta nem pensamento.
package search

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

const (
	// maxLinha: linha de jsonl acima disso (blob de requisição) é pulada sem carregar na memória.
	maxLinha = 8 << 20
	// maxTexto limita uma mensagem no índice (o resto do texto não entra; o jsonl continua sendo a fonte).
	maxTexto = 8000
)

// Msg é uma mensagem a indexar.
type Msg struct {
	Ord   int
	Role  string // "dono" | "agente"
	UUID  string
	Texto string
}

// Resultado de uma leitura: as mensagens e quantos bytes do início da entrada já podem ser dados como lidos.
type Resultado struct {
	Msgs      []Msg
	Consumido int64
}

type linha struct {
	Type        string `json:"type"`
	UUID        string `json:"uuid"`
	IsMeta      bool   `json:"isMeta"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// Extrair lê jsonl de r e devolve as mensagens a indexar, numeradas a partir de ordInicial+1. mask esconde segredos (nil = sem máscara).
//
// Resposta final: o último texto do agente antes da próxima mensagem do dono. Com o turno ainda aberto (final=false) ela fica
// retida e Consumido volta ao começo dela, para a próxima leitura decidir (se o agente seguir, aquele texto era intermediário).
// final=true (sessão parada ou encerrada) fecha o turno. Linha incompleta (gravação em curso) nunca é consumida.
func Extrair(r io.Reader, ordInicial int, final bool, mask func(string) string) Resultado {
	if mask == nil {
		mask = func(s string) string { return s }
	}
	br := bufio.NewReaderSize(r, 256<<10)
	var res Resultado
	ord := ordInicial
	var off int64 // fim da última linha completa lida
	var pend *Msg // resposta do agente do turno em curso
	var pendOff int64
	commit := func(m Msg) {
		ord++
		m.Ord = ord
		res.Msgs = append(res.Msgs, m)
	}
	for {
		ini := off
		bruto, tam, completa := lerLinha(br)
		off += int64(tam)
		if !completa { // fim do arquivo: a parte sem \n (gravação em curso) não conta
			off = ini
			break
		}
		if bruto == nil {
			continue // linha gigante pulada
		}
		b := bytes.TrimSpace(bruto)
		if len(b) == 0 || b[0] != '{' {
			continue
		}
		var l linha
		if json.Unmarshal(b, &l) != nil || l.IsMeta || l.IsSidechain {
			continue
		}
		switch l.Type {
		case "user":
			t := textoDoDono(l.Message.Content)
			if t == "" {
				continue // resultado de ferramenta ou comando de barra: não é fala do dono nem fecha o turno
			}
			if pend != nil {
				commit(*pend)
				pend = nil
			}
			commit(Msg{Role: "dono", UUID: l.UUID, Texto: limpar(t, mask)})
		case "assistant":
			if t := textoDoAgente(l.Message.Content); t != "" {
				pend = &Msg{Role: "agente", UUID: l.UUID, Texto: limpar(t, mask)}
				pendOff = ini
			}
		}
	}
	switch {
	case pend != nil && final:
		commit(*pend)
		res.Consumido = off
	case pend != nil:
		res.Consumido = pendOff
	default:
		res.Consumido = off
	}
	return res
}

// lerLinha devolve a linha com o \n e o tamanho total em bytes; completa=false se o arquivo acabou antes do \n.
// Linha acima de maxLinha vem com bruto=nil (é lida e descartada em pedaços, sem alocar o tamanho dela).
func lerLinha(br *bufio.Reader) (bruto []byte, tam int, completa bool) {
	var buf []byte
	for {
		frag, e := br.ReadSlice('\n')
		tam += len(frag)
		if tam <= maxLinha {
			buf = append(buf, frag...)
		}
		switch {
		case e == nil:
			if tam > maxLinha {
				return nil, tam, true
			}
			return buf, tam, true
		case errors.Is(e, bufio.ErrBufferFull):
			continue
		default:
			return nil, tam, false
		}
	}
}

func limpar(t string, mask func(string) string) string {
	t = strings.TrimSpace(mask(t))
	if len(t) > maxTexto {
		t = t[:maxTexto]
		for !utf8.ValidString(t) {
			t = t[:len(t)-1]
		}
	}
	return t
}

// textoDoDono extrai o que o dono digitou; "" para resultado de ferramenta, comando de barra, saída local e aviso de interrupção.
func textoDoDono(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return textoDeDono(s)
	}
	var blocos []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocos) != nil {
		return ""
	}
	var partes []string
	for _, b := range blocos {
		if b.Type != "text" {
			continue // tool_result, image...
		}
		if t := textoDeDono(b.Text); t != "" {
			partes = append(partes, t)
		}
	}
	return strings.Join(partes, "\n")
}

func textoDeDono(s string) string {
	t := strings.TrimSpace(s)
	if t == "" || strings.HasPrefix(t, "<command-") || strings.HasPrefix(t, "<local-command") || strings.HasPrefix(t, "[Request interrupted") {
		return ""
	}
	return t
}

// textoDoAgente junta os blocos de texto da resposta (ignora pensamento e uso de ferramenta).
func textoDoAgente(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var blocos []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocos) != nil {
		return ""
	}
	var partes []string
	for _, b := range blocos {
		if b.Type == "text" {
			if t := strings.TrimSpace(b.Text); t != "" {
				partes = append(partes, t)
			}
		}
	}
	return strings.Join(partes, "\n")
}

// Indexador alimenta o índice de forma incremental, sessão a sessão.
type Indexador struct {
	Store      *store.Store
	Mask       func(string) string        // varredura de segredo (session.MaskSecrets)
	Transcript func(store.Session) string // caminho do jsonl da sessão ("" = não tem)
}

// Indexar lê o que cresceu no jsonl da sessão desde a última vez e grava no índice. final=true quando a sessão não está no meio de um
// turno (parada, encerrada...). Só o agente Claude tem jsonl que o Podium lê; outras sessões são ignoradas sem erro.
func (ix *Indexador) Indexar(ctx context.Context, x store.Session, final bool) error {
	if x.Agent != api.AgentClaude || ix.Transcript == nil {
		return nil
	}
	path := ix.Transcript(x)
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil // arquivo sumiu: o que já foi indexado fica
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	cur, ok, err := ix.Store.GetConteudoCursor(ctx, x.ID)
	if err != nil {
		return err
	}
	reset := ok && (cur.Path != path || st.Size() < cur.Offset)
	if !ok || reset {
		cur = store.ConteudoCursor{Path: path}
	}
	if ok && !reset && st.Size() == cur.Offset {
		return nil // nada novo (e nenhuma resposta retida a decidir)
	}
	if _, err := f.Seek(cur.Offset, io.SeekStart); err != nil {
		return err
	}
	r := Extrair(f, cur.Ord, final, ix.Mask)
	if len(r.Msgs) == 0 && r.Consumido == 0 && !reset && ok {
		return nil
	}
	msgs := make([]store.ConteudoMsg, len(r.Msgs))
	for i, m := range r.Msgs {
		msgs[i] = store.ConteudoMsg{Ord: m.Ord, Role: m.Role, UUID: m.UUID, Texto: m.Texto}
	}
	if n := len(msgs); n > 0 {
		cur.Ord = msgs[n-1].Ord
	}
	cur.Offset += r.Consumido
	return ix.Store.PutConteudo(ctx, x.ID, cur, msgs, reset)
}
