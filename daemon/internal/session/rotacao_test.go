package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 91.3: a rotação mora no daemon (sessão nova primeiro, antiga depois), pergunta ao dono quando não há mãe e a executora de
// plano tem teto próprio.

func (a *autoFalsa) n() (int, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.pedidos), len(a.registros)
}

// prontaParaRotacionar põe a sessão acima do teto com o ESTADO gravado DEPOIS do aviso (rotação "pronta").
func prontaParaRotacionar(t *testing.T, m *Manager, st *store.Store, id string, tokens int64) string {
	t.Helper()
	ctx := context.Background()
	if err := st.SetFlag(ctx, id, flagRotEvt, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	custo(t, m, id, 1, tokens)
	row, _ := st.GetSession(ctx, id)
	path := m.estadoPath(ctx, row)
	if err := os.WriteFile(path, []byte("feito: x\nfalta: y\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func sucessoras(t *testing.T, st *store.Store, id string) []store.Session {
	t.Helper()
	all, err := st.ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []store.Session
	for _, c := range all {
		if c.RenewedFrom != nil && *c.RenewedFrom == id {
			out = append(out, c)
		}
	}
	return out
}

func TestRotacionarSemEstadoGravadoNaoRotacionaENemPergunta(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	au := &autoFalsa{dec: automacao.Executar}
	m.LigarAutomacao(au, nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	custo(t, m, f.ID, 1, 160_000) // passou do teto: avisada, mas o arquivo não existe
	esperaParada(t, m, f.ID)

	var re *RotacaoError
	if _, err := m.Rotacionar(ctx, f.ID); !errors.As(err, &re) || !strings.Contains(err.Error(), "sem ESTADO") {
		t.Fatalf("sem ESTADO gravado devia recusar com RotacaoError, veio %v", err)
	}
	m.rotacaoAoParar(ctx, f.ID)
	if p, _ := au.n(); p != 0 {
		t.Errorf("sem ESTADO o daemon não pode nem pedir a decisão (pedidos=%d)", p)
	}
	if n := len(sucessoras(t, st, f.ID)); n != 0 {
		t.Errorf("abriu %d sessão(ões) sem ESTADO", n)
	}
	if statusOf(m, f.ID) == api.StatusEncerrada {
		t.Error("a antiga não pode ser encerrada")
	}
}

func TestRotacionarSessaoAtivaNaoRotaciona(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	prontaParaRotacionar(t, m, st, f.ID, 160_000)
	esperaParada(t, m, f.ID)
	if err := m.Input(ctx, f.ID, "trabalha"); err != nil { // vira ativa até o PendingAfter
		t.Fatal(err)
	}
	if statusOf(m, f.ID) != api.StatusAtiva {
		t.Skip("a sessão voltou a parada antes do teste conferir (relógio)")
	}
	var re *RotacaoError
	if _, err := m.Rotacionar(ctx, f.ID); !errors.As(err, &re) || !strings.Contains(err.Error(), "não está parada") {
		t.Fatalf("sessão em turno devia recusar, veio %v", err)
	}
	if n := len(sucessoras(t, st, f.ID)); n != 0 {
		t.Errorf("sessão ativa rotacionou (%d novas)", n)
	}
}

func TestRotacionarAbreANovaDepoisEncerraAAntigaERepetirNaoAbreDuas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	path := prontaParaRotacionar(t, m, st, f.ID, 160_000)
	esperaParada(t, m, f.ID)
	ch, stop := m.Events()
	defer stop()

	r1, err := m.Rotacionar(ctx, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r1.NewID == "" || r1.NewID == f.ID || r1.Replay {
		t.Fatalf("resultado = %+v", r1)
	}
	nova, _ := m.Get(ctx, r1.NewID)
	if nova.Folder != f.Folder || nova.Model != f.Model || nova.Account != f.Account || nova.ParentID == nil || *nova.ParentID != o.ID || !strings.HasSuffix(nova.Title, "(continuação)") {
		t.Errorf("a nova devia herdar pasta, modelo, conta e mãe: %+v", nova)
	}
	if statusOf(m, f.ID) != api.StatusEncerrada {
		t.Errorf("a antiga devia estar encerrada, está %s", statusOf(m, f.ID))
	}
	if nrow, _ := st.GetSession(ctx, r1.NewID); !strings.Contains(nrow.FirstPrompt, path) {
		t.Errorf("a nova devia abrir com o prompt de retomada (com o caminho do ESTADO %s): %q", path, nrow.FirstPrompt)
	}

	evs := eventosDe(ch, api.EventSessionRotated)
	if len(evs) != 1 {
		t.Fatalf("eventos session.rotated = %d, quer 1", len(evs))
	}
	if d := evs[0].Data.(api.SessionRotatedData); d.OldID != f.ID || d.NewID != r1.NewID {
		t.Errorf("evento = %+v", d)
	}

	// chamada repetida: a mesma sessão nova, nenhuma outra
	r2, err := m.Rotacionar(ctx, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r2.NewID != r1.NewID || !r2.Replay {
		t.Errorf("repetir devia devolver a mesma sessão (replay): %+v", r2)
	}
	if n := len(sucessoras(t, st, f.ID)); n != 1 {
		t.Errorf("sucessoras = %d, quer 1", n)
	}
}

// falhaDepoisLauncher sobe a primeira sessão e falha em todas as seguintes (a sessão nova não abre).
type falhaDepoisLauncher struct {
	fakeLauncher
	chamadas int
}

func (f *falhaDepoisLauncher) Command(s Spec) (Command, error) {
	f.mu.Lock()
	f.chamadas++
	n := f.chamadas
	f.mu.Unlock()
	if n > 2 { // a orquestradora e a filha subiram; a nova não
		return Command{}, errors.New("sem binário")
	}
	return f.fakeLauncher.Command(s)
}

func TestRotacionarSeANovaFalharAAntigaFicaEOMotivoFicaRegistrado(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fl := &falhaDepoisLauncher{fakeLauncher: fakeLauncher{script: roteiroSemEco}}
	m, _, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.Launcher = fl })
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	prontaParaRotacionar(t, m, st, f.ID, 160_000)
	esperaParada(t, m, f.ID)

	_, err := m.Rotacionar(ctx, f.ID)
	if err == nil || !strings.Contains(err.Error(), "a antiga continua viva") {
		t.Fatalf("devia falhar dizendo que a antiga continua viva: %v", err)
	}
	if got := statusOf(m, f.ID); got == api.StatusEncerrada {
		t.Fatal("a nova falhou e a antiga foi encerrada")
	}
	evs, _ := st.Events(ctx, f.ID)
	achou := false
	for _, e := range evs {
		if e.Type == "rotacao_falhou" && strings.Contains(e.Data, "sem binário") {
			achou = true
		}
	}
	if !achou {
		t.Errorf("o motivo da falha devia ficar em session_event rotacao_falhou: %+v", evs)
	}
}

func TestRotacaoAoPararDaFilhaAbreSozinhaSemPerguntarERegistra(t *testing.T) {
	t.Parallel()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	au := &autoFalsa{dec: automacao.Perguntar} // a preferência "perguntar" não vale mais para a troca por contexto
	m.LigarAutomacao(au, nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	prontaParaRotacionar(t, m, st, f.ID, 160_000)
	// Ao parar o daemon mesmo chama rotacaoAoParar (avaliarAoParar) e encerra a antiga logo depois da nova: esperar "parada" aqui
	// corre contra a própria troca (plano 53). A condição que importa é a sucessora existir.
	waitFor(t, "a sessão nova abre sozinha", func() bool { return len(sucessoras(t, st, f.ID)) == 1 })
	waitFor(t, "o motor registra o porquê", func() bool { _, r := au.n(); return r == 1 })
	au.mu.Lock()
	defer au.mu.Unlock()
	if len(au.pedidos) != 0 {
		t.Errorf("não podia pedir decisão ao dono: %+v", au.pedidos)
	}
	if len(au.registros) != 1 || !strings.HasPrefix(au.registros[0], api.AutoRotacionar+"|"+o.ID+"|") {
		t.Errorf("registros = %v", au.registros)
	}
}

func TestMaeForaDoArNaoImpedeARotacao(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	prontaParaRotacionar(t, m, st, f.ID, 160_000)
	esperaParada(t, m, f.ID)

	// mãe parada e sem processo vivo: a rotação segue a mesma (o Rotacionar não olha o processo dela)
	m.mu.Lock()
	delete(m.live, o.ID)
	m.mu.Unlock()
	if _, err := m.Rotacionar(ctx, f.ID); err != nil {
		t.Fatalf("mãe sem processo não impede a rotação: %v", err)
	}
}

// Plano 22: filha de mãe viva, filha de mãe encerrada e sessão comum (sem mãe) trocam sozinhas, sem pedir nada ao dono, abrem UMA
// sessão nova com avisos repetidos, herdam pasta/modelo/conta e o título ganha o sufixo "(continuação)".
func TestSessoesDeTodoTipoTrocamSozinhasSemPerguntarEUmaVezSo(t *testing.T) {
	t.Parallel()
	for _, caso := range []string{"filha", "mãe encerrada", "sem mãe"} {
		t.Run(caso, func(t *testing.T) {
			ctx := context.Background()
			m, _, st, dir := newMgr(t, roteiroSemEco, nil)
			au := &autoFalsa{dec: automacao.Perguntar}
			m.LigarAutomacao(au, nil)
			var x api.Session
			var maeID string
			switch caso {
			case "sem mãe":
				var err error
				if x, _, err = m.Create(ctx, req(dir), "", ""); err != nil {
					t.Fatal(err)
				}
			default:
				o := novaOrq(t, m, dir)
				maeID = o.ID
				x = novaFilha(t, m, dir, o.ID)
				prontas(t, m, o.ID)
				if caso == "mãe encerrada" {
					if _, err := st.MarkEndedWith(ctx, o.ID, "teste", "", store.Now()); err != nil {
						t.Fatal(err)
					}
				}
			}
			prontas(t, m, x.ID)
			ch, stop := m.Events()
			defer stop()
			path := prontaParaRotacionar(t, m, st, x.ID, 160_000)
			esperaParada(t, m, x.ID) // a parada dispara a troca
			waitFor(t, "a sessão nova abre sozinha", func() bool { return len(sucessoras(t, st, x.ID)) == 1 })
			for i := 0; i < 3; i++ { // avisos repetidos (vigia, prazo, varredura): nenhuma segunda sessão
				m.rotacaoAoParar(ctx, x.ID)
				m.ScanRotacoes(ctx)
			}
			nv := sucessoras(t, st, x.ID)
			if len(nv) != 1 {
				t.Fatalf("sucessoras = %d, quer 1", len(nv))
			}
			if statusOf(m, x.ID) != api.StatusEncerrada {
				t.Errorf("a antiga devia estar encerrada, está %s", statusOf(m, x.ID))
			}
			if p, _ := au.n(); p != 0 {
				t.Errorf("não podia pedir decisão ao dono: %d pedidos", p)
			}
			nova, _ := m.Get(ctx, nv[0].ID)
			if nova.Folder != x.Folder || nova.Model != x.Model || nova.Account != x.Account || !strings.HasSuffix(nova.Title, "(continuação)") {
				t.Errorf("a nova devia herdar pasta, modelo e conta: %+v", nova)
			}
			if caso == "filha" && (nova.ParentID == nil || *nova.ParentID != maeID) {
				t.Errorf("a filha nova devia continuar sob a mesma mãe: %+v", nova.ParentID)
			}
			if caso != "filha" && nova.ParentID != nil {
				t.Errorf("sem mãe viva a nova nasce sem mãe: %v", *nova.ParentID)
			}
			if nrow, _ := st.GetSession(ctx, nv[0].ID); !strings.Contains(nrow.FirstPrompt, path) {
				t.Errorf("a nova devia abrir com o prompt de retomada (ESTADO %s): %q", path, nrow.FirstPrompt)
			}
			// o evento sai depois de a sucessora existir: espera ele chegar (antes o teste só lia o que já estava no canal)
			var evs []api.Event
			waitFor(t, "session.rotated", func() bool {
				evs = append(evs, eventosDe(ch, api.EventSessionRotated)...)
				return len(evs) > 0
			})
			if len(evs) != 1 || evs[0].Data.(api.SessionRotatedData).NewID != nv[0].ID {
				t.Errorf("session.rotated devia sair uma vez, com a nova: %+v", evs)
			}
		})
	}
}

func TestTituloDaContinuacaoUsaContadorEmVezDeCrescer(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, quer string }{
		{"PLANO 3 - x", "PLANO 3 - x (continuação)"},
		{"PLANO 3 - x (continuação)", "PLANO 3 - x (continuação 2)"},
		{"PLANO 3 - x (continuação 2)", "PLANO 3 - x (continuação 3)"},
		{"  PLANO 3 - x (continuação 9) ", "PLANO 3 - x (continuação 10)"},
	} {
		if got := tituloContinuacao(c.in); got != c.quer {
			t.Errorf("tituloContinuacao(%q) = %q, quer %q", c.in, got, c.quer)
		}
	}
}

// Texto do dono no campo adia a troca; apagar o texto (aviso sem texto) roda a troca adiada; o aviso vence sozinho.
func TestTextoNoCampoAdiaATrocaEApagarOuVencerLiberaA(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	x, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, x.ID)
	if err := m.SetRascunho(ctx, x.ID, true); err != nil {
		t.Fatal(err)
	}
	prontaParaRotacionar(t, m, st, x.ID, 160_000)
	esperaParada(t, m, x.ID)
	m.rotacaoAoParar(ctx, x.ID)
	m.ScanRotacoes(ctx)
	if n := len(sucessoras(t, st, x.ID)); n != 0 {
		t.Fatalf("com texto no campo a troca espera: %d sucessoras", n)
	}
	if err := m.SetRascunho(ctx, x.ID, false); err != nil { // o dono apagou (ou enviou) o texto
		t.Fatal(err)
	}
	waitFor(t, "a troca adiada roda quando o campo esvazia", func() bool { return len(sucessoras(t, st, x.ID)) == 1 })

	// o aviso envelhecido (app fechado) não segura a troca para sempre
	y, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, y.ID)
	if err := m.SetRascunho(ctx, y.ID, true); err != nil {
		t.Fatal(err)
	}
	m.rascMu.Lock()
	m.rascunhos[y.ID] = time.Now().Add(-ValidadeRascunho - time.Second)
	m.rascMu.Unlock()
	prontaParaRotacionar(t, m, st, y.ID, 160_000)
	esperaParada(t, m, y.ID)
	waitFor(t, "o rascunho vencido não adia", func() bool { m.ScanRotacoes(ctx); return len(sucessoras(t, st, y.ID)) == 1 })
}

// Pedido pendente ao dono (precisa_voce) não troca no meio; troca logo depois da decisão, quando a sessão volta a parar.
func TestPedidoPendenteAoDonoAdiaATrocaAteDepoisDaDecisao(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	x, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, x.ID)
	esperaParada(t, m, x.ID)
	m.Apply(ctx, x.ID, status.Event{Kind: status.Permission}) // precisa_voce
	waitFor(t, "precisa_voce", func() bool { return statusOf(m, x.ID) == api.StatusPrecisaVoce })
	prontaParaRotacionar(t, m, st, x.ID, 160_000)
	m.rotacaoAoParar(ctx, x.ID)
	m.ScanRotacoes(ctx)
	if n := len(sucessoras(t, st, x.ID)); n != 0 || statusOf(m, x.ID) == api.StatusEncerrada {
		t.Fatalf("com pedido pendente não troca no meio: %d sucessoras", n)
	}
	// o dono decide: a sessão volta a trabalhar e para de novo → troca
	m.Apply(ctx, x.ID, status.Event{Kind: status.UserPrompt})
	m.Apply(ctx, x.ID, status.Event{Kind: status.Stop})
	waitFor(t, "troca logo depois da decisão", func() bool { return len(sucessoras(t, st, x.ID)) == 1 })
}

