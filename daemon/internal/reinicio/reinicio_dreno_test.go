package reinicio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
)

// drenoFalso grava o que o session.Manager faria: liga, segura e libera.
type drenoFalso struct {
	ativo    bool
	desde    time.Time
	teto     time.Time
	fila     int
	liberou  int // vezes que a fila foi liberada
	liberada int // mensagens liberadas
}

func (d *drenoFalso) IniciarDreno(desde, teto time.Time) {
	d.ativo, d.desde, d.teto = true, desde, teto
}
func (d *drenoFalso) EncerrarDreno(context.Context) int {
	n := d.fila
	d.ativo, d.fila = false, 0
	d.liberou++
	d.liberada += n
	return n
}
func (d *drenoFalso) DrenoInfo() (bool, time.Time, time.Time, int) {
	return d.ativo, d.desde, d.teto, d.fila
}

type metaFalsa map[string]string

func (m metaFalsa) GetMeta(_ context.Context, k string) (string, error) {
	v, ok := m[k]
	if !ok {
		return "", errors.New("não achei")
	}
	return v, nil
}
func (m metaFalsa) SetMeta(_ context.Context, k, v string) error { m[k] = v; return nil }

type cenaDreno struct {
	*cena
	dreno  *drenoFalso
	meta   metaFalsa
	avisos []string
}

func novaDreno() *cenaDreno {
	c := &cenaDreno{cena: nova(api.AutoDreno), dreno: &drenoFalso{}, meta: metaFalsa{}}
	c.v.Dreno, c.v.Meta = c.dreno, c.meta
	c.v.Avisar = func(_ context.Context, t string) { c.avisos = append(c.avisos, t) }
	return c
}

func (c *cenaDreno) passo() { c.v.Passo(context.Background()) }

func (c *cenaDreno) avisou(trecho string) bool {
	for _, a := range c.avisos {
		if strings.Contains(a, trecho) {
			return true
		}
	}
	return false
}

// Turno vivo: entra em dreno, avisa antes, NÃO reinicia; quando o turno acaba, reinicia uma vez e marca a subida.
func TestDrenoEsperaOTurnoTerminarEReinicia(t *testing.T) {
	c := novaDreno()
	c.st.Ativas = 1
	c.passo()
	if !c.dreno.ativo {
		t.Fatal("com versão nova e turno vivo devia entrar em dreno")
	}
	if !c.avisou("reinício em dreno: turnos novos esperam") {
		t.Fatalf("faltou o aviso antes do dreno: %v", c.avisos)
	}
	if got := c.dreno.teto.Sub(c.dreno.desde); got != TetoDrenoPadrao {
		t.Fatalf("teto = %v, queria 15 min", got)
	}
	c.agora = c.agora.Add(5 * time.Minute)
	c.passo()
	if c.saiu != 0 {
		t.Fatal("reiniciou com turno ainda vivo")
	}
	c.st.Ativas = 0
	c.passo()
	if c.saiu != 1 {
		t.Fatalf("saiu = %d, queria 1 reinício depois que o turno acabou", c.saiu)
	}
	if c.meta[metaUltimo] == "" || c.meta[metaSubida] == "" {
		t.Fatalf("não marcou o último reinício e a subida: %v", c.meta)
	}
	if !c.dreno.ativo {
		t.Fatal("o dreno deve continuar ligado até o processo morrer (a fila fica gravada para depois do reinício)")
	}
}

func TestDrenoSemTurnoVivoReiniciaNoMesmoPasso(t *testing.T) {
	c := novaDreno()
	c.passo()
	if c.saiu != 1 || len(c.motor.registrado) == 0 {
		t.Fatalf("saiu=%d registrado=%v", c.saiu, c.motor.registrado)
	}
}

// Achado média (revisão do PR #182, lote 4, plano 75e): tudo parado = reinício no mesmo passo; o aviso por Input abriria um turno
// que morre no Sair em 1,5 s. Só o registro para o dono, sem Input.
func TestDrenoSemTurnoVivoNaoAvisaPorInput(t *testing.T) {
	c := novaDreno()
	c.passo()
	if c.saiu != 1 {
		t.Fatalf("saiu = %d", c.saiu)
	}
	if len(c.avisos) != 0 {
		t.Fatalf("aviso por Input logo antes do Sair abre turno que morre: %v", c.avisos)
	}
}

