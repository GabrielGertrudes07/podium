package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 75: o dreno segura o que começaria turno novo e entrega na ordem. Cada teste pega um defeito nomeado.

func usuarioTextos(t *testing.T, m *Manager, id string) []string {
	t.Helper()
	h, err := m.ChatHistory(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range h {
		if e.Kind == api.ChatMessage && e.Role == "user" {
			for _, b := range e.Blocks {
				if b.Type == api.BlockText {
					out = append(out, b.Text)
				}
			}
		}
	}
	return out
}

func esperaUsuarios(t *testing.T, m *Manager, id string, n int) []string {
	t.Helper()
	var got []string
	for i := 0; i < 100; i++ {
		if got = usuarioTextos(t, m, id); len(got) >= n {
			return got
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("esperava %d mensagem(ns) do dono, vieram %v", n, got)
	return nil
}

func chatViva(t *testing.T) (*Manager, api.Session) {
	t.Helper()
	m, dir := newChatMgr(t, nil)
	s, _, err := m.Create(context.Background(), chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	return m, s
}

// Defeito: mensagem do dono começava turno com o daemon prestes a reiniciar (e o turno morria). Em dreno ela fica na fila, não
// chega ao agente, e sai na ordem quando o dreno acaba.
func TestDrenoSeguraMensagemDoDonoEEntregaNaOrdemDepois(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	m.IniciarDreno(time.Now(), time.Now().Add(15*time.Minute))
	a, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "m1", Text: "primeira"})
	if err != nil || !a.Queued || a.ID != "m1" {
		t.Fatalf("resposta = %+v %v, queria queued com id", a, err)
	}
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "m2", Text: "segunda"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := usuarioTextos(t, m, s.ID); len(got) != 0 {
		t.Fatalf("o agente recebeu %v durante o dreno", got)
	}
	ativo, _, _, fila := m.DrenoInfo()
	if !ativo || fila != 2 {
		t.Fatalf("dreno ativo=%v fila=%d, queria ativo com 2", ativo, fila)
	}
	if v, _ := m.st.GetMeta(ctx, metaDrenoFila); !strings.Contains(v, "primeira") || !strings.Contains(v, "segunda") {
		t.Fatalf("a fila não foi gravada (o reinício a perderia): %q", v)
	}
	if n := m.EncerrarDreno(ctx); n != 2 {
		t.Fatalf("liberou %d, queria 2", n)
	}
	got := esperaUsuarios(t, m, s.ID, 1)
	// a 2ª pode virar fila do próprio runner (turno aberto pela 1ª) e sair junto; a ordem é o que importa
	junto := strings.Join(esperaUsuarios(t, m, s.ID, 1), "|")
	if !strings.HasPrefix(junto, "primeira") {
		t.Fatalf("ordem quebrada: %v", got)
	}
	if v, _ := m.st.GetMeta(ctx, metaDrenoFila); v != "" {
		t.Fatalf("fila gravada não foi limpa: %q", v)
	}
}

// Defeito: aviso [Podium] e `enviar` (Manager.Input) furavam o dreno e abriam turno.
func TestDrenoSeguraLinhaPodiumDoInput(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	m.IniciarDreno(time.Now(), time.Now().Add(time.Minute))
	if err := m.Input(ctx, s.ID, "[Podium] filha terminou"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := usuarioTextos(t, m, s.ID); len(got) != 0 {
		t.Fatalf("o aviso chegou ao agente em dreno: %v", got)
	}
	m.EncerrarDreno(ctx)
	if got := esperaUsuarios(t, m, s.ID, 1); got[0] != "[Podium] filha terminou" {
		t.Fatalf("got = %v", got)
	}
}

// Defeito: a sessão esperando o dono (precisa_voce) ficava muda porque a resposta dele ia para a fila do dreno.
func TestDrenoNaoSeguraSessaoQueEsperaODono(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	if err := m.st.SetStatus(ctx, s.ID, api.StatusPrecisaVoce, "", store.Now()); err != nil {
		t.Fatal(err)
	}
	m.IniciarDreno(time.Now(), time.Now().Add(time.Minute))
	r, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "r1", Text: "pode aprovar"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, fila := m.DrenoInfo(); fila != 0 {
		t.Fatalf("a resposta do dono foi retida (fila=%d, resposta=%+v)", fila, r)
	}
	esperaUsuarios(t, m, s.ID, 1)
}

// Defeito: cancelar na tela uma mensagem retida pelo dreno não a tirava da fila (ela saía depois mesmo assim).
func TestDrenoCancelarMensagemRetida(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	m.IniciarDreno(time.Now(), time.Now().Add(time.Minute))
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "x1", Text: "desisti"}); err != nil {
		t.Fatal(err)
	}
	// reenvio com o mesmo client_id não duplica na fila
	if r, _ := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "x1", Text: "desisti"}); !r.Duplicate {
		t.Fatalf("reenvio devia ser duplicado: %+v", r)
	}
	if ok, err := m.ChatCancelQueued(ctx, s.ID, "x1"); err != nil || !ok {
		t.Fatalf("cancelar = %v %v", ok, err)
	}
	if n := m.EncerrarDreno(ctx); n != 0 {
		t.Fatalf("a cancelada saiu (liberou %d)", n)
	}
}

