package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 55 (incidente 2): sessão "ativa" sem processo, que não responde. Cada teste pega um defeito nomeado da revisão (E03, E04, E05).

func recusaEncerrar(t *testing.T, m *Manager) {
	t.Helper()
	if _, err := m.st.DB().Exec(`CREATE TRIGGER recusa_encerrar BEFORE UPDATE OF ended_at ON session WHEN NEW.ended_at IS NOT NULL
		BEGIN SELECT RAISE(ABORT, 'disco cheio'); END`); err != nil {
		t.Fatal(err)
	}
}

func liberaEncerrar(t *testing.T, m *Manager) {
	t.Helper()
	if _, err := m.st.DB().Exec(`DROP TRIGGER recusa_encerrar`); err != nil {
		t.Fatal(err)
	}
}

func vigia(t *testing.T, m *Manager) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go m.RunStallWatcher(ctx, 20*time.Millisecond)
}

// E03: o banco recusou a gravação do encerramento. O processo NÃO pode morrer (a linha ficaria "ativa" sem processo), a sessão continua no
// mapa e o erro volta a quem pediu. Com o banco de volta, o mesmo pedido encerra.
func TestEncerrarComBancoRecusandoMantemProcessoEDevolveErro(t *testing.T) {
	ctx := context.Background()
	esperaGravacao = 5 * time.Millisecond
	t.Cleanup(func() { esperaGravacao = 150 * time.Millisecond })
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	l := m.live[s.ID]
	m.mu.Unlock()
	recusaEncerrar(t, m)

	err = m.End(ctx, s.ID)
	var ge *GravacaoError
	if !errors.As(err, &ge) {
		t.Fatalf("End com o banco recusando devolveu %v, quer *GravacaoError", err)
	}
	if l.proc.Exited() {
		t.Fatal("o processo foi parado sem o encerramento estar gravado")
	}
	if m.LiveCount() != 1 {
		t.Fatalf("a sessão saiu do mapa de vivas sem gravar: vivas=%d", m.LiveCount())
	}
	if row, _ := st.GetSession(ctx, s.ID); row.EndedAt != nil {
		t.Fatal("ended_at gravado apesar do trigger")
	}

	liberaEncerrar(t, m)
	if err := m.End(ctx, s.ID); err != nil {
		t.Fatalf("End com o banco de volta: %v", err)
	}
	if row, _ := st.GetSession(ctx, s.ID); row.EndedAt == nil || row.EndReason != endReasonDono {
		t.Fatalf("não encerrou: %+v", row)
	}
	waitFor(t, "processo parado", l.proc.Exited)
}

// E03: falha passageira (banco ocupado por um instante) é absorvida pelas 3 tentativas: o dono nem vê o erro.
func TestEncerrarTentaDeNovoQuandoOBancoVolta(t *testing.T) {
	ctx := context.Background()
	esperaGravacao = 200 * time.Millisecond // tentativas em ~0, 200 e 600 ms
	t.Cleanup(func() { esperaGravacao = 150 * time.Millisecond })
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	recusaEncerrar(t, m)
	go func() {
		time.Sleep(300 * time.Millisecond)
		liberaEncerrar(t, m)
	}()
	if err := m.End(ctx, s.ID); err != nil {
		t.Fatalf("a 3ª tentativa devia gravar: %v", err)
	}
	if row, _ := st.GetSession(ctx, s.ID); row.EndedAt == nil {
		t.Fatal("não gravou o encerramento")
	}
}

// E04: o SetStatus do apply falha (a memória já avançou) e o erro era engolido: banco "ativa", memória "parada", para sempre.
// O reconciliador regrava no tique seguinte.
func TestStatusQueNaoGravouEhRegravadoPeloReconciliador(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	if got := statusOf(m, s.ID); got != api.StatusAtiva {
		t.Fatalf("antes: %q", got)
	}
	if _, err := st.DB().Exec(`CREATE TRIGGER recusa_parada BEFORE UPDATE OF status ON session WHEN NEW.status = 'parada'
		BEGIN SELECT RAISE(ABORT, 'disco cheio'); END`); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	if got := statusOf(m, s.ID); got != api.StatusAtiva {
		t.Fatalf("o banco recusou; o teste precisa dele ainda em ativa: %q", got)
	}
	if _, err := st.DB().Exec(`DROP TRIGGER recusa_parada`); err != nil {
		t.Fatal(err)
	}
	vigia(t, m)
	waitFor(t, "banco regravado como parada", func() bool { return statusOf(m, s.ID) == api.StatusParada })
	if row, _ := st.GetSession(ctx, s.ID); row.StoppedReason != StopFimDoTurno {
		t.Errorf("stopped_reason = %q, quer %q", row.StoppedReason, StopFimDoTurno)
	}
}

