package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Dreno (plano 75): enquanto o daemon espera os turnos atuais terminarem para reiniciar, o que começaria um turno NOVO (mensagem do
// dono, linha [Podium], enviar) fica numa fila e sai na ordem quando o dreno acaba (reinício concluído ou teto estourado). Os dois
// únicos pontos onde entrada vira turno são Manager.Input e Manager.ChatSend; a checagem é uma função só (retemNoDreno), chamada nos dois.
//
// A fila é gravada na meta a cada mudança: o reinício mata o processo, e é depois dele que as mensagens são entregues.

const metaDrenoFila = "dreno_fila"

type retido struct {
	Seq    int64                   `json:"seq"`
	Tipo   string                  `json:"tipo"` // "input" (texto cru) ou "chat" (mensagem do dono com anexos)
	Sessao string                  `json:"sessao"`
	Texto  string                  `json:"texto,omitempty"`
	DoDono bool                    `json:"do_dono,omitempty"` // origem: só o dono/mãe reabre filha concluída (plano 75b)
	Req    *api.ChatMessageRequest `json:"req,omitempty"`
	TS     string                  `json:"ts"`
	// Tentativas conta as entregas que falharam por erro temporário; ao chegar em maxTentativasDreno sai da fila como o erro definitivo.
	Tentativas int `json:"tentativas,omitempty"`
}

const (
	maxTentativasDreno = 5
	metaDrenoDescartes = "dreno_descartadas" // texto das mensagens tiradas da fila sem entrega (sessão apagada/encerrada, tentativas esgotadas)
)

// erroDefinitivoDreno: a sessão não existe mais ou já encerrou; tentar de novo nunca vai entregar.
func erroDefinitivoDreno(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, ErrEnded)
}

// temRetidaDaSessao diz se ainda há mensagem retida para a sessão. Chamar com d.mu preso.
func (d *drenoEstado) temRetidaDaSessao(id string) bool {
	for _, r := range d.fila {
		if r.Sessao == id {
			return true
		}
	}
	return false
}

type drenoEstado struct {
	mu sync.Mutex
	// salvarMu serializa as gravações da fila na meta: o retrato é tirado DENTRO dele, então a última gravação é sempre a mais nova.
	salvarMu sync.Mutex
	ativo    bool
	desde    time.Time
	teto     time.Time
	seq      int64
	fila     []retido
	// entregando evita duas entregas da fila ao mesmo tempo (EncerrarDreno e partida).
	entregando bool
	// espera registra a última leitura de child-events de cada orquestradora (esperar_filhas faz polling de 1 s): ela parada nesse
	// laço está entre turnos, é retomável pelo resume.
	espera map[string]time.Time
	// bloqueio: sessão com entrega que falhou por erro temporário só volta a ser tentada depois deste instante (backoff por sessão:
	// a falha da A não segura as retidas da B, e a ordem dentro da A se mantém).
	bloqueio map[string]time.Time
	// relógio e agendador injetáveis nos testes; nil = time.Now / time.AfterFunc.
	agora   func() time.Time
	agendar func(time.Duration, func()) (parar func())
	parar   func() // cancela o reagendamento pendente
	parado  bool   // Shutdown: nada mais é reagendado
	// testeAposEntrega roda depois de entregar uma retida e antes de tirá-la da fila (só testes).
	testeAposEntrega func()
}

// backoffDreno: espera antes da próxima tentativa da sessão, por número de falhas (a última repete).
var backoffDreno = []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second}

func (d *drenoEstado) hora() time.Time {
	if d.agora != nil {
		return d.agora()
	}
	return time.Now()
}

type ctxSemDreno struct{}

// semDreno marca o contexto de quem entrega o que o dreno segurou (e dos avisos do próprio reinício): não volta para a fila.
func semDreno(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxSemDreno{}, true)
}

