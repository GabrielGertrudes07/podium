package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 52: mover de conta com a sessão trabalhando (interrompe, espera parar por evento, encerra, retoma, avisa).

// falhaNoResume faz o Launcher recusar só a subida com resume (a retomada na conta nova), como numa conta sem cota.
type falhaNoResume struct{ fakeLauncher }

func (f *falhaNoResume) Command(s Spec) (Command, error) {
	if s.Resume {
		return Command{}, errors.New("conta sem cota")
	}
	return f.fakeLauncher.Command(s)
}

// falhaLigavel é o falhaNoResume que só recusa depois de ligado (a mãe também sobe com resume ao virar orquestradora).
type falhaLigavel struct {
	fakeLauncher
	falha atomic.Bool
}

func (f *falhaLigavel) Command(s Spec) (Command, error) {
	if s.Resume && f.falha.Load() {
		return Command{}, errors.New("conta sem cota")
	}
	return f.fakeLauncher.Command(s)
}

func mgrComLauncher(t *testing.T, l Launcher) (*Manager, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	m := New(st, Options{Launcher: l, PendingAfter: time.Minute, EnterDelay: 20 * time.Millisecond, StopGrace: time.Second, MoverEspera: 600 * time.Millisecond, MoverPoll: 10 * time.Millisecond})
	t.Cleanup(m.Shutdown)
	return m, st
}

// mgrMover sobe um Manager cujo "agente" grava no arquivo tudo o que o terminal lhe entrega (raw, sem eco): é por ele que o
// teste vê o Esc chegar. O teste faz o papel do hook Stop.
func mgrMover(t *testing.T, mut func(*Options)) (*Manager, *fakeLauncher, *store.Store, string, string) {
	t.Helper()
	dir := t.TempDir()
	recebido := filepath.Join(dir, "recebido.bin")
	script := "stty raw -echo; cat >> " + recebido
	m, fl, st, _ := newMgr(t, script, func(o *Options) {
		o.MoverEspera = 600 * time.Millisecond
		o.MoverPoll = 10 * time.Millisecond
		if mut != nil {
			mut(o)
		}
	})
	return m, fl, st, dir, recebido
}

func recebeu(arq string) string {
	b, _ := os.ReadFile(arq)
	return string(b)
}

