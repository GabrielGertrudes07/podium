package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 42: retomada automática quando o turno acaba por erro de API.
//
// Detecção só por evento: o hook StopFailure do Claude chega como status.Stop com Err/ErrDetail (o fim normal e o
// Esc chegam como Stop sem erro e nunca retomam). Depois de um recuo (30 s, 2 min, 5 min), se a sessão continua
// parada pelo mesmo erro e ninguém mexeu nela, o daemon manda "continue" pelo mesmo caminho do Input. O limite é
// o contador do plano 18 (session_event "auto_resume", MaxRetomadasPorHora por hora), compartilhado com a
// retomada do reinício: um laço de qualquer origem para em 3.

// mensagemContinuar é o texto enviado à sessão.
const mensagemContinuar = "continue"

// Motivos de parada novos (api.Session.StoppedReason).
const (
	StopErroAPI           = "erro_api"            // erro de instabilidade da API; a retomada automática vem aí (ou a chave está desligada)
	StopErroAPIDefinitivo = "erro_api_definitivo" // login, cobrança, pedido inválido...: repetir não resolve
	// AvisoContaAntiga é o "motivo" (stopped_reason) de um child_state com from=to que avisa a mãe de que a executora ficou na
	// conta antiga depois de a mãe ser movida (plano 10). Não é motivo de parada de sessão: só o rótulo do aviso.
	AvisoContaAntiga = "conta_antiga"

	StopLimiteConta = "limite_conta" // cota/limite da conta (429): isso não é instabilidade, só avisa
)

// metaRetomadaAuto é a chave da tabela meta: "0" desliga; ausente ou qualquer outra coisa = ligada (padrão).
const metaRetomadaAuto = "retomada_auto"

// recuosPadrao é a espera antes da retomada n+1 (n = retomadas já feitas na última hora); passou do fim, vale o último.
var recuosPadrao = []time.Duration{30 * time.Second, 2 * time.Minute, 5 * time.Minute}

type classeErro int

const (
	erroDefinitivo classeErro = iota // repetir não resolve
	erroInstavel                     // instabilidade da API ou da rede: vale tentar de novo
	erroCota                         // limite/cota da conta
)

var (
	reCota     = regexp.MustCompile(`(?i)\b429\b|rate[ _]limit|usage[ _]limit|hit your .*limit`)
	reInstavel = regexp.MustCompile(`(?i)\b(500|502|503|504|529)\b|overloaded|timed? ?out|timeout|connection (lost|failed|reset)|can't reach|econn|enotfound|etimedout|socket hang up|response stopped arriving|went to sleep|internal server error|bad gateway|service unavailable`)
)

// classificarErroDeAPI decide o que fazer com o erro que o hook StopFailure trouxe. "server_error" é a
// instabilidade que o Claude já classifica (500/502/503/529, rede, timeout, computador dormiu); "rate_limit" é cota;
// "unknown" só vale como instabilidade se o texto citar um dos sinais conhecidos. O resto (login, cobrança, pedido
// inválido, limite de saída) um "continue" não resolve.
func classificarErroDeAPI(erro, detalhe string) classeErro {
	switch erro {
	case "server_error":
		return erroInstavel
	case "rate_limit":
		return erroCota
	case "unknown":
		if reCota.MatchString(detalhe) {
			return erroCota
		}
		if reInstavel.MatchString(detalhe) {
			return erroInstavel
		}
	}
	return erroDefinitivo
}

// atividade diz se o evento mostra que alguém (o dono ou o agente) mexeu na sessão depois da falha.
func atividade(k status.Kind) bool {
	switch k {
	case status.UserPrompt, status.InputSent, status.PreTool, status.Permission, status.PostTool, status.SubagentStart:
		return true
	}
	return false
}

// recuo é a espera antes da retomada seguinte; n = retomadas automáticas já feitas na última hora.
func (m *Manager) recuo(n int) time.Duration {
	r := m.opt.RecuoRetomada
	if len(r) == 0 {
		r = recuosPadrao
	}
	if n < 0 {
		n = 0
	}
	if n >= len(r) {
		n = len(r) - 1
	}
	return r[n]
}