// Sem ESTADO no prazo o daemon gera um do histórico e troca; antes do prazo não toca em nada.
func TestSemEstadoNoPrazoODaemonGeraDoHistoricoERotaciona(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.PrazoHandover = time.Hour })
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	x, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, x.ID)
	custo(t, m, x.ID, 1, 160_000) // passou do teto: a ordem de gravar o ESTADO é entregue (rot_self)
	// Plano 53: a entrega da ordem é assíncrona e grava rot_self=agora DEPOIS do Input (consumo.go, marca). Esperar a marca antes de
	// mexer nas flags: senão ela sobrescreve o "prazo vencido" do teste e o daemon nunca gera o ESTADO.
	waitFor(t, "a ordem de gravar o ESTADO ser entregue", func() bool {
		fl, err := st.Flags(ctx, x.ID)
		return err == nil && fl[flagRotSelf] != ""
	})
	esperaParada(t, m, x.ID)
	row, _ := st.GetSession(ctx, x.ID)
	path := m.estadoPath(ctx, row)
	_ = os.Remove(path)
	_ = st.ClearFlags(ctx, x.ID, flagRotSelf)

	m.rotacaoAoParar(ctx, x.ID) // ordem não entregue: não gera nada
	if _, err := os.Stat(path); err == nil || len(sucessoras(t, st, x.ID)) != 0 {
		t.Fatal("sem a ordem entregue não gera ESTADO")
	}
	if err := st.SetFlag(ctx, x.ID, flagRotSelf, store.Now()); err != nil {
		t.Fatal(err)
	}
	m.opt.PrazoHandover = time.Hour
	m.rotacaoAoParar(ctx, x.ID) // ordem recém-entregue, dentro do prazo: espera
	if _, err := os.Stat(path); err == nil || len(sucessoras(t, st, x.ID)) != 0 {
		t.Fatal("dentro do prazo não gera ESTADO")
	}
	_ = st.ClearFlags(ctx, x.ID, flagRotSelf)
	_ = st.SetFlag(ctx, x.ID, flagRotSelf, time.Now().Add(-2*time.Hour).UTC().Format(time.RFC3339)) // o prazo venceu
	// plano 133: sem ESTADO o /compact vem primeiro; aqui ele já falhou (rot_compact_falhou), então vale o caminho do resumo do histórico
	_ = st.SetFlag(ctx, x.ID, flagRotCompactFalhou, store.Now())
	// Plano 53: com um input do daemon em voo a sessão pode estar "ativa" neste instante e rotacaoAoParar sai cedo (só age com a
	// sessão parada). A parada/varredura repete a chamada; o teste também, até o ESTADO existir.
	waitFor(t, "o ESTADO do histórico ser gerado", func() bool {
		m.rotacaoAoParar(ctx, x.ID)
		_, err := os.Stat(path)
		return err == nil
	})
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "Estado gerado pelo Podium") {
		t.Fatalf("devia gerar o ESTADO do histórico: %v %q", err, b)
	}
	// Plano 53: um input do daemon ainda pode estar em voo (o aviso do teto) e a antiga voltar a trabalhar um instante; a troca então
	// espera ela parar (ela nunca abre a nova por cima do turno) e é repetida pela parada/varredura. O teste repete como elas.
	waitFor(t, "a troca segue com o ESTADO gerado", func() bool {
		m.rotacaoAoParar(ctx, x.ID)
		return len(sucessoras(t, st, x.ID)) == 1 && statusOf(m, x.ID) == api.StatusEncerrada
	})
	if n := len(sucessoras(t, st, x.ID)); n != 1 {
		t.Errorf("com o ESTADO gerado a troca segue: %d sucessoras, antiga %s", n, statusOf(m, x.ID))
	}
	if evs, _ := st.Events(ctx, x.ID); !temEvento(evs, "estado_gerado") {
		t.Error("o motivo devia ficar registrado (session_event estado_gerado)")
	}
}

