package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func (s *Server) originHosts() []string {
	var hs []string
	for _, o := range s.opt.AllowedOrigins {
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

// events: um frame de texto por evento, melhor-esforço, sem replay.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	c, err := s.accept(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ch, cancel := s.m.Events()
	defer cancel()
	ctx := c.CloseRead(r.Context()) // o cliente não manda nada neste canal
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b, _ := json.Marshal(ev)
			wctx, wcancel := context.WithTimeout(ctx, 5*time.Second)
			err := c.Write(wctx, websocket.MessageText, b)
			wcancel()
			if err != nil {
				return
			}
		}
	}
}

// stream liga o WebSocket ao PTY: binário nos dois sentidos, texto para controle (resize/exit).
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	p, err := s.m.Attach(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err) // 404 ou 409 antes do upgrade, em JSON
		return
	}
	c, err := s.accept(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Plano 35: o cliente já sabe o tamanho do xterm ao abrir; aplicar antes do scrollback e do primeiro byte ao vivo
	// evita que o agente desenhe a tela em 120x32 e a cauda dela fique fora do terminal. Inválido: ignora (vale o resize em controle).
	if cols, rows, ok := tamanhoDaURL(r); ok {
		_ = p.Resize(cols, rows)
	}

	snap, sub := p.Subscribe()
	defer sub.Close()

	// cliente → PTY
	go func() {
		defer cancel()
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				if _, err := p.WriteDono(data); err != nil { // teclas do dono: o daemon sabe quando ele digita (plano 68)
					return
				}
				continue
			}
			var ctl api.StreamControl
			if json.Unmarshal(data, &ctl) != nil || ctl.Type != api.StreamResize ||
				ctl.Cols < 1 || ctl.Rows < 1 || ctl.Cols > 65535 || ctl.Rows > 65535 {
				c.Close(websocket.StatusUnsupportedData, "controle inválido")
				return
			}
			_ = p.Resize(uint16(ctl.Cols), uint16(ctl.Rows))
		}
	}()

	// PTY → cliente: primeiro o scrollback, depois ao vivo
	write := func(b []byte) bool {
		wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
		defer wcancel()
		return c.Write(wctx, websocket.MessageBinary, b) == nil
	}
	if len(snap) > 0 && !write(snap) {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case b, ok := <-sub.C:
			if !ok {
				select {
				case <-p.Done():
					ctl, _ := json.Marshal(api.StreamControl{Type: api.StreamExit, ExitCode: p.ExitCode()})
					_ = c.Write(ctx, websocket.MessageText, ctl)
					c.Close(websocket.StatusNormalClosure, "")
				default: // consumidor ficou para trás: reconecta e recebe o scrollback de novo
					c.Close(websocket.StatusTryAgainLater, "reconecte")
				}
				return
			}
			if !write(b) {
				return
			}
		}
	}
}

// tamanhoDaURL lê ?cols=&rows= do stream; só aceita inteiros de 1 a 65535 nos dois.
func tamanhoDaURL(r *http.Request) (cols, rows uint16, ok bool) {
	c, err1 := strconv.ParseUint(r.URL.Query().Get("cols"), 10, 16)
	l, err2 := strconv.ParseUint(r.URL.Query().Get("rows"), 10, 16)
	if err1 != nil || err2 != nil || c < 1 || l < 1 {
		return 0, 0, false
	}
	return uint16(c), uint16(l), true
}