// Achado média (lote 4, plano 75e): o dreno do rollback vale até o Sair. Nem a preferência trocada, nem versão pendente sumida,
// nem o teto do dreno (= prazo do rollback) no Passo podem soltar a fila antes de sair.
func TestRollbackMantemODrenoAteOSairMesmoComPassoConcorrente(t *testing.T) {
	casos := []struct {
		nome   string
		ajuste func(c *cenaDreno)
	}{
		{"preferência trocada", func(c *cenaDreno) { c.motor.pref = api.AutoNunca }},
		{"teto estourado", func(c *cenaDreno) { c.agora = c.agora.Add(time.Hour) }},
		{"versão pendente sumiu", func(c *cenaDreno) { c.bin.v.Store(false) }},
	}
	for _, k := range casos {
		t.Run(k.nome, func(t *testing.T) {
			c, _ := cenaSubida(api.Saude{HooksOK: false, VersaoRodando: "v9"})
			c.st.Ativas = 1
			c.v.PrazoRollback = time.Second
			c.v.PassoSubida = 5 * time.Millisecond
			base := c.v.Estado
			rodou, emPasso := false, false
			c.v.Estado = func(ctx context.Context) (Estado, error) {
				if c.dreno.ativo && !rodou && !emPasso {
					rodou, emPasso = true, true
					k.ajuste(c)
					c.dreno.fila = 2
					c.v.Passo(ctx) // o laço do Rodar roda em paralelo ao rollback
					emPasso = false
					if !c.dreno.ativo || c.dreno.liberou != 0 {
						t.Errorf("o Passo soltou o dreno do rollback antes do Sair (ativo=%v liberou=%d)", c.dreno.ativo, c.dreno.liberou)
					}
					c.st.Ativas = 0
				}
				return base(ctx)
			}
			c.v.PosSubida(context.Background())
			if !rodou || c.saiu != 1 {
				t.Fatalf("rodou=%v saiu=%d", rodou, c.saiu)
			}
		})
	}
}

// Defeito nomeado: teto estourado com turno vivo reiniciaria matando o turno. Deve soltar a fila, adiar 30 min e tentar de novo.
func TestDrenoTetoEstouradoLiberaFilaEAdia30Min(t *testing.T) {
	c := novaDreno()
	c.st.Ativas = 1
	c.passo()
	c.dreno.fila = 3
	c.agora = c.agora.Add(15*time.Minute + time.Second)
	c.passo()
	if c.saiu != 0 {
		t.Fatal("reiniciou com turno vivo ao estourar o teto")
	}
	if c.dreno.ativo || c.dreno.liberada != 3 {
		t.Fatalf("o teto devia sair do dreno e liberar as 3 mensagens: ativo=%v liberada=%d", c.dreno.ativo, c.dreno.liberada)
	}
	if !c.avisou("cancelado") || !c.avisou("30 min") {
		t.Fatalf("avisos: %v", c.avisos)
	}
	// nada de dreno nos próximos 30 min
	c.agora = c.agora.Add(29 * time.Minute)
	c.passo()
	if c.dreno.ativo {
		t.Fatal("voltou ao dreno antes dos 30 min")
	}
	c.agora = c.agora.Add(2 * time.Minute)
	c.passo()
	if !c.dreno.ativo {
		t.Fatal("passados os 30 min devia tentar de novo")
	}
}