// RetomadaAutomatica diz se a chave global está ligada (padrão: ligada; um valor ilegível também liga: o padrão
// é o comportamento pedido, e o limite de 3 por hora segura qualquer laço).
func (m *Manager) RetomadaAutomatica(ctx context.Context) bool {
	v, err := m.st.GetMeta(ctx, metaRetomadaAuto)
	if err != nil {
		return true
	}
	return v != "0"
}

// SetRetomadaAutomatica grava a chave. Desligar cancela os recuos já armados.
func (m *Manager) SetRetomadaAutomatica(ctx context.Context, ligada bool) error {
	v := "0"
	if ligada {
		v = "1"
	}
	if err := m.st.SetMeta(ctx, metaRetomadaAuto, v); err != nil {
		return err
	}
	if !ligada {
		m.mu.Lock()
		for _, l := range m.live {
			cancelarRecuo(l)
		}
		m.mu.Unlock()
	}
	return nil
}

// cancelarRecuo desarma o timer da sessão (chamar com m.mu).
func cancelarRecuo(l *live) {
	if l.retry != nil {
		l.retry.Stop()
		l.retry = nil
	}
}

// decisaoErro é o que o apply decide ao ver o Stop com erro, antes de gravar o status.
type decisaoErro struct {
	motivo string
	retoma bool
	n      int // retomadas já feitas na última hora
}

func rotuloErro(erro string) string {
	if erro == "" {
		return "erro de API"
	}
	return "erro de API (" + erro + ")"
}

