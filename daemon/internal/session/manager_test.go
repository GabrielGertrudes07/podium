package session

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// fakeLauncher roda um shell de verdade dentro do PTY (nenhum agente real) e grava o que recebeu.
type fakeLauncher struct {
	mu     sync.Mutex
	script string
	specs  []Spec
}

func (f *fakeLauncher) Command(s Spec) (Command, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.specs = append(f.specs, s)
	return Command{Path: "/bin/sh", Args: []string{"-c", f.script}, Dir: s.Session.Folder}, nil
}

func (f *fakeLauncher) last() Spec {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.specs[len(f.specs)-1]
}

func newMgr(t *testing.T, script string, mut func(*Options)) (*Manager, *fakeLauncher, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	fl := &fakeLauncher{script: script}
	opt := Options{Launcher: fl, PendingAfter: 300 * time.Millisecond, EnterDelay: 20 * time.Millisecond, StopGrace: time.Second}
	if mut != nil {
		mut(&opt)
	}
	m := New(st, opt)
	t.Cleanup(m.Shutdown)
	return m, fl, st, dir
}

func req(folder string) api.CreateSessionRequest {
	return api.CreateSessionRequest{Title: "teste", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: folder}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second) // teto, não espera fixa: sob -race/GOMAXPROCS=1 a condição demora, mas vale assim que vier
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("tempo esgotado esperando: %s", what)
}

func statusOf(m *Manager, id string) string {
	s, _ := m.Get(context.Background(), id)
	return s.Status
}

// collect lê a saída acumulada de um processo (scrollback atual).
func output(p *Process) string {
	snap, sub := p.Subscribe()
	sub.Close()
	return string(snap)
}

func TestCriarSessaoSobeProcessoEmPTYEPersiste(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, st, dir := newMgr(t, "cat", nil)
	s, existed, err := m.Create(ctx, req(dir), "", "")
	if err != nil || existed {
		t.Fatalf("Create: %v %v", existed, err)
	}
	if s.Status != "parada" || s.EndedAt != nil || m.LiveCount() != 1 {
		t.Fatalf("estado inicial errado: %+v vivas=%d", s, m.LiveCount())
	}
	if fl.last().Resume {
		t.Error("criação não é resume")
	}
	// Claude: o id da conversa é o da sessão do Podium (necessário ao --resume)
	row, _ := st.GetSession(ctx, s.ID)
	if row.AgentSessionID != s.ID {
		t.Errorf("agent_session_id = %q, quer %q", row.AgentSessionID, s.ID)
	}
	p, err := m.Attach(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Write([]byte("oi\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "eco do PTY", func() bool { return strings.Contains(output(p), "oi") })
}

func TestInputViraAtivaEVoltaParadaSeAgenteNaoConfirma(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	if err := m.Input(ctx, s.ID, "faça algo"); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(m, s.ID); got != "ativa" {
		t.Fatalf("logo após o input: %q, quer ativa", got)
	}
	waitFor(t, "PendingTimeout devolver a parada", func() bool { return statusOf(m, s.ID) == "parada" })
	p, _ := m.Attach(ctx, s.ID)
	if !strings.Contains(output(p), "faça algo") {
		t.Error("o texto não chegou ao PTY")
	}
}

func TestEventosDeHookMudamStatusEPublicamEvento(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	evs, cancel := m.Events()
	defer cancel()
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, s.ID, status.Event{Kind: status.Permission})
	if got := statusOf(m, s.ID); got != "precisa_voce" {
		t.Fatalf("status = %q", got)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.PostTool})
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	if got := statusOf(m, s.ID); got != "parada" {
		t.Fatalf("status = %q", got)
	}
	var seen []string
	for len(evs) > 0 {
		e := <-evs
		if e.Type == api.EventSessionStatus {
			seen = append(seen, e.Data.(api.SessionStatusData).Status)
		}
	}
	if strings.Join(seen, ",") != "ativa,precisa_voce,ativa,parada" {
		t.Errorf("sequência de session.status = %v", seen)
	}
	log, _ := st.Events(ctx, s.ID)
	if len(log) < 4 {
		t.Errorf("eventos persistidos = %d", len(log))
	}
}

func TestProcessoQueMorreEncerraComCodigo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "exit 3", nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "encerrar", func() bool { return statusOf(m, s.ID) == "encerrada" })
	row, _ := st.GetSession(ctx, s.ID)
	if row.EndedAt == nil || !strings.Contains(row.EndReason, "código 3") {
		t.Fatalf("encerramento: %+v", row)
	}
	// evento atrasado de hook não ressuscita a sessão
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	if got := statusOf(m, s.ID); got != "encerrada" {
		t.Fatalf("evento atrasado mudou o status para %q", got)
	}
	if err := m.Input(ctx, s.ID, "x"); !errors.Is(err, ErrEnded) {
		t.Errorf("Input em encerrada = %v", err)
	}
	if _, err := m.Attach(ctx, s.ID); !errors.Is(err, ErrEnded) {
		t.Errorf("Attach em encerrada = %v", err)
	}
}