func TestDrenoPrecisaVoceImpede(t *testing.T) {
	c := novaDreno()
	c.st.PrecisaVoce = 1
	c.passo()
	if c.dreno.ativo || c.saiu != 0 {
		t.Fatalf("com precisa_voce aberto não entra em dreno nem reinicia: ativo=%v saiu=%d", c.dreno.ativo, c.saiu)
	}
	// aparece precisa_voce DEPOIS de entrar: não reinicia
	c.st.PrecisaVoce = 0
	c.st.Ativas = 1
	c.passo()
	c.st.Ativas, c.st.PrecisaVoce = 0, 1
	c.passo()
	if c.saiu != 0 {
		t.Fatal("reiniciou com precisa_voce aberto")
	}
	c.agora = c.agora.Add(16 * time.Minute)
	c.passo()
	if c.saiu != 0 || c.dreno.ativo {
		t.Fatalf("estourou o teto com precisa_voce: deve soltar o dreno sem reiniciar (saiu=%d ativo=%v)", c.saiu, c.dreno.ativo)
	}
}

func TestDrenoEsperarFilhasContaComoOcioso(t *testing.T) {
	c := novaDreno()
	c.st.Ativas, c.st.Esperando = 2, 2 // duas orquestradoras paradas no esperar_filhas
	c.passo()
	if c.saiu != 1 {
		t.Fatalf("orquestradora no esperar_filhas é retomável e não devia segurar o reinício (saiu=%d)", c.saiu)
	}
	// uma sessão em turno de verdade segura mesmo com a orquestradora esperando
	c2 := novaDreno()
	c2.st.Ativas, c2.st.Esperando = 2, 1
	c2.passo()
	if c2.saiu != 0 {
		t.Fatal("turno real vivo não pode ser morto")
	}
}

// Dois gatilhos juntos (ocioso e botão do dono) viram um reinício só.
func TestDrenoDoisGatilhosUmReinicio(t *testing.T) {
	c := novaDreno()
	c.passo()
	if err := c.v.Aprovado(context.Background(), automacaoPedido()); err != nil {
		t.Fatal(err)
	}
	c.passo()
	if c.saiu != 1 {
		t.Fatalf("saiu = %d, queria exatamente 1", c.saiu)
	}
}

func TestDrenoNoMaximoUmReinicioPor30Min(t *testing.T) {
	c := novaDreno()
	c.meta[metaUltimo] = c.agora.Add(-10 * time.Minute).Format(time.RFC3339Nano)
	c.passo()
	if c.dreno.ativo || c.saiu != 0 {
		t.Fatal("reiniciou de novo 10 min depois do último")
	}
	c.agora = c.agora.Add(21 * time.Minute)
	c.passo()
	if c.saiu != 1 {
		t.Fatal("passados 30 min do último devia reiniciar")
	}
}

func TestDrenoTetoVemDaMeta(t *testing.T) {
	c := novaDreno()
	c.meta[MetaTetoDreno] = "120"
	c.st.Ativas = 1
	c.passo()
	if got := c.dreno.teto.Sub(c.dreno.desde); got != 2*time.Minute {
		t.Fatalf("teto = %v, queria 2 min", got)
	}
}

func TestDrenoOcupanteExtraSegura(t *testing.T) {
	c := novaDreno()
	n := 1
	c.v.AdicionarExtra(func(context.Context) (int, string) { return n, "funcionários rodando" })
	c.passo()
	if c.saiu != 0 {
		t.Fatal("ocupante extra (funcionário rodando) devia segurar o reinício")
	}
	n = 0
	c.passo()
	if c.saiu != 1 {
		t.Fatal("sem ocupante devia reiniciar")
	}
}

func TestDrenoPreferenciaTrocadaSoltaAFila(t *testing.T) {
	c := novaDreno()
	c.st.Ativas = 1
	c.passo()
	c.dreno.fila = 2
	c.motor.pref = api.AutoNunca
	c.passo()
	if c.dreno.ativo || c.dreno.liberada != 2 {
		t.Fatal("o dono trocou a preferência: o dreno devia soltar a fila")
	}
}

// Regressão do plano 93: perguntar com os ganchos do dreno ligados continua igual (cartão, sem dreno, sem reinício).
func TestPerguntarContinuaIgualComDrenoLigado(t *testing.T) {
	c := novaDreno()
	c.motor.pref = api.AutoPerguntar
	c.passo() // começa a contar a ociosidade
	c.agora = c.agora.Add(11 * time.Minute)
	c.passo()
	if c.dreno.ativo || c.saiu != 0 || len(c.motor.decididos) != 1 {
		t.Fatalf("perguntar mudou: dreno=%v saiu=%d decididos=%d", c.dreno.ativo, c.saiu, len(c.motor.decididos))
	}
}

