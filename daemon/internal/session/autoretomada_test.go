package session

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 42: retomada automática quando o turno acaba por erro de API (hook StopFailure).

const recuoTeste = 80 * time.Millisecond

func mgrAuto(t *testing.T) (*Manager, *store.Store, string) {
	t.Helper()
	return mgrAutoRecuo(t, recuoTeste)
}

// mgrAutoRecuo: recuo configurável. Testes que encerram a sessão ANTES do recuo vencer usam um recuo folgado: sob -race e carga
// paralela o End() pode demorar mais que 80 ms e o recuo vencia antes do encerramento (falso positivo do plano 76).
func mgrAutoRecuo(t *testing.T, recuo time.Duration) (*Manager, *store.Store, string) {
	t.Helper()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) {
		o.RecuoRetomada = []time.Duration{recuo, recuo, recuo}
		o.PendingAfter = time.Minute
	})
	return m, st, dir
}

func novaSessao(t *testing.T, m *Manager, dir string) string {
	t.Helper()
	s, _, err := m.Create(context.Background(), req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

// falhaDeAPI simula o fim de turno por erro: o turno começa e o hook StopFailure chega com o erro.
func falhaDeAPI(m *Manager, id, erro, detalhe string) {
	ctx := context.Background()
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, id, status.Event{Kind: status.Stop, Err: erro, ErrDetail: detalhe})
}

func continuesEnviados(t *testing.T, m *Manager, id string) int {
	t.Helper()
	p, err := m.Attach(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	// o "cat" devolve o que recebe; cada continue aparece duas vezes (eco do PTY + saída do cat)
	return strings.Count(output(p), mensagemContinuar) / 2
}

func contaEventos(t *testing.T, st *store.Store, id, typ string) int {
	t.Helper()
	n, err := st.CountEventsSince(context.Background(), id, typ, "1970-01-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func motivo(m *Manager, id string) string {
	s, _ := m.Get(context.Background(), id)
	return s.StoppedReason
}

// Item A/B: cada erro de instabilidade da API retoma com "continue" depois do recuo.
func TestErroDeAPIDeInstabilidadeRetomaComContinue(t *testing.T) {
	t.Parallel()
	casos := []struct{ nome, erro, detalhe string }{
		{"server_error (500/502/503/529)", "server_error", ""},
		{"erro de rede com a mensagem real do Claude", "server_error", "API Error: Connection lost mid-response. The response above may be incomplete."},
		{"DNS/rede fora", "server_error", "API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)"},
		{"unknown com 529 overloaded", "unknown", `API Error: 529 {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`},
		{"unknown com 503", "unknown", "API Error: 503 Service Unavailable"},
		{"unknown com timeout", "unknown", "API Error: Request timed out."},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			m, st, dir := mgrAuto(t)
			id := novaSessao(t, m, dir)
			falhaDeAPI(m, id, c.erro, c.detalhe)
			if got := motivo(m, id); got != StopErroAPI {
				t.Fatalf("stopped_reason = %q, quer %q (recuando)", got, StopErroAPI)
			}
			if got := statusOf(m, id); got != "parada" {
				t.Fatalf("durante o recuo a sessão fica parada, veio %q", got)
			}
			waitFor(t, "o continue ser enviado", func() bool { return continuesEnviados(t, m, id) == 1 })
			if n := contaEventos(t, st, id, EventoRetomadaAuto); n != 1 {
				t.Errorf("auto_resume gravados = %d, quer 1", n)
			}
		})
	}
}

// Item A: o que repetir não resolve NÃO retoma: cota da conta (só avisa), login, cobrança, pedido inválido.
func TestErroQueNaoEInstabilidadeNaoRetoma(t *testing.T) {
	t.Parallel()
	casos := []struct{ nome, erro, detalhe, motivo string }{
		{"429/limite de cota", "rate_limit", "You've hit your 5-hour limit · resets 7:50am (America/Sao_Paulo)", StopLimiteConta},
		{"limite semanal", "rate_limit", "You've hit your weekly limit", StopLimiteConta},
		{"não logado", "authentication_failed", "Not logged in · Please run /login", StopErroAPIDefinitivo},
		{"cobrança", "billing_error", "", StopErroAPIDefinitivo},
		{"pedido inválido", "invalid_request", "", StopErroAPIDefinitivo},
		{"unknown sem sinal de instabilidade", "unknown", "alguma coisa estranha", StopErroAPIDefinitivo},
		{"unknown que cita 429", "unknown", "API Error: 429 rate_limit_error", StopLimiteConta},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			m, st, dir := mgrAuto(t)
			id := novaSessao(t, m, dir)
			falhaDeAPI(m, id, c.erro, c.detalhe)
			time.Sleep(4 * recuoTeste)
			if n := continuesEnviados(t, m, id); n != 0 {
				t.Fatalf("enviou %d continue, não devia retomar", n)
			}
			if got := motivo(m, id); got != c.motivo {
				t.Errorf("stopped_reason = %q, quer %q", got, c.motivo)
			}
			if n := contaEventos(t, st, id, EventoRetomadaAuto); n != 0 {
				t.Errorf("auto_resume gravados = %d, quer 0", n)
			}
			if n := contaEventos(t, st, id, "api_error"); n != 1 {
				t.Errorf("api_error gravados = %d, quer 1 (fica no histórico)", n)
			}
		})
	}
}

