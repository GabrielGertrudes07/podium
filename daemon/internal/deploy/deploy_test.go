package deploy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Nenhum teste roda deploy real: os comandos são scripts de teste que gravam arquivo, dormem ou saem com erro.

type ev struct{ Sessao, Tipo, Dados string }

type fake struct {
	mu      sync.Mutex
	vivas   map[string]bool
	cfg     Config
	dir     string
	semCfg  bool
	merge   bool   // PR mergeado
	checks  string // ok (padrão) | nenhum | falhando | pendente
	pr      int
	mcommit string // commit de merge do PR (o que o GitHub devolveu)
	commit  string // commit que a verificação do checkout devolve (o que vai ao ar)
	verErr  error  // recusa da verificação do checkout
	verArgs []string
	evs     []ev
}

func (f *fake) Viva(_ context.Context, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.vivas[id], nil
}
func (f *fake) Registrar(_ context.Context, id, tipo, dados string) {
	f.mu.Lock()
	f.evs = append(f.evs, ev{id, tipo, dados})
	f.mu.Unlock()
}
func (f *fake) Alvo(context.Context, string) (string, Config, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.semCfg {
		return "", Config{}, ErrSemDeploy
	}
	return f.dir, f.cfg, nil
}
func (f *fake) PR(context.Context, string) (EstadoPR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.checks
	if c == "" {
		c = ChecksOK
	}
	return EstadoPR{Numero: f.pr, Mergeado: f.merge, Checks: c, Commit: f.mcommit}, nil
}
func (f *fake) Verificar(_ context.Context, _ string, merge string) (string, Config, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.verArgs = append(f.verArgs, merge)
	if f.verErr != nil {
		return "", Config{}, "", f.verErr
	}
	return f.dir, f.cfg, f.commit, nil
}
func (f *fake) morre(id string) { f.mu.Lock(); f.vivas[id] = false; f.mu.Unlock() }
func (f *fake) tipos(sessao string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var o []string
	for _, e := range f.evs {
		if e.Sessao == sessao {
			o = append(o, e.Tipo)
		}
	}
	return o
}
func (f *fake) tem(tipo string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.evs {
		if e.Tipo == tipo {
			return true
		}
	}
	return false
}

type amb struct {
	t    *testing.T
	s    *Service
	f    *fake
	dir  string // "repositório" do teste (cwd do comando)
	marc string // arquivo onde o comando falso anota cada execução
}