// ---- depois da subida ----

func cenaSubida(sd api.Saude) (*cenaDreno, *int) {
	c := novaDreno()
	c.meta[metaSubida] = c.agora.Format(time.RFC3339Nano)
	c.v.Saude = func() api.Saude { return sd }
	c.v.EsperaSubida, c.v.PassoSubida = time.Millisecond, time.Millisecond
	voltou := 0
	c.v.Voltar = func() error { voltou++; return nil }
	return c, &voltou
}

func TestPosSubidaSaudavelAvisaNoAr(t *testing.T) {
	c, voltou := cenaSubida(api.Saude{HooksOK: true, VersaoRodando: "v9"})
	c.v.PosSubida(context.Background())
	if *voltou != 0 || c.saiu != 0 || !c.avisou("daemon v9 no ar") {
		t.Fatalf("voltou=%d saiu=%d avisos=%v", *voltou, c.saiu, c.avisos)
	}
	if c.meta[metaSubida] != "" {
		t.Fatal("a marca de subida devia ser limpa (conferência única)")
	}
}

func TestPosSubidaHooksMortosVoltaAoBinarioAnterior(t *testing.T) {
	c, voltou := cenaSubida(api.Saude{HooksOK: false, VersaoRodando: "v9"})
	c.v.PosSubida(context.Background())
	if *voltou != 1 || c.saiu != 1 || len(c.motor.registrado) == 0 || !strings.Contains(c.motor.registrado[len(c.motor.registrado)-1], "voltei ao binário anterior") {
		t.Fatalf("voltou=%d saiu=%d registrado=%v", *voltou, c.saiu, c.motor.registrado)
	}
}

func TestPosSubidaVersaoDivergenteVolta(t *testing.T) {
	c, voltou := cenaSubida(api.Saude{HooksOK: true, VersaoDivergente: true})
	c.v.PosSubida(context.Background())
	if *voltou != 1 {
		t.Fatal("versão rodando ≠ instalada devia voltar ao anterior")
	}
}

func TestPosSubidaSemBinarioAnteriorSoAvisa(t *testing.T) {
	c, _ := cenaSubida(api.Saude{HooksOK: false})
	c.v.Voltar = func() error { return errors.New("não há podiumd.anterior") }
	c.v.PosSubida(context.Background())
	if c.saiu != 0 || !c.avisou("não consegui voltar") {
		t.Fatalf("saiu=%d avisos=%v", c.saiu, c.avisos)
	}
}

func TestPosSubidaSemMarcaNaoFazNada(t *testing.T) {
	c, voltou := cenaSubida(api.Saude{HooksOK: false})
	c.meta[metaSubida] = ""
	c.v.PosSubida(context.Background())
	if *voltou != 0 || c.saiu != 0 || len(c.avisos) != 0 {
		t.Fatal("subida que não veio de um reinício por dreno não é conferida")
	}
}

func TestVoltarAoAnteriorTrocaOExecutavel(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "podiumd")
	escrever(t, exe, "novo", time.Now())
	if err := VoltarAoAnterior(exe)(); err == nil {
		t.Fatal("sem .anterior devia dar erro")
	}
	escrever(t, exe+".anterior", "velho", time.Now())
	if err := VoltarAoAnterior(exe)(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(exe)
	if string(b) != "velho" {
		t.Fatalf("conteúdo = %q", b)
	}
	if fi, _ := os.Stat(exe); fi.Mode().Perm() != 0o755 {
		t.Fatalf("modo = %v, queria 0755", fi.Mode().Perm())
	}
}

func automacaoPedido() automacao.Pedido { return automacao.Pedido{Tipo: api.AutoReiniciarOcioso} }