// Esc do dono e fim de turno normal chegam como Stop SEM erro: nunca retomam.
func TestFimDeTurnoNormalOuEscNaoRetoma(t *testing.T) {
	t.Parallel()
	m, st, dir := mgrAuto(t)
	id := novaSessao(t, m, dir)
	ctx := context.Background()
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, id, status.Event{Kind: status.Stop})
	time.Sleep(4 * recuoTeste)
	if n := continuesEnviados(t, m, id); n != 0 {
		t.Fatalf("enviou %d continue após fim normal/Esc", n)
	}
	if n := contaEventos(t, st, id, EventoRetomadaAuto); n != 0 {
		t.Errorf("auto_resume = %d, quer 0", n)
	}
	if got := motivo(m, id); got != StopFimDoTurno {
		t.Errorf("stopped_reason = %q, quer fim_do_turno", got)
	}
}

// O dono mandou um prompt no meio do recuo (hook UserPromptSubmit): a retomada é cancelada.
func TestDonoDigitouDuranteORecuoCancela(t *testing.T) {
	t.Parallel()
	m, st, dir := mgrAuto(t)
	id := novaSessao(t, m, dir)
	falhaDeAPI(m, id, "server_error", "")
	m.Apply(context.Background(), id, status.Event{Kind: status.UserPrompt}) // o dono escreveu outra coisa
	time.Sleep(4 * recuoTeste)
	if n := continuesEnviados(t, m, id); n != 0 {
		t.Fatalf("enviou %d continue por cima do que o dono escreveu", n)
	}
	if n := contaEventos(t, st, id, EventoRetomadaAuto); n != 0 {
		t.Errorf("auto_resume = %d, quer 0", n)
	}
}

// O dono começou a digitar no terminal (bytes no PTY, ainda sem Enter): "continue" colaria no texto dele.
func TestTeclasNoTerminalDuranteORecuoCancelam(t *testing.T) {
	t.Parallel()
	m, _, dir := mgrAuto(t)
	id := novaSessao(t, m, dir)
	falhaDeAPI(m, id, "server_error", "")
	p, _ := m.Attach(context.Background(), id)
	_, _ = p.Write([]byte("meu texto"))
	time.Sleep(4 * recuoTeste)
	if n := strings.Count(output(p), mensagemContinuar); n != 0 {
		t.Fatalf("enviou continue por cima do texto do dono (%d)", n)
	}
}

