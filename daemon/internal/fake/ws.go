package fake

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// hub distribui eventos aos assinantes de /v1/events. Entrega é "melhor esforço":
// assinante lento perde eventos; o cliente refaz GET ao reconectar.
type hub struct {
	mu   sync.Mutex
	subs map[chan api.Event]struct{}
}

func newHub() *hub { return &hub{subs: map[chan api.Event]struct{}{}} }

func (h *hub) subscribe() chan api.Event {
	ch := make(chan api.Event, 64)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *hub) unsubscribe(ch chan api.Event) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

// emit serializa os dados na hora: os chamadores seguram Server.mu, então o evento é um retrato
// consistente e nenhuma goroutine de WebSocket lê estruturas que ainda mudam.
func (h *hub) emit(typ string, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
	ev := api.Event{Type: typ, At: api.NowUTC(), Data: json.RawMessage(b)}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// originHosts transforma as origens permitidas nos padrões de host que o WebSocket confere.
func (s *Server) originHosts() []string {
	var hs []string
	for _, o := range s.opts.AllowedOrigins {
		if u, err := url.Parse(o); err == nil && u.Host != "" {
			hs = append(hs, u.Host)
		}
	}
	return hs
}

func (s *Server) accept(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	return websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:   []string{api.WSProtocol},
		OriginPatterns: s.originHosts(),
	})
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	c, err := s.accept(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ch := s.hub.subscribe()
	defer s.hub.unsubscribe(ch)
	ctx := c.CloseRead(r.Context()) // o cliente não manda nada neste canal
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-ch:
			b, _ := json.Marshal(ev)
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := c.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

// Roteiro do terminal fake: o que "aparece" na tela depois da conexão.
var terminalScript = []string{
	"\x1b[2J\x1b[H\x1b[1mpodiumd --fake\x1b[0m: terminal roteirizado, nenhum agente real\r\n",
	"\x1b[32m●\x1b[0m Lendo o escopo da tarefa...\r\n",
	"\x1b[32m●\x1b[0m Escrevendo o teste que falha primeiro\r\n",
	"\x1b[33m?\x1b[0m Posso rodar \x1b[1mgo test ./...\x1b[0m ? (s/n)\r\n",
	"> ",
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	x := s.st.session(r.PathValue("id"))
	var ended bool
	if x != nil {
		ended = x.Status == api.StatusEncerrada
	}
	s.mu.Unlock()
	if x == nil {
		notFound(w, "sessão")
		return
	}
	if ended {
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "a sessão está encerrada: use /resume")
		return
	}
	if s.chatDe(x.ID) != nil {
		api.WriteError(w, http.StatusConflict, api.CodeSessionChat, "a sessão está em modo chat: use /chat (WebSocket) e /messages")
		return
	}
	c, err := s.accept(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	sid := r.PathValue("id")
	// Sessão encerrada fecha o stream (com o controle "exit", como no contrato).
	ch := s.hub.subscribe()
	defer s.hub.unsubscribe(ch)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-ch:
				var d api.SessionStatusData
				raw, _ := ev.Data.(json.RawMessage)
				if ev.Type == api.EventSessionStatus && json.Unmarshal(raw, &d) == nil &&
					d.SessionID == sid && d.Status == api.StatusEncerrada {
					b, _ := json.Marshal(api.StreamControl{Type: api.StreamExit})
					_ = c.Write(ctx, websocket.MessageText, b)
					cancel()
					return
				}
			}
		}
	}()

	// Leitura: bytes binários = teclas do cliente (eco no fake); texto = controle (resize).
	go func() {
		defer cancel()
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				if len(data) == 1 && data[0] == '\r' {
					data = []byte("\r\n> ")
				}
				if c.Write(ctx, websocket.MessageBinary, data) != nil {
					return
				}
				continue
			}
			var ctl api.StreamControl
			if json.Unmarshal(data, &ctl) != nil || ctl.Type != api.StreamResize || ctl.Cols < 1 || ctl.Rows < 1 {
				c.Close(websocket.StatusUnsupportedData, "controle inválido")
				return
			}
		}
	}()

	for _, line := range terminalScript {
		if c.Write(ctx, websocket.MessageBinary, []byte(line)) != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(150 * time.Millisecond):
		}
	}
	<-ctx.Done()
	c.Close(websocket.StatusNormalClosure, "")
}