// Achado média (revisão do PR #182, plano 75c): o rollback é reinício obrigatório. O aviso que o próprio daemon dispara deixa
// as orquestradoras "ativa"; isso não pode cancelar a saída. Ocioso = sai e sobe o anterior.
func TestPosSubidaRollbackSaiComOciosaMesmoQueOAvisoAtivaAsSessoes(t *testing.T) {
	c, voltou := cenaSubida(api.Saude{HooksOK: false, VersaoRodando: "v9"})
	c.v.Atraso = 0 // caminho real: a saída é agendada e conferida de novo depois do aviso
	c.v.Avisar = func(_ context.Context, t string) { c.avisos = append(c.avisos, t); c.st.Ativas = 1 }
	c.v.PosSubida(context.Background())
	time.Sleep(50 * time.Millisecond)
	if *voltou != 1 || c.saiu != 1 {
		t.Fatalf("voltou=%d saiu=%d: o aviso do próprio daemon cancelou o rollback", *voltou, c.saiu)
	}
}

// Preferência "nunca" não vale para o rollback: o binário atual é o ruim.
func TestPosSubidaRollbackIgnoraPreferenciaNunca(t *testing.T) {
	c, voltou := cenaSubida(api.Saude{HooksOK: false})
	c.motor.pref = api.AutoNunca
	c.v.PosSubida(context.Background())
	if *voltou != 1 || c.saiu != 1 {
		t.Fatalf("voltou=%d saiu=%d com preferência nunca", *voltou, c.saiu)
	}
}

// Turno realmente em andamento é respeitado, mas só até o prazo; estourou, sai.
func TestPosSubidaRollbackEsperaTurnoRealAteOPrazo(t *testing.T) {
	c, voltou := cenaSubida(api.Saude{HooksOK: false, VersaoRodando: "v9"})
	c.st.Ativas = 1
	c.v.PrazoRollback = 30 * time.Millisecond
	c.v.PosSubida(context.Background())
	if *voltou != 1 || c.saiu != 1 {
		t.Fatalf("voltou=%d saiu=%d: depois do prazo o rollback devia sair", *voltou, c.saiu)
	}
}

// Falha repetida: para no limite, com aviso (sem laço infinito).
func TestPosSubidaRollbackParaNoLimite(t *testing.T) {
	c, voltou := cenaSubida(api.Saude{HooksOK: false})
	c.meta[metaRollbacks] = "2"
	c.v.PosSubida(context.Background())
	if *voltou != 0 || c.saiu != 0 || !c.avisou("não volto de novo") {
		t.Fatalf("voltou=%d saiu=%d avisos=%v", *voltou, c.saiu, c.avisos)
	}
}

func TestPosSubidaSaudavelZeraContadorDeRollbacks(t *testing.T) {
	c, _ := cenaSubida(api.Saude{HooksOK: true})
	c.meta[metaRollbacks] = "1"
	c.v.PosSubida(context.Background())
	if c.meta[metaRollbacks] != "" {
		t.Fatalf("contador = %q", c.meta[metaRollbacks])
	}
}

// Achado média (revisão do PR #182, lote 3), três defeitos do rollback:
// (a) durante a espera não havia dreno: turno novo abria e morria no Sair; (b) o aviso por Input logo antes do Sair abria um turno
// que morria; (c) a espera usava v.Estado e ignorava os extras (funcionários rodando).
func TestPosSubidaRollbackLigaODrenoEnquantoEspera(t *testing.T) {
	c, _ := cenaSubida(api.Saude{HooksOK: false, VersaoRodando: "v9"})
	c.st.Ativas = 1
	c.v.PrazoRollback = time.Second
	c.v.PassoSubida = 5 * time.Millisecond
	drenoNaEspera := false
	base := c.v.Estado
	c.v.Estado = func(ctx context.Context) (Estado, error) {
		if c.dreno.ativo {
			drenoNaEspera = true
			c.st.Ativas = 0 // o turno termina
		}
		return base(ctx)
	}
	c.v.PosSubida(context.Background())
	if !drenoNaEspera {
		t.Fatal("durante a espera do rollback o dreno devia estar ligado (turno novo não pode abrir para morrer no Sair)")
	}
	if c.saiu != 1 {
		t.Fatalf("saiu = %d", c.saiu)
	}
}