// Item B: com 3 retomadas na última hora (inclusive as do reinício do plano 18), para e marca o motivo.
func TestLimiteDeRetomadasParaEAvisa(t *testing.T) {
	t.Parallel()
	m, st, dir := mgrAuto(t)
	id := novaSessao(t, m, dir)
	ctx := context.Background()
	for i := 0; i < MaxRetomadasPorHora; i++ {
		_ = st.AddEvent(ctx, id, EventoRetomadaAuto, `{}`, store.Now())
	}
	falhaDeAPI(m, id, "server_error", "")
	time.Sleep(4 * recuoTeste)
	if n := continuesEnviados(t, m, id); n != 0 {
		t.Fatalf("passou do limite e enviou %d continue", n)
	}
	if got := motivo(m, id); got != StopLimiteRetomadas {
		t.Errorf("stopped_reason = %q, quer %q", got, StopLimiteRetomadas)
	}
	if n := contaEventos(t, st, id, "auto_resume_limit"); n != 1 {
		t.Errorf("auto_resume_limit = %d, quer 1", n)
	}
}

// Laço real: o erro volta a cada tentativa. Para depois de 3, sem a 4ª.
func TestErroQueSeRepeteParaDepoisDeTresRetomadas(t *testing.T) {
	t.Parallel()
	m, st, dir := mgrAuto(t)
	id := novaSessao(t, m, dir)
	for i := 1; i <= MaxRetomadasPorHora+1; i++ {
		falhaDeAPI(m, id, "server_error", "")
		if i <= MaxRetomadasPorHora {
			want := i
			waitFor(t, fmt.Sprintf("a retomada %d", want), func() bool { return contaEventos(t, st, id, EventoRetomadaAuto) == want })
		}
		time.Sleep(3 * recuoTeste)
	}
	if n := contaEventos(t, st, id, EventoRetomadaAuto); n != MaxRetomadasPorHora {
		t.Fatalf("retomadas = %d, quer exatamente %d", n, MaxRetomadasPorHora)
	}
	if got := motivo(m, id); got != StopLimiteRetomadas {
		t.Errorf("stopped_reason = %q, quer %q", got, StopLimiteRetomadas)
	}
}

// Evento duplicado: o mesmo StopFailure entregue duas vezes gera uma retomada só.
func TestEventoDuplicadoRetomaUmaVezSo(t *testing.T) {
	t.Parallel()
	m, st, dir := mgrAuto(t)
	id := novaSessao(t, m, dir)
	ctx := context.Background()
	m.Apply(ctx, id, status.Event{Kind: status.UserPrompt})
	e := status.Event{Kind: status.Stop, Err: "server_error"}
	m.Apply(ctx, id, e)
	m.Apply(ctx, id, e)
	m.Apply(ctx, id, e)
	waitFor(t, "o continue", func() bool { return continuesEnviados(t, m, id) >= 1 })
	time.Sleep(4 * recuoTeste)
	if n := continuesEnviados(t, m, id); n != 1 {
		t.Fatalf("continue enviados = %d, quer 1", n)
	}
	if n := contaEventos(t, st, id, EventoRetomadaAuto); n != 1 {
		t.Errorf("auto_resume = %d, quer 1", n)
	}
}

// Chave global desligada (meta): detecta e registra, mas não envia nada.
func TestChaveDesligadaNaoRetoma(t *testing.T) {
	t.Parallel()
	m, st, dir := mgrAuto(t)
	id := novaSessao(t, m, dir)
	ctx := context.Background()
	if err := m.SetRetomadaAutomatica(ctx, false); err != nil {
		t.Fatal(err)
	}
	if m.RetomadaAutomatica(ctx) {
		t.Fatal("a chave devia estar desligada")
	}
	falhaDeAPI(m, id, "server_error", "")
	time.Sleep(4 * recuoTeste)
	if n := continuesEnviados(t, m, id); n != 0 {
		t.Fatalf("chave desligada e enviou %d continue", n)
	}
	if got := motivo(m, id); got != StopErroAPI {
		t.Errorf("stopped_reason = %q, quer %q", got, StopErroAPI)
	}
	if n := contaEventos(t, st, id, "api_error"); n != 1 {
		t.Errorf("api_error = %d, quer 1", n)
	}
}