// Reinício no meio: a sessão nova já abriu (chave rot:<id>) mas a antiga não chegou a ser encerrada. A próxima avaliação encerra a
// antiga SEM abrir outra nova.
func TestReinicioNoMeioDaTrocaNaoDuplicaEConcluiOEncerramento(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	m.opt.Automacao = nil // segura a troca automática enquanto monto o estado do "meio"
	x, _, err := m.Create(ctx, req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, x.ID)
	prontaParaRotacionar(t, m, st, x.ID, 160_000)
	esperaParada(t, m, x.ID)
	row, _ := st.GetSession(ctx, x.ID)
	sum := sha256.Sum256([]byte(prefixoChaveRotacao + x.ID))
	from := x.ID
	meio, _, err := m.create(ctx, api.CreateSessionRequest{Title: tituloContinuacao(row.Title), Area: row.Area, Agent: row.Agent, Model: row.Model,
		Effort: row.Effort, Account: row.Account, Folder: row.Folder, Prompt: "retomada", Mode: api.ModeTerminal},
		prefixoChaveRotacao+x.ID, hex.EncodeToString(sum[:]), &from, nil)
	if err != nil {
		t.Fatal(err)
	}
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil) // "daemon reiniciado": a varredura retoma
	m.ScanRotacoes(ctx)
	m.ScanRotacoes(ctx)
	nv := sucessoras(t, st, x.ID)
	if len(nv) != 1 || nv[0].ID != meio.ID {
		t.Fatalf("devia reaproveitar a nova que já abriu (%s), sem duplicar: %+v", meio.ID, nv)
	}
	if statusOf(m, x.ID) != api.StatusEncerrada {
		t.Errorf("a antiga devia ter sido encerrada na retomada: %s", statusOf(m, x.ID))
	}
}

