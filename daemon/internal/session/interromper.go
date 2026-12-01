package session

import (
	"context"
	"io"
	"os"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 57 (H): provado com o `claude` real que o Esc NÃO dispara o hook Stop (a sessão ficava "ativa" até o prazo do mover).
// O que o Claude faz ao ser interrompido é gravar no arquivo de sessão a linha "[Request interrupted by user]" (ou "... for tool use]").
// Esse arquivo é uma fonte por evento (o mesmo que o daemon já lê); ler a tela continua proibido.
const linhaInterrompida = "[Request interrupted by user"

// resultadoEsc é o desfecho de interromper().
type resultadoEsc int

const (
	escParou       resultadoEsc = iota // a sessão parou (Stop, ou a linha de interrupção no arquivo de sessão)
	escSumiu                           // o processo já não é o mesmo (encerrada ou trocada)
	escSemTerminal                     // não deu para escrever o Esc no terminal
	escPrazo                           // passou o prazo e a sessão continua trabalhando
)

// tamanhoDoArquivo devolve o tamanho de path (0 se não existe).
func tamanhoDoArquivo(path string) int64 {
	if path == "" {
		return 0
	}
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

// viuInterrupcao diz se, depois do byte `desde`, o arquivo de sessão ganhou a linha de interrupção do Claude.
// Só olha o que foi acrescentado depois do Esc: interrupções de turnos antigos não contam.
func viuInterrupcao(path string, desde int64) bool {
	if path == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() <= desde {
		return false
	}
	if _, err := f.Seek(desde, io.SeekStart); err != nil {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(f, 4<<20))
	return err == nil && strings.Contains(string(b), linhaInterrompida)
}

// interromper manda UM Esc (dois seguidos abrem o menu de voltar no Claude) e espera a sessão parar por evento:
// o hook Stop (chega pelo apply) ou a linha de interrupção no arquivo de sessão (vira Stop aqui). Nunca lê a tela.
func (m *Manager) interromper(ctx context.Context, id string, l *live, prazo time.Duration) resultadoEsc {
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return escSumiu
	}
	path := ""
	if x.Agent == api.AgentClaude && m.opt.Transcript != nil {
		path = m.opt.Transcript(x)
	}
	base := tamanhoDoArquivo(path)
	if cr := l.chat(); cr != nil { // modo chat: control_request interrupt, com confirmação do claude
		if _, err = cr.InterruptTurn(); err != nil {
			return escSemTerminal
		}
	} else {
		l.wmu.Lock()
		_, err = l.proc.Write([]byte{0x1b})
		l.wmu.Unlock()
		if err != nil {
			return escSemTerminal
		}
	}
	limite := time.Now().Add(prazo)
	for {
		st, gone := m.statusVivo(id, l)
		if gone {
			return escSumiu
		}
		if st == api.StatusParada {
			return escParou
		}
		if path == "" { // o arquivo pode só passar a existir agora (primeira conversa)
			if x.Agent == api.AgentClaude && m.opt.Transcript != nil {
				path = m.opt.Transcript(x)
			}
		}
		if viuInterrupcao(path, base) {
			m.apply(ctx, id, l, status.Event{Kind: status.Stop})
			continue // relê o estado: precisa estar parada
		}
		if time.Now().After(limite) {
			return escPrazo
		}
		time.Sleep(m.moverPoll())
	}
}