func TestEndEIdempotenteEMataOProcesso(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	p, _ := m.Attach(ctx, s.ID)
	if err := m.End(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("processo continuou vivo depois do End")
	}
	if err := m.End(ctx, s.ID); err != nil {
		t.Fatalf("End repetido: %v", err)
	}
	if got, _ := m.Get(ctx, s.ID); got.Status != "encerrada" || got.EndedAt == nil || m.LiveCount() != 0 {
		t.Fatalf("depois do End: %+v", got)
	}
}

func TestEndDeOrquestradoraComFilhaViva(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	pai, _, _ := m.Create(ctx, func() api.CreateSessionRequest { r := req(dir); r.Orchestrator = true; return r }(), "", "")
	r := req(dir)
	r.ParentID = &pai.ID
	filha, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.End(ctx, pai.ID); !errors.Is(err, ErrActiveChildren) {
		t.Fatalf("End do pai com filha viva = %v", err)
	}
	if statusOf(m, pai.ID) == "encerrada" {
		t.Fatal("o pai foi encerrado mesmo com filha viva")
	}
	m.End(ctx, filha.ID)
	if err := m.End(ctx, pai.ID); err != nil {
		t.Fatalf("End do pai sem filhas: %v", err)
	}
	tree, _ := m.Tree(ctx, pai.ID)
	if len(tree.Children) != 1 || tree.Children[0].Session.ID != filha.ID {
		t.Fatalf("árvore: %+v", tree)
	}
}

func TestResumeReabreSessaoEncerrada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, _, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	if _, err := m.Resume(ctx, s.ID, ""); !errors.Is(err, ErrNotEnded) {
		t.Fatalf("resume de sessão viva = %v", err)
	}
	m.End(ctx, s.ID)
	got, err := m.Resume(ctx, s.ID, "outra")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "parada" || got.EndedAt != nil || got.Account != "outra" || !fl.last().Resume || m.LiveCount() != 1 {
		t.Fatalf("resume: %+v spec=%+v", got, fl.last())
	}
}

func TestIdempotenciaNaoSobeSegundoProcesso(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, _, dir := newMgr(t, "cat", nil)
	a, _, _ := m.Create(ctx, req(dir), "k1", "h")
	b, existed, err := m.Create(ctx, req(dir), "k1", "h")
	if err != nil || !existed || b.ID != a.ID {
		t.Fatalf("repetição: %+v %v %v", b, existed, err)
	}
	if len(fl.specs) != 1 || m.LiveCount() != 1 {
		t.Fatalf("subiu %d processos para a mesma chave", len(fl.specs))
	}
	if _, _, err := m.Create(ctx, req(dir), "k1", "outro"); !errors.Is(err, ErrIdemConflict) {
		t.Fatalf("corpo diferente = %v", err)
	}
}