// O dono envia uma mensagem enquanto a troca esperava (texto no campo): a troca roda e a mensagem vai para a NOVA sessão.
func TestMensagemEnviadaComTrocaAdiadaVaiParaANova(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, "cat", func(o *Options) {
		o.Launcher, o.ChatEnabled, o.ChatAsker = &chatLauncher{}, true, newFakeAsker()
	})
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	x, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetRascunho(ctx, x.ID, true); err != nil {
		t.Fatal(err)
	}
	prontaParaRotacionar(t, m, st, x.ID, 160_000) // (a ordem de gravar o ESTADO, se chegou, deixa a sessão em turno)
	m.Apply(ctx, x.ID, status.Event{Kind: status.Stop})
	waitFor(t, "parada", func() bool { return statusOf(m, x.ID) == api.StatusParada })
	m.rotacaoAoParar(ctx, x.ID)
	if len(sucessoras(t, st, x.ID)) != 0 {
		t.Fatal("com texto no campo a troca espera")
	}
	res, err := m.ChatSend(ctx, x.ID, api.ChatMessageRequest{ClientID: "c1", Text: "olá, continue"})
	if err != nil {
		t.Fatal(err)
	}
	nv := sucessoras(t, st, x.ID)
	if len(nv) != 1 || res.RotatedTo != nv[0].ID {
		t.Fatalf("a mensagem devia ir para a nova (rotated_to=%q, sucessoras=%+v)", res.RotatedTo, nv)
	}
	if statusOf(m, x.ID) != api.StatusEncerrada {
		t.Errorf("a antiga devia estar encerrada: %s", statusOf(m, x.ID))
	}
	// a mensagem entrou na NOVA (entregue ou na fila dela), nunca na antiga
	waitFor(t, "a mensagem do dono no histórico da nova", func() bool {
		hist, _ := m.ChatHistory(ctx, nv[0].ID)
		return strings.Contains(fmt.Sprint(hist), "olá, continue")
	})
}