// IniciarDreno liga o dreno até teto.
func (m *Manager) IniciarDreno(desde, teto time.Time) {
	d := &m.dreno
	d.mu.Lock()
	d.ativo, d.desde, d.teto = true, desde, teto
	d.mu.Unlock()
}

// EncerrarDreno desliga o dreno e entrega, na ordem, o que ficou na fila. Devolve quantas mensagens saíram. Cada mensagem só sai
// da fila depois de entregue (e a fila é regravada na hora): falha no meio deixa o resto retido para nova tentativa.
func (m *Manager) EncerrarDreno(ctx context.Context) int {
	d := &m.dreno
	d.mu.Lock()
	d.ativo = false
	d.desde, d.teto = time.Time{}, time.Time{}
	d.mu.Unlock()
	return m.entregarRetidosDaFila(ctx, true)
}

// DrenoInfo diz se o dreno está ligado, desde quando, até quando e quantas mensagens esperam.
func (m *Manager) DrenoInfo() (ativo bool, desde, teto time.Time, fila int) {
	d := &m.dreno
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ativo, d.desde, d.teto, len(d.fila)
}

// retemNoDreno guarda a entrada na fila e devolve true se o dreno está ligado. Sessão esperando o dono (precisa_voce) nunca é
// segurada: a resposta dele é justamente o que a destrava.
func (m *Manager) retemNoDreno(ctx context.Context, r retido) bool {
	if ctx.Value(ctxSemDreno{}) != nil {
		return false
	}
	d := &m.dreno
	d.mu.Lock()
	// Dreno desligado mas com retida pendente para a sessão (entrega falhou): a nova entra no fim da fila dela, senão passaria na frente.
	pendente := !d.ativo && d.temRetidaDaSessao(r.Sessao)
	if !d.ativo && !pendente {
		d.mu.Unlock()
		return false
	}
	if s, err := m.st.GetSession(ctx, r.Sessao); err == nil && s.Status == api.StatusPrecisaVoce {
		d.mu.Unlock()
		return false
	}
	d.seq++
	r.Seq, r.TS = d.seq, time.Now().UTC().Format(time.RFC3339Nano)
	d.fila = append(d.fila, r)
	d.mu.Unlock()
	m.salvarFilaDreno(ctx)
	if pendente {
		m.entregarRetidosDaFila(ctx, false) // tenta reentregar a fila inteira, na ordem, já com a nova no fim
	}
	return true
}

func (m *Manager) drenoAtivo() bool {
	d := &m.dreno
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ativo
}

// reterFilaChat (plano 75e) passa ao dreno as mensagens que já estavam na fila do chat quando o turno fechou. Falso se o dreno
// acabou no meio (quem chama envia na hora). Vai para o fim da fila do dreno, na ordem original.
func (m *Manager) reterFilaChat(ctx context.Context, sessao string, reqs []api.ChatMessageRequest) bool {
	d := &m.dreno
	d.mu.Lock()
	pendente := !d.ativo && d.temRetidaDaSessao(sessao)
	if !d.ativo && !pendente {
		d.mu.Unlock()
		return false
	}
	for i := range reqs {
		d.seq++
		d.fila = append(d.fila, retido{Seq: d.seq, Tipo: "chat", Sessao: sessao, Req: &reqs[i], TS: time.Now().UTC().Format(time.RFC3339Nano)})
	}
	d.mu.Unlock()
	m.salvarFilaDreno(ctx)
	if pendente {
		go m.entregarRetidosDaFila(context.WithoutCancel(ctx), false)
	}
	return true
}

// salvarFilaDreno grava na meta o retrato ATUAL da fila (nunca uma cópia velha passada por quem chama).
func (m *Manager) salvarFilaDreno(ctx context.Context) {
	d := &m.dreno
	d.salvarMu.Lock()
	defer d.salvarMu.Unlock()
	d.mu.Lock()
	fila := append([]retido(nil), d.fila...)
	d.mu.Unlock()
	v := ""
	if len(fila) > 0 {
		b, _ := json.Marshal(fila)
		v = string(b)
	}
	if err := m.st.SetMeta(context.WithoutCancel(ctx), metaDrenoFila, v); err != nil {
		log.Printf("podiumd: dreno: não gravei a fila de mensagens retidas: %v", err)
	}
}