// Defeito: o reinício matava o processo com a fila só na memória e as mensagens se perdiam. Depois da subida a fila gravada sai.
func TestDrenoFilaGravadaSaiDepoisDoReinicio(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	req := api.ChatMessageRequest{ClientID: "p1", Text: "guardada antes do reinício"}
	b, _ := json.Marshal([]retido{{Seq: 1, Tipo: "chat", Sessao: s.ID, Req: &req}})
	if err := m.st.SetMeta(ctx, metaDrenoFila, string(b)); err != nil {
		t.Fatal(err)
	}
	if n := m.LiberarRetidosDaPartida(ctx); n != 1 {
		t.Fatalf("entregou %d, queria 1", n)
	}
	if got := esperaUsuarios(t, m, s.ID, 1); got[0] != req.Text {
		t.Fatalf("got = %v", got)
	}
	if n := m.LiberarRetidosDaPartida(ctx); n != 0 {
		t.Fatalf("a fila foi entregue de novo (%d): segundo reinício repetiria mensagens", n)
	}
}

func TestDrenoDesligadoNaoMudaNada(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	r, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "n1", Text: "normal"})
	if err != nil || r.Queued {
		t.Fatalf("sem dreno devia ir direto: %+v %v", r, err)
	}
	esperaUsuarios(t, m, s.ID, 1)
}

// Achado alta (revisão do PR #182): enviar da mãe a filha concluída durante o dreno ficava retido sem a origem (doDono), saía como
// Input do daemon, `concluded` seguia 1 e o ScanConcluded encerrava a filha: a correção sumia. A origem é guardada e `concluded` zera antes de reter.
func TestDrenoInputDoDonoEmConcluidaZeraConcludedEGuardaOrigem(t *testing.T) {
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = st.SetConcluded(ctx, s.ID, true)
	m.IniciarDreno(time.Now(), time.Now().Add(time.Hour))
	if err := m.InputDoDono(ctx, s.ID, "corrige isso"); err != nil {
		t.Fatal(err)
	}
	if ativo, _, _, fila := m.DrenoInfo(); !ativo || fila != 1 {
		t.Fatalf("a mensagem devia ficar retida (ativo=%v fila=%d)", ativo, fila)
	}
	got, _ := st.GetSession(ctx, s.ID)
	if got.Concluded {
		t.Fatal("concluded devia zerar já ao reter (senão o ScanConcluded encerra a filha antes da entrega)")
	}
	if len(m.dreno.fila) != 1 || !m.dreno.fila[0].DoDono {
		t.Fatalf("o retido devia guardar a origem do dono: %+v", m.dreno.fila)
	}
}

// Input do daemon (aviso, retomada) retido NÃO reabre filha concluída: a origem é preservada como false.
func TestDrenoInputDoDaemonNaoGuardaOrigemDono(t *testing.T) {
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = st.SetConcluded(ctx, s.ID, true)
	m.IniciarDreno(time.Now(), time.Now().Add(time.Hour))
	if err := m.Input(ctx, s.ID, "aviso"); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetSession(ctx, s.ID)
	if !got.Concluded || m.dreno.fila[0].DoDono {
		t.Fatal("Input do daemon não pode reabrir filha concluída")
	}
}