func TestValidacaoECota(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		o.CheckAccount = func(acc, _ string) error {
			if acc == "esgotada" {
				return &RateLimitedError{RetryAfter: 60, Msg: "cota esgotada"}
			}
			return nil
		}
	})
	bad := []func(*api.CreateSessionRequest){
		func(r *api.CreateSessionRequest) { r.Area = "x" },
		func(r *api.CreateSessionRequest) { r.Agent = "x" },
		func(r *api.CreateSessionRequest) { r.Effort = "x" },
		func(r *api.CreateSessionRequest) { r.Model = " " },
		func(r *api.CreateSessionRequest) { r.Account = "" },
		func(r *api.CreateSessionRequest) { r.Folder = "/nao/existe/mesmo" },
		func(r *api.CreateSessionRequest) { r.Title = strings.Repeat("a", 201) },
		func(r *api.CreateSessionRequest) { id := "inexistente"; r.ParentID = &id },
	}
	for i, f := range bad {
		r := req(dir)
		f(&r)
		_, _, err := m.Create(ctx, r, "", "")
		var inv *InvalidError
		if !errors.As(err, &inv) {
			t.Errorf("caso %d: esperava InvalidError, veio %v", i, err)
		}
	}
	r := req(dir)
	r.Account = "esgotada"
	_, _, err := m.Create(ctx, r, "", "")
	var rl *RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter != 60 {
		t.Fatalf("cota: %v", err)
	}
	if m.LiveCount() != 0 {
		t.Error("requisição recusada subiu processo")
	}
}

func TestDoisInputsConcorrentesNaoSeMisturam(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	a, b := strings.Repeat("A", 200), strings.Repeat("B", 200)
	var wg sync.WaitGroup
	for _, txt := range []string{a, b} {
		wg.Add(1)
		go func(txt string) {
			defer wg.Done()
			if err := m.Input(ctx, s.ID, txt); err != nil {
				t.Error(err)
			}
		}(txt)
	}
	wg.Wait()
	p, _ := m.Attach(ctx, s.ID)
	waitFor(t, "as duas linhas no PTY", func() bool {
		o := output(p)
		return strings.Contains(o, a) && strings.Contains(o, b)
	})
	// cada texto inteiro aparece contíguo, ou seja, um não foi cortado pelo outro
	if o := output(p); strings.Contains(o, "AB") || strings.Contains(o, "BA") {
		t.Fatalf("textos misturados: %q", o)
	}
}

func TestDoisAnexosRecebemOMesmoEOScrollback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	p, _ := m.Attach(ctx, s.ID)
	p.Write([]byte("antes\r"))
	waitFor(t, "antes no scrollback", func() bool { return strings.Contains(output(p), "antes") })

	snap1, s1 := p.Subscribe()
	snap2, s2 := p.Subscribe()
	defer s1.Close()
	defer s2.Close()
	if !bytes.Contains(snap1, []byte("antes")) || !bytes.Equal(snap1, snap2) {
		t.Fatalf("scrollback dos anexos difere: %q / %q", snap1, snap2)
	}
	p.Write([]byte("depois\r"))
	for i, sub := range []*Sub{s1, s2} {
		var got []byte
		waitFor(t, "depois no anexo", func() bool {
			select {
			case c := <-sub.C:
				got = append(got, c...)
			default:
			}
			return bytes.Contains(got, []byte("depois"))
		})
		_ = i
	}
}