// entregarRetidosDaFila entrega a fila na ordem de cada sessão, uma por vez: depois de cada entrega com sucesso a mensagem sai da
// fila e a meta é regravada (queda no meio não repete as já entregues, não perde as pendentes). Erro temporário: a sessão entra em
// backoff (backoffDreno) e suas retidas esperam, mas as de outras sessões seguem; um timer reagenda a entrega sozinho (cancelado no
// Shutdown). Ao esgotar maxTentativasDreno a mensagem sai como o erro definitivo. Erro definitivo (sessão apagada/encerrada): tira da
// fila, guarda o texto em metaDrenoDescartes, avisa uma vez e segue. forcar ignora o backoff (fim do dreno, partida).
// A flag entregando pertence ao laço inteiro e só cai junto com a reconferência da fila (mesma trava): mensagem que entra durante a
// entrega é vista pelo laço, e quem entra depois encontra a flag livre. Devolve quantas foram entregues.
func (m *Manager) entregarRetidosDaFila(ctx context.Context, forcar bool) int {
	ctx = semDreno(context.WithoutCancel(ctx))
	d := &m.dreno
	d.mu.Lock()
	if forcar {
		d.bloqueio = nil
	}
	if d.entregando {
		d.mu.Unlock()
		return 0
	}
	d.entregando = true
	d.mu.Unlock()
	entregues := 0
	for {
		d.mu.Lock()
		r, ok := d.proximoElegivel()
		if !ok {
			d.entregando = false
			m.reagendarDrenoLocked()
			d.mu.Unlock()
			return entregues
		}
		d.mu.Unlock()
		if m.entregarUmRetido(ctx, r) {
			entregues++
		}
	}
}

// proximoElegivel devolve a primeira retida cuja sessão não está em backoff. Chamar com d.mu preso.
func (d *drenoEstado) proximoElegivel() (retido, bool) {
	agora := d.hora()
	for _, r := range d.fila {
		if ate, ok := d.bloqueio[r.Sessao]; ok && agora.Before(ate) {
			continue
		}
		return r, true
	}
	return retido{}, false
}

// reagendarDrenoLocked agenda uma passada para quando a primeira sessão bloqueada (com retida) puder ser tentada. Chamar com d.mu preso.
func (m *Manager) reagendarDrenoLocked() {
	d := &m.dreno
	if d.parar != nil {
		d.parar()
		d.parar = nil
	}
	if d.parado {
		return
	}
	agora := d.hora()
	var primeiro time.Time
	for _, r := range d.fila {
		if ate, ok := d.bloqueio[r.Sessao]; ok && ate.After(agora) && (primeiro.IsZero() || ate.Before(primeiro)) {
			primeiro = ate
		}
	}
	if primeiro.IsZero() {
		return
	}
	agendar := d.agendar
	if agendar == nil {
		agendar = func(t time.Duration, f func()) func() {
			tm := time.AfterFunc(t, f)
			return func() { tm.Stop() }
		}
	}
	d.parar = agendar(primeiro.Sub(agora), m.passadaAgendadaDreno)
}

// passadaAgendadaDreno é o que o timer de backoff dispara: reentrega o que já pode, a menos que o dreno tenha voltado ou o manager parado.
func (m *Manager) passadaAgendadaDreno() {
	d := &m.dreno
	d.mu.Lock()
	pular := d.parado || d.ativo
	d.mu.Unlock()
	if pular {
		return
	}
	m.entregarRetidosDaFila(context.Background(), false)
}

// pararDreno cancela o reagendamento (Shutdown): nenhum timer fica vivo depois dele.
func (m *Manager) pararDreno() {
	d := &m.dreno
	d.mu.Lock()
	d.parado = true
	if d.parar != nil {
		d.parar()
		d.parar = nil
	}
	d.mu.Unlock()
}