// Achado média: salvarFilaDreno fora do mutex deixava uma gravação velha vencer a nova (mensagem perdida ou duplicada depois do reinício).
func TestDrenoFilaGravadaSempreIgualAMemoria(t *testing.T) {
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	m.IniciarDreno(time.Now(), time.Now().Add(time.Hour))
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			m.retemNoDreno(ctx, retido{Tipo: "input", Sessao: s.ID, Texto: fmt.Sprintf("m%d", i)})
		}(i)
	}
	wg.Wait()
	v, _ := st.GetMeta(ctx, metaDrenoFila)
	var gravada []retido
	_ = json.Unmarshal([]byte(v), &gravada)
	if len(gravada) != 60 {
		t.Fatalf("a fila gravada (%d) devia ter as 60 mensagens retidas", len(gravada))
	}
}

// Achado média (revisão do PR #182, lote 4, plano 75e): mensagem que já estava na fila do próprio chat (turno em andamento quando o
// dreno ligou) saía junto ao fechar o turno e abria outro turno que morria no Sair. Com dreno ligado a fila é retida (e o
// client_id sai do idem, para a entrega depois da subida não virar Duplicate).
func TestFilaDoChatFicaRetidaQuandoODrenoLiga(t *testing.T) {
	t.Parallel()
	r := novoRunnerSemProcesso()
	dreno := true
	r.opt.DrenoAtivo = func() bool { return dreno }
	r.idem = map[string]struct{}{"a": {}, "b": {}}
	r.queue = []chatPend{
		{id: "a", req: api.ChatMessageRequest{ClientID: "a", Text: "um"}, text: "um"},
		{id: "b", req: api.ChatMessageRequest{ClientID: "b", Text: "dois"}, text: "dois"},
	}
	r.mu.Lock()
	content := r.drainQueueLocked()
	retidas := r.paraReter
	r.mu.Unlock()
	if content != nil || r.active {
		t.Fatalf("com dreno ligado a fila não pode abrir turno: content=%v active=%v", content, r.active)
	}
	if len(retidas) != 2 || retidas[0].ClientID != "a" || retidas[1].ClientID != "b" {
		t.Fatalf("a fila devia ser devolvida na ordem para o dreno: %+v", retidas)
	}
	if len(r.queue) != 0 {
		t.Fatalf("fila do runner devia esvaziar: %d", len(r.queue))
	}
	if _, dup := r.idem["a"]; dup {
		t.Fatal("o client_id retido tem de sair do idem, senão a entrega depois da subida vira Duplicate e some")
	}
	// sem dreno, comportamento de sempre: as duas viram um turno só
	dreno = false
	r.paraReter = nil
	r.queue = []chatPend{{id: "c", text: "tres"}}
	r.mu.Lock()
	content = r.drainQueueLocked()
	r.mu.Unlock()
	if content == nil || !r.active {
		t.Fatal("sem dreno a fila devia sair e abrir o turno")
	}
}

