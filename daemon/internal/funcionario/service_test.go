package funcionario

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

type relogioFalso struct {
	mu sync.Mutex
	t  time.Time
}

func (r *relogioFalso) agora() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *relogioFalso) ir(iso string) {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		panic(err)
	}
	r.mu.Lock()
	r.t = t
	r.mu.Unlock()
}

type avisos struct {
	mu   sync.Mutex
	l    []Aviso
	erro error
}

func (a *avisos) avisar(_ context.Context, x Aviso) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.l = append(a.l, x)
	return a.erro
}
func (a *avisos) tipos() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, x := range a.l {
		out = append(out, x.Tipo)
	}
	return out
}

type ambiente struct {
	s        *Service
	rel      *relogioFalso
	av       *avisos
	st       *store.Store
	dados    string
	reinicio bool
}

func novoAmbiente(t *testing.T) *ambiente {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	a := &ambiente{rel: &relogioFalso{}, av: &avisos{}, st: st, dados: t.TempDir()}
	a.rel.ir("2026-12-07T10:00:00Z") // segunda-feira, 07:00 em São Paulo
	a.s = New(Options{DB: st.DB(), DataDir: a.dados, Relogio: a.rel.agora, Avisar: a.av.avisar,
		ReinicioPendente: func() bool { return a.reinicio }, Graca: 300 * time.Millisecond})
	t.Cleanup(a.s.Aguardar)
	return a
}