// E04: linha viva no banco sem processo nenhum em m.live (o encerramento não gravou e o processo morreu): o reconciliador a encerra com
// "sem_processo" e um evento ended; o filtro "ativa" (que o caffeinate usa) deixa de contá-la.
func TestReconciliadorEncerraLinhaVivaSemProcesso(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	m.mu.Lock()
	l := m.live[s.ID]
	delete(m.live, s.ID) // o estado que o bug deixava: banco "ativa", nada de pé
	m.mu.Unlock()
	l.proc.Stop(time.Second)
	ativas := func() int {
		out, _ := m.List(ctx, Filter{Status: map[string]bool{api.StatusAtiva: true}})
		return len(out)
	}
	if ativas() != 1 {
		t.Fatal("pré-condição: a linha órfã conta como ativa")
	}
	vigia(t, m)
	waitFor(t, "órfã encerrada", func() bool { r, _ := st.GetSession(ctx, s.ID); return r.EndedAt != nil })
	if r, _ := st.GetSession(ctx, s.ID); r.EndReason != MotivoSemProcesso || r.Status != api.StatusEncerrada {
		t.Errorf("motivo/status = %q/%q", r.EndReason, r.Status)
	}
	evs, _ := st.Events(ctx, s.ID)
	achou := false
	for _, e := range evs {
		achou = achou || e.Type == "ended"
	}
	if !achou {
		t.Error("sem o evento ended")
	}
	if n := ativas(); n != 0 {
		t.Errorf("ativas = %d depois de reconciliar, quer 0 (o caffeinate conta isso)", n)
	}
}

// O reconciliador não pode confundir uma sessão com processo de pé (e status coerente) com fantasma.
func TestReconciliadorNaoMexeEmSessaoSaudavel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", nil)
	s, _, _ := m.Create(ctx, req(dir), "", "")
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt})
	for i := 0; i < 5; i++ {
		m.ReconciliarSessoes(ctx)
	}
	if r, _ := st.GetSession(ctx, s.ID); r.EndedAt != nil || r.Status != api.StatusAtiva {
		t.Fatalf("mexeu em sessão saudável: %+v", r)
	}
}

// E05: PostTool/PreTool dentro da graça (sem Stop) desarmava a rede do fim de turno do chat: "ativa" para sempre.
func TestChatPostToolNaGracaSemStopVaiParaParada(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) { o.ChatFimGrace = 150 * time.Millisecond })
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	back, _, sub, err := m.ChatSubscribe(ctx, s.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c1", Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatTurnEnd })
	for i := 0; i < 4; i++ { // hooks de ferramenta chegando na graça; o Stop nunca vem
		m.Apply(ctx, s.ID, status.Event{Kind: status.PostTool})
		time.Sleep(30 * time.Millisecond)
	}
	waitFor(t, "parada mesmo com PostTool na graça e sem Stop", func() bool { return statusOf(m, s.ID) == api.StatusParada })
}

// E05: com o Stop chegando de verdade na graça, a rede não o atropela com um segundo Stop (o motivo vem do hook).
func TestChatStopNaGracaDesarmaARede(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) { o.ChatFimGrace = 150 * time.Millisecond })
	s, _, _ := m.Create(ctx, chatReq(dir), "", "")
	back, _, sub, _ := m.ChatSubscribe(ctx, s.ID, 0)
	defer sub.Close()
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c1", Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatTurnEnd })
	m.Apply(ctx, s.ID, status.Event{Kind: status.PostTool})
	m.Apply(ctx, s.ID, status.Event{Kind: status.Stop})
	waitFor(t, "parada", func() bool { return statusOf(m, s.ID) == api.StatusParada })
	n0, _ := m.st.Events(ctx, s.ID)
	time.Sleep(600 * time.Millisecond)
	if n1, _ := m.st.Events(ctx, s.ID); len(n1) != len(n0) {
		t.Errorf("a rede aplicou outro Stop depois do hook: eventos %d → %d", len(n0), len(n1))
	}
}

// E05: hooks_silenciosos era cego ao chat (sem PTY, o modo padrão). `result` sem nenhum hook no turno = hooks que não chegam.
func TestHooksSilenciososEnxergaChat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) { o.ChatFimGrace = time.Hour })
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if m.HooksSilenciosos(50 * time.Millisecond) {
		t.Fatal("chat parado, sem turno, não é hook silencioso")
	}
	back, _, sub, _ := m.ChatSubscribe(ctx, s.ID, 0)
	defer sub.Close()
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c1", Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatTurnEnd })
	waitFor(t, "result sem nenhum hook no turno", func() bool { return m.HooksSilenciosos(50 * time.Millisecond) })
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt}) // um hook chegou: os hooks funcionam
	if m.HooksSilenciosos(50 * time.Millisecond) {
		t.Fatal("com hook no turno não é silencioso")
	}
}

// E05: o turno que teve hook (o caso normal) não pode levantar o alarme.
func TestHooksSilenciososNaoAlarmaChatComHook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir := newChatMgr(t, func(o *Options) { o.ChatFimGrace = time.Hour })
	s, _, _ := m.Create(ctx, chatReq(dir), "", "")
	back, _, sub, _ := m.ChatSubscribe(ctx, s.ID, 0)
	defer sub.Close()
	if _, err := m.ChatSend(ctx, s.ID, api.ChatMessageRequest{ClientID: "c1", Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, s.ID, status.Event{Kind: status.UserPrompt}) // o hook chega logo depois do envio
	esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatTurnEnd })
	time.Sleep(150 * time.Millisecond)
	if m.HooksSilenciosos(50 * time.Millisecond) {
		t.Fatal("turno com hook levantou o alarme")
	}
}