// Plano 75f (achado baixa do PR #182): paraReter só é esvaziado por reterFila() em handleResult. Este teste prende o acoplamento
// pelo caminho real (linha "result" do agente): a fila retirada chega ao dreno uma vez, na ordem, e um segundo fim de turno não
// a reentrega (nada se perde nem duplica).
func TestFimDeTurnoEntregaFilaRetidaAoDrenoUmaVezSo(t *testing.T) {
	t.Parallel()
	r := novoRunnerSemProcesso()
	r.opt.DrenoAtivo = func() bool { return true }
	var entregues [][]api.ChatMessageRequest
	r.opt.Reter = func(reqs []api.ChatMessageRequest) bool {
		entregues = append(entregues, append([]api.ChatMessageRequest(nil), reqs...))
		return true
	}
	r.idem = map[string]struct{}{"a": {}, "b": {}}
	r.queue = []chatPend{
		{id: "a", req: api.ChatMessageRequest{ClientID: "a", Text: "um"}, text: "um"},
		{id: "b", req: api.ChatMessageRequest{ClientID: "b", Text: "dois"}, text: "dois"},
	}
	res := []byte(`{"type":"result","subtype":"success","total_cost_usd":0.001,"usage":{"input_tokens":1,"output_tokens":1}}`)
	r.handleLine(res)
	if len(entregues) != 1 || len(entregues[0]) != 2 || entregues[0][0].ClientID != "a" || entregues[0][1].ClientID != "b" {
		t.Fatalf("o dreno devia receber a fila uma vez, na ordem: %+v", entregues)
	}
	r.mu.Lock()
	sobra := len(r.paraReter)
	r.mu.Unlock()
	if sobra != 0 {
		t.Fatalf("paraReter devia esvaziar no mesmo fim de turno: %d", sobra)
	}
	r.handleLine(res)
	if len(entregues) != 1 {
		t.Fatalf("segundo fim de turno reentregou a fila: %+v", entregues)
	}
}

// Plano 75g. Defeito: a entrega zerava/esvaziava a fila antes de entregar; falha no meio fazia a mensagem do dono sumir.
func TestDrenoFalhaDeEntregaMantemRetidaENaoInverteOrdem(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	m.IniciarDreno(time.Now(), time.Now().Add(time.Minute))
	for _, c := range []struct{ sessao, id, txt string }{{s.ID, "a1", "boa-1"}, {s.ID, "b1", "falha"}, {s.ID, "a2", "boa-2"}} {
		m.dreno.mu.Lock()
		m.dreno.seq++
		r := retido{Seq: m.dreno.seq, Tipo: "chat", Sessao: c.sessao, Req: &api.ChatMessageRequest{ClientID: c.id, Text: c.txt}}
		if c.id == "b1" { // erro TEMPORÁRIO (texto vazio é recusado com InvalidError); sessão inexistente seria definitivo e sairia da fila
			r = retido{Seq: m.dreno.seq, Tipo: "input", Sessao: s.ID, Texto: "", TS: "falha"}
		}
		m.dreno.fila = append(m.dreno.fila, r)
		m.dreno.mu.Unlock()
	}
	m.salvarFilaDreno(ctx)
	if n := m.EncerrarDreno(ctx); n != 1 {
		t.Fatalf("entregou %d, queria só a 1ª", n)
	}
	esperaUsuarios(t, m, s.ID, 1)
	if _, _, _, fila := m.DrenoInfo(); fila != 2 {
		t.Fatalf("fila = %d, queria 2 (a falhada e a seguinte seguem retidas)", fila)
	}
	v, _ := m.st.GetMeta(ctx, metaDrenoFila)
	if strings.Contains(v, "boa-1") || !strings.Contains(v, `"ts":"falha"`) || !strings.Contains(v, "boa-2") {
		t.Fatalf("meta não reflete o retrato (entregue fora, pendentes dentro): %q", v)
	}
	if got := usuarioTextos(t, m, s.ID); strings.Contains(strings.Join(got, "|"), "boa-2") {
		t.Fatalf("a 2ª boa passou na frente da falhada: %v", got)
	}
}

// Defeito: queda no meio da entrega repetia as já entregues na subida seguinte (fila inteira regravada só no fim).
func TestDrenoPartidaNaoRepeteEntreguesAposFalha(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	reqs := []retido{
		{Seq: 1, Tipo: "chat", Sessao: s.ID, Req: &api.ChatMessageRequest{ClientID: "k1", Text: "um"}},
		{Seq: 2, Tipo: "input", Sessao: s.ID, Texto: "", TS: "dois"}, // erro temporário (InvalidError)
	}
	b, _ := json.Marshal(reqs)
	_ = m.st.SetMeta(ctx, metaDrenoFila, string(b))
	if n := m.LiberarRetidosDaPartida(ctx); n != 1 {
		t.Fatalf("entregou %d, queria 1", n)
	}
	v, _ := m.st.GetMeta(ctx, metaDrenoFila)
	if strings.Contains(v, "um") || !strings.Contains(v, `"ts":"dois"`) {
		t.Fatalf("meta = %q: a entregue devia sair e a falhada ficar", v)
	}
	if n := m.LiberarRetidosDaPartida(ctx); n != 0 {
		t.Fatalf("nova partida entregou %d (repetiu ou perdeu)", n)
	}
	if got := esperaUsuarios(t, m, s.ID, 1); len(got) != 1 {
		t.Fatalf("duplicou: %v", got)
	}
}

