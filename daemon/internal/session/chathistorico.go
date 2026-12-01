package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 67f: o jsonl do claude é a fonte da verdade da conversa (Q2). O anel do ChatRunner vive em memória e nasce vazio a cada
// processo; sem isto, depois de reinício do daemon, Mover, Retomar, Renovar ou troca de modo o chat abria em branco. Aqui o
// anel é semeado com o que o jsonl já tem, ANTES de o processo novo falar, e o seq segue contíguo dali em diante.

// historicoMaxBytes limita a leitura ao fim do arquivo (jsonl de sessão longa passa de centenas de MB por causa dos blobs de
// requisição); o anel guarda no máximo ~2.000 eventos de qualquer jeito.
const historicoMaxBytes = 16 << 20

type linhaTranscript struct {
	Type        string          `json:"type"`
	IsSidechain bool            `json:"isSidechain"`
	IsMeta      bool            `json:"isMeta"`
	Message     json.RawMessage `json:"message"`
}

// semear lê o arquivo de sessão do claude e emite no anel os eventos da conversa (mensagens, ferramentas e fim de turno).
// Roda antes de qualquer goroutine do runner (sem concorrência) e nunca falha: arquivo ausente ou ilegível = chat vazio.
// Limites assumidos: sem artifacts de turnos antigos (o cartão nasce só de Write/Edit novos), sem custo por turno, sem
// pedidos pendentes (o que estava pendente morreu com o processo antigo).
func (r *ChatRunner) semear(path string) {
	if path == "" {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > historicoMaxBytes {
		if _, err := f.Seek(st.Size()-historicoMaxBytes, io.SeekStart); err != nil {
			return
		}
		br := bufio.NewReader(f)
		_, _ = br.ReadBytes('\n') // descarta a linha cortada ao meio
		r.semearDe(io.LimitReader(br, historicoMaxBytes))
		return
	}
	r.semearDe(io.LimitReader(f, historicoMaxBytes)) // origem viva (fork) continua crescendo: não passa do teto
}

func (r *ChatRunner) semearDe(rd io.Reader) {
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	r.mu.Lock()
	defer r.mu.Unlock()
	for sc.Scan() {
		raw := sc.Bytes()
		if len(raw) == 0 || raw[0] != '{' {
			continue
		}
		var l linhaTranscript
		if json.Unmarshal(raw, &l) != nil || l.IsSidechain || l.IsMeta {
			continue
		}
		switch l.Type {
		case "assistant":
			r.semearAssistente(l.Message)
		case "user":
			r.semearUsuario(l.Message)
		}
	}
	r.fecharTurnoSemeadoLocked()
	r.semeados = r.seq
}

func (r *ChatRunner) semearAssistente(msg json.RawMessage) {
	var texts []api.ChatBlock
	for _, b := range parseBlocks(msg) {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				texts = append(texts, api.ChatBlock{Type: api.BlockText, Text: MaskSecrets(b.Text)})
			}
		case "tool_use":
			r.beginTurnSemeadoLocked()
			if len(texts) > 0 {
				r.emitLocked(api.ChatEvent{Kind: api.ChatMessage, Role: "assistant", Blocks: texts})
				texts = nil
			}
			in := shrinkInput(b.Input, maxCampoEntrada)
			r.tools[b.ID] = &chatTool{name: b.Name, input: in}
			r.emitLocked(api.ChatEvent{Kind: api.ChatTool, Tool: &api.ChatToolEvent{ID: b.ID, Name: b.Name, Input: in, Status: api.ToolRunning}})
		}
	}
	if len(texts) > 0 {
		r.beginTurnSemeadoLocked()
		r.emitLocked(api.ChatEvent{Kind: api.ChatMessage, Role: "assistant", Blocks: texts})
	}
}

func (r *ChatRunner) semearUsuario(msg json.RawMessage) {
	var texts []api.ChatBlock
	for _, b := range parseBlocks(msg) {
		switch b.Type {
		case "tool_result":
			out, trunc := textoDeResultado(b.Content)
			out, cut := cortaChat(MaskSecrets(out), maxSaidaFerramenta)
			ev := &api.ChatToolEvent{ID: b.ToolUseID, Status: api.ToolOK, Output: out, Truncated: trunc || cut}
			if b.IsError {
				ev.Status = api.ToolError
			}
			if t := r.tools[b.ToolUseID]; t != nil {
				ev.Name, ev.Input = t.name, t.input
				delete(r.tools, b.ToolUseID)
			}
			r.beginTurnSemeadoLocked()
			r.emitLocked(api.ChatEvent{Kind: api.ChatTool, Tool: ev})
		case "text":
			t := strings.TrimSpace(b.Text)
			// o que o claude grava como "usuário" mas o dono nunca digitou: comandos de barra, saída local e o aviso de interrupção
			if t == "" || strings.HasPrefix(t, "<command-") || strings.HasPrefix(t, "<local-command") || strings.HasPrefix(t, "[Request interrupted") {
				continue
			}
			texts = append(texts, api.ChatBlock{Type: api.BlockText, Text: MaskSecrets(b.Text)})
		}
	}
	if len(texts) > 0 { // mensagem do dono: fecha o turno anterior e abre o seguinte
		r.fecharTurnoSemeadoLocked()
		r.beginTurnSemeadoLocked()
		r.emitLocked(api.ChatEvent{Kind: api.ChatMessage, Role: "user", Blocks: texts})
	}
}

// beginTurnSemeadoLocked abre um turno sem os efeitos do turno ao vivo (estado por evento: quem o dispara é o hook).
func (r *ChatRunner) beginTurnSemeadoLocked() {
	if r.active {
		return
	}
	r.active = true
	r.turn++
	r.emitLocked(api.ChatEvent{Kind: api.ChatTurnStart, Turn: r.turn})
}

// fecharTurnoSemeadoLocked termina o turno aberto da semeadura. Ferramenta sem resultado (o processo antigo morreu no meio)
// vira erro: sem isso o cartão ficaria "rodando" para sempre num turno que já acabou.
func (r *ChatRunner) fecharTurnoSemeadoLocked() {
	if !r.active {
		return
	}
	for id, t := range r.tools {
		r.emitLocked(api.ChatEvent{Kind: api.ChatTool, Tool: &api.ChatToolEvent{ID: id, Name: t.name, Input: t.input, Status: api.ToolError, Output: "sem resultado: o processo anterior terminou antes"}})
	}
	r.tools = map[string]*chatTool{}
	r.emitLocked(api.ChatEvent{Kind: api.ChatTurnEnd, TurnEnd: &api.ChatTurnEndEvent{OK: true}})
	r.active = false
}

// ChatHistoryEnded devolve o histórico de uma conversa em modo chat a partir do arquivo de sessão do claude, sem exigir a sessão viva
// (plano 69b: resumo de conversa encerrada pelo dono ou antes de um reinício). Sem arquivo, devolve erro.
func (m *Manager) ChatHistoryEnded(ctx context.Context, id string) ([]api.ChatEvent, error) {
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if x.Mode != api.ModeChat || m.opt.Transcript == nil || x.Agent != api.AgentClaude {
		return nil, ErrNotChat
	}
	path := m.opt.Transcript(x)
	if path == "" {
		return nil, errors.New("conversa sem arquivo de sessão")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	r := &ChatRunner{opt: ChatOptions{Now: time.Now}, ring: newChatRing(0, 0), tools: map[string]*chatTool{}}
	r.semear(path)
	return r.History(), nil
}