func TestReinicioRelancaVivasComResumeEMantemEncerradas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	viva, _, _ := m.Create(ctx, req(dir), "", "")
	morta, _, _ := m.Create(ctx, req(dir), "", "")
	m.End(ctx, morta.ID)
	m.Apply(ctx, viva.ID, status.Event{Kind: status.UserPrompt}) // estava no meio de um turno

	m.Shutdown() // daemon parou
	row, _ := st.GetSession(ctx, viva.ID)
	if row.EndedAt != nil {
		t.Fatal("Shutdown encerrou a sessão no banco: ela não voltaria no próximo início")
	}

	fl2 := &fakeLauncher{script: "cat"}
	m2 := New(st, Options{Launcher: fl2, PendingAfter: time.Second, StopGrace: time.Second})
	defer m2.Shutdown()
	n, errs := m2.RestoreOnStart(ctx)
	if n != 1 || len(errs) != 0 {
		t.Fatalf("restaurou %d, erros %v", n, errs)
	}
	if len(fl2.specs) != 1 || !fl2.specs[0].Resume || fl2.specs[0].Session.ID != viva.ID {
		t.Fatalf("specs: %+v", fl2.specs)
	}
	// plano 18: o turno em andamento não se perde em silêncio: a sessão recebe a mensagem de retomada e volta ativa
	if fl2.specs[0].Prompt != MensagemRetomada {
		t.Errorf("prompt de retomada = %q, quer %q", fl2.specs[0].Prompt, MensagemRetomada)
	}
	if got := statusOf(m2, viva.ID); got != "ativa" {
		t.Errorf("status após reinício = %q, quer ativa", got)
	}
	if got := statusOf(m2, morta.ID); got != "encerrada" {
		t.Errorf("encerrada ressuscitou: %q", got)
	}
}

// Reiniciar duas vezes seguidas não duplica processo nem perde a sessão.
func TestReinicioDuasVezesSeguidasMantemUmaSoSessaoViva(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	viva, _, _ := m.Create(ctx, req(dir), "", "")
	m.Shutdown()
	for i := 1; i <= 2; i++ {
		fl := &fakeLauncher{script: "cat"}
		mi := New(st, Options{Launcher: fl, PendingAfter: time.Second, StopGrace: time.Second})
		n, errs := mi.RestoreOnStart(ctx)
		if n != 1 || len(errs) != 0 {
			t.Fatalf("reinício %d: restaurou %d, erros %v", i, n, errs)
		}
		if mi.LiveCount() != 1 || len(fl.specs) != 1 || !fl.specs[0].Resume {
			t.Fatalf("reinício %d: vivos=%d specs=%+v", i, mi.LiveCount(), fl.specs)
		}
		if got := statusOf(mi, viva.ID); got != "parada" {
			t.Errorf("reinício %d: status %q, quer parada", i, got)
		}
		mi.Shutdown()
		row, _ := st.GetSession(ctx, viva.ID)
		if row.EndedAt != nil {
			t.Fatalf("reinício %d: sessão encerrada no banco", i)
		}
	}
}

type failLauncher struct{}

func (failLauncher) Command(Spec) (Command, error) { return Command{}, errors.New("binário ausente") }

func TestReinicioQueNaoConsegueRelancarEncerraComMotivo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Shutdown()
	m2 := New(st, Options{Launcher: failLauncher{}})
	n, errs := m2.RestoreOnStart(ctx)
	if n != 0 || len(errs) != 1 {
		t.Fatalf("n=%d errs=%v", n, errs)
	}
	row, _ := st.GetSession(ctx, s.ID)
	if row.EndedAt == nil || !strings.Contains(row.EndReason, "binário ausente") {
		t.Fatalf("sessão deveria estar encerrada com motivo: %+v", row)
	}
}

func TestRingDescartaOMaisAntigo(t *testing.T) {
	t.Parallel()
	r := NewRing(5)
	r.Write([]byte("abc"))
	r.Write([]byte("def"))
	if got := string(r.Snapshot()); got != "bcdef" {
		t.Fatalf("got %q", got)
	}
	r.Write([]byte("0123456789"))
	if got := string(r.Snapshot()); got != "56789" {
		t.Fatalf("got %q", got)
	}
}