// Plano 75h. Defeito: item que nunca pode ser entregue (sessão apagada) travava a fila inteira para sempre, repetindo log e aviso.
func TestDrenoSessaoApagadaNaoTravaAsDemaisEAvisaUmaVez(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	orq, _, err := m.Create(ctx, chatReq(t.TempDir()), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.st.SetOrchestrator(ctx, orq.ID, true, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	m.IniciarDreno(time.Now(), time.Now().Add(time.Minute))
	for _, c := range []struct{ sessao, id, txt string }{{"sessao-apagada", "x1", "texto-do-dono-perdido"}, {s.ID, "a1", "boa-1"}} {
		m.dreno.mu.Lock()
		m.dreno.seq++
		m.dreno.fila = append(m.dreno.fila, retido{Seq: m.dreno.seq, Tipo: "chat", Sessao: c.sessao, Req: &api.ChatMessageRequest{ClientID: c.id, Text: c.txt}})
		m.dreno.mu.Unlock()
	}
	m.salvarFilaDreno(ctx)
	if n := m.EncerrarDreno(ctx); n != 1 {
		t.Fatalf("entregou %d, queria 1 (a boa passa por cima da apagada)", n)
	}
	esperaUsuarios(t, m, s.ID, 1)
	if _, _, _, fila := m.DrenoInfo(); fila != 0 {
		t.Fatalf("fila = %d, queria 0: a apagada tem de sair", fila)
	}
	if n := m.EncerrarDreno(ctx); n != 0 {
		t.Fatalf("segunda passada entregou %d", n)
	}
	v, _ := m.st.GetMeta(ctx, metaDrenoDescartes)
	if !strings.Contains(v, "texto-do-dono-perdido") {
		t.Fatalf("texto descartado não foi guardado: %q", v)
	}
	avisos := 0
	for _, x := range usuarioTextos(t, m, orq.ID) {
		if strings.Contains(x, "texto-do-dono-perdido") {
			avisos++
		}
	}
	if avisos != 1 {
		t.Fatalf("avisou %d vezes, queria 1", avisos)
	}
}

// Plano 75h. Defeito: erro temporário sem limite travava a fila; ao esgotar as tentativas sai como o definitivo.
func TestDrenoTentativasEsgotadasTiramDaFila(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	m.dreno.mu.Lock()
	m.dreno.fila = []retido{{Seq: 1, Tipo: "input", Sessao: s.ID, Texto: ""}}
	m.dreno.seq = 1
	m.dreno.mu.Unlock()
	for i := 0; i < maxTentativasDreno; i++ {
		m.entregarRetidosDaFila(ctx, true)
	}
	if _, _, _, fila := m.DrenoInfo(); fila != 0 {
		t.Fatalf("fila = %d depois de %d tentativas, queria 0", fila, maxTentativasDreno)
	}
}

// Plano 75h. Defeito: depois de EncerrarDreno com retida por falha, mensagem nova ia direto à sessão e passava na frente.
func TestDrenoNovaMensagemAposEncerrarRespeitaARetida(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	m.dreno.mu.Lock()
	m.dreno.seq = 1
	m.dreno.fila = []retido{{Seq: 1, Tipo: "input", Sessao: s.ID, Texto: "", TS: "x"}} // falha temporária; fica retida
	m.dreno.mu.Unlock()
	m.EncerrarDreno(ctx)
	if _, _, _, fila := m.DrenoInfo(); fila != 1 {
		t.Fatalf("pré-condição: fila = %d, queria 1", fila)
	}
	if err := m.Input(ctx, s.ID, "nova-depois"); err != nil {
		t.Fatal(err)
	}
	if got := usuarioTextos(t, m, s.ID); strings.Contains(strings.Join(got, "|"), "nova-depois") {
		t.Fatalf("a nova passou na frente da retida: %v", got)
	}
	m.dreno.mu.Lock()
	n, ultimo := len(m.dreno.fila), m.dreno.fila[len(m.dreno.fila)-1].Texto
	m.dreno.mu.Unlock()
	if n != 2 || ultimo != "nova-depois" {
		t.Fatalf("a nova devia ir ao fim da fila (n=%d, último=%q)", n, ultimo)
	}
}

// relogioDreno: relógio e agendador falsos (sem sleep): avancar dispara, na hora, os timers vencidos.
type relogioDreno struct {
	mu     sync.Mutex
	agora  time.Time
	timers []*timerDreno
}
type timerDreno struct {
	quando    time.Time
	f         func()
	cancelado bool
}

func (r *relogioDreno) hora() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.agora }
func (r *relogioDreno) agendar(d time.Duration, f func()) func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := &timerDreno{quando: r.agora.Add(d), f: f}
	r.timers = append(r.timers, t)
	return func() { r.mu.Lock(); t.cancelado = true; r.mu.Unlock() }
}
func (r *relogioDreno) vivos() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, t := range r.timers {
		if !t.cancelado {
			n++
		}
	}
	return n
}
func (r *relogioDreno) avancar(d time.Duration) {
	r.mu.Lock()
	r.agora = r.agora.Add(d)
	var vencidos []*timerDreno
	for _, t := range r.timers {
		if !t.cancelado && !t.quando.After(r.agora) {
			t.cancelado = true
			vencidos = append(vencidos, t)
		}
	}
	r.mu.Unlock()
	for _, t := range vencidos {
		t.f()
	}
}

