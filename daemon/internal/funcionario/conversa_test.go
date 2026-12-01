package funcionario

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// sessoesFalsas faz o papel do session.Manager: guarda o que foi criado e o histórico que cada teste monta.
type sessoesFalsas struct {
	mu         sync.Mutex
	criadas    []api.CreateSessionRequest
	hist       map[string][]api.ChatEvent
	vivas      map[string]bool
	encerrar   error
	encerradas []string
	vinculo    func(id string) bool // chamado dentro de Criar: o launcher já enxerga a sessão como conversa?
	vinculoOK  []bool
	vivaErro   error // erro transitório que Viva devolve (a sessão não é dada como encerrada)
}

func (f *sessoesFalsas) Criar(_ context.Context, req api.CreateSessionRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vinculo != nil {
		f.vinculoOK = append(f.vinculoOK, f.vinculo(req.IDFixo))
	}
	f.criadas = append(f.criadas, req)
	if f.vivas == nil {
		f.vivas = map[string]bool{}
	}
	f.vivas[req.IDFixo] = true
	return req.IDFixo, nil
}
func (f *sessoesFalsas) Historico(_ context.Context, id string) ([]api.ChatEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hist[id], nil
}
func (f *sessoesFalsas) Viva(_ context.Context, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vivaErro != nil {
		return false, f.vivaErro
	}
	return f.vivas[id], nil
}
func (f *sessoesFalsas) Encerrar(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.encerrar != nil {
		return f.encerrar
	}
	f.vivas[id] = false
	f.encerradas = append(f.encerradas, id)
	return nil
}

func msg(ts, role, texto string) api.ChatEvent {
	return api.ChatEvent{TS: ts, Kind: "message", Role: role, Blocks: []api.ChatBlock{{Type: "text", Text: texto}}}
}

// claudeFalso grava os argumentos e a entrada recebidos e responde com o texto dado (ou sai com erro, se falhar).
func claudeFalso(t *testing.T, resposta string, falhar bool) (bin, args, entrada string) {
	t.Helper()
	d := t.TempDir()
	bin, args, entrada = filepath.Join(d, "claude"), filepath.Join(d, "args"), filepath.Join(d, "entrada")
	corpo := "#!/bin/sh\necho \"$@\" >> '" + args + "'\ncat > '" + entrada + "'\n"
	if falhar {
		corpo += "echo falhou >&2\nexit 1\n"
	} else {
		corpo += "echo '" + resposta + "'\n"
	}
	if err := os.WriteFile(bin, []byte(corpo), 0o755); err != nil {
		t.Fatal(err)
	}
	return
}

type cenarioConversa struct {
	a    *ambiente
	ses  *sessoesFalsas
	f    Funcionario
	exec Execucao
}

func novoCenarioConversa(t *testing.T, claude string) *cenarioConversa {
	t.Helper()
	a := novoAmbiente(t)
	ses := &sessoesFalsas{hist: map[string][]api.ChatEvent{}}
	a.s.o.Sessoes = ses
	a.s.o.Claude = claude
	ses.vinculo = a.s.EhConversa
	f, err := a.s.Criar(context.Background(), Novo{Nome: "Analista de vendas", Papel: "vendas", Instrucoes: "Seja objetivo.", Tipo: TipoScript,
		ComandoColeta: "echo relatório do dia", Pasta: t.TempDir(), Conta: "conta1", PrazoS: 30})
	if err != nil {
		t.Fatal(err)
	}
	a.ativar(t, f.ID)
	e := a.rodar(t, f.ID, "k")
	if e.Estado != ExecEntregue {
		t.Fatalf("execução = %s (%s), quer entregue", e.Estado, e.Motivo)
	}
	return &cenarioConversa{a: a, ses: ses, f: f, exec: e}
}

