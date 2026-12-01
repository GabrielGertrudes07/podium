package awake

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"testing"
	"time"
)

// procFalso é um processo que o teste "mata" à vontade.
type procFalso struct {
	exited chan struct{}
	once   sync.Once
	stops  int
}

func novoProcFalso() *procFalso { return &procFalso{exited: make(chan struct{})} }

func (p *procFalso) Exited() <-chan struct{} { return p.exited }
func (p *procFalso) Stop()                   { p.stops++; p.morre() }
func (p *procFalso) morre()                  { p.once.Do(func() { close(p.exited) }) }

// memoria é o armazenamento do estado desejado (o SQLite no daemon real).
type memoria struct {
	ligado  bool
	saves   int
	falhaAo error
}

func (m *memoria) Load(context.Context) (bool, error) { return m.ligado, nil }
func (m *memoria) Save(_ context.Context, v bool) error {
	if m.falhaAo != nil {
		return m.falhaAo
	}
	m.ligado = v
	m.saves++
	return nil
}

type cenario struct {
	tela   *Tela
	mem    *memoria
	procs  []*procFalso
	now    time.Time
	falhar error
}

func novoCenario() *cenario {
	c := &cenario{mem: &memoria{}, now: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	c.tela = &Tela{
		Store: c.mem,
		Start: func() (ProcVivo, error) {
			if c.falhar != nil {
				return nil, c.falhar
			}
			p := novoProcFalso()
			c.procs = append(c.procs, p)
			return p, nil
		},
		Now: func() time.Time { return c.now },
	}
	return c
}

func (c *cenario) vivos() int {
	n := 0
	for _, p := range c.procs {
		select {
		case <-p.exited:
		default:
			n++
		}
	}
	return n
}

func TestTelaLigarNaoSobeDoisProcessos(t *testing.T) {
	// defeito nomeado: clicar duas vezes (ou dois clientes) deixar dois caffeinate -d no ar
	c := novoCenario()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		e, err := c.tela.Definir(ctx, true)
		if err != nil || !e.Ligado || !e.Rodando || e.Erro != "" {
			t.Fatalf("ligar #%d: %+v %v", i, e, err)
		}
	}
	c.tela.Tick(ctx)
	c.tela.Tick(ctx)
	if len(c.procs) != 1 || c.vivos() != 1 {
		t.Fatalf("subiram %d processo(s), %d vivo(s); quer 1 e 1", len(c.procs), c.vivos())
	}
}

func TestTelaDesligarMataEEsperaSair(t *testing.T) {
	c := novoCenario()
	ctx := context.Background()
	c.tela.Definir(ctx, true)
	e, err := c.tela.Definir(ctx, false)
	if err != nil || e.Ligado || e.Rodando || e.Erro != "" {
		t.Fatalf("desligar: %+v %v", e, err)
	}
	if c.vivos() != 0 || c.procs[0].stops != 1 {
		t.Fatalf("processo vivo=%d stops=%d; quer 0 e 1", c.vivos(), c.procs[0].stops)
	}
	// desligar de novo é idempotente e não religa por engano num tick
	if _, err := c.tela.Definir(ctx, false); err != nil {
		t.Fatal(err)
	}
	c.now = c.now.Add(time.Hour)
	c.tela.Tick(ctx)
	if len(c.procs) != 1 || c.procs[0].stops != 1 {
		t.Fatalf("desligada não pode subir nem parar de novo: procs=%d stops=%d", len(c.procs), c.procs[0].stops)
	}
}

func TestTelaProcessoMortoReligaComBackoff(t *testing.T) {
	// defeito nomeado: o caffeinate morrer sozinho (kill externo) e a chave seguir "ligada" sem segurar a tela
	c := novoCenario()
	ctx := context.Background()
	c.tela.Definir(ctx, true)
	c.procs[0].morre()

	// logo após a morte: o estado real aparece, com o erro
	e := c.tela.Estado()
	if !e.Ligado || e.Rodando || e.Erro == "" {
		t.Fatalf("morto: %+v; quer ligado, não rodando, com erro", e)
	}
	// o primeiro tick religa (sem esperar: a primeira queda não tem recuo)
	c.tela.Tick(ctx)
	if len(c.procs) != 2 || !c.tela.Estado().Rodando {
		t.Fatalf("depois do tick: procs=%d estado=%+v", len(c.procs), c.tela.Estado())
	}
	if c.tela.Estado().Erro != "" {
		t.Errorf("religou: o erro deveria sumir, veio %q", c.tela.Estado().Erro)
	}

	// laço quente: morre logo de novo, vários ticks seguidos: o recuo segura as tentativas
	c.procs[1].morre()
	c.tela.Tick(ctx) // segunda queda seguida: entra em recuo, não sobe agora
	antes := len(c.procs)
	for i := 0; i < 5; i++ {
		c.tela.Tick(ctx)
	}
	if len(c.procs) != antes {
		t.Fatalf("durante o recuo subiu processo: %d -> %d", antes, len(c.procs))
	}
	c.now = c.now.Add(time.Hour)
	c.tela.Tick(ctx)
	if len(c.procs) != antes+1 || !c.tela.Estado().Rodando {
		t.Fatalf("depois do recuo deveria religar: procs=%d estado=%+v", len(c.procs), c.tela.Estado())
	}
}