func novo(t *testing.T, comando string, mod func(*Config)) *amb {
	t.Helper()
	repo := t.TempDir()
	f := &fake{vivas: map[string]bool{"s1": true, "s2": true}, dir: repo, merge: true, pr: 7, mcommit: "merge777", commit: "abc123",
		cfg: Config{Comando: comando, Alvo: "vps", Timeout: 5 * time.Second}}
	if mod != nil {
		mod(&f.cfg)
	}
	s, err := New(Options{Dir: filepath.Join(t.TempDir(), "deploy"), Sessoes: f, Graca: 200 * time.Millisecond,
		SaudeTentativas: 2, SaudeIntervalo: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	// o TempDir só esvazia depois que nenhum comando (inclusive os disparados pelo automático) ainda roda
	t.Cleanup(func() {
		for i := 0; i < 600; i++ {
			s.mu.Lock()
			n := len(s.rodando)
			s.mu.Unlock()
			if n == 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
	return &amb{t: t, s: s, f: f, dir: repo, marc: filepath.Join(repo, "marca")}
}

func (a *amb) execucoes() int {
	b, _ := os.ReadFile(a.marc)
	return strings.Count(string(b), "\n")
}

func (a *amb) rodar(sessao string) Execucao {
	a.t.Helper()
	ex, err := a.s.Executar(context.Background(), sessao)
	if err != nil {
		a.t.Fatalf("Executar: %v", err)
	}
	fim, err := a.s.Aguardar(context.Background(), ex)
	if err != nil {
		a.t.Fatal(err)
	}
	return fim
}

func esperar(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("não aconteceu: %s", msg)
}

// ---- leitor de [deploy] ----

func TestFromKVTabela(t *testing.T) {
	ok := map[string]string{"comando": "scripts/deploy.sh", "alvo": "vps-1"}
	casos := []struct {
		nome string
		kv   map[string]string
		erro string // trecho esperado; "" = válido
		quer Config
	}{
		{"mínimo", ok, "", Config{Comando: "scripts/deploy.sh", Alvo: "vps-1", Timeout: TimeoutPadrao}},
		{"completo", map[string]string{"comando": "./d", "alvo": "a", "saude": "https://x.test/h", "trava": "srv", "timeout": "2m"}, "",
			Config{Comando: "./d", Alvo: "a", Saude: "https://x.test/h", Trava: "srv", Timeout: 2 * time.Minute}},
		{"sem comando", map[string]string{"alvo": "a"}, "falta o comando", Config{}},
		{"sem alvo", map[string]string{"comando": "x"}, "falta o alvo", Config{}},
		{"chave desconhecida", map[string]string{"comando": "x", "alvo": "a", "senha": "1"}, "desconhecida", Config{}},
		{"alvo com barra", map[string]string{"comando": "x", "alvo": "../a"}, "alvo", Config{}},
		{"trava inválida", map[string]string{"comando": "x", "alvo": "a", "trava": "a b"}, "trava", Config{}},
		{"timeout ruim", map[string]string{"comando": "x", "alvo": "a", "timeout": "dez"}, "timeout", Config{}},
		{"timeout acima do máximo", map[string]string{"comando": "x", "alvo": "a", "timeout": "3h"}, "máximo", Config{}},
		{"segredo: token literal", map[string]string{"comando": "curl -H 'X' && TOKEN=abc123def deploy", "alvo": "a"}, "segredo", Config{}},
		{"segredo: url com senha", map[string]string{"comando": "x", "alvo": "a", "saude": "https://admin:hunter2@x.test/h"}, "segredo", Config{}},
		{"segredo: bearer", map[string]string{"comando": "curl -H 'Authorization: Bearer abcdefgh12345678' x", "alvo": "a"}, "segredo", Config{}},
		{"variável não é segredo", map[string]string{"comando": `. ~/.config/credenciais/vps.env && deploy --token "$TOKEN"`, "alvo": "a"}, "", Config{Comando: `. ~/.config/credenciais/vps.env && deploy --token "$TOKEN"`, Alvo: "a", Timeout: TimeoutPadrao}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got, err := FromKV(c.kv)
			if c.erro != "" {
				if err == nil || !strings.Contains(err.Error(), c.erro) {
					t.Fatalf("erro = %v, quer conter %q", err, c.erro)
				}
				return
			}
			if err != nil || got != c.quer {
				t.Fatalf("got %+v, %v; quer %+v", got, err, c.quer)
			}
		})
	}
}

func TestChaveDaTravaPadraoEhOAlvo(t *testing.T) {
	if (Config{Alvo: "a"}).Chave() != "a" || (Config{Alvo: "a", Trava: "t"}).Chave() != "t" {
		t.Fatal("chave da trava errada")
	}
}

func TestRedigirTiraSegredoDaSaida(t *testing.T) {
	in := "ok\nTOKEN=abc123xyz\nGET https://u:pw@h.test/x\nAuthorization: Bearer abcdefgh12345678\nchave sk-abcdefghijklmnopqrstu\nsenha: hunter2\nfim"
	out := Redigir(in)
	for _, x := range []string{"abc123xyz", "pw@", "abcdefgh12345678", "sk-abcdefghijklmnopqrstu", "hunter2"} {
		if strings.Contains(out, x) {
			t.Errorf("a saída ainda tem %q:\n%s", x, out)
		}
	}
	if !strings.Contains(out, "ok") || !strings.Contains(out, "fim") || !strings.Contains(out, "h.test") {
		t.Errorf("redigiu demais:\n%s", out)
	}
}

// ---- execução ----

func TestDeployOKGravaNoArComCommit(t *testing.T) {
	a := novo(t, `echo rodou >> marca; echo "subiu"`, nil)
	ex := a.rodar("s1")
	if ex.Estado != EstOK || ex.Codigo == nil || *ex.Codigo != 0 || a.execucoes() != 1 {
		t.Fatalf("ex = %+v, execuções = %d", ex, a.execucoes())
	}
	if ex.Saude != SaudeNaoConfigura || !strings.Contains(ex.Saida, "subiu") || ex.Commit != "abc123" || ex.Origem != OrigemBotao {
		t.Errorf("ex = %+v", ex)
	}
	v := a.s.Visao(context.Background(), "s1")
	if !v.Configurado || v.NoAr == nil || v.NoAr.Commit != "abc123" || v.Trava != nil {
		t.Errorf("visão = %+v", v)
	}
	if got := a.f.tipos("s1"); len(got) != 2 || got[0] != "deploy_iniciado" || got[1] != "deploy_concluido" {
		t.Errorf("linha do tempo = %v", got)
	}
	// a trava foi solta: outro deploy é possível
	if ex2 := a.rodar("s2"); ex2.Estado != EstOK || a.execucoes() != 2 {
		t.Errorf("segundo deploy depois do fim: %+v", ex2)
	}
}

func TestDeploySimultaneoSoUmExecuta(t *testing.T) {
	a := novo(t, `echo rodou >> marca; sleep 0.4`, nil)
	var ok, ocupado, outro int32
	var wg sync.WaitGroup
	var execs sync.Map
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sess := []string{"s1", "s2"}[i%2]
			ex, err := a.s.Executar(context.Background(), sess)
			var oc *OcupadoError
			switch {
			case err == nil:
				atomic.AddInt32(&ok, 1)
				execs.Store(ex.ID, ex)
			case errors.As(err, &oc):
				atomic.AddInt32(&ocupado, 1)
			default:
				atomic.AddInt32(&outro, 1)
				t.Errorf("erro inesperado: %v", err)
			}
		}(i)
	}
	wg.Wait()
	execs.Range(func(_, v any) bool { _, _ = a.s.Aguardar(context.Background(), v.(Execucao)); return true })
	if ok != 1 || ocupado != 7 || outro != 0 || a.execucoes() != 1 {
		t.Fatalf("ok=%d ocupado=%d outro=%d execuções=%d: quer exatamente 1 deploy", ok, ocupado, outro, a.execucoes())
	}
	if !a.f.tem("deploy_recusado") {
		t.Error("a recusa não foi para a linha do tempo")
	}
}

func TestCliqueRepetidoNaMesmaSessaoEhRecusadoEnquantoRoda(t *testing.T) {
	a := novo(t, `echo rodou >> marca; sleep 0.3`, nil)
	ex, err := a.s.Executar(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	var oc *OcupadoError
	if _, err := a.s.Executar(context.Background(), "s1"); !errors.As(err, &oc) || oc.Sessao != "s1" {
		t.Fatalf("2º clique = %v, quer OcupadoError da própria sessão", err)
	}
	if v := a.s.Visao(context.Background(), "s1"); v.Trava == nil || !v.Trava.Propria || v.Ultima.Estado != EstRodando {
		t.Errorf("visão durante o deploy = %+v", v)
	}
	_, _ = a.s.Aguardar(context.Background(), ex)
	if a.execucoes() != 1 {
		t.Fatalf("execuções = %d", a.execucoes())
	}
}

func TestFalhaNoMeioNaoMudaNoArNemTentaDeNovo(t *testing.T) {
	a := novo(t, `echo rodou >> marca; echo "passo 1 ok"; echo "boom" >&2; exit 3`, nil)
	a.f.mu.Lock()
	a.f.cfg.Saude = "true" // não deve nem rodar a saúde de um deploy que falhou
	a.f.mu.Unlock()
	ex := a.rodar("s1")
	if ex.Estado != EstFalhou || ex.Codigo == nil || *ex.Codigo != 3 || ex.Saude != "" {
		t.Fatalf("ex = %+v", ex)
	}
	if !strings.Contains(ex.Saida, "passo 1 ok") || !strings.Contains(ex.Saida, "boom") {
		t.Errorf("saída = %q", ex.Saida)
	}
	time.Sleep(100 * time.Millisecond)
	if a.execucoes() != 1 {
		t.Fatalf("o comando rodou %d vezes: nunca pode repetir sozinho", a.execucoes())
	}
	if v := a.s.Visao(context.Background(), "s1"); v.NoAr != nil || v.Trava != nil {
		t.Errorf("falha não pode virar No ar nem segurar a trava: %+v", v)
	}
}

func TestFalhaPreservaNoArAnterior(t *testing.T) {
	a := novo(t, `[ -f falha ] && exit 1; echo ok`, nil)
	if ex := a.rodar("s1"); ex.Estado != EstOK {
		t.Fatalf("1º = %+v", ex)
	}
	if err := os.WriteFile(filepath.Join(a.dir, "falha"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if ex := a.rodar("s1"); ex.Estado != EstFalhou {
		t.Fatalf("2º = %+v", ex)
	}
	v := a.s.Visao(context.Background(), "s1")
	if v.NoAr == nil || v.NoAr.Commit != "abc123" || v.Ultima.Estado != EstFalhou {
		t.Errorf("visão = %+v: No ar deve seguir o último que deu certo", v)
	}
}

func TestTimeoutMataOGrupoNaoTentaDeNovoEDizQueNaoSabe(t *testing.T) {
	a := novo(t, `echo rodou >> marca; sleep 30 & sleep 30; echo nunca`, func(c *Config) { c.Timeout = 300 * time.Millisecond })
	t0 := time.Now()
	ex := a.rodar("s1")
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("demorou %s: o timeout não matou o grupo", d)
	}
	if ex.Estado != EstTimeout || !strings.Contains(ex.Mensagem, "NÃO sei") {
		t.Fatalf("ex = %+v", ex)
	}
	if ex.Estado == EstFalhou {
		t.Fatal("timeout não é falha: a resposta não chegou")
	}
	time.Sleep(150 * time.Millisecond)
	if a.execucoes() != 1 {
		t.Fatalf("o comando rodou %d vezes: timeout nunca re-tenta", a.execucoes())
	}
	if v := a.s.Visao(context.Background(), "s1"); v.NoAr != nil || v.Trava != nil {
		t.Errorf("timeout não confirma No ar e solta a trava: %+v", v)
	}
}

func TestComandoMudoSemSaidaEhTimeoutEComandoQuietoEhSucesso(t *testing.T) {
	a := novo(t, `sleep 30`, func(c *Config) { c.Timeout = 200 * time.Millisecond })
	if ex := a.rodar("s1"); ex.Estado != EstTimeout || ex.Saida != "" {
		t.Errorf("mudo e pendurado: %+v", ex)
	}
	b := novo(t, `true`, nil)
	if ex := b.rodar("s1"); ex.Estado != EstOK || ex.Saida != "" {
		t.Errorf("exit 0 sem saída: %+v", ex)
	}
}

func TestSaidaGrandeEhCortadaESemSegredo(t *testing.T) {
	a := novo(t, `i=0; while [ $i -lt 3000 ]; do echo "linha $i enchendo"; i=$((i+1)); done; echo "TOKEN=supersegredo123"; echo "https://u:pw123@h.test/x"`, nil)
	ex := a.rodar("s1")
	if ex.Estado != EstOK || len(ex.Saida) > saidaMax+10 {
		t.Fatalf("estado %s, saída com %d bytes", ex.Estado, len(ex.Saida))
	}
	if strings.Contains(ex.Saida, "supersegredo123") || strings.Contains(ex.Saida, "pw123") {
		t.Errorf("segredo na saída: %q", ex.Saida[len(ex.Saida)-120:])
	}
	a.f.mu.Lock()
	defer a.f.mu.Unlock()
	for _, e := range a.f.evs {
		if strings.Contains(e.Dados, "supersegredo123") {
			t.Errorf("segredo no evento %s", e.Tipo)
		}
	}
}

func TestComandoNaoRecebeEnvDoPodium(t *testing.T) {
	t.Setenv("PODIUM_TOKEN_TESTE", "nao-pode-vazar")
	a := novo(t, `env > marca`, nil)
	a.rodar("s1")
	b, _ := os.ReadFile(a.marc)
	if strings.Contains(string(b), "nao-pode-vazar") {
		t.Fatal("o comando de deploy herdou PODIUM_*")
	}
}

// ---- trava: sessão morre, órfã ----

func TestSessaoMorreNoMeioNaoSoltaATravaDeUmComandoVivoMasExpiraAAutorizacao(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "libera")
	a := novo(t, `echo rodou >> marca; while [ ! -f `+gate+` ]; do sleep 0.02; done`, nil)
	if _, err := a.s.Autorizar(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	ex, err := a.s.Executar(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	a.f.morre("s1")
	a.s.SessaoEncerrada("s1")
	if _, ok := a.s.Autorizada(context.Background(), "s1"); ok {
		t.Error("autorização sobreviveu ao encerramento")
	}
	var oc *OcupadoError
	if _, err := a.s.Executar(context.Background(), "s2"); !errors.As(err, &oc) || oc.Sessao != "s1" {
		t.Fatalf("com o comando ainda rodando a trava segue presa: %v", err)
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fim, _ := a.s.Aguardar(context.Background(), ex)
	if fim.Estado != EstOK {
		t.Fatalf("o deploy que já rodava deve terminar sozinho: %+v", fim)
	}
	if _, err := a.s.Executar(context.Background(), "s1"); !errors.Is(err, ErrSessaoEncerrada) {
		t.Errorf("sessão morta não dispara deploy: %v", err)
	}
	ex2, err := a.s.Executar(context.Background(), "s2") // trava solta: sem órfã
	if err != nil {
		t.Fatalf("a trava não soltou depois do fim: %v", err)
	}
	_, _ = a.s.Aguardar(context.Background(), ex2)
	if a.execucoes() != 2 {
		t.Errorf("execuções = %d, quer 2", a.execucoes())
	}
	if !a.f.tem("deploy_autorizacao_expirada") {
		t.Error("a expiração não foi para a linha do tempo")
	}
}

func escreverTrava(t *testing.T, a *amb, pid int) {
	t.Helper()
	if err := gravarJSON(a.s.arq("trava", "vps"), travaArq{Sessao: "morta", Run: "d-antigo", PID: pid, Inicio: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := gravarJSON(a.s.arq("estado", "vps"), estadoAlvo{Ultima: &Execucao{ID: "d-antigo", Sessao: "morta", Estado: EstRodando}}); err != nil {
		t.Fatal(err)
	}
}

func TestTravaOrfaDePidMortoEhSoltaERunAnteriorViraDesconhecido(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	c := exec.Command("true")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	escreverTrava(t, a, c.Process.Pid) // pid de processo que já terminou
	ex := a.rodar("s1")
	if ex.Estado != EstOK || a.execucoes() != 1 {
		t.Fatalf("a órfã devia ser solta: %+v", ex)
	}
	if !a.f.tem("deploy_trava_orfa") {
		t.Error("a liberação da órfã não foi registrada")
	}
	var e estadoAlvo
	_ = lerJSON(a.s.arq("estado", "vps"), &e)
	if e.NoAr == nil || e.Ultima.ID == "d-antigo" {
		t.Errorf("estado = %+v", e)
	}
}

func TestTravaOrfaSemPidTambemEhSolta(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	escreverTrava(t, a, 0) // daemon caiu entre reservar e iniciar
	if ex := a.rodar("s1"); ex.Estado != EstOK {
		t.Fatalf("ex = %+v", ex)
	}
}

func TestTravaComPidVivoDeOutroDaemonBloqueia(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	c := exec.Command("sleep", "30")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	escreverTrava(t, a, c.Process.Pid)
	var oc *OcupadoError
	if _, err := a.s.Executar(context.Background(), "s1"); !errors.As(err, &oc) || oc.Sessao != "morta" {
		t.Fatalf("pid vivo = deploy rodando: %v", err)
	}
	if v := a.s.Visao(context.Background(), "s1"); v.Trava == nil || v.Trava.Propria {
		t.Errorf("visão = %+v", v)
	}
	if a.execucoes() != 0 {
		t.Fatal("rodou mesmo com a trava ocupada")
	}
}

func TestReinicioMarcaRunPendenteComoDesconhecido(t *testing.T) {
	a := novo(t, `true`, nil)
	if err := gravarJSON(a.s.arq("estado", "vps"), estadoAlvo{Ultima: &Execucao{ID: "x", Sessao: "s1", Estado: EstRodando}}); err != nil {
		t.Fatal(err)
	}
	s2, err := New(Options{Dir: a.s.o.Dir, Sessoes: a.f})
	if err != nil {
		t.Fatal(err)
	}
	v := s2.Visao(context.Background(), "s1")
	if v.Ultima == nil || v.Ultima.Estado != EstDesconhecido || !strings.Contains(v.Ultima.Mensagem, "não repeti") {
		t.Errorf("visão = %+v: reinício não é falha", v.Ultima)
	}
}

func TestTravaPorChaveDivideEntreAlvos(t *testing.T) {
	a := novo(t, `sleep 0.3`, func(c *Config) { c.Alvo = "app-a"; c.Trava = "servidor" })
	ex, err := a.s.Executar(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	a.f.mu.Lock()
	a.f.cfg.Alvo = "app-b" // outro alvo, mesma trava (mesmo servidor)
	a.f.mu.Unlock()
	var oc *OcupadoError
	if _, err := a.s.Executar(context.Background(), "s2"); !errors.As(err, &oc) || oc.Chave != "servidor" {
		t.Fatalf("alvos que dividem a trava não podem rodar juntos: %v", err)
	}
	_, _ = a.s.Aguardar(context.Background(), ex)
}

// ---- recusas, autorização, automático ----

func TestRecusas(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	a.f.mu.Lock()
	a.f.merge = false
	a.f.mu.Unlock()
	if _, err := a.s.Executar(context.Background(), "s1"); !errors.Is(err, ErrSemMergeVerde) {
		t.Errorf("sem merge verde: %v", err)
	}
	a.f.mu.Lock()
	a.f.merge, a.f.semCfg = true, true
	a.f.mu.Unlock()
	if _, err := a.s.Executar(context.Background(), "s1"); !errors.Is(err, ErrSemDeploy) {
		t.Errorf("repo sem [deploy]: %v", err)
	}
	if v := a.s.Visao(context.Background(), "s1"); v.Configurado || v.Erro != "" {
		t.Errorf("visão sem [deploy] = %+v", v)
	}
	if _, err := a.s.Autorizar(context.Background(), "s1"); !errors.Is(err, ErrSemDeploy) {
		t.Errorf("autorizar sem [deploy]: %v", err)
	}
	a.f.mu.Lock()
	a.f.semCfg = false
	a.f.mu.Unlock()
	a.f.morre("s2")
	if _, err := a.s.Executar(context.Background(), "s2"); !errors.Is(err, ErrSessaoEncerrada) {
		t.Errorf("sessão encerrada: %v", err)
	}
	if _, err := a.s.Autorizar(context.Background(), "s2"); !errors.Is(err, ErrSessaoEncerrada) {
		t.Errorf("autorizar sessão encerrada: %v", err)
	}
	if a.execucoes() != 0 {
		t.Fatal("alguma recusa rodou o comando")
	}
}

func TestAutorizacaoEscopadaVisivelERevogavel(t *testing.T) {
	a := novo(t, `true`, nil)
	ctx := context.Background()
	if v := a.s.Visao(ctx, "s1"); v.Autorizacao != nil {
		t.Fatal("nasceu autorizada: autorização nunca é implícita")
	}
	au, err := a.s.Autorizar(ctx, "s1")
	if err != nil || !au.Automatico || au.Alvo != "vps" {
		t.Fatalf("autorizar = %+v, %v", au, err)
	}
	if v := a.s.Visao(ctx, "s1"); v.Autorizacao == nil {
		t.Error("autorização não aparece na visão")
	}
	if v := a.s.Visao(ctx, "s2"); v.Autorizacao != nil {
		t.Error("autorização vazou para outra sessão")
	}
	if !a.s.Revogar("s1") || a.s.Revogar("s1") {
		t.Error("revogar deve ser verdadeiro uma vez só")
	}
	if _, ok := a.s.Autorizada(ctx, "s1"); ok {
		t.Error("revogada continua valendo")
	}
}

func TestAutorizacaoExpiraSeASessaoMorreSemOGancho(t *testing.T) {
	a := novo(t, `true`, nil)
	if _, err := a.s.Autorizar(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	a.f.morre("s1") // o gancho de encerramento não chegou: a conferência de vida pega
	if _, ok := a.s.Autorizada(context.Background(), "s1"); ok {
		t.Fatal("autorização de sessão morta ainda vale")
	}
	if !a.f.tem("deploy_autorizacao_expirada") {
		t.Error("sem evento de expiração")
	}
}

func TestAutomaticoSoComAutorizacaoEUmaVezPorPR(t *testing.T) {
	a := novo(t, `echo rodou >> marca; exit 1`, nil) // falha de propósito: não pode tentar de novo
	ctx := context.Background()
	a.s.VarrerAutomaticos(ctx)
	if a.execucoes() != 0 {
		t.Fatal("rodou sem autorização")
	}
	if _, err := a.s.executar(ctx, "s1", OrigemAutomatico); !errors.Is(err, ErrNaoAutorizada) {
		t.Fatalf("automático sem autorização: %v", err)
	}
	if _, err := a.s.Autorizar(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	a.f.mu.Lock()
	a.f.merge = false
	a.f.mu.Unlock()
	a.s.VarrerAutomaticos(ctx)
	if a.execucoes() != 0 {
		t.Fatal("rodou antes do merge verde")
	}
	a.f.mu.Lock()
	a.f.merge = true
	a.f.mu.Unlock()
	a.s.VarrerAutomaticos(ctx)
	esperar(t, func() bool {
		return a.s.Visao(ctx, "s1").Ultima != nil && a.s.Visao(ctx, "s1").Ultima.Estado == EstFalhou
	}, "automático falhar")
	for i := 0; i < 3; i++ {
		a.s.VarrerAutomaticos(ctx)
	}
	time.Sleep(100 * time.Millisecond)
	if a.execucoes() != 1 {
		t.Fatalf("automático rodou %d vezes para o mesmo PR (falha não re-tenta)", a.execucoes())
	}
	if u := a.s.Visao(ctx, "s1").Ultima; u.Origem != OrigemAutomatico {
		t.Errorf("origem = %q", u.Origem)
	}
	a.f.mu.Lock()
	a.f.pr = 8 // PR novo: pode de novo
	a.f.mu.Unlock()
	a.s.VarrerAutomaticos(ctx)
	esperar(t, func() bool { return a.execucoes() == 2 }, "automático do PR novo")
}

func TestAutomaticoOcupadoTentaNaProximaPassadaSemPerderOPR(t *testing.T) {
	a := novo(t, `echo rodou >> marca; sleep 0.3`, nil)
	ctx := context.Background()
	if _, err := a.s.Autorizar(ctx, "s2"); err != nil {
		t.Fatal(err)
	}
	ex, err := a.s.Executar(ctx, "s1") // s1 segura a trava
	if err != nil {
		t.Fatal(err)
	}
	esperar(t, func() bool { return a.execucoes() == 1 }, "s1 começar")
	a.s.VarrerAutomaticos(ctx) // s2 esbarra na trava: nada roda e o PR não é queimado
	if a.execucoes() != 1 {
		t.Fatalf("execuções = %d", a.execucoes())
	}
	_, _ = a.s.Aguardar(ctx, ex)
	a.s.VarrerAutomaticos(ctx)
	esperar(t, func() bool { return a.execucoes() == 2 }, "automático depois que a trava soltou")
}

// ---- saúde ----

func TestSaudeURLOkEFalha(t *testing.T) {
	var bom atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if bom.Load() {
			return
		}
		http.Error(w, "fora", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	a := novo(t, `echo rodou >> marca`, func(c *Config) { c.Saude = srv.URL })
	ex := a.rodar("s1")
	if ex.Estado != EstOK || ex.Saude != SaudeFalhou || !strings.Contains(ex.Mensagem, "saúde") {
		t.Fatalf("saúde falhando: %+v", ex)
	}
	if v := a.s.Visao(context.Background(), "s1"); v.NoAr == nil || v.NoAr.Saude != SaudeFalhou {
		t.Errorf("No ar deve mostrar a saúde falha: %+v", v.NoAr)
	}
	bom.Store(true)
	ex = a.rodar("s1")
	if ex.Saude != SaudeOK {
		t.Fatalf("saúde ok: %+v", ex)
	}
	if v := a.s.Visao(context.Background(), "s1"); v.NoAr.Saude != SaudeOK {
		t.Errorf("No ar = %+v", v.NoAr)
	}
	if a.execucoes() != 2 {
		t.Errorf("a saúde repete, o deploy não: execuções = %d", a.execucoes())
	}
}

func TestSaudePorComandoRepeteSoASaude(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, func(c *Config) { c.Saude = `echo t >> tentativas; [ $(wc -l < tentativas) -ge 2 ]` })
	ex := a.rodar("s1")
	if ex.Saude != SaudeOK {
		t.Fatalf("saúde deveria passar na 2ª tentativa: %+v", ex)
	}
	b, _ := os.ReadFile(filepath.Join(a.dir, "tentativas"))
	if n := strings.Count(string(b), "\n"); n != 2 {
		t.Errorf("tentativas de saúde = %d", n)
	}
	if a.execucoes() != 1 {
		t.Errorf("o deploy rodou %d vezes", a.execucoes())
	}
}

func TestSaudeNoTimeoutInformaMasNaoViraNoAr(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	a := novo(t, `sleep 30`, func(c *Config) { c.Timeout = 200 * time.Millisecond; c.Saude = srv.URL })
	ex := a.rodar("s1")
	if ex.Estado != EstTimeout || ex.Saude != SaudeOK {
		t.Fatalf("ex = %+v", ex)
	}
	if v := a.s.Visao(context.Background(), "s1"); v.NoAr != nil {
		t.Errorf("saúde ok não prova que o deploy subiu: %+v", v.NoAr)
	}
}

func TestNovoExigeDirESessoes(t *testing.T) {
	if _, err := New(Options{Sessoes: &fake{}}); err == nil {
		t.Error("sem Dir")
	}
	if _, err := New(Options{Dir: t.TempDir()}); err == nil {
		t.Error("sem Sessoes")
	}
}

// ---- plano 184: commit verificado, deploy duplicado, sem checks, teto de runs ----

func TestCheckoutForaDoMergeRecusaSemRodarNemMudarNoAr(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	ctx := context.Background()
	a.f.mu.Lock()
	a.f.verErr = &CheckoutError{Motivo: "checkout local não está no commit mergeado: rode git pull"}
	a.f.mu.Unlock()
	_, err := a.s.Executar(ctx, "s1")
	var ce *CheckoutError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "git pull") {
		t.Fatalf("erro = %v, quer CheckoutError com o motivo", err)
	}
	if a.execucoes() != 0 {
		t.Fatal("rodou o deploy com o checkout fora do merge")
	}
	if v := a.s.Visao(ctx, "s1"); v.NoAr != nil || v.Ultima != nil {
		t.Errorf("a recusa mexeu no estado: %+v", v)
	}
	if code, _ := chamar(t, a, "", "POST", "/v1/sessions/s1/deploy", `{"confirmar":true}`); code != http.StatusConflict {
		t.Errorf("rota com checkout desatualizado = %d, quer 409", code)
	}
}

func TestVerificacaoRecebeOCommitDeMergeENoArRegistraOVerificado(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	ctx := context.Background()
	a.f.mu.Lock()
	a.f.commit = "def4567" // HEAD verificado (a main andou além do merge)
	a.f.mu.Unlock()
	ex, err := a.s.Executar(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	fim, _ := a.s.Aguardar(ctx, ex)
	a.f.mu.Lock()
	args := append([]string(nil), a.f.verArgs...)
	a.f.mu.Unlock()
	if len(args) != 1 || args[0] != "merge777" {
		t.Errorf("Verificar recebeu %v, quer o commit de merge do PR", args)
	}
	if v := a.s.Visao(ctx, "s1"); fim.Commit != "def4567" || v.NoAr == nil || v.NoAr.Commit != "def4567" {
		t.Errorf("commit = %q, no ar = %+v, quer o verificado", fim.Commit, v.NoAr)
	}
}

func TestBotaoSeguidoDaVigiaNaoGeraSegundoDeployDoMesmoPR(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	ctx := context.Background()
	if _, err := a.s.Autorizar(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	ex, err := a.s.Executar(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = a.s.Aguardar(ctx, ex)
	for i := 0; i < 3; i++ {
		a.s.VarrerAutomaticos(ctx)
	}
	time.Sleep(100 * time.Millisecond)
	if n := a.execucoes(); n != 1 {
		t.Fatalf("botão + vigia rodaram %d vezes para o mesmo PR", n)
	}
	// o botão continua valendo quando o dono quer repetir de propósito; PR novo volta a valer para a vigia
	a.f.mu.Lock()
	a.f.pr = 8
	a.f.mu.Unlock()
	a.s.VarrerAutomaticos(ctx)
	esperar(t, func() bool { return a.execucoes() == 2 }, "automático do PR novo")
}

func TestBotaoQueNaoIniciouNaoQueimaOPRDaVigia(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	ctx := context.Background()
	if _, err := a.s.Autorizar(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	a.f.mu.Lock()
	a.f.verErr = &CheckoutError{Motivo: "sujo"}
	a.f.mu.Unlock()
	if _, err := a.s.Executar(ctx, "s1"); err == nil {
		t.Fatal("quer recusa")
	}
	a.f.mu.Lock()
	a.f.verErr = nil
	a.f.mu.Unlock()
	a.s.VarrerAutomaticos(ctx)
	esperar(t, func() bool { return a.execucoes() == 1 }, "automático depois da recusa do botão")
}

func TestAutomaticoNaoDisparaSemChecksMasBotaoPermite(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	ctx := context.Background()
	a.f.mu.Lock()
	a.f.checks = ChecksNenhum
	a.f.mu.Unlock()
	if _, err := a.s.Autorizar(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.executar(ctx, "s1", OrigemAutomatico); !errors.Is(err, ErrSemChecks) {
		t.Fatalf("automático sem checks: %v", err)
	}
	for i := 0; i < 3; i++ {
		a.s.VarrerAutomaticos(ctx)
	}
	time.Sleep(100 * time.Millisecond)
	if a.execucoes() != 0 {
		t.Fatal("o automático rodou sem checks")
	}
	n := 0
	for _, e := range a.f.tipos("s1") {
		if e == "deploy_recusado" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("deploy_recusado registrado %d vezes, quer 1 (explica sem repetir a cada passada)", n)
	}
	ex, err := a.s.Executar(ctx, "s1") // botão: continua permitido
	if err != nil {
		t.Fatalf("botão sem checks: %v", err)
	}
	if fim, _ := a.s.Aguardar(ctx, ex); fim.Estado != EstOK {
		t.Errorf("estado = %s", fim.Estado)
	}
}

func TestAutomaticoComCheckoutDesatualizadoTentaDeNovoSemRepetirOAviso(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	ctx := context.Background()
	if _, err := a.s.Autorizar(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	a.f.mu.Lock()
	a.f.verErr = &CheckoutError{Motivo: "checkout local não está no commit mergeado: rode git pull"}
	a.f.mu.Unlock()
	for i := 0; i < 3; i++ {
		a.s.VarrerAutomaticos(ctx)
	}
	if a.execucoes() != 0 {
		t.Fatal("rodou com o checkout fora do merge")
	}
	n := 0
	for _, e := range a.f.tipos("s1") {
		if e == "deploy_recusado" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("aviso registrado %d vezes, quer 1", n)
	}
	a.f.mu.Lock()
	a.f.verErr = nil // o dono deu git pull
	a.f.mu.Unlock()
	a.s.VarrerAutomaticos(ctx)
	esperar(t, func() bool { return a.execucoes() == 1 }, "automático depois do git pull")
}

func TestRunsEmMemoriaTemTetoPorSessao(t *testing.T) {
	a := novo(t, `true`, nil)
	ctx := context.Background()
	total := MaxRunsPorSessao + 15
	for i := 0; i < total; i++ {
		ex, err := a.s.Executar(ctx, "s1")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = a.s.Aguardar(ctx, ex)
	}
	a.s.mu.Lock()
	n := len(a.s.runs)
	a.s.mu.Unlock()
	if n > MaxRunsPorSessao {
		t.Fatalf("runs em memória = %d, teto %d", n, MaxRunsPorSessao)
	}
	// a execução mais recente continua consultável
	if v := a.s.Visao(ctx, "s1"); v.Ultima == nil || v.Ultima.Estado != EstOK {
		t.Errorf("visão = %+v", v)
	}
}