func corta(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// retomadasNaHora conta os auto_resume da última hora.
func (m *Manager) retomadasNaHora(ctx context.Context, id string) (int, error) {
	since := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	return m.st.CountEventsSince(ctx, id, EventoRetomadaAuto, since)
}

// decidirErroDeAPI classifica o erro, grava o evento "api_error" (fica no histórico mesmo sem retomar) e diz o
// motivo da parada e se há retomada a armar.
func (m *Manager) decidirErroDeAPI(ctx context.Context, id string, e status.Event) decisaoErro {
	classe := classificarErroDeAPI(e.Err, e.ErrDetail)
	nomes := map[classeErro]string{erroDefinitivo: "definitivo", erroInstavel: "instavel", erroCota: "cota"}
	d, _ := json.Marshal(map[string]any{"error": e.Err, "detail": corta(e.ErrDetail, 300), "class": nomes[classe]})
	_ = m.st.AddEvent(ctx, id, "api_error", string(d), store.Now())
	switch classe {
	case erroCota:
		return decisaoErro{motivo: StopLimiteConta}
	case erroDefinitivo:
		return decisaoErro{motivo: StopErroAPIDefinitivo}
	}
	if !m.RetomadaAutomatica(ctx) {
		return decisaoErro{motivo: StopErroAPI}
	}
	n, err := m.retomadasNaHora(ctx, id)
	if err != nil {
		log.Printf("podiumd: não consegui contar as retomadas da sessão %s (não retomo sozinha): %v", id, err)
		return decisaoErro{motivo: StopErroAPI}
	}
	if n >= MaxRetomadasPorHora {
		m.registrarLimite(ctx, id, e.Err)
		return decisaoErro{motivo: StopLimiteRetomadas, n: n}
	}
	return decisaoErro{motivo: StopErroAPI, retoma: true, n: n}
}

// registrarLimite grava o aviso de que o limite de retomadas da hora acabou (a sessão fica parada; o dono decide).
func (m *Manager) registrarLimite(ctx context.Context, id, erro string) {
	d, _ := json.Marshal(map[string]any{"cause": "api_error", "error": erro, "max_per_hour": MaxRetomadasPorHora})
	_ = m.st.AddEvent(ctx, id, "auto_resume_limit", string(d), store.Now())
	log.Printf("podiumd: sessão %s ficou parada após %s: já teve %d retomadas automáticas na última hora", id, rotuloErro(erro), MaxRetomadasPorHora)
}

// armarRetomada agenda o "continue" depois do recuo. Idempotente: um recuo por vez por processo (evento
// repetido não arma outro).
func (m *Manager) armarRetomada(id string, l *live, erro string, n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || m.live[id] != l || l.retry != nil {
		return
	}
	ep, armado := l.atividade, time.Now()
	var t *time.Timer
	t = time.AfterFunc(m.recuo(n), func() {
		// armarRetomada segura m.mu até atribuir t: ler aqui, sob o lock, evita correr com a atribuição quando o
		// recuo é curto.
		m.mu.Lock()
		self := t
		m.mu.Unlock()
		m.dispararRetomada(id, l, self, erro, ep, armado)
	})
	l.retry = t
}

// dispararRetomada roda quando o recuo acaba: reconfere tudo (nada pode ter mudado) e só então envia.
func (m *Manager) dispararRetomada(id string, l *live, t *time.Timer, erro string, ep uint64, armado time.Time) {
	m.mu.Lock()
	ok := !m.closing && m.live[id] == l && l.retry == t && l.atividade == ep && !l.proc.Exited() &&
		l.state.Status() == api.StatusParada && !l.lastWrite().After(armado)
	if l.retry == t {
		l.retry = nil
	}
	m.mu.Unlock()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if !m.RetomadaAutomatica(ctx) {
		return
	}
	n, err := m.retomadasNaHora(ctx, id)
	if err != nil {
		log.Printf("podiumd: não consegui contar as retomadas da sessão %s (não retomo sozinha): %v", id, err)
		return
	}
	if n >= MaxRetomadasPorHora {
		m.registrarLimite(ctx, id, erro)
		_ = m.st.SetStoppedReason(ctx, id, StopLimiteRetomadas)
		if out, err := m.get(ctx, id); err == nil {
			m.emit(api.EventSessionUpdated, out)
		}
		return
	}
	n++
	msg := fmt.Sprintf("Retomada automática %d/%d após %s.", n, MaxRetomadasPorHora, rotuloErro(erro))
	d, _ := json.Marshal(map[string]any{"n": n, "max": MaxRetomadasPorHora, "error": erro, "cause": "api_error"})
	// Grava ANTES de enviar (é o contador do limite): sem gravar, não envia.
	if err := m.st.AddEvent(ctx, id, EventoRetomadaAuto, string(d), store.Now()); err != nil {
		log.Printf("podiumd: sessão %s não retomada: não consegui registrar a retomada: %v", id, err)
		return
	}
	m.emit(api.EventSessionAutoResume, api.SessionAutoResumeData{SessionID: id, N: n, Max: MaxRetomadasPorHora, Error: erro, Message: msg})
	if err := m.Input(ctx, id, mensagemContinuar); err != nil && !errors.Is(err, ErrEnded) {
		log.Printf("podiumd: retomada automática da sessão %s falhou ao enviar: %v", id, err)
	}
}

// rearmarRecuo (reinício do daemon): o timer em memória se perdeu, mas o motivo "erro_api" está no banco. Rearma
// o recuo do zero; o limite de 3 por hora vale igual.
func (m *Manager) rearmarRecuo(ctx context.Context, s store.Session) {
	if !m.RetomadaAutomatica(ctx) {
		return
	}
	m.mu.Lock()
	l := m.live[s.ID]
	m.mu.Unlock()
	if l == nil {
		return
	}
	erro := ""
	if evs, err := m.st.Events(ctx, s.ID); err == nil {
		for i := len(evs) - 1; i >= 0; i-- {
			if evs[i].Type == "api_error" {
				var d struct {
					Error string `json:"error"`
				}
				_ = json.Unmarshal([]byte(evs[i].Data), &d)
				erro = d.Error
				break
			}
		}
	}
	n, err := m.retomadasNaHora(ctx, s.ID)
	if err != nil {
		log.Printf("podiumd: não consegui contar as retomadas da sessão %s (não retomo sozinha): %v", s.ID, err)
		return
	}
	if n >= MaxRetomadasPorHora {
		m.registrarLimite(ctx, s.ID, erro)
		_ = m.st.SetStoppedReason(ctx, s.ID, StopLimiteRetomadas)
		return
	}
	m.armarRetomada(s.ID, l, erro, n)
}