func TestTelaFalhaAoIniciarExpoeErroEContinuaTentando(t *testing.T) {
	c := novoCenario()
	ctx := context.Background()
	c.falhar = errors.New("caffeinate: sem permissão")
	e, err := c.tela.Definir(ctx, true)
	if err != nil {
		t.Fatalf("falha ao subir o processo não é erro da chamada: %v", err)
	}
	if !e.Ligado || e.Rodando || e.Erro == "" {
		t.Fatalf("estado %+v; quer ligado, parado e com erro", e)
	}
	if !c.mem.ligado {
		t.Error("o desejo de ligar tem de ficar salvo mesmo com a falha")
	}
	c.falhar = nil
	c.now = c.now.Add(time.Hour)
	c.tela.Tick(ctx)
	if e := c.tela.Estado(); !e.Rodando || e.Erro != "" {
		t.Fatalf("depois de corrigir: %+v", e)
	}
}

func TestTelaReinicioDoDaemonReligaPeloBanco(t *testing.T) {
	// defeito nomeado: reiniciar o daemon/Mac apagar o desejo do dono
	c := novoCenario()
	ctx := context.Background()
	c.tela.Definir(ctx, true)
	c.tela.Close() // o daemon encerra: o processo cai, o desejo continua no banco
	if c.vivos() != 0 {
		t.Fatal("Close deveria matar o processo")
	}
	if !c.mem.ligado {
		t.Fatal("Close não pode apagar o desejo salvo")
	}

	novo := &Tela{Store: c.mem, Start: c.tela.Start, Now: c.tela.Now} // "daemon novo", mesmo banco
	if err := novo.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if e := novo.Estado(); !e.Ligado || !e.Rodando {
		t.Fatalf("depois do reinício: %+v; quer ligado e rodando", e)
	}
	if c.vivos() != 1 {
		t.Fatalf("vivos=%d; quer 1", c.vivos())
	}

	// banco com a chave desligada: o daemon novo não sobe nada
	c2 := novoCenario()
	n2 := &Tela{Store: c2.mem, Start: c2.tela.Start, Now: c2.tela.Now}
	n2.Init(ctx)
	if e := n2.Estado(); e.Ligado || e.Rodando || len(c2.procs) != 0 {
		t.Fatalf("desligada: %+v procs=%d", e, len(c2.procs))
	}
}

func TestTelaFalhaAoSalvarNaoMudaNada(t *testing.T) {
	c := novoCenario()
	c.mem.falhaAo = errors.New("banco travado")
	if _, err := c.tela.Definir(context.Background(), true); err == nil {
		t.Fatal("quer erro quando o banco não grava")
	}
	if len(c.procs) != 0 || c.tela.Estado().Ligado {
		t.Fatalf("sem gravar o desejo, nada muda: procs=%d estado=%+v", len(c.procs), c.tela.Estado())
	}
}

func TestStartTelaProcessoDeVerdadeMorreComStopEAvisaQuandoMorreSozinho(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sem sleep")
	}
	p, err := iniciar(sleep, "60")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.Exited():
		t.Fatal("saiu antes do Stop")
	default:
	}
	p.Stop()
	select {
	case <-p.Exited():
	case <-time.After(2 * time.Second):
		t.Fatal("Stop não esperou o processo sair")
	}
	p.Stop() // idempotente

	q, err := iniciar(sleep, "0")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-q.Exited():
	case <-time.After(3 * time.Second):
		t.Fatal("o fim sozinho do processo não foi notificado")
	}
	if _, err := iniciar("/nao/existe/caffeinate"); err == nil {
		t.Fatal("binário inexistente deveria falhar")
	}
}