// Desligar a chave DURANTE o recuo também cancela.
func TestDesligarADuranteORecuoCancela(t *testing.T) {
	t.Parallel()
	m, _, dir := mgrAuto(t)
	id := novaSessao(t, m, dir)
	falhaDeAPI(m, id, "server_error", "")
	if err := m.SetRetomadaAutomatica(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * recuoTeste)
	if n := continuesEnviados(t, m, id); n != 0 {
		t.Fatalf("enviou %d continue com a chave desligada", n)
	}
}

func TestChaveComecaLigada(t *testing.T) {
	t.Parallel()
	m, _, _ := mgrAuto(t)
	if !m.RetomadaAutomatica(context.Background()) {
		t.Fatal("padrão: ligada")
	}
	if err := m.SetRetomadaAutomatica(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !m.RetomadaAutomatica(context.Background()) {
		t.Fatal("ligada de novo")
	}
}

// Reinício do daemon no meio do recuo: o timer em memória some, mas o motivo "erro_api" está no banco;
// o daemon novo rearma e envia UM continue (não zero, não dois).
func TestReinicioNoMeioDoRecuoRearmaEEnviaUmaVez(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) {
		o.RecuoRetomada = []time.Duration{time.Hour} // o daemon antigo nunca chega a enviar
		o.PendingAfter = time.Minute
	})
	id := novaSessao(t, m, dir)
	falhaDeAPI(m, id, "server_error", "")
	if got := motivo(m, id); got != StopErroAPI {
		t.Fatalf("stopped_reason = %q, quer %q", got, StopErroAPI)
	}
	m.Shutdown()

	fl := &fakeLauncher{script: "cat"}
	m2 := New(st, Options{Launcher: fl, PendingAfter: time.Minute, EnterDelay: 10 * time.Millisecond, StopGrace: time.Second, RecuoRetomada: []time.Duration{recuoTeste}})
	t.Cleanup(m2.Shutdown)
	if _, errs := m2.RestoreOnStart(ctx); len(errs) != 0 {
		t.Fatal(errs)
	}
	if got := promptsDe(fl); len(got) != 1 || got[0] != "" {
		t.Fatalf("o reinício não deve mandar a mensagem de retomada do plano 18 a sessão parada: %q", got)
	}
	waitFor(t, "o continue do daemon novo", func() bool { return continuesEnviados(t, m2, id) == 1 })
	time.Sleep(4 * recuoTeste)
	if n := continuesEnviados(t, m2, id); n != 1 {
		t.Fatalf("continue = %d, quer 1", n)
	}
	if n := contaEventos(t, st, id, EventoRetomadaAuto); n != 1 {
		t.Errorf("auto_resume = %d, quer 1", n)
	}
}

