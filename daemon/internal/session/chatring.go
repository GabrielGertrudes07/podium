package session

import (
	"encoding/json"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Anel de eventos do chat (plano 67a): guarda os últimos eventos normalizados de uma sessão (limite por quantidade e por bytes)
// e entrega aos assinantes sem perder nem repetir. Quem pede `since` que já saiu do anel recebe um evento `gap` e carrega o
// histórico pelo /conversation. Vive em memória: reiniciar o daemon zera (o seq recomeça, e o app recarrega pelo histórico).

const (
	chatRingEvents = 2000
	chatRingBytes  = 4 << 20
	chatSubBuffer  = 512
)

// ChatSub é uma conexão assistindo ao chat. C fecha quando o runner termina ou quando o consumidor fica para trás (ele
// reconecta com o último seq que viu).
type ChatSub struct {
	C chan api.ChatEvent
	r *ChatRunner
}

// Close desinscreve (idempotente).
func (s *ChatSub) Close() {
	s.r.mu.Lock()
	defer s.r.mu.Unlock()
	if _, ok := s.r.subs[s]; ok {
		delete(s.r.subs, s)
		close(s.C)
	}
}

type ringEntry struct {
	ev   api.ChatEvent
	size int
}

// chatRing é o anel em si (sem lock: quem usa segura ChatRunner.mu).
type chatRing struct {
	entries []ringEntry
	bytes   int
	maxN    int
	maxB    int
}

func newChatRing(maxN, maxB int) *chatRing {
	if maxN <= 0 {
		maxN = chatRingEvents
	}
	if maxB <= 0 {
		maxB = chatRingBytes
	}
	return &chatRing{maxN: maxN, maxB: maxB}
}

func (g *chatRing) add(ev api.ChatEvent) {
	n := 0
	if b, err := json.Marshal(ev); err == nil {
		n = len(b)
	}
	g.entries = append(g.entries, ringEntry{ev, n})
	g.bytes += n
	for len(g.entries) > 1 && (len(g.entries) > g.maxN || g.bytes > g.maxB) {
		g.bytes -= g.entries[0].size
		g.entries[0] = ringEntry{}
		g.entries = g.entries[1:]
	}
	if cap(g.entries) > 4*g.maxN && len(g.entries) < g.maxN { // não deixa o array antigo preso na memória
		g.entries = append([]ringEntry(nil), g.entries...)
	}
}

// since devolve os eventos com seq > since e, quando o que o cliente pediu já saiu do anel, o aviso de gap. since==0 devolve
// tudo o que há (cliente novo). lastSeq é o último seq emitido (0 se nada).
func (g *chatRing) since(since int64, lastSeq int64) ([]api.ChatEvent, *api.ChatGapEvent) {
	if len(g.entries) == 0 {
		return nil, nil
	}
	oldest := g.entries[0].ev.Seq
	var gap *api.ChatGapEvent
	if since > 0 && oldest > since+1 {
		gap = &api.ChatGapEvent{OldestSeq: oldest, LastSeq: lastSeq}
	}
	var out []api.ChatEvent
	for _, e := range g.entries {
		if e.ev.Seq > since {
			out = append(out, e.ev)
		}
	}
	return out, gap
}

// dropKind tira do anel os eventos de um tipo (os text_delta que o `message` já substituiu), sem mexer no seq dos demais.
func (g *chatRing) dropKind(kind string) {
	out := g.entries[:0]
	g.bytes = 0
	for _, e := range g.entries {
		if e.ev.Kind == kind {
			continue
		}
		out = append(out, e)
		g.bytes += e.size
	}
	for i := len(out); i < len(g.entries); i++ {
		g.entries[i] = ringEntry{}
	}
	g.entries = out
}