func relogioNoManager(m *Manager) *relogioDreno {
	r := &relogioDreno{agora: time.Now()}
	m.dreno.mu.Lock()
	m.dreno.agora, m.dreno.agendar = r.hora, r.agendar
	m.dreno.mu.Unlock()
	return r
}

func filaDe(m *Manager, itens ...retido) {
	m.dreno.mu.Lock()
	for _, r := range itens {
		m.dreno.seq++
		r.Seq = m.dreno.seq
		m.dreno.fila = append(m.dreno.fila, r)
	}
	m.dreno.mu.Unlock()
}

// Plano 75i. Defeito: erro temporário com o dreno desligado deixava a mensagem retida até chegar outra ou o daemon reiniciar.
func TestDrenoFalhaTemporariaReagendaSozinhaComBackoff(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	rel := relogioNoManager(m)
	filaDe(m, retido{Tipo: "input", Sessao: s.ID, Texto: ""}) // texto vazio: InvalidError (temporário)
	m.EncerrarDreno(ctx)
	if _, _, _, fila := m.DrenoInfo(); fila != 1 {
		t.Fatalf("fila = %d, queria 1", fila)
	}
	if rel.vivos() != 1 {
		t.Fatalf("timers vivos = %d, queria 1 (reagendamento)", rel.vivos())
	}
	m.dreno.mu.Lock()
	m.dreno.fila[0].Texto = "entregue-pelo-retry" // a causa temporária passou
	m.dreno.mu.Unlock()
	rel.avancar(time.Second) // antes do backoff de 2 s: nada
	if got := usuarioTextos(t, m, s.ID); strings.Contains(strings.Join(got, "|"), "entregue-pelo-retry") {
		t.Fatalf("entregou antes do backoff: %v", got)
	}
	rel.avancar(time.Second)
	esperaUsuarios(t, m, s.ID, 1)
	if _, _, _, fila := m.DrenoInfo(); fila != 0 {
		t.Fatalf("fila = %d, queria 0 depois do retry", fila)
	}
	if rel.vivos() != 0 {
		t.Fatalf("sobrou timer vivo: %d", rel.vivos())
	}
}