func TestFalhaAoIniciarNaoDeixaSessaoViva(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) { o.Launcher = failLauncher{} })
	_, _, err := m.Create(ctx, req(dir), "", "")
	if err == nil {
		t.Fatal("deveria falhar")
	}
	alive, _ := st.ListAlive(ctx)
	if len(alive) != 0 {
		t.Fatalf("ficou %d sessão viva sem processo", len(alive))
	}
}

// Codex: o status vem do arquivo de sessão (Follow), o id da conversa é descoberto por ele e gravado
// (sem isso o resume do Codex não teria o que retomar), e evento atrasado de processo morto é ignorado.
func TestCodexFollowAlimentaStatusEIdDaConversa(t *testing.T) {
	t.Parallel()
	var emitFn func(status.Event)
	ready := make(chan struct{})
	m, _, st, dir := newMgr(t, "cat", func(o *Options) {
		o.Follow = func(ctx context.Context, x store.Session, since time.Time, resume bool, emit func(status.Event), setID func(string)) {
			emitFn = emit
			setID("conv-descoberta")
			close(ready)
		}
	})
	r := req(dir)
	r.Agent = "codex"
	s, _, err := m.Create(context.Background(), r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	<-ready
	waitFor(t, "id da conversa gravado", func() bool {
		row, _ := st.GetSession(context.Background(), s.ID)
		return row.AgentSessionID == "conv-descoberta"
	})
	if got := statusOf(m, s.ID); got != api.StatusParada {
		t.Fatalf("status inicial %q", got)
	}
	emitFn(status.Event{Kind: status.UserPrompt})
	if got := statusOf(m, s.ID); got != api.StatusAtiva {
		t.Fatalf("após task_started: %q", got)
	}
	emitFn(status.Event{Kind: status.Stop})
	if got := statusOf(m, s.ID); got != api.StatusParada {
		t.Fatalf("após task_complete: %q", got)
	}
	if err := m.End(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	emitFn(status.Event{Kind: status.UserPrompt}) // atrasado
	if got := statusOf(m, s.ID); got != api.StatusEncerrada {
		t.Fatalf("evento atrasado ressuscitou a sessão: %q", got)
	}
}

// OnLink liga a sessão à conversa do agente (alimenta o custo): criar, renomear e retomar chamam o
// gancho com o id da conversa; sessão sem id de conversa (Codex ainda não descoberto) não chama.
func TestOnLinkNaCriacaoRenomearERetomada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var mu sync.Mutex
	var got []store.Session
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		o.OnLink = func(x store.Session) { mu.Lock(); got = append(got, x); mu.Unlock() }
	})
	snap := func() []store.Session { mu.Lock(); defer mu.Unlock(); return append([]store.Session(nil), got...) }

	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if c := snap(); len(c) != 1 || c[0].ID != s.ID || c[0].AgentSessionID != s.ID || c[0].Title != "teste" {
		t.Fatalf("criar: chamadas %+v", c)
	}
	if _, err := m.Rename(ctx, s.ID, "novo título"); err != nil {
		t.Fatal(err)
	}
	if c := snap(); len(c) != 2 || c[1].Title != "novo título" {
		t.Fatalf("renomear: chamadas %+v", c)
	}
	if err := m.End(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Resume(ctx, s.ID, ""); err != nil {
		t.Fatal(err)
	}
	if c := snap(); len(c) != 3 {
		t.Fatalf("retomar: chamadas %d, quer 3", len(c))
	}

	cx := req(dir)
	cx.Agent = "codex"
	n := len(snap())
	if _, _, err := m.Create(ctx, cx, "", ""); err != nil {
		t.Fatal(err)
	}
	if len(snap()) != n {
		t.Errorf("Codex sem id de conversa não deveria chamar OnLink ainda")
	}
}