func TestPosSubidaRollbackNaoAvisaPorInputAntesDoSair(t *testing.T) {
	c, _ := cenaSubida(api.Saude{HooksOK: false, VersaoRodando: "v9"})
	c.v.PosSubida(context.Background())
	for _, a := range c.avisos {
		if strings.Contains(a, "reinicio agora") {
			t.Fatalf("aviso por Input logo antes do Sair abre um turno que morre: %q", a)
		}
	}
	if len(c.motor.registrado) == 0 || c.saiu != 1 {
		t.Fatalf("o rollback devia ser registrado para o dono (sem Input) e sair: registrado=%v saiu=%d", c.motor.registrado, c.saiu)
	}
}

func TestPosSubidaRollbackEsperaOsExtras(t *testing.T) {
	c, _ := cenaSubida(api.Saude{HooksOK: false, VersaoRodando: "v9"})
	c.v.PrazoRollback = time.Second
	c.v.PassoSubida = 5 * time.Millisecond
	restam := 3
	c.v.AdicionarExtra(func(context.Context) (int, string) { restam--; return max(restam, 0), "funcionário" })
	c.v.PosSubida(context.Background())
	if restam > 0 || c.saiu != 1 {
		t.Fatalf("saiu antes de os extras acabarem: restam=%d saiu=%d", restam, c.saiu)
	}
}

// Plano 75f, defeito nomeado: rollback que termina sem chegar ao Sair deixava rollback=true e o dreno ligado para sempre
// (fila do dono e turnos novos retidos, Passo sem agir).
func TestRollbackCtxCanceladoSoltaODrenoEDevolveOPasso(t *testing.T) {
	c, _ := cenaSubida(api.Saude{HooksOK: false, VersaoRodando: "v9"})
	c.st.Ativas = 1 // turno real: o laço do rollback fica esperando
	c.v.PrazoRollback = time.Minute
	c.v.PassoSubida = 5 * time.Millisecond
	ctx, cancela := context.WithCancel(context.Background())
	base := c.v.Estado
	c.v.Estado = func(cx context.Context) (Estado, error) {
		if c.dreno.ativo {
			c.dreno.fila = 2
			cancela() // o processo está encerrando / contexto cancelado no meio da espera
		}
		return base(cx)
	}
	c.v.PosSubida(ctx)
	if c.saiu != 0 {
		t.Fatalf("saiu = %d, não devia sair com ctx cancelado", c.saiu)
	}
	if c.dreno.ativo || c.dreno.liberada != 2 {
		t.Fatalf("dreno devia estar solto com a fila liberada: ativo=%v liberada=%d", c.dreno.ativo, c.dreno.liberada)
	}
	c.v.mu.Lock()
	emRollback := c.v.rollback
	c.v.mu.Unlock()
	if emRollback {
		t.Fatal("rollback devia voltar a false quando o Sair não acontece")
	}
	// o Passo volta a agir: versão pendente some → solta/avalia normalmente (prova: não retorna cedo por emRollback)
	c.dreno.IniciarDreno(c.agora, c.agora.Add(time.Hour))
	c.bin.v.Store(false)
	c.v.Estado = base
	c.passo()
	if c.dreno.ativo {
		t.Fatal("o Passo não voltou a agir: dreno ligado continuou")
	}
}

// Outro gatilho já marcou a saída (agendado): o rollback também não chega ao Sair e não pode reter o dreno.
func TestRollbackComSaidaJaAgendadaSoltaODreno(t *testing.T) {
	c, _ := cenaSubida(api.Saude{HooksOK: false, VersaoRodando: "v9"})
	c.v.mu.Lock()
	c.v.agendado = true
	c.v.mu.Unlock()
	c.v.PosSubida(context.Background())
	c.v.mu.Lock()
	emRollback := c.v.rollback
	c.v.mu.Unlock()
	if c.saiu != 0 || c.dreno.ativo || emRollback {
		t.Fatalf("saiu=%d dreno=%v rollback=%v", c.saiu, c.dreno.ativo, emRollback)
	}
}