// Plano 75i. Defeito: a cabeça falhando (sessão A) bloqueava as retidas da sessão B.
func TestDrenoSessaoComFalhaNaoBloqueiaOutraSessao(t *testing.T) {
	ctx := context.Background()
	m, a := chatViva(t)
	b, _, err := m.Create(ctx, chatReq(t.TempDir()), "", "")
	if err != nil {
		t.Fatal(err)
	}
	relogioNoManager(m)
	filaDe(m,
		retido{Tipo: "input", Sessao: a.ID, Texto: ""},
		retido{Tipo: "chat", Sessao: b.ID, Req: &api.ChatMessageRequest{ClientID: "b1", Text: "da-sessao-b"}},
		retido{Tipo: "chat", Sessao: a.ID, Req: &api.ChatMessageRequest{ClientID: "a2", Text: "a-depois"}},
	)
	if n := m.EncerrarDreno(ctx); n != 1 {
		t.Fatalf("entregou %d, queria 1 (só a da B)", n)
	}
	esperaUsuarios(t, m, b.ID, 1)
	if got := usuarioTextos(t, m, a.ID); strings.Contains(strings.Join(got, "|"), "a-depois") {
		t.Fatalf("a 2ª da A passou na frente da falhada: %v", got)
	}
	if _, _, _, fila := m.DrenoInfo(); fila != 2 {
		t.Fatalf("fila = %d, queria 2 (as da A)", fila)
	}
}

// Plano 75i. Defeito: mensagem retida durante uma entrega que já passou do último item ficava sem gatilho (flag entregando ocupada).
func TestDrenoNovaRetidaDuranteEntregaNaoFicaSemGatilho(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	filaDe(m, retido{Tipo: "chat", Sessao: s.ID, Req: &api.ChatMessageRequest{ClientID: "p1", Text: "primeira"}})
	var uma sync.Once
	m.dreno.testeAposEntrega = func() {
		uma.Do(func() {
			// a mensagem nova chega com a 1ª ainda na fila (retida pendente) e a flag entregando ocupada
			if !m.retemNoDreno(ctx, retido{Tipo: "chat", Sessao: s.ID, Req: &api.ChatMessageRequest{ClientID: "p2", Text: "segunda"}}) {
				t.Error("a nova devia ter sido retida atrás da pendente")
			}
		})
	}
	m.EncerrarDreno(ctx)
	got := esperaUsuarios(t, m, s.ID, 2)
	if got[0] != "primeira" || got[1] != "segunda" {
		t.Fatalf("ordem/entrega = %v", got)
	}
	if _, _, _, fila := m.DrenoInfo(); fila != 0 {
		t.Fatalf("fila = %d, queria 0", fila)
	}
}

// Plano 75i. Defeito: timer de reagendamento sobrevivia ao Shutdown (goroutine órfã).
func TestDrenoShutdownCancelaReagendamento(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	rel := relogioNoManager(m)
	filaDe(m, retido{Tipo: "input", Sessao: s.ID, Texto: ""})
	m.EncerrarDreno(ctx)
	if rel.vivos() != 1 {
		t.Fatalf("timers = %d, queria 1", rel.vivos())
	}
	m.Shutdown()
	if rel.vivos() != 0 {
		t.Fatalf("Shutdown deixou %d timer(s) vivo(s)", rel.vivos())
	}
}

// I6 (revisão Opus do #218). Defeito: a fila volta da meta com as Seq do processo anterior, mas o contador recomeçava em 0;
// mensagem nova do dono colidia com uma retida e a remoção por Seq apagava a errada (uma perdida, outra duplicada).
func TestDrenoPartidaRetomaContadorSeqDaFilaRestaurada(t *testing.T) {
	ctx := context.Background()
	m, s := chatViva(t)
	reqs := []retido{
		{Seq: 1, Tipo: "input", Sessao: s.ID, Texto: "", TS: "a"}, // falha temporária (texto vazio): fica
		{Seq: 2, Tipo: "input", Sessao: s.ID, Texto: "", TS: "b"},
	}
	b, _ := json.Marshal(reqs)
	_ = m.st.SetMeta(ctx, metaDrenoFila, string(b))
	m.LiberarRetidosDaPartida(ctx)
	m.dreno.mu.Lock()
	seq := m.dreno.seq
	m.dreno.mu.Unlock()
	if seq < 2 {
		t.Fatalf("contador seq = %d depois de restaurar a fila com Seq 1 e 2: a próxima mensagem colidiria", seq)
	}
}