// ApplyCost grava custo e contexto na sessão e publica cost.updated.
func TestApplyCostGravaEPublica(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	ch, cancel := m.Events()
	defer cancel()

	if err := m.ApplyCost(ctx, api.CostUpdatedData{SessionID: s.ID, CostUSD: 0.013, TodayUSD: 1.5}, 13000); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Get(ctx, s.ID)
	if got.CostUSD != 0.013 || got.ContextTokens != 13000 {
		t.Errorf("sessão: cost=%v contexto=%v", got.CostUSD, got.ContextTokens)
	}
	if got.UpdatedAt != s.UpdatedAt {
		t.Errorf("custo novo não é atividade do agente: updated_at mudou de %s para %s", s.UpdatedAt, got.UpdatedAt)
	}
	select {
	case e := <-ch:
		d, ok := e.Data.(api.CostUpdatedData)
		if e.Type != api.EventCostUpdated || !ok || d.SessionID != s.ID || d.TodayUSD != 1.5 || d.ContextTokens != 13000 {
			t.Errorf("evento inesperado: %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("cost.updated não foi publicado")
	}
}

// Achado da revisão: dois Resume simultâneos subiam dois agentes e perdiam o controle de um.
func TestResumeSimultaneoSobeUmSoProcesso(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, fl, _, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.End(ctx, s.ID)
	antes := len(fl.specs)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.Resume(ctx, s.ID, ""); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			} else if !errors.Is(err, ErrNotEnded) {
				t.Errorf("erro inesperado: %v", err)
			}
		}()
	}
	wg.Wait()
	fl.mu.Lock()
	subiram := len(fl.specs) - antes
	fl.mu.Unlock()
	if ok != 1 || subiram != 1 || m.LiveCount() != 1 {
		t.Fatalf("resumes ok=%d processos novos=%d vivos=%d (queria 1, 1, 1)", ok, subiram, m.LiveCount())
	}
}

// Achado da revisão: eventos concorrentes gravavam fora de ordem e o banco ficava com o estado antigo.
func TestEventosConcorrentesDeixamBancoIgualAoEstadoEmMemoria(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	for rodada := 0; rodada < 40; rodada++ {
		var wg sync.WaitGroup
		for i := 0; i < 6; i++ {
			wg.Add(1)
			k := status.UserPrompt
			if i%2 == 1 {
				k = status.Stop
			}
			go func() { defer wg.Done(); m.Apply(ctx, s.ID, status.Event{Kind: k}) }()
		}
		wg.Wait()
		m.mu.Lock()
		mem := m.live[s.ID].state.Status()
		m.mu.Unlock()
		row, _ := st.GetSession(ctx, s.ID)
		if row.Status != mem {
			t.Fatalf("rodada %d: banco=%q memória=%q", rodada, row.Status, mem)
		}
	}
}

// Achado da revisão do plano 03: a chave de idempotência era gravada antes do launch; se o launch falhava, o retry
// com a mesma chave devolvia 200 com a sessão já encerrada, e o app tratava como sucesso.
func TestFalhaAoIniciarLiberaIdempotencyKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) { o.Launcher = failLauncher{} })
	if _, _, err := m.Create(ctx, req(dir), "chave-1", "h1"); err == nil {
		t.Fatal("deveria falhar")
	}
	// Com o launcher saudável de novo, a mesma chave e o mesmo corpo precisam criar uma sessão nova e viva.
	m.opt.Launcher = &fakeLauncher{script: "cat"}
	s, replay, err := m.Create(ctx, req(dir), "chave-1", "h1")
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if replay {
		t.Fatal("o retry devolveu a sessão morta da tentativa que falhou")
	}
	if got, _ := st.GetSession(ctx, s.ID); got.EndedAt != nil {
		t.Fatal("a sessão do retry nasceu encerrada")
	}
}

// Achado da revisão do plano 03: conta só com espaços no resume passava no Check (usava a original) mas era gravada crua.
func TestResumeContaSoEspacosMantemAOriginal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.End(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Resume(ctx, s.ID, "   "); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetSession(ctx, s.ID)
	if got.Account != s.Account {
		t.Fatalf("conta gravada %q, esperava a original %q", got.Account, s.Account)
	}
}