func TestSessaoSemMaeRecebeAvisoDeGravarEPararEDeQueODaemonAbreANova(t *testing.T) {
	t.Parallel()
	m, _, _, dir := newMgr(t, roteiroSemEco, nil)
	x, _, err := m.Create(context.Background(), req(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	prontas(t, m, x.ID)
	custo(t, m, x.ID, 1, 160_000)
	got := saida(t, m, x.ID)
	if !strings.Contains(got, "Grave o estado em") || !strings.Contains(got, "o daemon abre a sessão nova sozinho") || strings.Contains(got, "pergunta") || strings.Contains(got, "rotacionar_sessao") {
		t.Errorf("o aviso da sessão sem mãe devia mandar gravar e parar e dizer que o daemon abre a nova sozinho: %q", got)
	}
}

func TestTetoDaExecutoraDePlanoEDe100MilSoNoPapelExecutar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, st, dir := newMgr(t, roteiroSemEco, nil)
	o := novaOrq(t, m, dir)
	exec := novaFilha(t, m, dir, o.ID)
	outra := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, exec.ID, outra.ID)
	ef, _, err := st.InsertEffort(ctx, store.Effort{ID: "ef-1", OrchestratorID: o.ID, Slug: "x", Title: "X", State: api.EffortExecutando, CreatedAt: store.Now(), UpdatedAt: store.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.LinkEffortSession(ctx, store.EffortSession{SessionID: exec.ID, EffortID: ef.ID, Papel: api.PapelExecutar, PlanN: 1, CreatedAt: store.Now()}); err != nil {
		t.Fatal(err)
	}
	// o padrão da executora subiu para 150 mil (plano 64); aqui fixa 100 mil para provar que o teto próprio vale só no papel executar
	if _, err := m.SetConsumoAjustes(ctx, api.ConsumoAjustesRequest{ExecutorCeiling: ptrI(100_000)}); err != nil {
		t.Fatal(err)
	}
	if aj := m.ConsumoAjustes(ctx); aj.ExecutorCeiling != 100_000 || aj.ContextCeiling != 150_000 {
		t.Fatalf("ajustes = %+v", aj)
	}
	custo(t, m, exec.ID, 1, 110_000)
	custo(t, m, outra.ID, 1, 110_000)
	re, _ := m.Rotation(ctx, exec.ID)
	ro, _ := m.Rotation(ctx, outra.ID)
	if re.Ceiling != 100_000 || re.State != api.RotationAvisada {
		t.Errorf("executora de plano a 110 mil devia estar avisada com teto 100 mil: %+v", re)
	}
	if ro.Ceiling != 150_000 || ro.State != api.RotationOK {
		t.Errorf("filha comum a 110 mil não passou do teto de 150 mil: %+v", ro)
	}
	if !strings.Contains(saida(t, m, exec.ID), "Seu contexto está em 110 mil tokens (teto 100 mil)") {
		t.Errorf("a executora devia ser avisada com o teto dela")
	}
	if strings.Contains(saida(t, m, outra.ID), "Seu contexto está em") {
		t.Errorf("a filha comum não devia ser avisada a 110 mil")
	}
	// ajustável, dentro da faixa
	if _, err := m.SetConsumoAjustes(ctx, api.ConsumoAjustesRequest{ExecutorCeiling: ptrI(120_000)}); err != nil {
		t.Fatal(err)
	}
	if got := m.ConsumoAjustes(ctx).ExecutorCeiling; got != 120_000 {
		t.Errorf("executor_ceiling = %d", got)
	}
	if _, err := m.SetConsumoAjustes(ctx, api.ConsumoAjustesRequest{ExecutorCeiling: ptrI(50_000)}); err == nil {
		t.Error("abaixo de 100 mil devia ser recusado")
	}
}

// Defeito nomeado (02/12/2026, plano 132): esforço de planos em arquivo (sem proposta aprovada) não rotacionava: a sucessora era
// pedida com papel=executar sem plano_arquivo e o ciclo recusava com "não tem proposta aprovada". A executora ficava parada acima do teto.
func TestRotacaoDeExecutoraDeEsforcoSemPropostaUsaPlanoArquivo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cf := &cicloFalso{}
	m, fl, st, dir := newMgr(t, roteiroSemEco, func(o *Options) { o.Ciclo = cf })
	cf.launcher = fl
	m.LigarAutomacao(&autoFalsa{dec: automacao.Perguntar}, nil)
	o := novaOrq(t, m, dir)
	f := novaFilha(t, m, dir, o.ID)
	prontas(t, m, o.ID, f.ID)
	ef, _, err := st.InsertEffort(ctx, store.Effort{ID: "ef-pa", OrchestratorID: o.ID, Slug: "pa", Title: "PA", State: api.EffortExecutando, CreatedAt: store.Now(), UpdatedAt: store.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if ef.Version != 0 {
		t.Fatalf("esforço de teste devia nascer sem proposta (version=%d)", ef.Version)
	}
	if err := st.LinkEffortSession(ctx, store.EffortSession{SessionID: f.ID, EffortID: ef.ID, Papel: api.PapelExecutar, PlanN: 1, CreatedAt: store.Now()}); err != nil {
		t.Fatal(err)
	}
	cf.semProposta = true
	prontaParaRotacionar(t, m, st, f.ID, 160_000)
	waitFor(t, "a sucessora abre mesmo sem proposta aprovada", func() bool { return len(sucessoras(t, st, f.ID)) == 1 })
}
