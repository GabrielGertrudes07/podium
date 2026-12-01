package awake

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Chave "Tela acesa" (plano 32): um `caffeinate -d` próprio, ligado e desligado pelo dono no cabeçalho do app.
// É independente do Keeper (que segura o repouso por inatividade enquanto há sessão ativa): um não conhece o outro.

// ProcVivo é o processo do caffeinate -d. Exited fecha quando ele sai (por Stop ou sozinho); Stop é idempotente
// e só volta depois que o processo saiu.
type ProcVivo interface {
	Exited() <-chan struct{}
	Stop()
}

// Memoria guarda o desejo do dono (ligado/desligado) para sobreviver a reinício do daemon e do Mac.
type Memoria interface {
	Load(ctx context.Context) (bool, error)
	Save(ctx context.Context, ligado bool) error
}

// Estado é o que a API devolve: o desejo (Ligado), a realidade (Rodando: processo vivo) e o último erro.
type Estado = api.AwakeDisplay

const (
	// recuoBase e recuoMax limitam as tentativas de religar quando o processo morre ou não sobe: a primeira queda
	// religa na hora; da segunda seguida em diante o intervalo dobra (5 s, 10 s, ... até 5 min).
	recuoBase = 5 * time.Second
	recuoMax  = 5 * time.Minute
	// estavel: processo que ficou vivo por tanto tempo zera a contagem de quedas seguidas.
	estavel = time.Minute
)

// Tela gerencia o processo `caffeinate -d`. Todos os métodos são seguros para uso concorrente.
type Tela struct {
	Store Memoria
	Start func() (ProcVivo, error)
	Now   func() time.Time

	mu      sync.Mutex
	ligado  bool
	proc    ProcVivo
	desde   time.Time // quando o processo atual subiu
	erro    string
	falhas  int       // quedas/falhas seguidas
	proxima time.Time // não tenta religar antes disso
	fechada bool
}

// Init lê o desejo salvo e, se estava ligado, sobe o processo (daemon novo, mesmo banco). Falha ao ler o banco
// é devolvida; falha ao subir o processo não é: vira erro no estado e o Tick tenta de novo.
func (t *Tela) Init(ctx context.Context) error {
	v, err := t.Store.Load(ctx)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ligado = v
	if v {
		t.subir()
	}
	return nil
}

// Definir grava o desejo e leva o processo até ele. Ligar de novo não sobe um segundo processo; desligar mata e
// espera sair. Se o banco não grava, nada muda e o erro volta.
func (t *Tela) Definir(ctx context.Context, ligado bool) (Estado, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.Store.Save(ctx, ligado); err != nil {
		return t.estado(), err
	}
	t.ligado = ligado
	if !ligado {
		t.parar()
		t.erro, t.falhas, t.proxima = "", 0, time.Time{}
		return t.estado(), nil
	}
	if t.vivo() {
		return t.estado(), nil
	}
	t.falhas, t.proxima = 0, time.Time{} // o dono pediu agora: tenta já, sem recuo
	t.subir()
	return t.estado(), nil
}

// Estado é a fotografia atual (o desejo e a realidade).
func (t *Tela) Estado() Estado {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.estado()
}

// Tick religa o processo se a chave está ligada e ele não está vivo, respeitando o recuo.
func (t *Tela) Tick(context.Context) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ligado || t.fechada {
		return
	}
	if t.proc != nil {
		if t.vivo() {
			return
		}
		// morreu sozinho
		if t.agora().Sub(t.desde) >= estavel {
			t.falhas = 0
		}
		t.proc = nil
		t.falhas++
		t.proxima = t.agora().Add(recuo(t.falhas))
		t.erro = "o caffeinate encerrou sozinho"
	}
	if t.agora().Before(t.proxima) {
		return
	}
	t.subir()
}

// Run avalia a cada intervalo até o contexto acabar (e então solta o processo).
func (t *Tela) Run(ctx context.Context, every time.Duration) {
	tk := time.NewTicker(every)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Close()
			return
		case <-tk.C:
			t.Tick(ctx)
		}
	}
}

// Close mata o processo ao encerrar o daemon; o desejo salvo continua no banco (o próximo início religa).
func (t *Tela) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.fechada = true
	t.parar()
}

// --- internos (chamados com t.mu) ---

func (t *Tela) agora() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

func (t *Tela) vivo() bool {
	if t.proc == nil {
		return false
	}
	select {
	case <-t.proc.Exited():
		return false
	default:
		return true
	}
}

func (t *Tela) parar() {
	if t.proc != nil {
		t.proc.Stop()
		t.proc = nil
	}
}

func (t *Tela) subir() {
	if t.fechada || t.vivo() {
		return
	}
	p, err := t.Start()
	if err != nil {
		t.falhas++
		t.proxima = t.agora().Add(max(recuo(t.falhas), recuoBase))
		t.erro = "não consegui iniciar o caffeinate: " + err.Error()
		return
	}
	t.proc, t.desde, t.erro, t.proxima = p, t.agora(), "", time.Time{}
}

func (t *Tela) estado() Estado {
	e := Estado{Ligado: t.ligado, Rodando: t.vivo(), Erro: t.erro}
	if e.Ligado && !e.Rodando && e.Erro == "" {
		e.Erro = "o caffeinate encerrou sozinho" // morreu e o próximo Tick ainda não passou
	}
	return e
}

// recuo: 0 na primeira falha seguida; depois 5 s, 10 s, 20 s... até 5 min.
func recuo(falhas int) time.Duration {
	if falhas <= 1 {
		return 0
	}
	d := recuoBase
	for i := 2; i < falhas && d < recuoMax; i++ {
		d *= 2
	}
	return min(d, recuoMax)
}

// --- processo de verdade ---

type procReal struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (p *procReal) Exited() <-chan struct{} { return p.done }

func (p *procReal) Stop() {
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	<-p.done
}

// iniciar sobe o programa e vigia a saída (Wait numa goroutine fecha done).
func iniciar(bin string, args ...string) (ProcVivo, error) {
	cmd := exec.Command(bin, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &procReal{cmd: cmd, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(p.done) }()
	return p, nil
}

// StartTela sobe `caffeinate -d -w <pid do daemon>`: -d impede a tela de apagar e -w faz o caffeinate sair se o
// daemon morrer (nunca fica órfão segurando a tela acesa).
func StartTela(daemonPID int) (ProcVivo, error) {
	return iniciar("/usr/bin/caffeinate", "-d", "-w", strconv.Itoa(daemonPID))
}

// --- persistência no SQLite (tabela meta; só o daemon escreve) ---

// MetaChave é a chave da tabela meta onde fica o desejo ("1" ligado, "0" desligado).
const MetaChave = "tela_acesa"

// MetaStore guarda o desejo na tabela meta (key/value) do mesa.db: sem migration, reaproveitando a tabela de
// configuração que o daemon já tem.
type MetaStore struct{ DB *store.Store }

func (m MetaStore) Load(ctx context.Context) (bool, error) {
	v, err := m.DB.GetMeta(ctx, MetaChave)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return v == "1", err
}

func (m MetaStore) Save(ctx context.Context, ligado bool) error {
	v := "0"
	if ligado {
		v = "1"
	}
	return m.DB.SetMeta(ctx, MetaChave, v)
}