func (c *cenarioConversa) abrir(t *testing.T) string {
	t.Helper()
	id, err := c.a.s.AbrirConversa(context.Background(), c.f.ID, c.exec.ID)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAbrirConversaDuasChamadasUmaSessao(t *testing.T) {
	c := novoCenarioConversa(t, "")
	id1, id2 := c.abrir(t), c.abrir(t)
	if id1 == "" || id1 != id2 {
		t.Fatalf("ids = %q e %q, quer o mesmo", id1, id2)
	}
	if len(c.ses.criadas) != 1 {
		t.Fatalf("sessões criadas = %d, quer 1", len(c.ses.criadas))
	}
	req := c.ses.criadas[0]
	if !req.Lean || !req.NoWorktree || !req.SemHerdarConectores || req.Model != "sonnet" || req.Effort != "low" || req.Account != "conta1" || req.Folder != c.f.Pasta || req.Mode != api.ModeChat {
		t.Errorf("pedido de sessão fora do plano: %+v", req)
	}
	for _, quer := range []string{"Analista de vendas", "Seja objetivo.", "relatório do dia", c.exec.EntregaPath} {
		if !strings.Contains(req.Prompt, quer) {
			t.Errorf("prompt semente sem %q", quer)
		}
	}
	if len(c.ses.vinculoOK) != 1 || !c.ses.vinculoOK[0] {
		t.Errorf("o vínculo não estava gravado quando a sessão foi criada (launcher a lançaria sem o perfil somente leitura): %v", c.ses.vinculoOK)
	}
	if !c.a.s.EhConversa(id1) || c.a.s.EhConversa("outra") {
		t.Error("EhConversa errou")
	}
	if got, _, _ := c.a.s.Execucao(context.Background(), c.exec.ID); got.SessaoConversaID != id1 {
		t.Errorf("sessao_conversa_id = %q, quer %q", got.SessaoConversaID, id1)
	}
}

func TestAbrirConversaDepoisDeEncerradaAbreOutra(t *testing.T) {
	c := novoCenarioConversa(t, "")
	id1 := c.abrir(t)
	c.ses.vivas[id1] = false
	if id2 := c.abrir(t); id2 == id1 || len(c.ses.criadas) != 2 {
		t.Errorf("conversa encerrada deveria abrir sessão nova (id2=%q, criadas=%d)", id2, len(c.ses.criadas))
	}
}

func TestAbrirConversaFalhaNaoDeixaVinculo(t *testing.T) {
	c := novoCenarioConversa(t, "")
	c.a.s.o.Sessoes = &erroAoCriar{}
	if _, err := c.a.s.AbrirConversa(context.Background(), c.f.ID, c.exec.ID); err == nil {
		t.Fatal("esperava erro")
	}
	if got, _, _ := c.a.s.Execucao(context.Background(), c.exec.ID); got.SessaoConversaID != "" {
		t.Errorf("vínculo ficou gravado após a falha: %q", got.SessaoConversaID)
	}
}

type erroAoCriar struct{ sessoesFalsas }

func (*erroAoCriar) Criar(context.Context, api.CreateSessionRequest) (string, error) {
	return "", errors.New("sem vaga")
}

func (c *cenarioConversa) tickApos(t *testing.T, d time.Duration) {
	t.Helper()
	c.a.rel.ir(c.a.s.agora().Add(d).Format(time.RFC3339))
	if err := c.a.s.FecharConversasOciosas(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (c *cenarioConversa) conversaDoDono(id string) {
	c.ses.hist[id] = []api.ChatEvent{
		msg("2026-12-07T10:00:01Z", "user", "SEMENTE"),
		msg("2026-12-07T10:00:05Z", "assistant", "pronto"),
		msg("2026-12-07T10:05:00Z", "user", "por que as vendas caíram?"),
		msg("2026-12-07T10:05:30Z", "assistant", "caiu a região sul"),
	}
}

func TestConversaOciosaComMensagemViraResumoNoCaderno(t *testing.T) {
	bin, args, entrada := claudeFalso(t, "O dono perguntou da queda no sul.", false)
	c := novoCenarioConversa(t, bin)
	id := c.abrir(t)
	c.conversaDoDono(id)
	c.a.rel.ir("2026-12-07T10:06:00Z")
	c.tickApos(t, time.Hour) // menos que 3 h: segue aberta
	if len(c.ses.encerradas) != 0 {
		t.Fatal("encerrou antes do limite de inatividade")
	}
	c.tickApos(t, 3*time.Hour)
	if len(c.ses.encerradas) != 1 || c.ses.encerradas[0] != id {
		t.Fatalf("encerradas = %v, quer [%s]", c.ses.encerradas, id)
	}
	cad, _ := c.a.s.Caderno(context.Background(), c.f.ID)
	if len(cad) != 1 || cad[0].Origem != "conversa" || cad[0].ExecucaoID != c.exec.ID || !strings.Contains(cad[0].Texto, "queda no sul") {
		t.Fatalf("caderno = %+v", cad)
	}
	a, _ := os.ReadFile(args)
	for _, quer := range []string{"-p", "--model haiku", "--max-budget-usd 0.05"} {
		if !strings.Contains(string(a), quer) {
			t.Errorf("argumentos do resumo %q sem %q", a, quer)
		}
	}
	in, _ := os.ReadFile(entrada)
	if !strings.Contains(string(in), "Dono: por que as vendas caíram?") || strings.Contains(string(in), "SEMENTE") {
		t.Errorf("texto enviado ao resumo errado (a semente não pode entrar): %q", in)
	}
	c.tickApos(t, time.Hour) // já fechada: nada de novo
	if len(c.ses.encerradas) != 1 {
		t.Error("encerrou duas vezes")
	}
}

func TestConversaOciosaSemMensagemDoDonoFechaSemResumo(t *testing.T) {
	bin, args, _ := claudeFalso(t, "NÃO DEVIA CHAMAR", false)
	c := novoCenarioConversa(t, bin)
	id := c.abrir(t)
	c.ses.hist[id] = []api.ChatEvent{msg("2026-12-07T10:00:01Z", "user", "SEMENTE"), msg("2026-12-07T10:00:05Z", "assistant", "pronto")}
	c.tickApos(t, 4*time.Hour)
	if len(c.ses.encerradas) != 1 {
		t.Fatal("deveria fechar")
	}
	if cad, _ := c.a.s.Caderno(context.Background(), c.f.ID); len(cad) != 0 {
		t.Errorf("caderno ganhou entrada sem o dono ter escrito: %+v", cad)
	}
	if _, err := os.Stat(args); err == nil {
		t.Error("o claude foi chamado sem mensagem do dono")
	}
}

func TestResumoFalhandoTresVezesFechaComMotivo(t *testing.T) {
	bin, _, _ := claudeFalso(t, "", true)
	c := novoCenarioConversa(t, bin)
	id := c.abrir(t)
	c.conversaDoDono(id)
	c.tickApos(t, 4*time.Hour)
	c.tickApos(t, time.Minute)
	if len(c.ses.encerradas) != 0 {
		t.Fatal("fechou antes da 3ª tentativa")
	}
	c.tickApos(t, time.Minute)
	if len(c.ses.encerradas) != 1 {
		t.Fatal("não fechou após 3 falhas")
	}
	got, _, _ := c.a.s.Execucao(context.Background(), c.exec.ID)
	if !strings.Contains(got.Motivo, "3 tentativas") || !strings.Contains(got.Motivo, "falhou") {
		t.Errorf("motivo da execução = %q", got.Motivo)
	}
	if cad, _ := c.a.s.Caderno(context.Background(), c.f.ID); len(cad) != 0 {
		t.Errorf("caderno com resumo inventado: %+v", cad)
	}
}

func TestEncerrarFalhandoMantemAConversaParaOProximoTick(t *testing.T) {
	bin, _, _ := claudeFalso(t, "resumo", false)
	c := novoCenarioConversa(t, bin)
	id := c.abrir(t)
	c.conversaDoDono(id)
	c.ses.encerrar = errors.New("em turno")
	c.tickApos(t, 4*time.Hour)
	c.ses.encerrar = nil
	c.tickApos(t, time.Minute)
	if len(c.ses.encerradas) != 1 {
		t.Fatal("deveria ter encerrado no tick seguinte")
	}
}

func TestResumoDaConversaCadernoRespeitaLimite(t *testing.T) {
	bin, _, _ := claudeFalso(t, "resumo novo", false)
	c := novoCenarioConversa(t, bin)
	ctx := context.Background()
	for i := 0; i < CadernoMaxEntradas; i++ {
		if err := c.a.s.AnotarCaderno(ctx, c.f.ID, "dono", "", "nota "+strings.Repeat("x", i%7+1)); err != nil {
			t.Fatal(err)
		}
	}
	id := c.abrir(t)
	c.conversaDoDono(id)
	c.tickApos(t, 4*time.Hour)
	cad, _ := c.a.s.Caderno(ctx, c.f.ID)
	if len(cad) != CadernoMaxEntradas || cad[0].Origem != "conversa" {
		t.Fatalf("caderno com %d entradas, primeira origem %q: quer %d com o resumo no topo", len(cad), cad[0].Origem, CadernoMaxEntradas)
	}
}

func TestAnalisarConversaCortaDoComecoSemPartirCaractere(t *testing.T) {
	var h []api.ChatEvent
	h = append(h, msg("2026-12-07T10:00:00Z", "user", "SEMENTE"))
	h = append(h, msg("2026-12-07T10:01:00Z", "user", "COMECO"+strings.Repeat("é", MaxConversaResumo)))
	h = append(h, msg("2026-12-07T10:02:00Z", "assistant", "FIM"))
	_, texto, dono := analisarConversa(h)
	if !dono || len(texto) > MaxConversaResumo || !strings.HasSuffix(strings.TrimSpace(texto), "FIM") || strings.Contains(texto, "COMECO") {
		t.Errorf("corte errado: dono=%v len=%d", dono, len(texto))
	}
	if !strings.HasPrefix(texto, "é") {
		t.Errorf("o corte partiu um caractere: %q", texto[:4])
	}
}

func (f *sessoesFalsas) HistoricoEncerrado(_ context.Context, id string) ([]api.ChatEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hist[id], nil
}

// Plano 69b: conversa encerrada pelo dono (fora do ciclo) vira resumo no caderno; o fechamento usa o estado do banco, não a memória.
func TestConversaEncerradaPeloDonoViraResumo(t *testing.T) {
	bin, _, _ := claudeFalso(t, "O dono perguntou da queda no sul.", false)
	c := novoCenarioConversa(t, bin)
	id := c.abrir(t)
	c.conversaDoDono(id)
	c.ses.vivas[id] = false // o dono encerrou pela tela
	c.tickApos(t, time.Minute)
	cad, _ := c.a.s.Caderno(context.Background(), c.f.ID)
	if len(cad) != 1 || cad[0].Origem != "conversa" || !strings.Contains(cad[0].Texto, "queda no sul") {
		t.Fatalf("caderno = %+v, quer 1 resumo da conversa", cad)
	}
	c.tickApos(t, time.Hour) // idempotente
	if cad, _ := c.a.s.Caderno(context.Background(), c.f.ID); len(cad) != 1 {
		t.Fatalf("resumo duplicado: %d entradas", len(cad))
	}
}

// Reinício do daemon simulado: a memória zera (visto/tentativas/fechadas) e a conversa já encerrada ainda é resumida, uma vez só.
func TestConversaEncerradaAntesDoReinicioEhResumidaUmaVez(t *testing.T) {
	bin, _, _ := claudeFalso(t, "Resumo da conversa.", false)
	c := novoCenarioConversa(t, bin)
	id := c.abrir(t)
	c.conversaDoDono(id)
	c.ses.vivas[id] = false
	c.a.s.conversas = conversasEstado{} // processo novo
	c.tickApos(t, time.Minute)
	c.a.s.conversas = conversasEstado{} // e outro reinício depois
	c.tickApos(t, time.Minute)
	if cad, _ := c.a.s.Caderno(context.Background(), c.f.ID); len(cad) != 1 {
		t.Fatalf("caderno com %d entradas, quer 1", len(cad))
	}
}

// Conversa fechada pelo ciclo normal também fica marcada no banco: reinício depois não resume de novo.
func TestConversaFechadaPeloCicloNaoRepeteAposReinicio(t *testing.T) {
	bin, _, _ := claudeFalso(t, "Resumo.", false)
	c := novoCenarioConversa(t, bin)
	id := c.abrir(t)
	c.conversaDoDono(id)
	c.a.rel.ir("2026-12-07T10:06:00Z")
	c.tickApos(t, 4*time.Hour)
	c.a.s.conversas = conversasEstado{}
	c.tickApos(t, time.Hour)
	if cad, _ := c.a.s.Caderno(context.Background(), c.f.ID); len(cad) != 1 {
		t.Fatalf("caderno com %d entradas, quer 1", len(cad))
	}
}

// Plano 69c (média 1): o perfil somente leitura não pode depender de sessao_conversa_id (muda ao reabrir e não passa para o fork).
func TestConversaReabertaMantemPerfilSomenteLeituraDaAntiga(t *testing.T) {
	c := novoCenarioConversa(t, "")
	id1 := c.abrir(t)
	c.ses.vivas[id1] = false
	id2 := c.abrir(t)
	if id2 == id1 {
		t.Fatal("deveria abrir sessão nova")
	}
	if !c.a.s.EhConversa(id1) {
		t.Error("a conversa antiga perdeu o perfil somente leitura depois de reabrir (resume dela subiria com Bash/Write/Edit)")
	}
	if !c.a.s.EhConversa(id2) {
		t.Error("a conversa nova não está marcada")
	}
}

func TestForkDaConversaHerdaPerfilSomenteLeitura(t *testing.T) {
	c := novoCenarioConversa(t, "")
	id1 := c.abrir(t)
	origem := id1
	for _, id := range []string{"fork-1", "fork-2"} { // fork de fork também
		orig := origem
		if _, _, err := c.a.st.InsertSession(context.Background(), store.Session{ID: id, Title: "fork", Area: "trabalho", Effort: "low", Model: "sonnet", Account: "conta1", Folder: "/tmp", Agent: "claude", Status: "ativa", ForkedFrom: &orig}, "", ""); err != nil {
			t.Fatal(err)
		}
		origem = id
		if !c.a.s.EhConversa(id) {
			t.Errorf("fork %s da conversa subiria sem o perfil somente leitura (Bash/Write/Edit com a entrega no histórico)", id)
		}
	}
	if c.a.s.EhConversa("sessao-comum") {
		t.Error("sessão comum não é conversa")
	}
}

// Plano 69c (média 1): reabrir "Conversar" troca o vínculo; a conversa antiga encerrada e ainda não resumida não pode perder o resumo.
func TestReabrirConversaResumeAAntigaNaoResumida(t *testing.T) {
	bin, _, _ := claudeFalso(t, "O dono perguntou da queda no sul.", false)
	c := novoCenarioConversa(t, bin)
	id1 := c.abrir(t)
	c.conversaDoDono(id1)
	c.ses.vivas[id1] = false // o dono encerrou pela tela, sem passar pelo fechamento
	id2 := c.abrir(t)
	if id2 == id1 {
		t.Fatal("deveria abrir sessão nova")
	}
	var cad []Entrada
	for i := 0; i < 100 && len(cad) == 0; i++ { // plano 69d: o resumo da antiga roda fora do lock
		cad, _ = c.a.s.Caderno(context.Background(), c.f.ID)
		time.Sleep(50 * time.Millisecond)
	}
	if len(cad) != 1 || cad[0].Origem != "conversa" || !strings.Contains(cad[0].Texto, "queda no sul") {
		t.Fatalf("caderno = %+v, quer o resumo da conversa antiga (o vínculo trocou e ela nunca mais seria vista)", cad)
	}
	var quando *string
	if err := c.a.s.o.DB.QueryRow(`SELECT conversa_resumida_em FROM funcionario_execucao WHERE id = ?`, c.exec.ID).Scan(&quando); err != nil || quando != nil {
		t.Errorf("a conversa nova precisa começar sem a marca de resumida (%v, %v)", quando, err)
	}
}

// Plano 69c (média 3): o resumo roda com o isolamento do analista, na conta da conversa, e o que parece credencial não entra no caderno.
func TestResumoRodaIsoladoNaContaDaConversa(t *testing.T) {
	bin, args, _ := claudeFalso(t, "O dono perguntou da queda no sul.", false)
	c := novoCenarioConversa(t, bin)
	var contas []string
	c.a.s.o.EnvConta = func(conta string) []string { contas = append(contas, conta); return nil }
	id := c.abrir(t)
	if _, err := c.a.s.o.DB.Exec(`UPDATE funcionario_execucao SET conta = 'conta-da-execucao' WHERE id = ?`, c.exec.ID); err != nil {
		t.Fatal(err)
	}
	c.conversaDoDono(id)
	c.tickApos(t, 4*time.Hour)
	a, _ := os.ReadFile(args)
	for _, quer := range []string{"--setting-sources local", "--strict-mcp-config", "--disable-slash-commands"} {
		if !strings.Contains(string(a), quer) {
			t.Errorf("resumo sem o isolamento do analista: %q sem %q", a, quer)
		}
	}
	if len(contas) != 1 || contas[0] != "conta-da-execucao" {
		t.Errorf("o resumo rodou na conta %v, quer a da conversa (conta-da-execucao)", contas)
	}
}

func TestResumoComSegredoNaoVaiParaOCaderno(t *testing.T) {
	bin, _, _ := claudeFalso(t, "O dono passou a chave sk-abcdefghijklmnop1234 para guardar.", false)
	c := novoCenarioConversa(t, bin)
	id := c.abrir(t)
	c.conversaDoDono(id)
	c.tickApos(t, 4*time.Hour)
	cad, _ := c.a.s.Caderno(context.Background(), c.f.ID)
	if len(cad) != 0 {
		t.Fatalf("resumo com cara de credencial foi para o caderno: %+v", cad)
	}
	e, _, _ := c.a.s.Execucao(context.Background(), c.exec.ID)
	if !strings.Contains(e.Motivo, "segredo") || strings.Contains(e.Motivo, "sk-abcdef") {
		t.Errorf("motivo = %q, quer citar o tipo do segredo sem o valor", e.Motivo)
	}
}

// Achado da revisão do PR #192: erro transitório ao consultar a sessão virava "encerrada" e disparava o resumo de uma conversa viva.
func TestErroTransitorioAoConsultarSessaoNaoResume(t *testing.T) {
	bin, _, _ := claudeFalso(t, "Resumo.", false)
	c := novoCenarioConversa(t, bin)
	id := c.abrir(t)
	c.conversaDoDono(id)
	c.ses.vivaErro = errors.New("banco ocupado")
	c.tickApos(t, time.Minute)
	if cad, _ := c.a.s.Caderno(context.Background(), c.f.ID); len(cad) != 0 {
		t.Fatalf("resumiu com erro transitório: %+v", cad)
	}
	c.ses.vivaErro = nil
	c.ses.vivas[id] = false
	c.tickApos(t, time.Minute)
	if cad, _ := c.a.s.Caderno(context.Background(), c.f.ID); len(cad) != 1 {
		t.Fatalf("passado o erro, devia resumir: %+v", cad)
	}
}

// Achado da revisão do PR #192: conversa viva de execução com mais de 30 dias nunca era fechada.
func TestConversaVivaDeExecucaoAntigaEhFechada(t *testing.T) {
	bin, _, _ := claudeFalso(t, "Resumo.", false)
	c := novoCenarioConversa(t, bin)
	id := c.abrir(t)
	c.conversaDoDono(id)
	if _, err := c.a.s.o.DB.Exec(`UPDATE funcionario_execucao SET terminou_em = ? WHERE id = ?`, fmtT(c.a.s.agora().Add(-40*24*time.Hour)), c.exec.ID); err != nil {
		t.Fatal(err)
	}
	c.tickApos(t, 4*time.Hour)
	if len(c.ses.encerradas) != 1 || c.ses.encerradas[0] != id {
		t.Fatalf("encerradas = %v, quer [%s]", c.ses.encerradas, id)
	}
}

// claudeLento só responde depois que o arquivo "liberar" existir (simula o resumo de até 2 min).
func claudeLento(t *testing.T, resposta string) (bin, args, liberar string) {
	t.Helper()
	d := t.TempDir()
	bin, args, liberar = filepath.Join(d, "claude"), filepath.Join(d, "args"), filepath.Join(d, "liberar")
	corpo := "#!/bin/sh\necho \"$@\" >> '" + args + "'\ncat > /dev/null\nwhile [ ! -f '" + liberar + "' ]; do sleep 0.05; done\necho '" + resposta + "'\n"
	if err := os.WriteFile(bin, []byte(corpo), 0o755); err != nil {
		t.Fatal(err)
	}
	return
}

// Plano 69d: o resumo da conversa antiga roda fora do lock; reabrir não espera o claude e dois cliques geram um resumo só.
func TestReabrirNaoEsperaOResumoDaAntigaEResumeUmaVez(t *testing.T) {
	bin, args, liberar := claudeLento(t, "O dono perguntou da queda no sul.")
	c := novoCenarioConversa(t, bin)
	id1 := c.abrir(t)
	c.conversaDoDono(id1)
	c.ses.mu.Lock()
	c.ses.vivas[id1] = false
	c.ses.mu.Unlock()

	feito := make(chan string, 2)
	go func() { feito <- c.abrir(t) }()
	var id2 string
	select {
	case id2 = <-feito:
	case <-time.After(3 * time.Second):
		t.Fatal("AbrirConversa ficou esperando o resumo da conversa antiga")
	}
	// segundo clique (a nova segue viva): devolve a mesma, sem outro resumo
	if outra := c.abrir(t); outra != id2 {
		t.Errorf("segundo clique abriu %s, quer %s", outra, id2)
	}
	// outro funcionário não fica preso atrás do lock enquanto o resumo roda
	c.a.s.mConversa.Lock()
	c.a.s.mConversa.Unlock()

	if err := os.WriteFile(liberar, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var cad []Entrada
	for i := 0; i < 100; i++ {
		cad, _ = c.a.s.Caderno(context.Background(), c.f.ID)
		if len(cad) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(cad) != 1 || !strings.Contains(cad[0].Texto, "queda no sul") {
		t.Fatalf("caderno = %+v, quer o resumo da antiga", cad)
	}
	a, _ := os.ReadFile(args)
	if n := strings.Count(string(a), "\n"); n != 1 {
		t.Errorf("claude rodou %d vezes, quer 1", n)
	}
	// o resumo da antiga não pode marcar a conversa nova como resumida
	var quando *string
	if err := c.a.s.o.DB.QueryRow(`SELECT conversa_resumida_em FROM funcionario_execucao WHERE id = ?`, c.exec.ID).Scan(&quando); err != nil || quando != nil {
		t.Errorf("a conversa nova perdeu o resumo futuro: marca=%v err=%v", quando, err)
	}
}

// Plano 69e: o tick resume a antiga (lento) e, no meio, o dono reabre a conversa. A nova NÃO pode sair marcada como resumida e a antiga
// é resumida uma vez só (o tick e o resumirAntigaAsync não escrevem os dois).
func TestTickResumindoAAntigaEReaberturaNoMeioNaoMarcaANova(t *testing.T) {
	bin, args, liberar := claudeLento(t, "O dono perguntou da queda no sul.")
	c := novoCenarioConversa(t, bin)
	id1 := c.abrir(t)
	c.conversaDoDono(id1)
	c.a.rel.ir("2026-12-07T10:06:00Z")
	c.tickApos(t, 0) // registra a base de inatividade
	c.a.rel.ir(c.a.s.agora().Add(4 * time.Hour).Format(time.RFC3339))

	tickFeito := make(chan error, 1)
	go func() { tickFeito <- c.a.s.FecharConversasOciosas(context.Background()) }()
	for i := 0; ; i++ { // espera o claude do tick começar
		if b, _ := os.ReadFile(args); strings.Count(string(b), "\n") >= 1 {
			break
		}
		if i > 200 {
			t.Fatal("o resumo do tick não começou")
		}
		time.Sleep(25 * time.Millisecond)
	}
	// a antiga morre e o dono reabre no meio do resumo do tick
	c.ses.mu.Lock()
	c.ses.vivas[id1] = false
	c.ses.mu.Unlock()
	id2 := c.abrir(t)
	if id2 == id1 {
		t.Fatal("não abriu conversa nova")
	}
	if err := os.WriteFile(liberar, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := <-tickFeito; err != nil {
		t.Fatal(err)
	}
	c.a.s.Aguardar()
	time.Sleep(300 * time.Millisecond) // o resumirAntigaAsync (se rodou) termina
	var quando *string
	if err := c.a.s.o.DB.QueryRow(`SELECT conversa_resumida_em FROM funcionario_execucao WHERE id = ?`, c.exec.ID).Scan(&quando); err != nil || quando != nil {
		t.Errorf("a conversa nova ficou marcada como resumida: marca=%v err=%v", quando, err)
	}
	cad, _ := c.a.s.Caderno(context.Background(), c.f.ID)
	if len(cad) != 1 {
		t.Errorf("caderno com %d entradas, quer 1 (resumo da antiga uma vez só): %+v", len(cad), cad)
	}
	if b, _ := os.ReadFile(args); strings.Count(string(b), "\n") != 1 {
		t.Errorf("claude rodou %d vezes, quer 1", strings.Count(string(b), "\n"))
	}
}

// Plano 69e: sem contexto base o resumo da antiga falha com motivo anotado, sem panic.
func TestResumirAntigaSemBaseAnotaMotivo(t *testing.T) {
	c := novoCenarioConversa(t, "/nao/existe")
	id1 := c.abrir(t)
	c.conversaDoDono(id1)
	c.ses.mu.Lock()
	c.ses.vivas[id1] = false
	c.ses.mu.Unlock()
	c.a.s.mu.Lock()
	c.a.s.base = nil
	c.a.s.mu.Unlock()
	c.abrir(t)
	c.a.s.Aguardar()
	time.Sleep(200 * time.Millisecond)
	var motivo string
	if err := c.a.s.o.DB.QueryRow(`SELECT motivo FROM funcionario_execucao WHERE id = ?`, c.exec.ID).Scan(&motivo); err != nil || !strings.Contains(motivo, "sem resumo") {
		t.Errorf("motivo = %q err=%v, quer o motivo da falha", motivo, err)
	}
}

// Plano 69f (médio 1): a mesma conversa nunca vira duas entradas no caderno (o tick marcou sem efeito porque o dono reabriu e a
// reabertura resumiu de novo a antiga).
func TestMesmaConversaResumidaDuasVezesGravaUmaEntrada(t *testing.T) {
	bin, _, _ := claudeFalso(t, "O dono perguntou da queda no sul.", false)
	c := novoCenarioConversa(t, bin)
	id1 := c.abrir(t)
	ctx := context.Background()
	for _, marca := range []bool{true, false} { // 1ª: o tick; 2ª: o resumo da antiga da reabertura
		if !c.a.s.tratarResumo(ctx, c.f, c.exec.ID, id1, "Dono: por que caiu?", true, marca) {
			t.Fatal("tratarResumo pediu nova tentativa")
		}
	}
	if cad, _ := c.a.s.Caderno(ctx, c.f.ID); len(cad) != 1 {
		t.Errorf("caderno com %d entradas, quer 1 (resumo duplicado): %+v", len(cad), cad)
	}
}

// Plano 69f (médio 2): se criar a sessão falha, desfazer devolve também a marca de resumida da conversa antiga.
func TestFalhaAoReabrirRestauraMarcaDeResumida(t *testing.T) {
	c := novoCenarioConversa(t, "")
	id1 := c.abrir(t)
	c.ses.vivas[id1] = false
	if _, err := c.a.s.o.DB.Exec(`UPDATE funcionario_execucao SET conversa_resumida_em = '2026-12-07T10:00:00Z' WHERE id = ?`, c.exec.ID); err != nil {
		t.Fatal(err)
	}
	c.a.s.o.Sessoes = &erroAoCriar{}
	if _, err := c.a.s.AbrirConversa(context.Background(), c.f.ID, c.exec.ID); err == nil {
		t.Fatal("esperava erro")
	}
	var quando *string
	var vinc string
	if err := c.a.s.o.DB.QueryRow(`SELECT conversa_resumida_em, sessao_conversa_id FROM funcionario_execucao WHERE id = ?`, c.exec.ID).Scan(&quando, &vinc); err != nil {
		t.Fatal(err)
	}
	if quando == nil || *quando != "2026-12-07T10:00:00Z" || vinc != id1 {
		t.Errorf("marca=%v vínculo=%q, quer a marca original e o vínculo %q (a antiga seria resumida de novo)", quando, vinc, id1)
	}
}

// Plano 69f (médio 3): erro de banco falha fechado, e a sessão renovada (renewed_from) de uma conversa continua somente leitura.
func TestEhConversaFalhaFechadaERenovadaHerda(t *testing.T) {
	c := novoCenarioConversa(t, "")
	id1 := c.abrir(t)
	origem := id1
	if _, _, err := c.a.st.InsertSession(context.Background(), store.Session{ID: "renovada-1", Title: "r", Area: "trabalho", Effort: "low", Model: "sonnet", Account: "conta1", Folder: "/tmp", Agent: "claude", Status: "ativa", RenewedFrom: &origem}, "", ""); err != nil {
		t.Fatal(err)
	}
	if !c.a.s.EhConversa("renovada-1") {
		t.Error("a sessão renovada da conversa subiria com Bash/Write/Edit")
	}
	if _, err := c.a.s.o.DB.Exec(`DROP TABLE funcionario_conversa_marca`); err != nil {
		t.Fatal(err)
	}
	if !c.a.s.EhConversa("qualquer") {
		t.Error("erro de banco liberou a sessão (deve falhar fechado: somente leitura)")
	}
}

// Plano 69f (médio 4): o resumo roda com ambiente mínimo; nenhuma credencial do daemon chega ao claude.
func TestResumoNaoHerdaCredenciaisDoDaemon(t *testing.T) {
	d := t.TempDir()
	envOut := filepath.Join(d, "env")
	bin := filepath.Join(d, "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nenv > '"+envOut+"'\ncat > /dev/null\necho 'resumo ok'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "segredo-anthropic")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "segredo-oauth")
	t.Setenv("PODIUM_TOKEN", "segredo-podium")
	t.Setenv("CLAUDE_CONFIG_DIR", "/conta/do/daemon")
	c := novoCenarioConversa(t, bin)
	c.a.s.o.EnvConta = func(string) []string { return []string{"CLAUDE_CONFIG_DIR=/conta/da-conversa"} }
	if _, err := c.a.s.resumir(context.Background(), c.f, "Dono: oi"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(envOut)
	for _, ruim := range []string{"segredo-anthropic", "segredo-oauth", "segredo-podium", "/conta/do/daemon"} {
		if strings.Contains(string(b), ruim) {
			t.Errorf("o ambiente do resumo vazou %q", ruim)
		}
	}
	if !strings.Contains(string(b), "CLAUDE_CONFIG_DIR=/conta/da-conversa") || !strings.Contains(string(b), "PATH=") {
		t.Errorf("faltou o ambiente da conta ou o PATH: %s", b)
	}
}

// Plano I5 (revisão do #192): o SQLite do daemon tem SetMaxOpenConns(1); anotarMotivo com a transação do caderno ainda aberta esperava
// uma segunda conexão que nunca vinha (deadlock do tick de resumo).
func TestFalhaNoCadernoNaoTravaAnotandoOMotivoComATransacaoAberta(t *testing.T) {
	bin, _, _ := claudeFalso(t, "O dono perguntou da queda no sul.", false)
	c := novoCenarioConversa(t, bin)
	id1 := c.abrir(t)
	if _, err := c.a.s.o.DB.Exec(`DROP TABLE funcionario_caderno`); err != nil {
		t.Fatal(err)
	}
	feito := make(chan bool, 1)
	go func() {
		feito <- c.a.s.tratarResumo(context.Background(), c.f, c.exec.ID, id1, "Dono: por que caiu?", true, true)
	}()
	select {
	case <-feito:
	case <-time.After(10 * time.Second):
		t.Fatal("tratarResumo travou: anotarMotivo esperando conexão com a transação do caderno aberta")
	}
	if e, _, err := c.a.s.Execucao(context.Background(), c.exec.ID); err != nil || !strings.Contains(e.Motivo, "sem resumo") {
		t.Errorf("motivo = %q err=%v, quer o motivo da falha do caderno", e.Motivo, err)
	}
}
