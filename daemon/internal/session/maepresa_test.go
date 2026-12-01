package session

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 28: o aviso à mãe não pode depender do hook Stop. Incidente de 30/11: hook.sock morto, a mãe ficou "ativa" por 2 h e os
// avisos [Podium] de 8 executoras concluídas nunca foram entregues (só entregava com a mãe ociosa).

func optsMaePresa(o *Options) {
	optsPush(o)
	o.AvisoPresaApos = 400 * time.Millisecond
	o.AvisoPresaChecagem = 50 * time.Millisecond
}

// Plano 33 (revisão do #166): com a mãe em "ativa" e nenhum hook chegando, o estado dela é DESCONHECIDO (pode estar num diálogo de
// permissão: o hook PermissionRequest também não chega). Nunca se digita nada no terminal: o aviso fica retido (esperar_filhas e a
// faixa do app o mostram) e sai quando um evento provar que ela está ociosa (o Stop).
func TestMaePresaEmAtivaNaoRecebeTeclaNenhumaEOAvisoFicaRetido(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, dir, recebido := mgrAvisoCru(t, func(o *Options) {
		o.AvisoPresaApos = 300 * time.Millisecond
		o.AvisoPresaChecagem = 40 * time.Millisecond
		o.ConcluirGrace = time.Hour
	})
	o := novaOrq(t, m, dir)
	m.Apply(ctx, o.ID, status.Event{Kind: status.UserPrompt}) // a mãe está "trabalhando" (ou num diálogo) e o Stop nunca virá
	f := filhaTrabalhando(t, m, dir, o.ID)
	relatarConcluida(t, m, f.ID) // sem nenhum evento de hook da filha: só o relato
	waitFor(t, "o aviso ser dado como retido", func() bool { return len(m.AvisosRetidos()) == 1 })
	time.Sleep(600 * time.Millisecond)
	if got := recebeu(recebido); got != "" {
		t.Fatalf("o daemon digitou no terminal de uma mãe em estado desconhecido (um Enter aprovaria um diálogo de permissão): %q", got)
	}
	r := m.AvisosRetidos()[0]
	if r.MaeID != o.ID || r.Filhas != 1 || r.Desde == "" {
		t.Errorf("aviso retido mal descrito: %+v", r)
	}
	// um evento prova a ociosidade: agora sim o aviso é colado
	m.Apply(ctx, o.ID, status.Event{Kind: status.Stop})
	waitFor(t, "o aviso chegar depois do Stop", func() bool { return strings.Contains(recebeu(recebido), "[Podium]") })
	waitFor(t, "o aviso deixar de constar como retido", func() bool { return len(m.AvisosRetidos()) == 0 })
}

// Hooks mortos (socket fora do ar): mesmo com a mãe "parada" no banco, o estado pode estar velho. Nada é digitado.
func TestHooksMortosNuncaDigitamNoTerminalDaMae(t *testing.T) {
	t.Parallel()
	var vivos atomic.Bool
	m, dir, recebido := mgrAvisoCru(t, func(o *Options) {
		o.AvisoPresaChecagem = 40 * time.Millisecond
		o.HooksVivos = vivos.Load
	})
	o := novaOrq(t, m, dir)
	filhaParaEAvisa(t, m, dir, o.ID) // mãe parada, filha para: com hooks vivos o aviso sairia
	time.Sleep(700 * time.Millisecond)
	if got := recebeu(recebido); got != "" {
		t.Fatalf("digitou com os hooks mortos: %q", got)
	}
	if n := len(m.AvisosRetidos()); n != 1 {
		t.Fatalf("avisos retidos = %d, quer 1 (a faixa do app precisa mostrar)", n)
	}
	vivos.Store(true) // o canal voltou
	waitFor(t, "o aviso sair quando os hooks voltam", func() bool { return strings.Contains(recebeu(recebido), "[Podium]") })
}

// Mãe ativa que continua produzindo saída NÃO está presa: o aviso espera (não interrompe um turno em andamento).
func TestMaeAtivaComSaidaRecenteNaoRecebeAvisoDePresa(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", func(o *Options) {
		optsPush(o)
		o.AvisoPresaApos = 300 * time.Millisecond
		o.AvisoPresaChecagem = 40 * time.Millisecond
	})
	o := novaOrq(t, m, dir)
	m.Apply(ctx, o.ID, status.Event{Kind: status.UserPrompt})
	f := filhaTrabalhando(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	fim := time.Now().Add(900 * time.Millisecond)
	for time.Now().Before(fim) {
		// o cat ecoa o que recebe: simula a mãe escrevendo na tela (sem passar pelo aviso)
		m.mu.Lock()
		l := m.live[o.ID]
		m.mu.Unlock()
		l.pty().Write([]byte("x"))
		time.Sleep(50 * time.Millisecond)
	}
	if strings.Contains(saidaDaMae(t, m, o.ID), "[Podium]") {
		t.Fatal("avisou uma mãe ativa que ainda escreve")
	}
}

// precisa_voce nunca recebe texto, nem presa: cairia na caixa de permissão.
func TestMaeEmPermissaoNuncaRecebeAvisoMesmoPresa(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", optsMaePresa)
	o := novaOrq(t, m, dir)
	m.Apply(ctx, o.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, o.ID, status.Event{Kind: status.Permission})
	f := filhaTrabalhando(t, m, dir, o.ID)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	time.Sleep(900 * time.Millisecond)
	if strings.Contains(saidaDaMae(t, m, o.ID), "[Podium]") {
		t.Fatal("escreveu em mãe com pedido de permissão aberto")
	}
}

// Nit 3 da revisão: o socket atende, mas nenhum hook chega (comando de hook quebrado). Sessão ativa que produz saída há tempo sem
// nenhum hook = hooks_silenciosos; um hook recente, ou sessão parada sem saída, não conta.
func TestHooksSilenciososSoComSessaoAtivaQueProduzSaidaSemHook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", nil)
	o := novaOrq(t, m, dir)
	if m.HooksSilenciosos(150 * time.Millisecond) {
		t.Fatal("sessão parada e quieta não é hook silencioso")
	}
	m.Apply(ctx, o.ID, status.Event{Kind: status.UserPrompt}) // ativa, com hook agora
	m.mu.Lock()
	l := m.live[o.ID]
	m.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	l.pty().Write([]byte("x")) // a tela mexe: está trabalhando (o eco leva um instante a chegar)
	waitFor(t, "ativa, com saída recente e sem hook há mais que o limite: silencioso", func() bool {
		l.pty().Write([]byte("x"))
		return m.HooksSilenciosos(150 * time.Millisecond)
	})
	m.Apply(ctx, o.ID, status.Event{Kind: status.PreTool}) // um hook chegou
	if m.HooksSilenciosos(150 * time.Millisecond) {
		t.Fatal("com hook recente não é silencioso")
	}
}