// entregarUmRetido tenta entregar r (cabeça da sessão). true: foi entregue.
func (m *Manager) entregarUmRetido(ctx context.Context, r retido) bool {
	d := &m.dreno
	var err error
	switch {
	case r.Tipo == "chat" && r.Req != nil:
		_, err = m.ChatSend(ctx, r.Sessao, *r.Req)
	default:
		err = m.input(ctx, r.Sessao, r.Texto, r.DoDono) // a origem volta com a mensagem: só dono/mãe reabre filha concluída
	}
	if err == nil {
		if d.testeAposEntrega != nil {
			d.testeAposEntrega()
		}
		m.tirarDaFila(ctx, r.Seq)
		d.mu.Lock()
		delete(d.bloqueio, r.Sessao)
		d.mu.Unlock()
		return true
	}
	r.Tentativas++
	if erroDefinitivoDreno(err) || r.Tentativas >= maxTentativasDreno {
		m.descartarRetido(ctx, r, err)
		d.mu.Lock()
		delete(d.bloqueio, r.Sessao)
		d.mu.Unlock()
		return false
	}
	d.mu.Lock()
	for i := range d.fila {
		if d.fila[i].Seq == r.Seq {
			d.fila[i].Tentativas = r.Tentativas
		}
	}
	if d.bloqueio == nil {
		d.bloqueio = map[string]time.Time{}
	}
	espera := backoffDreno[min(r.Tentativas-1, len(backoffDreno)-1)]
	d.bloqueio[r.Sessao] = d.hora().Add(espera)
	restantes := len(d.fila)
	d.mu.Unlock()
	m.salvarFilaDreno(ctx)
	log.Printf("podiumd: dreno: mensagem retida para %s não foi entregue (segue retida, %d na fila, tentativa %d/%d, nova em %s): %v", r.Sessao, restantes, r.Tentativas, maxTentativasDreno, espera, err)
	m.AvisarOrquestradoras(ctx, fmt.Sprintf("[Podium] %d mensagem(ns) retida(s) pelo reinício não foi(ram) entregue(s) (sessão %s): seguem na fila, nova tentativa em %s (%d/%d).", restantes, r.Sessao, espera, r.Tentativas, maxTentativasDreno))
	return false
}

// tirarDaFila remove pela Seq (a fila pode ter sido cancelada/alterada durante a entrega) e regrava a meta.
func (m *Manager) tirarDaFila(ctx context.Context, seq int64) {
	d := &m.dreno
	d.mu.Lock()
	for i := range d.fila {
		if d.fila[i].Seq == seq {
			d.fila = append(d.fila[:i:i], d.fila[i+1:]...)
			break
		}
	}
	d.mu.Unlock()
	m.salvarFilaDreno(ctx)
}

// descartarRetido tira da fila uma mensagem que não será entregue, sem perder o texto: grava em metaDrenoDescartes e o inclui no aviso.
func (m *Manager) descartarRetido(ctx context.Context, r retido, causa error) {
	m.tirarDaFila(ctx, r.Seq)
	texto := r.Texto
	if r.Req != nil {
		texto = r.Req.Text
	}
	var antigos []retido
	if v, err := m.st.GetMeta(ctx, metaDrenoDescartes); err == nil && v != "" {
		_ = json.Unmarshal([]byte(v), &antigos)
	}
	antigos = append(antigos, r)
	if len(antigos) > 50 {
		antigos = antigos[len(antigos)-50:]
	}
	b, _ := json.Marshal(antigos)
	if err := m.st.SetMeta(ctx, metaDrenoDescartes, string(b)); err != nil {
		log.Printf("podiumd: dreno: não gravei a mensagem descartada: %v", err)
	}
	log.Printf("podiumd: dreno: mensagem retida para %s descartada da fila (%v)", r.Sessao, causa)
	exibido := []rune(texto)
	if len(exibido) > 1500 {
		exibido = append(exibido[:1500], []rune("…")...)
	}
	m.AvisarOrquestradoras(ctx, fmt.Sprintf("[Podium] mensagem retida pelo reinício NÃO pôde ser entregue e saiu da fila (sessão %s: %v). Texto: %q", r.Sessao, causa, string(exibido)))
}