// novoScript cria um funcionário script (em rascunho) com o comando dado, numa pasta temporária.
func (a *ambiente) novoScript(t *testing.T, nome, comando, cron string) Funcionario {
	t.Helper()
	f, err := a.s.Criar(context.Background(), Novo{Nome: nome, Tipo: TipoScript, ComandoColeta: comando, Pasta: t.TempDir(), AgendaCron: cron, PrazoS: 30})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (a *ambiente) ativar(t *testing.T, id string) Funcionario {
	t.Helper()
	f, err := a.s.MudarEstado(context.Background(), id, EstadoAtivo, "")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (a *ambiente) execs(t *testing.T, id string) []Execucao {
	t.Helper()
	l, err := a.s.Execucoes(context.Background(), id, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func (a *ambiente) contar(t *testing.T, id, estado string) int {
	n := 0
	for _, e := range a.execs(t, id) {
		if e.Estado == estado {
			n++
		}
	}
	return n
}

// rodar executa manualmente e espera o fim; devolve a execução já terminada.
func (a *ambiente) rodar(t *testing.T, id, chave string) Execucao {
	t.Helper()
	e, err := a.s.Executar(context.Background(), id, false, chave)
	if err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	got, _, err := a.s.Execucao(context.Background(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestC01AgendaDiaUtil8hSaoPauloProximaEmUTC(t *testing.T) {
	a := novoAmbiente(t)
	f := a.novoScript(t, "Boletim", "echo oi", "0 8 * * 1-5")
	a.rel.ir("2026-12-04T15:00:00Z") // sexta 12:00 em SP
	f = a.ativar(t, f.ID)
	if f.ProximaExecucao != "2026-12-07T11:00:00Z" {
		t.Fatalf("proxima_execucao = %s, quer 2026-12-07T11:00:00Z (segunda 08:00 de SP)", f.ProximaExecucao)
	}
	a.rel.ir("2026-12-07T11:00:20Z")
	if err := a.s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	l := a.execs(t, f.ID)
	if len(l) != 1 || l[0].Estado != ExecEntregue || l[0].Gatilho != GatAgenda || l[0].AgendadaPara != "2026-12-07T11:00:00Z" {
		t.Fatalf("execuções = %+v, quer 1 de agenda entregue às 11:00Z", l)
	}
	if f, _ = a.s.Obter(context.Background(), f.ID); f.ProximaExecucao != "2026-12-08T11:00:00Z" {
		t.Errorf("depois de rodar, proxima_execucao = %s, quer 2026-12-08T11:00:00Z", f.ProximaExecucao)
	}
	// o mesmo horário não roda duas vezes
	a.rel.ir("2026-12-07T11:00:40Z")
	_ = a.s.Tick(context.Background())
	a.s.Aguardar()
	if n := len(a.execs(t, f.ID)); n != 1 {
		t.Errorf("segundo tick no mesmo horário criou execução: %d", n)
	}
}

func TestC02EdicaoSomaVersaoERecalculaProxima(t *testing.T) {
	a := novoAmbiente(t)
	f := a.novoScript(t, "Boletim", "echo oi", "0 8 * * 1-5")
	f = a.ativar(t, f.ID)
	if f.Versao != 1 || f.ProximaExecucao != "2026-12-07T11:00:00Z" {
		t.Fatalf("antes: versao=%d proxima=%s", f.Versao, f.ProximaExecucao)
	}
	nova := "30 9 * * *"
	f, err := a.s.Editar(context.Background(), f.ID, Edicao{AgendaCron: &nova})
	if err != nil {
		t.Fatal(err)
	}
	if f.Versao != 2 || f.ProximaExecucao != "2026-12-07T12:30:00Z" {
		t.Errorf("depois: versao=%d proxima=%s, quer 2 e 2026-12-07T12:30:00Z", f.Versao, f.ProximaExecucao)
	}
	ruim := "99 * * * *"
	if _, err := a.s.Editar(context.Background(), f.ID, Edicao{AgendaCron: &ruim}); err == nil {
		t.Error("agenda inválida deveria ser recusada")
	}
	if g, _ := a.s.Obter(context.Background(), f.ID); g.Versao != 2 {
		t.Errorf("edição recusada mudou a versão para %d", g.Versao)
	}
	// a execução já em andamento guarda a versão com que começou
	e := a.rodar(t, f.ID, "k-v2")
	if e.Versao != 2 {
		t.Errorf("execução na versão %d, quer 2", e.Versao)
	}
}

func TestC03MesmaChaveManualNaoDuplica(t *testing.T) {
	a := novoAmbiente(t)
	f := a.ativar(t, a.novoScript(t, "Coletor", "echo oi", "").ID)
	e1, err := a.s.Executar(context.Background(), f.ID, false, "chave-1")
	if err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	e2, err := a.s.Executar(context.Background(), f.ID, false, "chave-1")
	if err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	if e1.ID != e2.ID {
		t.Errorf("mesma Idempotency-Key devolveu execuções diferentes: %s e %s", e1.ID, e2.ID)
	}
	if n := len(a.execs(t, f.ID)); n != 1 {
		t.Errorf("há %d execuções, quer 1", n)
	}
	a.rodar(t, f.ID, "chave-2")
	if n := len(a.execs(t, f.ID)); n != 2 {
		t.Errorf("chave nova deveria criar outra execução: %d", n)
	}
	// a mesma Idempotency-Key em OUTRO funcionário é outra execução (a chave vale por funcionário)
	g := a.ativar(t, a.novoScript(t, "Outro", "echo oi", "").ID)
	if e := a.rodar(t, g.ID, "chave-1"); e.FuncionarioID != g.ID || e.Estado != ExecEntregue {
		t.Errorf("chave repetida em outro funcionário devolveu %+v", e)
	}
}

func TestC04SobreposicaoPulaComDesde(t *testing.T) {
	a := novoAmbiente(t)
	f := a.ativar(t, a.novoScript(t, "Lento", "sleep 2", "").ID)
	e1, err := a.s.Executar(context.Background(), f.ID, false, "a")
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.s.Executar(context.Background(), f.ID, false, "b")
	var so *SobreposicaoError
	if !errors.As(err, &so) {
		t.Fatalf("erro = %v, quer *SobreposicaoError", err)
	}
	if so.Desde != "2026-12-07T10:00:00Z" || !strings.Contains(err.Error(), "rodando desde 2026-12-07T10:00:00Z") || so.ExecucaoID != e1.ID {
		t.Errorf("erro = %q (desde=%s id=%s)", err, so.Desde, so.ExecucaoID)
	}
	if a.s.Rodando() != 1 {
		t.Errorf("Rodando = %d, quer 1", a.s.Rodando())
	}
	a.s.Aguardar()
	if a.contar(t, f.ID, ExecPuladaSobrepos) != 1 || a.contar(t, f.ID, ExecEntregue) != 1 {
		t.Errorf("execuções = %+v, quer 1 entregue e 1 pulada_sobreposicao", a.execs(t, f.ID))
	}
}

func TestC08PrazoMataOGrupoInteiroInclusiveNetosQueIgnoramSIGTERM(t *testing.T) {
	a := novoAmbiente(t)
	// o filho do sh ignora SIGTERM (herdado): só o SIGKILL no grupo o derruba
	f := a.ativar(t, a.novoScript(t, "Preso", `trap '' TERM; sleep 60 & echo $! > filho.pid; wait`, "").ID)
	if _, err := a.s.Editar(context.Background(), f.ID, Edicao{PrazoS: ptr(1)}); err != nil {
		t.Fatal(err)
	}
	f, _ = a.s.Obter(context.Background(), f.ID)
	ini := time.Now()
	e := a.rodar(t, f.ID, "k")
	if e.Estado != ExecPrazoEstourado {
		t.Fatalf("estado = %s (%s), quer prazo_estourado", e.Estado, e.Motivo)
	}
	if d := time.Since(ini); d > 8*time.Second {
		t.Errorf("levou %s: o SIGKILL do grupo deveria vir ~0,3 s depois do SIGTERM", d)
	}
	b, err := os.ReadFile(filepath.Join(f.Pasta, "filho.pid"))
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	for _, c := range strings.TrimSpace(string(b)) {
		pid = pid*10 + int(c-'0')
	}
	vivo := true
	for i := 0; i < 40 && vivo; i++ {
		vivo = syscall.Kill(pid, 0) == nil
		if vivo {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if vivo {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Errorf("o processo filho %d do sh continua vivo depois do prazo", pid)
	}
	if e.EntregaPath != "" {
		t.Error("prazo estourado não grava entrega")
	}
}

func ptr[T any](v T) *T { return &v }

func TestC12SegredoNaSaidaViraFalhaDefinitivaSemArquivo(t *testing.T) {
	segredos := map[string]string{
		"sk-":       "echo 'chave sk-abcdefghijklmnop1234'",
		"ghp_":      "echo 'token ghp_abcdefghijklmnopqrstuvwx'",
		"xox":       "echo 'slack xoxb-1234567890-abcdefgh'",
		"JWT":       "echo 'eyJhbGciOiJIUzI1.eyJzdWIiOiIxMjM0.abcdefghijklmnop'",
		"password=": "printf 'ok\\nPASSWORD=hunter2\\n'",
	}
	for tipo, cmd := range segredos {
		t.Run(tipo, func(t *testing.T) {
			a := novoAmbiente(t)
			f := a.ativar(t, a.novoScript(t, "Vaza", cmd, "").ID)
			e := a.rodar(t, f.ID, "k")
			if e.Estado != ExecFalhouDef || e.EntregaPath != "" || e.EntregaHash != "" {
				t.Fatalf("estado=%s entrega=%q, quer falhou_definitiva sem entrega", e.Estado, e.EntregaPath)
			}
			if !strings.Contains(e.Motivo, tipo) || !strings.Contains(e.Motivo, "linha") {
				t.Errorf("motivo = %q, deveria citar o tipo %q e a linha", e.Motivo, tipo)
			}
			for _, v := range []string{"abcdefghijklmnop", "hunter2", "1234567890"} {
				if strings.Contains(e.Motivo, v) {
					t.Errorf("o motivo vazou o segredo: %q", e.Motivo)
				}
			}
			if _, err := os.Stat(filepath.Join(a.dados, "funcionarios", f.ID, "entregas")); err == nil {
				ents, _ := os.ReadDir(filepath.Join(a.dados, "funcionarios", f.ID, "entregas"))
				if len(ents) > 0 {
					t.Errorf("há arquivo de entrega: %v", ents)
				}
			}
		})
	}
}

func TestC13TresFalhasSeguidasPausamEAvisam(t *testing.T) {
	a := novoAmbiente(t)
	f := a.ativar(t, a.novoScript(t, "Quebrado", "echo boom >&2; exit 2", "0 8 * * *").ID)
	for i, k := range []string{"1", "2", "3"} {
		e := a.rodar(t, f.ID, k)
		if e.Estado != ExecFalhouDef || !strings.Contains(e.Motivo, "código 2") || !strings.Contains(e.Motivo, "boom") {
			t.Fatalf("execução %d: estado=%s motivo=%q", i+1, e.Estado, e.Motivo)
		}
		g, _ := a.s.Obter(context.Background(), f.ID)
		if i < 2 && (g.Estado != EstadoAtivo || g.FalhasSeguidas != i+1) {
			t.Fatalf("depois de %d falha(s): estado=%s falhas=%d", i+1, g.Estado, g.FalhasSeguidas)
		}
	}
	g, _ := a.s.Obter(context.Background(), f.ID)
	if g.Estado != EstadoPausado || g.FalhasSeguidas != 3 || !strings.Contains(g.MotivoPausa, "3 falhas seguidas") || g.ProximaExecucao != "" {
		t.Errorf("estado=%s falhas=%d motivo=%q proxima=%q, quer pausado, 3, motivo com '3 falhas seguidas' e sem próxima", g.Estado, g.FalhasSeguidas, g.MotivoPausa, g.ProximaExecucao)
	}
	if tp := a.av.tipos(); len(tp) != 4 || tp[3] != AvisoPausado {
		t.Errorf("avisos = %v, quer 3 falhou + pausado", tp)
	}
	// execução de teste não conta como falha seguida
	f2 := a.ativar(t, a.novoScript(t, "Teste", "exit 1", "").ID)
	for i := 0; i < 4; i++ {
		if _, err := a.s.Executar(context.Background(), f2.ID, true, "t"+string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
		a.s.Aguardar()
	}
	if g, _ := a.s.Obter(context.Background(), f2.ID); g.Estado != EstadoAtivo || g.FalhasSeguidas != 0 {
		t.Errorf("teste não deveria pausar: estado=%s falhas=%d", g.Estado, g.FalhasSeguidas)
	}
	// sucesso zera a contagem
	f3 := a.ativar(t, a.novoScript(t, "Alterna", `if [ -f ok ]; then echo oi; else touch ok; exit 1; fi`, "").ID)
	a.rodar(t, f3.ID, "x")
	a.rodar(t, f3.ID, "y")
	if g, _ := a.s.Obter(context.Background(), f3.ID); g.FalhasSeguidas != 0 {
		t.Errorf("sucesso deveria zerar as falhas: %d", g.FalhasSeguidas)
	}
}

// insere à mão uma execução "rodando" que o daemon deixou para trás num reinício.
func (a *ambiente) deixarRodando(t *testing.T, f Funcionario, slot string) {
	t.Helper()
	_, err := a.st.DB().Exec(`INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, agendada_para, iniciou_em, estado)
		VALUES ('velha', ?, ?, ?, 'agenda', ?, ?, 'rodando')`, f.ID, f.Versao, "func:"+f.ID+":1:"+slot, slot, slot)
	if err != nil {
		t.Fatal(err)
	}
}

func TestC16ReinicioComRodandoViraInterrompidaERecuperaUmaVez(t *testing.T) {
	a := novoAmbiente(t)
	f := a.ativar(t, a.novoScript(t, "Diario", "echo oi", "0 8 * * *").ID) // 11:00Z todo dia; próxima = hoje 11:00Z
	a.rel.ir("2026-12-07T11:00:10Z")
	_ = a.s.Tick(context.Background()) // roda e termina o horário das 11:00Z
	a.s.Aguardar()
	a.deixarRodando(t, f, "2026-12-08T11:00:00Z")
	a.rel.ir("2026-12-08T11:20:00Z") // o daemon caiu às 11:00Z do dia 8 e voltou 20 min depois
	if _, err := a.st.DB().Exec(`UPDATE funcionario SET proxima_execucao = '2026-12-09T11:00:00Z' WHERE id = ?`, f.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.s.Reconciliar(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	if n := a.contar(t, f.ID, ExecInterrompida); n != 1 {
		t.Errorf("interrompida_reinicio = %d, quer 1", n)
	}
	var rec []Execucao
	for _, e := range a.execs(t, f.ID) {
		if e.Gatilho == GatRecuperacao {
			rec = append(rec, e)
		}
	}
	if len(rec) != 1 || rec[0].Estado != ExecEntregue || rec[0].AgendadaPara != "2026-12-08T11:00:00Z" {
		t.Fatalf("recuperações = %+v, quer 1 entregue do horário 11:00Z", rec)
	}
	// outro reinício logo depois: a recuperação não se repete
	if err := a.s.Reconciliar(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	if n := a.contar(t, f.ID, ExecEntregue); n != 2 { // a das 11:00Z do dia 7 e a recuperação
		t.Errorf("entregues = %d, quer 2 (recuperação 1×)", n)
	}
	if n := a.contar(t, f.ID, ExecInterrompida); n != 1 {
		t.Errorf("a interrompida foi regravada: %d", n)
	}
}

func TestC17AtrasoForaDaJanelaViraPerdidaComAlarme(t *testing.T) {
	a := novoAmbiente(t)
	f := a.ativar(t, a.novoScript(t, "Diario", "echo oi", "0 8 * * *").ID) // 11:00Z
	a.rel.ir("2026-12-07T15:00:00Z")                                       // 4 h depois; a janela padrão é 2 h
	if err := a.s.Reconciliar(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	l := a.execs(t, f.ID)
	if len(l) != 1 || l[0].Estado != ExecPerdida || l[0].AgendadaPara != "2026-12-07T11:00:00Z" {
		t.Fatalf("execuções = %+v, quer 1 perdida do horário 11:00Z", l)
	}
	if tp := a.av.tipos(); len(tp) != 1 || tp[0] != AvisoNaoRodou {
		t.Errorf("avisos = %v, quer o alarme nao_rodou", tp)
	}
	if g, _ := a.s.Obter(context.Background(), f.ID); g.ProximaExecucao != "2026-12-08T11:00:00Z" {
		t.Errorf("próxima = %s, quer 2026-12-08T11:00:00Z", g.ProximaExecucao)
	}
	// dentro da janela (1 h de atraso): recupera 1×
	a2 := novoAmbiente(t)
	f2 := a2.ativar(t, a2.novoScript(t, "Diario", "echo oi", "0 8 * * *").ID)
	a2.rel.ir("2026-12-07T12:00:00Z")
	_ = a2.s.Reconciliar(context.Background())
	a2.s.Aguardar()
	if l := a2.execs(t, f2.ID); len(l) != 1 || l[0].Gatilho != GatRecuperacao || l[0].Estado != ExecEntregue {
		t.Errorf("execuções = %+v, quer 1 recuperação entregue", l)
	}
	// política pular: nunca recupera
	a3 := novoAmbiente(t)
	f3 := a3.novoScript(t, "Diario", "echo oi", "0 8 * * *")
	pular := "pular"
	a3.s.Editar(context.Background(), f3.ID, Edicao{PoliticaPerdida: &pular})
	a3.ativar(t, f3.ID)
	a3.rel.ir("2026-12-07T12:00:00Z")
	_ = a3.s.Reconciliar(context.Background())
	a3.s.Aguardar()
	if l := a3.execs(t, f3.ID); len(l) != 1 || l[0].Estado != ExecPerdida {
		t.Errorf("política pular: execuções = %+v, quer 1 perdida", l)
	}
}

func TestC18ReinicioPendenteNaoComecaNadaNovo(t *testing.T) {
	a := novoAmbiente(t)
	f := a.ativar(t, a.novoScript(t, "Diario", "echo oi > rodou.txt", "0 8 * * *").ID)
	a.reinicio = true
	a.rel.ir("2026-12-07T11:00:10Z")
	_ = a.s.Tick(context.Background())
	e, err := a.s.Executar(context.Background(), f.ID, false, "manual")
	if err != nil || e.Estado != ExecAdiadaReinicio {
		t.Fatalf("manual com reinício pendente: estado=%s err=%v, quer adiada_reinicio", e.Estado, err)
	}
	a.s.Aguardar()
	if n := a.contar(t, f.ID, ExecAdiadaReinicio); n != 2 {
		t.Errorf("adiada_reinicio = %d, quer 2 (agenda e manual)", n)
	}
	if _, err := os.Stat(filepath.Join(f.Pasta, "rodou.txt")); err == nil {
		t.Error("o script rodou apesar do reinício pendente")
	}
	if a.s.Rodando() != 0 {
		t.Errorf("Rodando = %d", a.s.Rodando())
	}
	// depois do reinício a adiada do horário é recuperada uma vez
	a.reinicio = false
	a.rel.ir("2026-12-07T11:30:00Z")
	_ = a.s.Reconciliar(context.Background())
	a.s.Aguardar()
	if n := a.contar(t, f.ID, ExecEntregue); n != 1 {
		t.Errorf("entregues depois do reinício = %d, quer 1 (recuperação da adiada)", n)
	}
}

func TestC19UmaPerdidaPorFuncionarioPorSubida(t *testing.T) {
	a := novoAmbiente(t)
	f1 := a.ativar(t, a.novoScript(t, "A cada 10 min", "echo oi", "*/10 * * * *").ID)
	f2 := a.ativar(t, a.novoScript(t, "Horário", "echo oi", "0 * * * *").ID)
	a.rel.ir("2026-12-07T16:00:00Z") // 6 h parado: dezenas de horários vencidos
	if err := a.s.Reconciliar(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	for _, f := range []Funcionario{f1, f2} {
		if n := a.contar(t, f.ID, ExecPerdida); n != 1 {
			t.Errorf("%s: perdidas = %d, quer 1", f.Nome, n)
		}
		if n := len(a.execs(t, f.ID)); n != 1 {
			t.Errorf("%s: execuções = %d, quer só a perdida", f.Nome, n)
		}
	}
	if n := len(a.av.tipos()); n != 2 {
		t.Errorf("avisos = %v, quer 2 alarmes", a.av.tipos())
	}
}

func TestC20CadernoPodaNaMesmaTransacao(t *testing.T) {
	a := novoAmbiente(t)
	f := a.novoScript(t, "Memória", "echo oi", "")
	ctx := context.Background()
	for i := 0; i < 55; i++ {
		if err := a.s.AnotarCaderno(ctx, f.ID, "dono", "", "nota "+string(rune('A'+i%26))+strings.Repeat("x", i)); err != nil {
			t.Fatal(err)
		}
		if l, _ := a.s.Caderno(ctx, f.ID); len(l) > CadernoMaxEntradas {
			t.Fatalf("depois da inserção %d o caderno tinha %d entradas (poda tem que ser na mesma transação)", i+1, len(l))
		}
	}
	l, _ := a.s.Caderno(ctx, f.ID)
	if len(l) != 50 || !strings.HasSuffix(l[0].Texto, strings.Repeat("x", 54)) {
		t.Fatalf("entradas = %d, a mais nova termina em %d x; quer 50 e a última de 54 x", len(l), len(l[0].Texto))
	}
	if !strings.HasSuffix(l[49].Texto, strings.Repeat("x", 5)) || strings.HasSuffix(l[49].Texto, strings.Repeat("x", 6)) {
		t.Errorf("a mais antiga que sobrou deveria ser a 6ª (5 x): %q", l[49].Texto)
	}
	// por bytes: entradas de ~2000 bytes; cabem 16 em 32 KB
	b := novoAmbiente(t)
	g := b.novoScript(t, "Memória", "echo oi", "")
	for i := 0; i < 30; i++ {
		if err := b.s.AnotarCaderno(ctx, g.ID, "execucao", "", strings.Repeat("y", 2000)); err != nil {
			t.Fatal(err)
		}
	}
	l, _ = b.s.Caderno(ctx, g.ID)
	total := 0
	for _, e := range l {
		total += len(e.Texto)
	}
	if len(l) != 16 || total > CadernoMaxBytes {
		t.Errorf("entradas = %d, bytes = %d; quer 16 e ≤ 32768", len(l), total)
	}
	// entrada inválida (> 2 KB) é recusada e não apaga nada
	if err := b.s.AnotarCaderno(ctx, g.ID, "dono", "", strings.Repeat("z", 2049)); err == nil {
		t.Error("anotação de mais de 2 KB deveria ser recusada")
	}
	if l2, _ := b.s.Caderno(ctx, g.ID); len(l2) != 16 {
		t.Errorf("anotação recusada mexeu no caderno: %d", len(l2))
	}
	// esquecer apaga a memória; o histórico fica
	if err := b.s.EsquecerEstado(ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	if l3, _ := b.s.Caderno(ctx, g.ID); len(l3) != 0 {
		t.Errorf("EsquecerEstado deixou %d entradas", len(l3))
	}
}

func TestC22LeitorSemPerfilERecusadoEAnalistaNao(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	_, err := a.s.Criar(ctx, Novo{Nome: "X leitor", Tipo: TipoLeitor, TetoExecucaoUSD: 0.25, Pasta: "/tmp"}) // sem perfil: 422 (o leitor existe desde o plano 72)
	var iv *InvalidError
	if !errors.As(err, &iv) {
		t.Errorf("Criar leitor sem perfil: erro = %v, quer 422", err)
	}
	if _, err := a.s.Criar(ctx, Novo{Nome: "X analista", Tipo: TipoAnalista, ComandoColeta: "echo oi", Modelo: "claude-haiku-5-5", Pasta: "/tmp"}); err != nil {
		t.Errorf("Criar analista: %v, quer sucesso (plano 70)", err)
	}
	// uma linha leitor que já esteja no banco (esquema aceita o tipo) também não executa
	if _, err := a.st.DB().Exec(`INSERT INTO funcionario(id, nome, tipo, teto_execucao_usd, estado, criado_em, atualizado_em) VALUES ('le1','Leitor','leitor',0.25,'ativo','2026-12-07T10:00:00Z','2026-12-07T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.AbrirConversa(ctx, "le1", ""); !errors.Is(err, ErrIndisponivel) {
		t.Errorf("AbrirConversa: erro = %v, quer ErrIndisponivel", err)
	}
	if n, _ := a.s.Listar(ctx); len(n) != 2 { // o analista criado + o leitor inserido; o leitor recusado não deixa lixo
		t.Errorf("Criar recusado deixou lixo: %d funcionários, quer 2", len(n))
	}
}

func TestScriptCodigosDeSaidaCursorCadernoEAmbiente(t *testing.T) {
	t.Setenv("SEGREDO_DO_DAEMON", "valor-que-nao-pode-vazar")
	a := novoAmbiente(t)
	ctx := context.Background()
	casos := []struct {
		nome, cmd, quer string
		entrega         bool
		falhaSeg        int
	}{
		{"0 entregue", "echo relatorio", ExecEntregue, true, 0},
		{"4 entregue com alerta", "echo relatorio; echo cuidado >&2; exit 4", ExecEntregue, true, 0},
		{"3 sem novidade", "echo nada; exit 3", ExecSemNovidade, false, 0},
		{"75 falha temporária", "exit 75", ExecFalhouTemp, false, 1},
		{"outro código falha definitiva", "exit 9", ExecFalhouDef, false, 1},
	}
	for _, c := range casos {
		f := a.ativar(t, a.novoScript(t, c.nome, c.cmd, "").ID)
		e := a.rodar(t, f.ID, "k")
		if e.Estado != c.quer || (e.EntregaPath != "") != c.entrega {
			t.Errorf("%s: estado=%s entrega=%q, quer %s e entrega=%v", c.nome, e.Estado, e.EntregaPath, c.quer, c.entrega)
		}
		if c.nome == "4 entregue com alerta" && !strings.Contains(e.Alertas, "cuidado") {
			t.Errorf("alertas = %q", e.Alertas)
		}
		if c.entrega {
			_, texto, _ := a.s.Execucao(ctx, e.ID)
			if texto != "relatorio\n" || len(e.EntregaHash) != 64 {
				t.Errorf("%s: texto=%q hash=%q", c.nome, texto, e.EntregaHash)
			}
			if !strings.HasPrefix(e.EntregaPath, filepath.Join(a.dados, "funcionarios", f.ID, "entregas")) {
				t.Errorf("entrega fora da pasta do funcionário: %s", e.EntregaPath)
			}
		}
		if g, _ := a.s.Obter(ctx, f.ID); g.FalhasSeguidas != c.falhaSeg {
			t.Errorf("%s: falhas_seguidas = %d, quer %d", c.nome, g.FalhasSeguidas, c.falhaSeg)
		}
	}

	// ambiente mínimo, cursor em coleta/cursor.json e caderno em coleta/caderno.txt
	f := a.ativar(t, a.novoScript(t, "Ambiente", `env | sort > env.txt; echo "{\"n\": $(( $(sed -n 's/.*"n": \([0-9]*\).*/\1/p' coleta/cursor.json 2>/dev/null || true) + 1 ))}" > coleta/cursor.json; echo "visto" > coleta/caderno.txt; echo ok`, "").ID)
	a.rodar(t, f.ID, "1")
	a.rodar(t, f.ID, "2")
	env, _ := os.ReadFile(filepath.Join(f.Pasta, "env.txt"))
	if strings.Contains(string(env), "SEGREDO_DO_DAEMON") || strings.Contains(string(env), "valor-que-nao-pode-vazar") {
		t.Error("o script enxergou variável do daemon")
	}
	for _, v := range []string{"PODIUM_FUNCIONARIO_ID=" + f.ID, "PODIUM_FUNCIONARIO_PASTA=" + f.Pasta, "PODIUM_EXECUCAO_ID=", "TZ=America/Sao_Paulo", "PATH=", "HOME=", "LANG="} {
		if !strings.Contains(string(env), v) {
			t.Errorf("faltou %s no ambiente do script", v)
		}
	}
	cur, _, _ := a.s.Estado(ctx, f.ID)
	if strings.TrimSpace(cur) != `{"n": 2}` {
		t.Errorf("cursor = %q, quer {\"n\": 2} (lido de volta na 2ª execução)", cur)
	}
	if l, _ := a.s.Caderno(ctx, f.ID); len(l) != 2 || l[0].Origem != "execucao" || l[0].Texto != "visto" || l[0].ExecucaoID == "" {
		t.Errorf("caderno = %+v, quer 2 entradas 'visto' de origem execucao", l)
	}
}

func TestAvisoQueFalhaGravaAvisoFalhouSemMudarEstado(t *testing.T) {
	a := novoAmbiente(t)
	a.av.erro = errors.New("push fora do ar")
	f := a.novoScript(t, "Sempre", "echo oi", "")
	sempre := "sempre"
	a.s.Editar(context.Background(), f.ID, Edicao{Aviso: &sempre})
	a.ativar(t, f.ID)
	e := a.rodar(t, f.ID, "k")
	if e.Estado != ExecEntregue || !e.AvisoFalhou {
		t.Errorf("estado=%s aviso_falhou=%v, quer entregue e true", e.Estado, e.AvisoFalhou)
	}
	// preferência: so_alerta não avisa entrega; nunca não avisa nada
	b := novoAmbiente(t)
	g := b.ativar(t, b.novoScript(t, "Quieto", "echo oi", "").ID)
	b.rodar(t, g.ID, "k")
	if n := len(b.av.tipos()); n != 0 {
		t.Errorf("so_alerta avisou entrega: %v", b.av.tipos())
	}
}

func TestCancelarMataOGrupoEMarcaCancelada(t *testing.T) {
	a := novoAmbiente(t)
	f := a.ativar(t, a.novoScript(t, "Longo", "sleep 60", "").ID)
	e, err := a.s.Executar(context.Background(), f.ID, false, "k")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.s.Cancelar(context.Background(), e.ID); err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	got, _, _ := a.s.Execucao(context.Background(), e.ID)
	if got.Estado != ExecCancelada {
		t.Errorf("estado = %s, quer cancelada", got.Estado)
	}
	if g, _ := a.s.Obter(context.Background(), f.ID); g.FalhasSeguidas != 0 {
		t.Errorf("cancelar não é falha: falhas=%d", g.FalhasSeguidas)
	}
}

func TestCriarValidaEntrada(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	ok := Novo{Nome: "Ok", Tipo: TipoScript, ComandoColeta: "echo", Pasta: "/tmp"}
	ruins := map[string]func(n *Novo){
		"sem nome":        func(n *Novo) { n.Nome = " " },
		"sem comando":     func(n *Novo) { n.ComandoColeta = "" },
		"pasta relativa":  func(n *Novo) { n.Pasta = "rel" },
		"cron inválido":   func(n *Novo) { n.AgendaCron = "61 * * * *" },
		"fuso inválido":   func(n *Novo) { n.Fuso = "Marte/Olimpo" },
		"instruções 9 KB": func(n *Novo) { n.Instrucoes = strings.Repeat("a", 9<<10) },
		"tipo inválido":   func(n *Novo) { n.Tipo = "robo" },
	}
	for nome, mod := range ruins {
		n := ok
		mod(&n)
		var ie *InvalidError
		if _, err := a.s.Criar(ctx, n); !errors.As(err, &ie) {
			t.Errorf("%s: erro = %v, quer InvalidError", nome, err)
		}
	}
	if _, err := a.s.Criar(ctx, ok); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.Criar(ctx, ok); err == nil {
		t.Error("nome repetido deveria ser recusado")
	}
	if _, err := a.s.MudarEstado(ctx, "inexistente", EstadoAtivo, ""); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("erro = %v, quer ErrNaoEncontrado", err)
	}
}

// Achado médio do PR #181: Reconciliar roda antes de Run, então o ctx das execuções que ele dispara nunca era cancelado e o script
// sobrevivia ao desligamento. Com SetBase(ctx) antes de Reconciliar, cancelar o ctx mata o script.
func TestReconciliarUsaOContextoBaseEMataOScriptNoDesligamento(t *testing.T) {
	a := novoAmbiente(t)
	f := a.ativar(t, a.novoScript(t, "Longo", "sleep 60", "0 8 * * *").ID)
	a.rel.ir("2026-12-07T11:00:10Z") // horário das 11:00Z vencido: o Reconciliar o dispara
	ctx, cancel := context.WithCancel(context.Background())
	a.s.SetBase(ctx)
	if err := a.s.Reconciliar(ctx); err != nil {
		t.Fatal(err)
	}
	if a.contar(t, f.ID, ExecRodando) != 1 {
		t.Fatalf("esperava 1 execução rodando: %+v", a.execs(t, f.ID))
	}
	cancel() // SIGTERM do daemon
	feito := make(chan struct{})
	go func() { a.s.Aguardar(); close(feito) }()
	select {
	case <-feito:
	case <-time.After(10 * time.Second):
		t.Fatal("o script disparado pelo Reconciliar sobreviveu ao cancelamento do contexto")
	}
	if n := a.contar(t, f.ID, ExecInterrompida); n != 1 {
		t.Errorf("interrompida = %d, quer 1: %+v", n, a.execs(t, f.ID))
	}
}

// Achado baixo: finalizar sobrescrevia um estado já terminal (cancelada) porque o UPDATE não filtrava o estado.
func TestFinalizarNaoSobrescreveExecucaoJaCancelada(t *testing.T) {
	a := novoAmbiente(t)
	f := a.ativar(t, a.novoScript(t, "Curto", "sleep 0.3; echo oi", "").ID)
	e, err := a.s.Executar(context.Background(), f.ID, false, "k")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.DB().Exec(`UPDATE funcionario_execucao SET estado='cancelada', terminou_em='2026-12-07T10:00:00Z', motivo='cancelada pelo dono' WHERE id=?`, e.ID); err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	got, _, _ := a.s.Execucao(context.Background(), e.ID)
	if got.Estado != ExecCancelada {
		t.Errorf("estado = %s, quer cancelada (finalizar sobrescreveu)", got.Estado)
	}
}