func trabalhando(t *testing.T, m *Manager, dir string) string {
	t.Helper()
	s, _, err := m.Create(context.Background(), req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	m.Apply(context.Background(), s.ID, status.Event{Kind: status.UserPrompt})
	if got := statusOf(m, s.ID); got != api.StatusAtiva {
		t.Fatalf("status = %q, quer ativa", got)
	}
	return s.ID
}

// espera a operação terminar (o "movendo para…" some) e devolve a sessão.
func esperaMover(t *testing.T, m *Manager, id string) api.Session {
	t.Helper()
	waitFor(t, "o mover terminar", func() bool {
		s, err := m.Get(context.Background(), id)
		return err == nil && s.MovingTo == ""
	})
	s, _ := m.Get(context.Background(), id)
	return s
}

func eventosDoTipo(t *testing.T, st *store.Store, id, tipo string) []string {
	t.Helper()
	rows, err := st.TimelineEvents(context.Background(), id, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		if r.Type == tipo && r.SessionID == id {
			out = append(out, r.Data)
		}
	}
	return out
}

// esperaFalhaMover lê os eventos até chegar o session.move_failed (o moving_to some antes dele: quem só espera o card
// "voltar" pode olhar cedo demais). nil se não vier em 5 s.
func esperaFalhaMover(t *testing.T, evs <-chan api.Event) *api.SessionMoveFailedData {
	t.Helper()
	limite := time.After(5 * time.Second)
	for {
		select {
		case e := <-evs:
			if e.Type == api.EventSessionMoveFailed {
				d := e.Data.(api.SessionMoveFailedData)
				return &d
			}
		case <-limite:
			return nil
		}
	}
}

func contaDe(m *Manager, id string) string {
	s, _ := m.Get(context.Background(), id)
	return s.Account
}

// Fluxo feliz: ativa → Esc → o hook Stop chega → encerra → retoma na conta nova com a mensagem → registro na linha do tempo.
func TestMoverAtivaInterrompeEsperaPararMoveERetoma(t *testing.T) {
	t.Parallel()
	m, fl, st, dir, recebido := mgrMover(t, nil)
	id := trabalhando(t, m, dir)
	evs, cancel := m.Events()
	defer cancel()

	out, err := m.Mover(context.Background(), id, api.MoveRequest{Account: "secundaria", Interrupt: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.MovingTo != "secundaria" {
		t.Fatalf("a resposta devia mostrar movendo para secundaria, veio %q", out.MovingTo)
	}
	// o Esc (um só) chegou ao terminal; o agente "para" por evento
	waitFor(t, "o Esc no terminal", func() bool { return strings.Contains(recebeu(recebido), "\x1b") })
	if n := strings.Count(recebeu(recebido), "\x1b"); n != 1 {
		t.Fatalf("Esc enviados = %d, quer 1 (dois Esc abrem o menu de voltar no Claude)", n)
	}
	if s, _ := m.Get(context.Background(), id); s.Account != "principal" || s.EndedAt != nil {
		t.Fatalf("nada pode mudar antes de a sessão parar: conta %q encerrada %v", s.Account, s.EndedAt)
	}
	m.Apply(context.Background(), id, status.Event{Kind: status.Stop})

	s := esperaMover(t, m, id)
	if s.Account != "secundaria" || s.EndedAt != nil || s.Status == api.StatusEncerrada {
		t.Fatalf("depois do mover: conta %q status %q (quer secundaria viva)", s.Account, s.Status)
	}
	sp := fl.last()
	if !sp.Resume || sp.Session.Account != "secundaria" {
		t.Fatalf("a subida devia ser resume na conta nova: %+v", sp)
	}
	if !strings.Contains(sp.Prompt, "movida para a conta secundaria") || !strings.Contains(sp.Prompt, "continue exatamente de onde parou") {
		t.Fatalf("mensagem de retomada errada: %q", sp.Prompt)
	}
	// o motivo fica na linha do tempo
	mv := eventosDoTipo(t, st, id, "move")
	if len(mv) != 1 || !strings.Contains(mv[0], `"to":"secundaria"`) || !strings.Contains(mv[0], `"from":"principal"`) || !strings.Contains(mv[0], `"interrupted":true`) || !strings.Contains(mv[0], "o dono pediu") {
		t.Fatalf("evento move = %v", mv)
	}
	// session.updated com moving_to saiu no começo e sem ele no fim
	viu := false
	for len(evs) > 0 {
		e := <-evs
		if d, ok := e.Data.(api.Session); ok && e.Type == api.EventSessionUpdated && d.ID == id && d.MovingTo == "secundaria" {
			viu = true
		}
	}
	if !viu {
		t.Error("faltou o session.updated com moving_to para o card mostrar 'movendo para…'")
	}
}

// A sessão não para em MoverEspera: erro claro, nada muda (continua viva, na conta antiga) e o estado "movendo" some.
func TestMoverQueNaoParaNoPrazoNaoMudaNada(t *testing.T) {
	t.Parallel()
	m, fl, st, dir, _ := mgrMover(t, nil)
	id := trabalhando(t, m, dir)
	evs, cancel := m.Events()
	defer cancel()
	antes := len(fl.specs)

	if _, err := m.Mover(context.Background(), id, api.MoveRequest{Account: "secundaria", Interrupt: true}); err != nil {
		t.Fatal(err)
	}
	s := esperaMover(t, m, id)
	if s.Account != "principal" || s.EndedAt != nil || s.Status == api.StatusEncerrada {
		t.Fatalf("a sessão mudou apesar de não ter parado: conta %q status %q", s.Account, s.Status)
	}
	if len(fl.specs) != antes {
		t.Fatalf("subiu outro processo (%d → %d) sem a sessão parar", antes, len(fl.specs))
	}
	falha := esperaFalhaMover(t, evs)
	if falha == nil || falha.SessionID != id || falha.Account != "secundaria" || falha.Ended || !strings.Contains(falha.Error, "não parou") {
		t.Fatalf("session.move_failed = %+v", falha)
	}
	if n := len(eventosDoTipo(t, st, id, "move")); n != 0 {
		t.Errorf("registrou %d 'move' de uma troca que não houve", n)
	}
	if n := len(eventosDoTipo(t, st, id, "move_failed")); n != 1 {
		t.Errorf("move_failed = %d, quer 1", n)
	}
	// e dá para tentar de novo depois (o estado não ficou preso)
	if _, err := m.Mover(context.Background(), id, api.MoveRequest{Account: "secundaria", Interrupt: true}); err != nil {
		t.Fatalf("nova tentativa recusada: %v", err)
	}
	m.Apply(context.Background(), id, status.Event{Kind: status.Stop})
	if s := esperaMover(t, m, id); s.Account != "secundaria" {
		t.Fatalf("a segunda tentativa não moveu: conta %q", s.Account)
	}
}

// A retomada na conta nova falha: a sessão já estava encerrada, então fica no Histórico (consistente) e o erro diz isso.
func TestMoverComFalhaNoResumeDeixaEncerradaEAvisa(t *testing.T) {
	t.Parallel()
	fl := &falhaNoResume{fakeLauncher{script: "cat"}}
	m3, st3 := mgrComLauncher(t, fl)
	id := trabalhando(t, m3, t.TempDir())
	evs, cancel := m3.Events()
	defer cancel()

	if _, err := m3.Mover(context.Background(), id, api.MoveRequest{Account: "secundaria", Interrupt: true}); err != nil {
		t.Fatal(err)
	}
	m3.Apply(context.Background(), id, status.Event{Kind: status.Stop})
	s := esperaMover(t, m3, id)
	if s.Status != api.StatusEncerrada || s.EndedAt == nil {
		t.Fatalf("devia ficar encerrada (no Histórico): status %q", s.Status)
	}
	if s.Account != "principal" {
		t.Errorf("a conta mudou apesar da falha: %q", s.Account)
	}
	falha := esperaFalhaMover(t, evs)
	if falha == nil || !falha.Ended || !strings.Contains(falha.Error, "Histórico") || !strings.Contains(falha.Error, "conta sem cota") {
		t.Fatalf("session.move_failed = %+v", falha)
	}
	if n := len(eventosDoTipo(t, st3, id, "move_failed")); n != 1 {
		t.Errorf("move_failed = %d, quer 1", n)
	}
	if n := len(eventosDoTipo(t, st3, id, "move")); n != 0 {
		t.Errorf("registrou 'move' de uma troca que falhou")
	}
}

// Duas chamadas seguidas (clique duplo, tela e atalho): uma só operação. Outra conta no meio: 409.
func TestMoverDuasChamadasSeguidasFazUmaOperacaoSo(t *testing.T) {
	t.Parallel()
	m, fl, st, dir, recebido := mgrMover(t, nil)
	id := trabalhando(t, m, dir)
	subidasAntes := len(fl.specs)

	a, err := m.Mover(context.Background(), id, api.MoveRequest{Account: "secundaria", Interrupt: true})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Mover(context.Background(), id, api.MoveRequest{Account: "secundaria", Interrupt: true})
	if err != nil {
		t.Fatalf("a repetição devia ser aceita sem nova operação: %v", err)
	}
	if a.MovingTo != "secundaria" || b.MovingTo != "secundaria" {
		t.Fatalf("moving_to = %q e %q", a.MovingTo, b.MovingTo)
	}
	var conf *ConflictError
	if _, err := m.Mover(context.Background(), id, api.MoveRequest{Account: "trabalho", Interrupt: true}); !errors.As(err, &conf) {
		t.Fatalf("outra conta no meio da operação devia dar 409, deu %v", err)
	}
	waitFor(t, "o Esc", func() bool { return strings.Contains(recebeu(recebido), "\x1b") })
	m.Apply(context.Background(), id, status.Event{Kind: status.Stop})
	esperaMover(t, m, id)

	if n := strings.Count(recebeu(recebido), "\x1b"); n != 1 {
		t.Errorf("Esc = %d, quer 1", n)
	}
	if got := len(fl.specs) - subidasAntes; got != 1 {
		t.Errorf("subidas após o mover = %d, quer 1 (uma só retomada)", got)
	}
	if n := len(eventosDoTipo(t, st, id, "move")); n != 1 {
		t.Errorf("move = %d, quer 1", n)
	}
}

// Sessão parada: move direto, sem Esc e sem mensagem (nada foi interrompido), como o fluxo do app já fazia.
func TestMoverParadaNaoInterrompeNemMandaMensagem(t *testing.T) {
	t.Parallel()
	m, fl, st, dir, recebido := mgrMover(t, nil)
	s, _, _ := m.Create(context.Background(), req(dir), "", "")
	if _, err := m.Mover(context.Background(), s.ID, api.MoveRequest{Account: "secundaria", Interrupt: true}); err != nil {
		t.Fatal(err)
	}
	got := esperaMover(t, m, s.ID)
	if got.Account != "secundaria" || got.EndedAt != nil {
		t.Fatalf("conta %q encerrada %v", got.Account, got.EndedAt)
	}
	if strings.Contains(recebeu(recebido), "\x1b") {
		t.Error("mandou Esc a uma sessão parada (um Esc no prompt vazio ainda mexe com a TUI)")
	}
	if p := fl.last().Prompt; p != "" {
		t.Errorf("mandou mensagem de retomada a quem não foi interrompida: %q", p)
	}
	if mv := eventosDoTipo(t, st, s.ID, "move"); len(mv) != 1 || !strings.Contains(mv[0], `"interrupted":false`) {
		t.Fatalf("move = %v", mv)
	}
}

// Plano 258 (c): mover_conta com o nome de exibição ("Secundária") move para o id certo; a sessão grava o id, nunca o nome.
func TestMoverAceitaNomeDaContaEGravaOId(t *testing.T) {
	t.Parallel()
	m, _, _, dir, _ := mgrMover(t, func(o *Options) {
		o.ResolverConta = func(conta string) string {
			if strings.EqualFold(strings.TrimSpace(conta), "Secundária") {
				return "secundaria"
			}
			return conta
		}
		o.CheckAccount = func(account, _ string) error {
			if account != "principal" && account != "secundaria" {
				return &InvalidError{"conta desconhecida: " + account}
			}
			return nil
		}
	})
	s, _, _ := m.Create(context.Background(), req(dir), "", "")
	if _, err := m.Mover(context.Background(), s.ID, api.MoveRequest{Account: "SECUNDÁRIA"}); err != nil {
		t.Fatal(err)
	}
	if got := esperaMover(t, m, s.ID); got.Account != "secundaria" {
		t.Fatalf("conta gravada %q, quer o id %q", got.Account, "secundaria")
	}
}

// Recusas que nunca interrompem nada.
func TestMoverRecusaAntesDeInterromper(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir, recebido := mgrMover(t, func(o *Options) {
		o.CheckAccount = func(account, agent string) error {
			if account == "sem-cota" {
				return &RateLimitedError{RetryAfter: 60, Msg: "conta sem cota"}
			}
			return nil
		}
	})
	id := trabalhando(t, m, dir)

	tabela := []struct {
		nome string
		id   string
		req  api.MoveRequest
		quer func(error) bool
	}{
		{"sem interrupt, trabalhando", id, api.MoveRequest{Account: "secundaria"}, func(e error) bool { var c *ConflictError; return errors.As(e, &c) }},
		{"mesma conta", id, api.MoveRequest{Account: "principal", Interrupt: true}, func(e error) bool { var c *InvalidError; return errors.As(e, &c) }},
		{"conta vazia", id, api.MoveRequest{Interrupt: true}, func(e error) bool { var c *InvalidError; return errors.As(e, &c) }},
		{"conta sem cota", id, api.MoveRequest{Account: "sem-cota", Interrupt: true}, func(e error) bool { var c *RateLimitedError; return errors.As(e, &c) }},
		{"sessão inexistente", "nao-existe", api.MoveRequest{Account: "secundaria", Interrupt: true}, func(e error) bool { return errors.Is(e, ErrNotFound) }},
	}
	for _, c := range tabela {
		if _, err := m.Mover(ctx, c.id, c.req); err == nil || !c.quer(err) {
			t.Errorf("%s: erro = %v", c.nome, err)
		}
	}
	// espera a pedir decisão: responder é do dono, nunca interromper
	m.Apply(ctx, id, status.Event{Kind: status.Permission})
	var c *ConflictError
	if _, err := m.Mover(ctx, id, api.MoveRequest{Account: "secundaria", Interrupt: true}); !errors.As(err, &c) {
		t.Errorf("precisa_voce: erro = %v, quer conflito", err)
	}
	if strings.Contains(recebeu(recebido), "\x1b") {
		t.Error("alguma recusa mandou Esc ao terminal")
	}
	if s, _ := m.Get(ctx, id); s.MovingTo != "" || s.Account != "principal" {
		t.Errorf("recusa deixou rastro: moving_to %q conta %q", s.MovingTo, s.Account)
	}
	// encerrada: o caminho é /resume
	if err := m.End(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Mover(ctx, id, api.MoveRequest{Account: "secundaria", Interrupt: true}); !errors.Is(err, ErrEnded) {
		t.Errorf("encerrada: erro = %v, quer ErrEnded", err)
	}
}

// Plano 57 (B): orquestradora com executora viva MOVE de conta (as executoras são outras sessões): antes era um beco sem saída
// ("há sessões filhas ainda ativas"). A mãe volta na conta nova, ainda orquestradora (com o MCP), e a filha nem percebe.
func TestMoverOrquestradoraComExecutoraVivaMoveEMantemAFilha(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, _, dir, _ := mgrMover(t, nil)
	id := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	filha := novaFilha(t, m, dir, id)
	m.Apply(ctx, filha.ID, status.Event{Kind: status.UserPrompt}) // a executora está trabalhando (o caso real)
	if filhasAtivas(m, id) != 1 {
		t.Fatal("a mãe devia ter 1 executora viva")
	}
	if _, err := m.Mover(ctx, id, api.MoveRequest{Account: "secundaria"}); err != nil {
		t.Fatalf("mover mãe com executora viva = %v, quer aceitar", err)
	}
	s := esperaMover(t, m, id)
	if s.Account != "secundaria" || s.EndedAt != nil || !s.Orchestrator {
		t.Fatalf("depois do mover: conta %q encerrada %v orquestradora %v (quer secundaria, viva, orquestradora)", s.Account, s.EndedAt, s.Orchestrator)
	}
	if sp := fl.last(); !sp.Resume || !sp.Session.Orchestrator || sp.Session.Account != "secundaria" {
		t.Fatalf("a subida devia ser resume na conta nova COM o MCP de orquestradora: %+v", sp)
	}
	f, err := m.Get(ctx, filha.ID)
	if err != nil || f.EndedAt != nil || f.ParentID == nil || *f.ParentID != id || f.Account != "principal" {
		t.Fatalf("a executora não pode ser afetada pelo mover da mãe: %+v err=%v", f, err)
	}
	// o End normal da mãe continua recusado com executora viva: só o mover tem essa passagem
	if err := m.End(ctx, id); !errors.Is(err, ErrActiveChildren) {
		t.Errorf("End da mãe com executora viva = %v, quer ErrActiveChildren", err)
	}
}

// Revisão do plano 52: enquanto o daemon move, End e Resume de fora (o app, o Histórico) são 409 e não mexem em nada.
func TestMoverEmCursoRecusaEndEResumeDeFora(t *testing.T) {
	t.Parallel()
	m, _, _, dir, _ := mgrMover(t, func(o *Options) { o.MoverEspera = 400 * time.Millisecond })
	id := trabalhando(t, m, dir)
	if _, err := m.Mover(context.Background(), id, api.MoveRequest{Account: "secundaria", Interrupt: true}); err != nil {
		t.Fatal(err)
	}
	for nome, err := range map[string]error{
		"End":    m.End(context.Background(), id),
		"Resume": func() error { _, e := m.Resume(context.Background(), id, "secundaria"); return e }(),
	} {
		var c *ConflictError
		if !errors.As(err, &c) || !strings.Contains(c.Msg, "movida para a conta secundaria") {
			t.Errorf("%s durante o mover = %v, quer ConflictError sobre a conta de destino", nome, err)
		}
	}
	s := esperaMover(t, m, id) // não parou no prazo: nada mudou
	if s.Account != "principal" || s.EndedAt != nil {
		t.Fatalf("conta %q, encerrada %v: um End/Resume de fora mexeu na sessão", s.Account, s.EndedAt)
	}
	// terminada a operação, End volta a funcionar
	if err := m.End(context.Background(), id); err != nil {
		t.Fatalf("End depois do mover: %v", err)
	}
}

// Revisão do plano 52: pedido sem interrupt (a sessão estava parada) e o dono digitou antes da goroutine ler o estado:
// o daemon não manda Esc num turno que o dono não autorizou cortar.
func TestMoverSemConsentimentoNaoInterrompeTurnoNovo(t *testing.T) {
	t.Parallel()
	m, _, st, dir, recebido := mgrMover(t, nil)
	id := trabalhando(t, m, dir) // já ativa quando a goroutine olha
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	m.rodarMover(id, l, "principal", "secundaria", false)
	if strings.Contains(recebeu(recebido), "\x1b") {
		t.Error("mandou Esc sem interrupt: true")
	}
	if got := contaDe(m, id); got != "principal" {
		t.Errorf("conta = %q, quer principal (nada muda)", got)
	}
	if f := eventosDoTipo(t, st, id, "move_failed"); len(f) != 1 || !strings.Contains(f[0], "voltou a trabalhar") {
		t.Fatalf("move_failed = %v", f)
	}
}

// Plano 57 (H), provado com o claude real: o Esc NÃO gera o hook Stop; o Claude só grava "[Request interrupted by user]" no arquivo
// de sessão. Aqui o teste faz o papel do Claude (escreve a linha depois do Esc) e NÃO manda Stop: o mover tem de seguir por esse sinal.
func TestMoverSegueQuandoOEscSoGravaALinhaDeInterrupcaoNoArquivoDeSessao(t *testing.T) {
	t.Parallel()
	arq := filepath.Join(t.TempDir(), "sessao.jsonl")
	antiga := `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}` + "\n" // de um turno antigo: não vale
	if err := os.WriteFile(arq, []byte(antiga), 0o600); err != nil {
		t.Fatal(err)
	}
	m, fl, _, dir, recebido := mgrMover(t, func(o *Options) {
		o.Transcript = func(store.Session) string { return arq }
		o.MoverEspera = 3 * time.Second
	})
	id := trabalhando(t, m, dir)
	if _, err := m.Mover(context.Background(), id, api.MoveRequest{Account: "secundaria", Interrupt: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "o Esc no terminal", func() bool { return strings.Contains(recebeu(recebido), "\x1b") })
	time.Sleep(150 * time.Millisecond) // a linha antiga, sozinha, não pode ter movido nada
	if s, _ := m.Get(context.Background(), id); s.Account != "principal" || s.EndedAt != nil {
		t.Fatalf("a interrupção antiga no arquivo não vale: conta %q encerrada %v", s.Account, s.EndedAt)
	}
	f, err := os.OpenFile(arq, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(antiga); err != nil { // a linha nova, depois do Esc
		t.Fatal(err)
	}
	f.Close()

	s := esperaMover(t, m, id)
	if s.Account != "secundaria" || s.EndedAt != nil || s.Status == api.StatusEncerrada {
		t.Fatalf("depois do mover: conta %q status %q (quer secundaria viva)", s.Account, s.Status)
	}
	if sp := fl.last(); !sp.Resume || !strings.Contains(sp.Prompt, "movida para a conta secundaria") {
		t.Fatalf("a subida devia ser resume com a mensagem de retomada: %+v", sp)
	}
}

func TestViuInterrupcaoOlhaSoOQueFoiAcrescentado(t *testing.T) {
	t.Parallel()
	arq := filepath.Join(t.TempDir(), "s.jsonl")
	l1 := `{"x":1}` + "\n"
	l2 := `{"message":{"content":[{"text":"[Request interrupted by user for tool use]"}]}}` + "\n"
	if err := os.WriteFile(arq, []byte(l1+l2), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		nome  string
		path  string
		desde int64
		quer  bool
	}{
		{"linha nova depois do ponto", arq, int64(len(l1)), true},
		{"linha só antes do ponto", arq, int64(len(l1) + len(l2)), false},
		{"arquivo inexistente", arq + ".nao", 0, false},
		{"sem caminho", "", 0, false},
		{"arquivo sem a linha", func() string {
			p := filepath.Join(t.TempDir(), "o.jsonl")
			_ = os.WriteFile(p, []byte(l1), 0o600)
			return p
		}(), 0, false},
	}
	for _, c := range cases {
		if got := viuInterrupcao(c.path, c.desde); got != c.quer {
			t.Errorf("%s: viuInterrupcao = %v, quer %v", c.nome, got, c.quer)
		}
	}
}

// Plano 64: mover UMA executora de conta (menu do card). O vínculo com a mãe sobrevive ao encerra-e-retoma, a mãe e as irmãs
// não são tocadas, a troca não vira aviso "filha encerrada" para a mãe e os avisos seguintes da filha continuam chegando.
func TestMoverExecutoraMantemVinculoComAMaeEAsIrmas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, st, dir, _ := mgrMover(t, nil)
	mae := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, mae, true); err != nil {
		t.Fatal(err)
	}
	filha := novaFilha(t, m, dir, mae)
	irma := novaFilha(t, m, dir, mae)
	m.Apply(ctx, irma.ID, status.Event{Kind: status.UserPrompt}) // a irmã trabalha: não pode sentir nada
	waitFor(t, "a filha parada", func() bool { return statusOf(m, filha.ID) == api.StatusParada })
	antes := eventosDaMae(t, m, mae)

	if _, err := m.Mover(ctx, filha.ID, api.MoveRequest{Account: "secundaria"}); err != nil {
		t.Fatalf("mover a executora = %v, quer aceitar", err)
	}
	f := esperaMover(t, m, filha.ID)
	if f.Account != "secundaria" || f.EndedAt != nil || f.ParentID == nil || *f.ParentID != mae {
		t.Fatalf("depois do mover: conta %q encerrada %v parent %v (quer secundaria, viva, filha de %s)", f.Account, f.EndedAt, f.ParentID, mae)
	}
	if sp := fl.last(); !sp.Resume || sp.Session.Account != "secundaria" || sp.Session.ParentID == nil || *sp.Session.ParentID != mae {
		t.Fatalf("a subida devia ser resume na conta nova ainda como filha da mãe: %+v", sp)
	}
	// a mãe e a irmã seguem como estavam
	if x, _ := m.Get(ctx, mae); x.Account != "principal" || x.EndedAt != nil || !x.Orchestrator {
		t.Fatalf("a mãe não pode ser afetada: %+v", x)
	}
	if x, _ := m.Get(ctx, irma.ID); x.Account != "principal" || x.EndedAt != nil || x.ParentID == nil || *x.ParentID != mae {
		t.Fatalf("a irmã não pode ser afetada: %+v", x)
	}
	if got := filhasAtivas(m, mae); got != 1 { // só a irmã trabalha; a movida voltou parada
		t.Errorf("a mãe devia seguir com 1 executora trabalhando (a irmã), tem %d", got)
	}
	// a troca não vira "filha encerrada" para a mãe (quem pediu foi o dono)
	for _, e := range eventosDaMae(t, m, mae)[len(antes):] {
		if e.ChildID == filha.ID && e.To == api.StatusEncerrada {
			t.Errorf("a mãe recebeu um aviso de encerramento por causa do mover: %+v", e)
		}
	}
	// os avisos da filha continuam chegando à mãe depois do mover
	n := len(eventosDaMae(t, m, mae))
	if err := m.ReportStatus(ctx, filha.ID, api.ReportRequest{Etapa: "depois do mover", Concluida: false}); err != nil {
		t.Fatalf("reportar_status da filha movida = %v", err)
	}
	evs := eventosDaMae(t, m, mae)
	if len(evs) != n+1 || evs[n].ChildID != filha.ID || evs[n].Report == nil || evs[n].Report.Etapa != "depois do mover" {
		t.Fatalf("o relato da filha movida devia chegar à mãe: %+v", evs[n:])
	}
	if got := eventosDoTipo(t, st, filha.ID, eventoMover); len(got) != 1 {
		t.Errorf("a linha do tempo da filha devia ter 1 registro de mover, tem %d", len(got))
	}
}

// Plano 64: se o mover da executora falha com ela já encerrada (a conta nova recusou o resume), AÍ a mãe é avisada de que a filha
// foi para o Histórico: o encerramento do meio da troca foi escondido dela, e ele deixou de ser só o meio.
func TestMoverExecutoraQueNaoVoltaAvisaAMaeQueEncerrou(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	lc := &falhaLigavel{fakeLauncher: fakeLauncher{script: "stty raw -echo; cat >/dev/null"}}
	m, _ := mgrComLauncher(t, lc)
	mae := parada(t, m, dir)
	if _, err := m.SetOrchestrator(ctx, mae, true); err != nil {
		t.Fatal(err)
	}
	filha := novaFilha(t, m, dir, mae)
	waitFor(t, "a filha parada", func() bool { return statusOf(m, filha.ID) == api.StatusParada })
	lc.falha.Store(true) // só agora a conta nova passa a recusar o resume
	if _, err := m.Mover(ctx, filha.ID, api.MoveRequest{Account: "secundaria"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "o mover terminar", func() bool { s, _ := m.Get(ctx, filha.ID); return s.MovingTo == "" })
	var enc int
	for _, e := range eventosDaMae(t, m, mae) {
		if e.ChildID == filha.ID && e.To == api.StatusEncerrada {
			enc++
		}
	}
	if enc != 1 {
		t.Fatalf("a mãe devia receber 1 aviso de encerramento da filha que não voltou, recebeu %d", enc)
	}
}