// LiberarRetidosDaPartida (depois do RestoreOnStart) entrega o que o dreno segurou antes do reinício.
func (m *Manager) LiberarRetidosDaPartida(ctx context.Context) int {
	v, err := m.st.GetMeta(ctx, metaDrenoFila)
	if err != nil || v == "" {
		return 0
	}
	var fila []retido
	if json.Unmarshal([]byte(v), &fila) != nil {
		return 0
	}
	m.dreno.mu.Lock()
	m.dreno.fila = fila
	// I6: a fila volta com as Seq do processo anterior; o contador recomeçava em 0 e uma mensagem nova colidia com uma retida
	// (a remoção por Seq apagava a errada: perda + duplicata).
	for _, r := range fila {
		if r.Seq > m.dreno.seq {
			m.dreno.seq = r.Seq
		}
	}
	m.dreno.mu.Unlock()
	return m.entregarRetidosDaFila(ctx, true)
}

// cancelarRetido tira da fila do dreno a mensagem do dono com esse client_id (DELETE /messages/{mid}).
func (m *Manager) cancelarRetido(ctx context.Context, sessao, clientID string) bool {
	d := &m.dreno
	d.mu.Lock()
	achou := false
	for i, r := range d.fila {
		if r.Tipo == "chat" && r.Sessao == sessao && r.Req != nil && r.Req.ClientID == clientID {
			d.fila = append(d.fila[:i:i], d.fila[i+1:]...)
			achou = true
			break
		}
	}
	d.mu.Unlock()
	if achou {
		m.salvarFilaDreno(ctx)
	}
	return achou
}

func (m *Manager) retidoDuplicado(sessao, clientID string) bool {
	d := &m.dreno
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, r := range d.fila {
		if r.Tipo == "chat" && r.Sessao == sessao && r.Req != nil && r.Req.ClientID == clientID {
			return true
		}
	}
	return false
}

// MarcarEspera registra que a orquestradora acabou de ler os avisos das executoras (esperar_filhas em laço).
func (m *Manager) MarcarEspera(id string) {
	d := &m.dreno
	d.mu.Lock()
	if d.espera == nil {
		d.espera = map[string]time.Time{}
	}
	d.espera[id] = time.Now()
	d.mu.Unlock()
}

// LimparEspera tira a marca: a mãe acordou para trabalhar (leitura com eventos ou mensagem do dono na fila).
func (m *Manager) LimparEspera(id string) {
	d := &m.dreno
	d.mu.Lock()
	delete(d.espera, id)
	d.mu.Unlock()
}

// EsperandoFilhas diz se a orquestradora leu os avisos há menos de janela (está no esperar_filhas, entre turnos de verdade).
func (m *Manager) EsperandoFilhas(id string, janela time.Duration) bool {
	d := &m.dreno
	d.mu.Lock()
	defer d.mu.Unlock()
	t, ok := d.espera[id]
	return ok && time.Since(t) < janela
}

// AvisarOrquestradoras escreve texto (linha [Podium]) em cada orquestradora viva que não espera o dono. Passa por cima do dreno.
func (m *Manager) AvisarOrquestradoras(ctx context.Context, texto string) {
	vivas, err := m.st.ListAlive(ctx)
	if err != nil {
		return
	}
	for _, s := range vivas {
		if !s.Orchestrator || s.Status == api.StatusPrecisaVoce {
			continue
		}
		if err := m.Input(semDreno(ctx), s.ID, texto); err != nil {
			log.Printf("podiumd: aviso de reinício à orquestradora %s não saiu: %v", s.ID, err)
		}
	}
}