// Sessão encerrada no meio do recuo: nada é enviado (nem erro).
func TestEncerrarNoMeioDoRecuoNaoEnvia(t *testing.T) {
	t.Parallel()
	const recuo = 1500 * time.Millisecond
	m, st, dir := mgrAutoRecuo(t, recuo)
	id := novaSessao(t, m, dir)
	falhaDeAPI(m, id, "server_error", "")
	if err := m.End(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	time.Sleep(recuo + 500*time.Millisecond) // passa do vencimento do recuo: se o End não tivesse cancelado, já teria enviado
	if n := contaEventos(t, st, id, EventoRetomadaAuto); n != 0 {
		t.Fatalf("auto_resume = %d em sessão encerrada", n)
	}
}

// Item C: a retomada vira evento SSE "session.auto_resume" e linha de histórico com n/max e o erro.
func TestRetomadaPublicaEventoComContagem(t *testing.T) {
	t.Parallel()
	m, st, dir := mgrAuto(t)
	ch, cancel := m.Events()
	defer cancel()
	id := novaSessao(t, m, dir)
	falhaDeAPI(m, id, "server_error", "API Error: Connection lost mid-response.")
	var got api.SessionAutoResumeData
	deadline := time.After(5 * time.Second)
loop:
	for {
		select {
		case ev := <-ch:
			if ev.Type == api.EventSessionAutoResume {
				got = ev.Data.(api.SessionAutoResumeData)
				break loop
			}
		case <-deadline:
			t.Fatal("não chegou session.auto_resume")
		}
	}
	if got.SessionID != id || got.N != 1 || got.Max != MaxRetomadasPorHora || got.Error != "server_error" || !strings.Contains(got.Message, "1/3") {
		t.Errorf("evento = %+v", got)
	}
	evs, _ := st.Events(context.Background(), id)
	achou := false
	for _, e := range evs {
		if e.Type == EventoRetomadaAuto && strings.Contains(e.Data, `"n":1`) && strings.Contains(e.Data, `"error":"server_error"`) {
			achou = true
		}
	}
	if !achou {
		t.Errorf("auto_resume sem n/erro no histórico: %+v", evs)
	}
}

func TestClassificarErroDeAPI(t *testing.T) {
	t.Parallel()
	casos := []struct {
		erro, detalhe string
		want          classeErro
	}{
		{"server_error", "", erroInstavel},
		{"rate_limit", "", erroCota},
		{"authentication_failed", "", erroDefinitivo},
		{"billing_error", "", erroDefinitivo},
		{"invalid_request", "", erroDefinitivo},
		{"max_output_tokens", "", erroDefinitivo},
		{"unknown", "", erroDefinitivo},
		{"unknown", "API Error: 502 Bad Gateway", erroInstavel},
		{"unknown", "Overloaded", erroInstavel},
		{"unknown", "API Error: 429 Too Many Requests", erroCota},
		{"", "", erroDefinitivo},
	}
	for _, c := range casos {
		if got := classificarErroDeAPI(c.erro, c.detalhe); got != c.want {
			t.Errorf("classificar(%q,%q) = %v, quer %v", c.erro, c.detalhe, got, c.want)
		}
	}
}

func TestRecuoCresceComAsTentativas(t *testing.T) {
	t.Parallel()
	m := &Manager{opt: Options{}}
	m.opt.RecuoRetomada = recuosPadrao
	want := []time.Duration{30 * time.Second, 2 * time.Minute, 5 * time.Minute, 5 * time.Minute}
	for n, w := range want {
		if got := m.recuo(n); got != w {
			t.Errorf("recuo(%d) = %v, quer %v", n, got, w)
		}
	}
}

func TestTeclasDoDono(t *testing.T) {
	t.Parallel()
	casos := []struct {
		nome string
		in   string
		want bool
	}{
		{"texto", "oi", true},
		{"Enter", "\r", true},
		{"foco entrou/saiu (xterm responde sozinho)", "\x1b[I", false},
		{"foco saiu", "\x1b[O", false},
		{"posição do cursor", "\x1b[12;40R", false},
		{"atributos do dispositivo", "\x1b[?62;4c", false},
		{"resposta OSC de cor", "\x1b]11;rgb:0000/0000/0000\x07", false},
		{"foco seguido de texto do dono", "\x1b[Ioi", true},
		{"colar (bracketed paste)", "\x1b[200~texto\x1b[201~", true},
	}
	for _, c := range casos {
		if got := teclasDoDono([]byte(c.in)); got != c.want {
			t.Errorf("%s: teclasDoDono(%q) = %v, quer %v", c.nome, c.in, got, c.want)
		}
	}
}

// Defeito nomeado: o app aberto no terminal manda "foco" ao xterm a cada clique; isso não é o dono digitando e não
// pode cancelar a retomada.
func TestRespostaAutomaticaDoTerminalNaoCancelaARetomada(t *testing.T) {
	t.Parallel()
	m, st, dir := mgrAuto(t)
	id := novaSessao(t, m, dir)
	falhaDeAPI(m, id, "server_error", "")
	p, _ := m.Attach(context.Background(), id)
	_, _ = p.Write([]byte("\x1b[I"))
	waitFor(t, "o continue apesar do foco", func() bool { return contaEventos(t, st, id, EventoRetomadaAuto) == 1 })
}
