// Comando podiumd: daemon do Podium.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/accounts"
	"github.com/GabrielGertrudes07/podium/daemon/internal/agentbin"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ajuste"
	"github.com/GabrielGertrudes07/podium/daemon/internal/anexo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/awake"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/codex"
	"github.com/GabrielGertrudes07/podium/daemon/internal/conectores"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
	"github.com/GabrielGertrudes07/podium/daemon/internal/deploy"
	"github.com/GabrielGertrudes07/podium/daemon/internal/fake"
	"github.com/GabrielGertrudes07/podium/daemon/internal/funcionario"
	gitpkg "github.com/GabrielGertrudes07/podium/daemon/internal/git"
	"github.com/GabrielGertrudes07/podium/daemon/internal/hook"
	"github.com/GabrielGertrudes07/podium/daemon/internal/launcher"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/pedidos"
	"github.com/GabrielGertrudes07/podium/daemon/internal/preview"
	"github.com/GabrielGertrudes07/podium/daemon/internal/push"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/reinicio"
	"github.com/GabrielGertrudes07/podium/daemon/internal/renew"
	"github.com/GabrielGertrudes07/podium/daemon/internal/search"
	"github.com/GabrielGertrudes07/podium/daemon/internal/server"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
	"github.com/GabrielGertrudes07/podium/daemon/internal/versao"
)

// dataDir é onde ficam banco e token: PODIUM_DATA_DIR ou ~/Library/Application Support/Podium.
// Plano 28: o daemon (runDaemon) e qualquer binário de teste só chegam à pasta REAL de forma explícita (veja resolverPasta).
func dataDir() string {
	d, err := resolverPasta(os.Getenv, os.UserHomeDir, os.Args[0], false)
	if err != nil {
		log.Fatalf("podiumd: %v", err)
	}
	return d
}

// dataDirDaemon é o dataDir de quem ESCREVE na pasta (o próprio daemon): mais estrito, só o launchd chega à pasta real sem pedir.
func dataDirDaemon() string {
	sob := consumirMarcadorLaunchd()
	env := func(k string) string {
		if k == marcadorLaunchd && sob {
			return "1"
		}
		return os.Getenv(k)
	}
	d, err := resolverPasta(env, os.UserHomeDir, os.Args[0], true)
	if err != nil {
		log.Fatalf("podiumd: %v", err)
	}
	return d
}

// esperaTrava é quanto o daemon espera o anterior soltar a trava (reinício do launchd, em que o processo velho ainda está saindo). Variável só para teste.
var esperaTrava = 20 * time.Second

// marcadorLaunchd é a variável que SÓ o plist do LaunchAgent passa (veja plistTmpl). Não se usa XPC_SERVICE_NAME como prova: o launchd
// o põe no daemon e ele seria herdado por toda sessão filha, que então poderia subir um podiumd na pasta real (revisão do #166).
// O daemon lê o marcador e o remove do próprio ambiente (consumirMarcadorLaunchd); childEnv também o remove, por garantia.
const marcadorLaunchd = "PODIUM_SOB_LAUNCHD"

// consumirMarcadorLaunchd diz se este processo foi subido pelo plist e tira dele o marcador e os XPC_* do launchd, para que nenhum
// subprocesso (git, claude, login, renovação) os herde. Chamar uma vez, no início do daemon.
func consumirMarcadorLaunchd() bool {
	sob := os.Getenv(marcadorLaunchd) == "1"
	os.Unsetenv(marcadorLaunchd)
	os.Unsetenv("XPC_SERVICE_NAME")
	os.Unsetenv("XPC_FLAGS")
	return sob
}

// resolverPasta (plano 28) decide a pasta de dados. Incidente de 30/11: um segundo podiumd (go run, binário solto, teste) subiu sem
// PODIUM_DATA_DIR, caiu na pasta REAL do dono, mexeu no hook.sock do daemon vivo e deixou todas as sessões "ativas" para sempre.
//   - PODIUM_DATA_DIR definida: vale (inclusive a real, escrita de propósito).
//   - sem ela, o caminho real só vale (a) para o subcomando de cliente (daemon=false: accounts, cost, hook, mcp... leem o que o daemon
//     real gravou), (b) para o daemon subido pelo plist do launchd (PODIUM_SOB_LAUNCHD=1, que nenhum filho herda) ou (c) com PODIUM_PERMITIR_PASTA_REAL=1;
//   - binário de teste (go test) sem PODIUM_DATA_DIR: erro, nunca a pasta real, em qualquer caso.
func resolverPasta(env func(string) string, home func() (string, error), arg0 string, daemon bool) (string, error) {
	if d := env("PODIUM_DATA_DIR"); d != "" {
		return d, nil
	}
	if strings.HasSuffix(arg0, ".test") {
		return "", errors.New("binário de teste sem PODIUM_DATA_DIR: recuso a pasta de dados real (~/Library/Application Support/Podium). Use t.TempDir()/t.Setenv(\"PODIUM_DATA_DIR\", ...)")
	}
	h, err := home()
	if err != nil {
		return "", err
	}
	real := filepath.Join(h, "Library", "Application Support", "Podium")
	if daemon && env(marcadorLaunchd) != "1" && env("PODIUM_PERMITIR_PASTA_REAL") != "1" {
		return "", fmt.Errorf("recuso subir o daemon na pasta de dados real (%s): só o LaunchAgent instalado faz isso. Para teste use PODIUM_DATA_DIR=<pasta temporária> E PODIUM_ADDR=<outra porta>; se o dono quer mesmo, PODIUM_PERMITIR_PASTA_REAL=1", real)
	}
	return real, nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "precos" {
		os.Exit(runPrecos(os.Stdout))
	}
	if len(os.Args) > 1 && os.Args[1] == "hook" {
		os.Exit(runHook(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "install" {
		os.Exit(runInstall(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "accounts" {
		os.Exit(runAccounts(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "cost" {
		os.Exit(runCost(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		os.Exit(runMCP(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "filhas" {
		os.Exit(runFilhas(os.Args[2:], os.Stdout, os.Stderr))
	}
	useFake := flag.Bool("fake", false, "serve o contrato da API v1 com dados de exemplo (sem agentes reais); token em <data-dir>/fake/token")
	flag.Parse()

	addr := os.Getenv("PODIUM_ADDR")
	if addr == "" {
		addr = "127.0.0.1:7420"
	}
	if err := api.ValidateBind(addr); err != nil {
		log.Fatalf("podiumd: %v", err)
	}

	if *useFake {
		runFake(addr)
		return
	}
	runDaemon(addr)
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

func listen(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
}

func runFake(addr string) {
	// O fake usa token próprio (subpasta fake) para nunca colidir com o do daemon real.
	dir := filepath.Join(dataDir(), "fake")
	token, err := api.LoadOrCreateToken(dir)
	if err != nil {
		log.Fatalf("podiumd: %v", err)
	}
	f := fake.New(fake.Options{Token: token, TickEvery: 5 * time.Second, AnexosDir: filepath.Join(dir, "anexos"), WebDir: os.Getenv("PODIUM_WEB_DIR"), AddrForLink: addr, SemAgente: os.Getenv("PODIUM_FAKE_SEM_AGENTE") == "1", ChatSeed: os.Getenv("PODIUM_FAKE_CHAT") == "1"})
	fakeSaiComPai()
	go f.Run(make(chan struct{}))
	log.Printf("podiumd --fake: dados de exemplo, nada é persistido; token em %s", filepath.Join(dir, "token"))
	log.Printf("podiumd %s ouvindo em %s", api.Version, addr)
	log.Fatal(listen(addr, f.Handler()).ListenAndServe())
}

func runDaemon(addr string) {
	dir := dataDirDaemon()
	soltar, err := travarInstancia(dir, esperaTrava)
	if err != nil {
		log.Fatalf("podiumd: %v", err)
	}
	defer soltar()
	token, err := api.LoadOrCreateToken(dir)
	if err != nil {
		log.Fatalf("podiumd: %v", err)
	}
	st, err := store.Open(dir)
	if err != nil {
		log.Fatalf("podiumd: banco: %v", err)
	}
	defer st.Close()
	if err := st.Migrate(context.Background()); err != nil {
		log.Fatalf("podiumd: migrations: %v", err)
	}
	// plano 07: o índice de busca é reconstruído a cada início (barato e idempotente)
	if n, err := st.Reindex(context.Background()); err != nil {
		log.Fatalf("podiumd: índice de busca: %v", err)
	} else {
		log.Printf("podiumd: índice de busca: %d sessão(ões)", n)
	}
	exe, err := os.Executable()
	if err != nil {
		log.Fatalf("podiumd: %v", err)
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	settings, err := hook.WriteSettings(dir, exe)
	if err != nil {
		log.Fatalf("podiumd: %v", err)
	}
	chatSettings, err := hook.WriteSettingsChat(dir, exe) // plano 67a: hooks do modo chat (sem PermissionRequest)
	if err != nil {
		log.Fatalf("podiumd: %v", err)
	}
	// Plano 67c (Q5): o chat vem LIGADO e é o padrão das sessões novas; PODIUM_CHAT=0 desliga tudo (volta ao terminal).
	chatOn := os.Getenv("PODIUM_CHAT") != "0"
	sock := hook.SocketPath(dir)
	cus, err := abrirCusto(dir, st)
	if err != nil {
		log.Fatalf("podiumd: custo: %v", err)
	}
	defer cus.Close()
	accSvc, err := abrirContas(dir, cus)
	if err != nil {
		log.Fatalf("podiumd: contas: %v", err)
	}
	if os.Getenv("PODIUM_BUSCA_CONTEUDO") != "0" { // plano 147: busca no texto das conversas (PODIUM_BUSCA_CONTEUDO=0 desliga a indexação)
		cus.ix = &search.Indexador{Store: st, Mask: session.MaskSecrets,
			Transcript: func(x store.Session) string { return claudeTranscript(accSvc.Login(x.Account).ClaudeConfigDir, x) }}
	}
	// Orquestradoras (plano 04): token de escopo por sessão e config do MCP em <dir>/mcp (modo 700)
	scopes := orchestrator.NewScopes(0)
	inj := &orchestrator.Injector{Dir: dir, Exe: exe, APIURL: "http://" + addr, Scopes: scopes}
	// plano 58: o modo da orquestração automática é lido a cada abertura de sessão (o Manager nasce depois, daí a variável)
	var mgrAuto func() string
	inj.Auto = func() string {
		if mgrAuto == nil {
			return api.OrchAutoDesligada
		}
		return mgrAuto()
	}
	if err := inj.CleanDir(); err != nil {
		log.Fatalf("podiumd: pasta do MCP: %v", err)
	}
	// plano 08: worktree por sessão e estado de git/PR (migration 0800, aditiva: só cria session_worktree)
	wtStore, err := gitpkg.OpenStore(filepath.Join(dir, "mesa.db"))
	if err != nil {
		log.Fatalf("podiumd: worktrees: %v", err)
	}
	defer wtStore.Close()
	var fila *queue.Service // criada logo após o Manager (ele publica os eventos da fila)
	var mgr *session.Manager
	// plano 59B: o ciclo do esforço (planejar, aprovar, cortar, executar). O Manager nasce depois e o ciclo o usa por fechamento.
	cicloSvc := ciclo.New(ciclo.Options{
		Store:   st,
		DataDir: dir,
		Publish: func(typ string, data any) {
			if mgr != nil {
				mgr.Publish(typ, data)
			}
		},
		Avisar: func(ctx context.Context, mae string, ev api.ChildEffort, titulo string) {
			if mgr != nil {
				mgr.AvisarEsforco(ctx, mae, ev, titulo)
			}
		},
		AvisarPedido: func(ctx context.Context, mae string) { // plano 94: pedido do dono na caixa → linha [Podium] quando a mãe estiver parada
			if mgr != nil {
				mgr.AvisarPedidoDono(ctx, mae)
			}
		},
		Sincronizar: func(ctx context.Context, mae string) {
			if mgr != nil {
				mgr.SincronizarAprovacao(ctx, mae)
			}
		},
		Input: func(ctx context.Context, id, texto string) error {
			if mgr == nil {
				return errors.New("daemon ainda iniciando")
			}
			return mgr.Input(ctx, id, texto)
		},
	})
	inj.Papel = func(id string) string { return cicloSvc.Papel(context.Background(), id) }
	// Plano 25: conectores (MCP) por sessão, login de conector e skills. A descoberta e o login rodam o `claude` com o login da conta da sessão.
	claudeBin := func() (string, error) { return agentbin.Resolve("claude", "") }
	contaEnv := func(account string) []string {
		if d := expandHome(accSvc.Login(account).ClaudeConfigDir); d != "" {
			return []string{"CLAUDE_CONFIG_DIR=" + d}
		}
		return nil
	}
	descobridor := &conectores.Descobridor{Rodar: conectores.RodarClaudeMcpList(claudeBin, contaEnv)}
	// Plano 69: o Service dos funcionários nasce ANTES do manager, porque o launcher pergunta a ele se a sessão é uma conversa (somente
	// leitura) e o restore dos sessões vivas lança comandos antes do resto subir. Sem push (plano 66) e sem ReinicioPendente (plano 75).
	funcOpts := opcoesFuncionario(dir, func(conta string) string { return accSvc.Login(conta).ClaudeConfigDir })
	funcOpts.DB = st.DB()
	funcOpts.Emitir = funcionario.Publicar(func(t string, d any) { mgr.Publish(t, d) })
	funcOpts.Sessoes = sessoesFuncionario{func() *session.Manager { return mgr }}
	// Plano 70: o analista usa a conta só abaixo de 80% da cota e roda o claude com o ambiente dela.
	funcOpts.CotaAcima80 = func(conta string) (bool, string) {
		return accSvc.UsoAcima(context.Background(), conta, accounts.CessaoPct)
	}
	funcOpts.EnvConta = accSvc.EnvClaude
	// Plano 66: durante o dreno do reinício nada novo começa (grava adiada_reinicio e retoma na subida); o push nasce depois (pushSvc).
	funcOpts.ReinicioPendente = func() bool {
		if mgr == nil {
			return false
		}
		ativo, _, _, _ := mgr.DrenoInfo()
		return ativo
	}
	var pushFunc atomic.Pointer[push.Service]
	funcOpts.Avisar = funcionario.AvisarPush(func(k push.Kind, chave string) {
		if p := pushFunc.Load(); p != nil {
			p.Notify(k, chave)
		}
	})
	funcOpts.ClaudeBin = claudeBin
	funcSvc := funcionario.New(funcOpts)
	previas, err := preview.Novo(preview.Opcoes{Dir: filepath.Join(dir, "previews")}) // plano 180: recolhe as órfãs de um daemon anterior
	if err != nil {
		log.Fatalf("podiumd: prévias: %v", err)
	}
	var hooksSaude atomic.Pointer[func() hook.Saude] // preenchido quando o servidor de hooks sobe (depois do manager)
	mgr = session.New(st, session.Options{
		// plano 33: sem o canal de hooks o estado das sessões é desconhecido e o daemon não digita nada no terminal da mãe
		HooksVivos: func() bool {
			f := hooksSaude.Load()
			return f == nil || (*f)().OK
		},
		Conectores: session.ConectoresOpt{
			Descobridor: descobridor,
			Login:       &conectores.Login{Claude: claudeBin, Env: contaEnv, Concluido: descobridor.Invalidar},
			Skills:      &conectores.Skills{},
			Icones:      conectores.NovoIcones(filepath.Join(dir, "cache", "icones")),
			ConfigDir:   func(account string) string { return expandHome(accSvc.Login(account).ClaudeConfigDir) },
			// cadastro de servidor novo pode valer para todas as pastas (escopo usuário): esquece todas as listas
			Gerenciador: &conectores.Gerenciador{Claude: claudeBin, Env: contaEnv, Mudou: func(string, string) { descobridor.InvalidarTudo() }},
		},
		Ciclo:           cicloSvc,
		PastaEstado:     func(ctx context.Context, x store.Session) string { return cicloSvc.PastaDe(ctx, x.ID) },
		CheckAccount:    accSvc.Check,
		ResolverConta:   accSvc.Resolver,
		ContaLivre:      accSvc.Livre,
		ContaNome:       func(id string) string { return accSvc.Name(id) },
		ReaberturaConta: accSvc.Reabertura,
		OnLink:          cus.Link,
		OnEnded: func(id string) {
			if fila != nil {
				fila.SessionEnded(id)
			}
			previas.AoEncerrarSessao(id)                                        // plano 180: derruba a prévia do app do worktree (pelo PID salvo)
			launcher.RemoverSettingsMCP(filepath.Join(dir, "mcp-settings"), id) // leva a URL do remoto, que pode ter chave
			cicloSvc.AoEncerrar(context.Background(), id)                       // plano 91.6: vaga e dependências mudam; a fila de planos reavalia
		},
		OnGatilho: cicloSvc.AoGatilhoDaSessao, // plano 91.10: bloqueio e orçamento estourado abrem a decisora
		OnRevoke:  inj.Revoke,
		// plano 71: tornar_orquestradora pede ao dono (item virar_orquestradora da fila)
		PedirVirar: func(ctx context.Context, id, motivo string) (api.QueueItem, bool, error) {
			if fila == nil {
				return api.QueueItem{}, false, errors.New("fila indisponível")
			}
			return fila.PedirVirar(ctx, id, motivo)
		},
		// plano 99: repositório fora da pasta da orquestradora pede o "sim" do dono (item pasta_externa da fila)
		PedirPastaExterna: func(ctx context.Context, id, root string) (api.QueueItem, bool, error) {
			if fila == nil {
				return api.QueueItem{}, false, errors.New("fila indisponível")
			}
			return fila.PedirPastaExterna(ctx, id, root)
		},
		// plano 109/112: vigia de CI e revisão automática do PR reportado; cartão "CI falhou: reabrir?" na mãe (item da fila tipo automacao)
		PRVigias:      true,
		PRComentarios: true,
		PedirReaberturaCI: func(ctx context.Context, mae, comando, chave string) (api.QueueItem, bool, error) {
			if fila == nil {
				return api.QueueItem{}, false, errors.New("fila indisponível")
			}
			return fila.Enqueue(ctx, mae, queue.Request{Kind: api.QueueAutomacao, Risk: api.RiscoBaixo, Command: comando, Key: chave,
				Preview: "O CI do PR da executora falhou e ela já terminou. Aprovar reabre a executora (resume) e avisa do CI; recusar não faz nada."})
		},
		// plano 57 (F): sem pedido na fila, o diálogo de permissão da executora é nativo (a mãe só nega)
		TemPedidoNaFila: func(id string, desde time.Time) bool { return fila != nil && fila.HasItemSince(id, desde) },
		DecidirFila: func(ctx context.Context, id, decision, by, note string) error {
			if fila == nil {
				return errors.New("fila indisponível")
			}
			_, err := fila.DecideBy(ctx, id, decision, by, note)
			return err
		},
		AprovacaoPendente: func(id string) bool { return fila != nil && fila.HasPendingApproval(id) },
		// plano 07: resumo do Renovar por agente (Haiku, conta com mais folga) e série de custo da linha do tempo
		Summarizer: &renew.Agent{
			Bin: "", // vazio: agentbin.Resolve (PATH do daemon + ~/.local/bin etc., plano 54)
			Pick: func(ctx context.Context) (string, bool) {
				id, ok := accSvc.Freest(ctx)
				if !ok {
					return "", false
				}
				return expandHome(accSvc.Login(id).ClaudeConfigDir), true
			},
		},
		Series: func(ctx context.Context, root string, until time.Time) ([]session.CostPoint, error) {
			pts, err := cus.svc.Series(ctx, root, until)
			out := make([]session.CostPoint, len(pts))
			for i, p := range pts {
				out[i] = session.CostPoint{At: p.At, CostUSD: p.CostUSD}
			}
			return out, err
		},
		Transcript: func(x store.Session) string { return claudeTranscript(accSvc.Login(x.Account).ClaudeConfigDir, x) },
		PrecoSubagente: func(model string, in, out, cr, w5, w1 int64) (float64, bool) { // plano 151
			if cus.prices == nil {
				return 0, false
			}
			return cus.prices.Cost(model, cost.Usage{In: in, Out: out, CacheRead: cr, CacheWrite5m: w5, CacheWrite1h: w1})
		},
		LateralBin: func(x store.Session) (string, []string, error) { // plano 153
			p, err := agentbin.Resolve("claude", "")
			if err != nil {
				return "", nil, err
			}
			var env []string
			if d := expandHome(accSvc.Login(x.Account).ClaudeConfigDir); d != "" {
				env = append(env, "CLAUDE_CONFIG_DIR="+d)
			}
			return p, env, nil
		},
		MaxChildren:  maxChildren(),
		StallAfter:   stallAfter(),
		BgStallAfter: bgStallAfter(),
		PushHint:     inj.FilhasHint, // plano 29: o aviso na mãe traz o comando exato para ler sem o MCP
		Git:          gitpkg.New(gitpkg.Options{}),
		Worktrees:    wtStore,
		ChatEnabled:  chatOn,
		ModeloValido: func(model, agent string) bool { return cus.prices == nil || cus.prices.Valido(model, agent) }, // plano 88
		ModelosDoAgente: func(agent string) []string { // plano 103: a lista no erro de modelo inválido
			if cus.prices == nil {
				return nil
			}
			var ids []string
			for _, mi := range cus.prices.Catalogo() {
				if mi.Agent == agent {
					ids = append(ids, mi.ID)
				}
			}
			return ids
		},
		EsforcosDoModelo: func(model, agent string) ([]string, bool) { // plano 14: esforço × modelo
			if cus.prices == nil {
				return nil, false
			}
			return cus.prices.EsforcosDe(model, agent)
		},
		ChatCheck: session.ClaudeChatCheck,
		ChatPadrao: func() error {
			p, err := agentbin.Resolve("claude", "")
			if err != nil {
				return err
			}
			return session.ClaudeChatCheck(p)
		},
		ChatAsker: chatAsker(func() *queue.Service { return fila }),
		Launcher: &launcher.Launcher{
			Lookup: func(id string) launcher.Account {
				e := accSvc.Login(id)
				return launcher.Account{ClaudeConfigDir: e.ClaudeConfigDir, CodexHome: e.CodexHome}
			},
			ExtraArgs:      launcher.ClaudeHookArgsModo(settings, chatSettings),
			ExtraEnv:       launcher.HookEnv(sock),
			Orchestrator:   inj.Prepare,
			Papel:          func(id string) string { return cicloSvc.Papel(context.Background(), id) },
			SomenteLeitura: funcSvc.EhConversa,
			ArgsConversa:   funcSvc.ArgsConversa,
			Conectores:     func(id string) ([]conectores.Regra, error) { return mgr.RegrasConectores(id) },
			SettingsDir:    filepath.Join(dir, "mcp-settings"),
			// plano 23: laboratório de economia de tokens (opção por sessão, desligada por padrão; itens pelas variáveis PODIUM_LAB_*)
			Lab:      func(id string) bool { return st.IsLab(context.Background(), id) },
			LabItens: launcher.LabItensDoAmbiente(filepath.Join(dir, "lab"), os.Getenv),
			// plano 60: busca de ferramentas por papel (chave tool_search_papeis, lida a cada lançamento)
			ToolSearchPapeis: func() []string { return mgr.ToolSearchPapeis(context.Background()) },
			Revisora:         func(id string) bool { return st.EhRevisoraAutomatica(context.Background(), id) },
		},
		Follow: func(ctx context.Context, x store.Session, since time.Time, resume bool, emit func(status.Event), setID func(string)) {
			o := codex.Options{Home: expandHome(accSvc.Login(x.Account).CodexHome), Folder: x.Folder, Since: since}
			if resume {
				o.KnownID = x.AgentSessionID
			}
			codex.Follow(ctx, o, emit, setID)
		},
	})
	// Plano 53: remover conta recusa se houver sessão viva nela, e a lista mostra quantas há.
	accSvc.Live = func(ctx context.Context) (map[string]int, error) {
		l, err := mgr.List(ctx, session.Filter{})
		if err != nil {
			return nil, err
		}
		n := map[string]int{}
		for _, x := range l {
			n[x.Account]++
		}
		return n, nil
	}
	mgrAuto = func() string { return mgr.OrquestracaoAutomatica(context.Background()) }
	// Plano 210: tabela de ajustes (Configurações v2). Traz para ela, ao subir, o que a meta já tem (rollback seguido de avanço).
	ajusteSvc, err := ajuste.New(ajuste.Options{DB: st.DB(), Publish: mgr.Publish, VersaoPodium: api.Version})
	if err != nil {
		log.Fatalf("ajustes: %v", err)
	}
	if err := ajusteSvc.Sincronizar(context.Background()); err != nil {
		log.Printf("ajustes: não consegui sincronizar a meta na subida: %v", err)
	}
	// Plano 91.1: motor único das ações automáticas (preferência por tipo, 1ª vez pergunta ao dono, porquê registrado pelo daemon).
	autoSvc := automacao.New(automacao.Options{Prefs: st, Evento: st.AddEvent, Publish: mgr.Publish,
		Pasta: func(ctx context.Context, sessionID, esforco string) (string, error) {
			x, err := st.GetSession(ctx, sessionID)
			if err != nil {
				return "", err
			}
			return ciclo.PastaDoEsforco(x.Folder, dir, esforco)
		}})
	fila = queue.New(st.DB(), queue.Options{Publish: mgr.Publish, OnAdded: mgr.PedidoDeFilha, Veto: cicloSvc.Veto,
		// plano 19: pedido pendente ao dono prende a sessão em precisa_voce; goroutine porque a fila chama com o mutex dela travado
		OnChanged: func(sessionID string) {
			go mgr.SincronizarAprovacao(context.Background(), sessionID)
		},
		OnDecided: func(it api.QueueItem) {
			mgr.PedidoVirarDecidido(it)
			mgr.PerguntaRespondida(it)
			mgr.PastaExternaDecidida(it)
			mgr.CIFalhouDecidida(it)
			autoSvc.OnDecided(it)
			go cicloSvc.AssumirDecidido(it) // plano 52: assumir_esforco aprovado passa o esforço para a orquestradora que pediu (fora do mutex da fila)
		}})
	autoSvc.SetFila(fila)
	cicloSvc.LigarAssumir(fila.Pedir) // plano 52: assumir_esforco pede ao dono pela fila (pedido_orquestradora)
	// Plano 91.6: a fila de planos abre sozinha e a integradora (preferências abrir_planos e integradora do motor de automações).
	cicloSvc.LigarFila(ciclo.FilaOptions{
		Auto:     autoCiclo{autoSvc},
		Abrir:    mgr.Create,
		Vivas:    mgr.VivasDa,
		MaxVivas: maxChildren(),
		PR:       mgr.PRDaSessao,
		// plano 91.8: a abertura automática avisa a sobreposição de arquivos com outras frentes da pasta (mesmo mapa do criar_sessao)
		Sobreposicao: server.AvisoDePlano(mgr, nil),
		// plano 91.10: a decisora que passa do prazo é encerrada pelo daemon (mesmo caminho do dono); sem isso ela travava a fila do esforço
		Encerrar: mgr.End,
		// plano 73: o daemon lê o preflight da pasta da integradora e manda a mensagem de liberação do merge
		Preflight: func(ctx context.Context, id string) (ciclo.PreflightLote, error) {
			x, err := st.GetSession(ctx, id)
			if err != nil {
				return ciclo.PreflightLote{}, err
			}
			return ciclo.LerPreflightLote(ctx, x.Folder)
		},
		Enviar: mgr.Input,
		Exec:   ciclo.ExecReal, // plano 78: gh, git e pnpm da via rápida
	})
	mgr.LigarEntrega(cicloSvc.ResultadoDoPlano) // plano 195: confere diff, PR, Resultado e comando rápido antes de encerrar a executora que concluiu
	cicloSvc.LigarDecisora()                    // plano 91.10: ESTADO.md por esforço e decisoras curtas nos gatilhos
	autoSvc.Executor(api.AutoAbrirPlanos, func(ctx context.Context, p automacao.Pedido) error { return cicloSvc.AbrirAprovado(ctx, p.Alvo) })
	autoSvc.Executor(api.AutoMergearLote, func(ctx context.Context, p automacao.Pedido) error { return cicloSvc.MergearAprovado(ctx, p.Alvo) })
	autoSvc.Executor(api.AutoIntegradora, func(ctx context.Context, p automacao.Pedido) error { return cicloSvc.IntegrarAprovado(ctx, p.Alvo) })
	// Plano 91.2: encerrar a executora concluída (ou com PR pronto) passa pelo motor; o dono aprovando faz o encerramento; o aviso que
	// não pede decisão vira linha no COORDENACAO.md.
	// Plano 91.3: aprovado pelo dono (rotacionar na mãe, continuar_sessao na sessão sem mãe), o daemon abre a sessão nova e encerra a antiga.
	autoSvc.Executor(api.AutoRotacionar, func(ctx context.Context, p automacao.Pedido) error { return mgr.RotacionarPorAutomacao(ctx, p.Alvo) })
	autoSvc.Executor(api.AutoTrocarOrquestradora, func(ctx context.Context, p automacao.Pedido) error { return mgr.RotacionarPorAutomacao(ctx, p.Alvo) })
	autoSvc.Executor(api.AutoContinuarSessao, func(ctx context.Context, p automacao.Pedido) error { return mgr.RotacionarPorAutomacao(ctx, p.Alvo) })
	autoSvc.Executor(api.AutoEncerrarConcluida, func(ctx context.Context, p automacao.Pedido) error { return mgr.EncerrarPorAutomacao(ctx, p.Alvo) })
	autoSvc.Executor(api.AutoTrocarConta, func(ctx context.Context, p automacao.Pedido) error { return mgr.TrocarContaPorAutomacao(ctx, p.Alvo) })
	// Plano 93: reinício do daemon quando há binário novo instalado (só com a preferência reiniciar_ocioso; nunca com sessão em turno).
	vigia := novoVigia(mgr, autoSvc, st)
	vigia.AdicionarExtra(funcSvc.OcupantesReinicio) // plano 66: funcionário rodando segura o reinício (teto do dreno é do 75)
	autoSvc.Executor(api.AutoReiniciarOcioso, vigia.Aprovado)
	mgr.LigarAutomacao(autoSvc, func(ctx context.Context, sessionID, esforco, linha string) error {
		if esforco == "" {
			return nil
		}
		x, err := st.GetSession(ctx, sessionID)
		if err != nil {
			return err
		}
		d, err := ciclo.PastaDoEsforco(x.Folder, dir, esforco)
		if err != nil {
			return err
		}
		_, _, err = ciclo.Coordenar(d, linha, time.Now())
		return err
	})
	if n, err := fila.ResetPending(context.Background()); err != nil {
		log.Fatalf("podiumd: fila: %v", err)
	} else if n > 0 {
		log.Printf("podiumd: fila: %d pedido(s) pendente(s) do início anterior fechados como cancelados (daemon_reiniciou; a sessão retomada os repete)", n)
	}
	hs, err := hook.ListenGate(sock, func(id string, e status.Event) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		mgr.Apply(ctx, id, e)
	}, fila)
	if err != nil {
		log.Fatalf("podiumd: %v", err)
	}
	defer hs.Close()
	hs.SetPosTool(func(id string) string { // plano 64: aviso de rotação entregue no meio do turno
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return mgr.AvisoPosTool(ctx, id)
	})
	hs.SetPosToolConfirma(func(id string) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		mgr.ConfirmarAvisoPosTool(ctx, id)
	})
	saudeHooks := hs.Saude
	hooksSaude.Store(&saudeHooks)

	restored, errs := mgr.RestoreOnStart(context.Background())
	mgr.RetomarVigiasCI(context.Background()) // plano 109: vigias de CI pendentes voltam depois do reinício
	for _, e := range errs {
		log.Printf("podiumd: não voltou após reinício: %v", e)
	}
	log.Printf("podiumd: %d sessão(ões) retomada(s) com resume", restored)
	if n := mgr.LiberarRetidosDaPartida(context.Background()); n > 0 { // plano 75: o que o dreno segurou antes do reinício sai agora, na ordem
		log.Printf("podiumd: %d mensagem(ns) retida(s) pelo dreno entregue(s)", n)
	}

	cctx, cstop := context.WithCancel(context.Background())
	defer cstop()
	backupVigia := novoVigiaBackup(st) // plano 51: backup diário do mesa.db
	// Plano 63: funcionários (script + agenda); plano 65: rotas HTTP e eventos WS (o funcSvc nasce antes do manager, plano 69).
	// Plano 66 (I6): o push nasce ANTES do Reconciliar, senão o aviso de execução perdida na subida cai em pushFunc nil e some.
	chaves, err := push.LoadOrCreateKeys(dir)
	if err != nil {
		log.Fatalf("podiumd: chaves VAPID: %v", err)
	}
	pushSvc := push.New(st.DB(), chaves, push.Options{})
	defer pushSvc.Close()
	pushFunc.Store(pushSvc)
	funcSvc.SetBase(cctx) // antes do Reconciliar: o que ele dispara precisa morrer com o daemon
	if err := funcSvc.Reconciliar(cctx); err != nil {
		log.Printf("podiumd: funcionários: reconciliar: %v", err)
	}
	// Impede o repouso do Mac enquanto houver sessão ativa (plano 10).
	repouso := &awake.Keeper{
		Grace: time.Minute,
		Active: func(ctx context.Context) (int, error) {
			l, err := mgr.List(ctx, session.Filter{Status: map[string]bool{"ativa": true}})
			// Plano 66: funcionário rodando (ou com execução em até 2 min) também segura o Mac acordado.
			f, _ := funcSvc.Ocupantes(ctx)
			return len(l) + f, err
		},
		Start: func() (awake.Proc, error) { return awake.StartCaffeinate(os.Getpid()) },
		// Plano 217: ajuste "sistema.repouso_automatico" (padrão ligado). Falha ao ler o ajuste mantém ligado: o comportamento de sempre.
		Enabled: func(ctx context.Context) bool {
			c, err := ajusteSvc.Config(ctx, "")
			if err != nil {
				return true
			}
			v, ok := c.Valores["sistema.repouso_automatico"].Valor.(bool)
			return !ok || v
		},
	}
	// Plano 32: chave "Tela acesa" (caffeinate -d próprio, à parte do repouso automático acima). O desejo do dono
	// fica no SQLite; se estava ligada, religa agora. Falha ao ler o banco não impede o daemon de subir.
	tela := &awake.Tela{
		Store: awake.MetaStore{DB: st},
		Start: func() (awake.ProcVivo, error) { return awake.StartTela(os.Getpid()) },
	}
	if err := tela.Init(context.Background()); err != nil {
		log.Printf("podiumd: chave Tela acesa: não li o estado salvo: %v", err)
	}
	// Plano 27: cópias de arquivos arrastados para o chat; some o que passa de 24 h (ao iniciar e de hora em hora).
	anexosDir := filepath.Join(dir, "anexos")

	// Plano 09: dispositivos, push e cliente web na borda do servidor (nada abre porta: o remoto é o tailscale serve).
	evCh, evStop := mgr.Events()
	defer evStop()
	rm := novoRemoto(dir, token, addr, st.DB(), pushSvc)
	// Plano 28: o canal de hooks é a base do status e dos avisos; se o vigia não conseguir recriar o socket, o dono é avisado por push.
	hs.OnSaude(func(ok bool) {
		if !ok {
			pushSvc.Notify(push.HooksCaidos, "hooks-caidos-"+time.Now().UTC().Format(time.RFC3339))
		}
	})
	// plano 181: deploy como ação (trava por alvo, autorização por sessão, saúde); só o dono dispara, nada roda sozinho sem autorização
	deploySvc, err := deploy.New(deploy.Options{Dir: filepath.Join(dir, "deploy"), Sessoes: mgr.DeployFonte()})
	if err != nil {
		log.Fatalf("podiumd: deploy: %v", err)
	}
	mgr.AoEncerrar(deploySvc.SessaoEncerrada)
	monitor, iniciadoEm := versao.NovoMonitor(), time.Now().UTC()
	saude := func() api.Saude {
		out := montarSaude(hs.Saude(), monitor, iniciadoEm, mgr, backupVigia.Saude())
		sctx, scancel := context.WithTimeout(context.Background(), 2*time.Second) // I6: health não pode travar atrás do SQLite
		f := funcSvc.Saude(sctx)                                                  // plano 66
		scancel()
		out.Funcionarios = &f
		return out
	}
	vigia.Saude = saude
	// Serviços em segundo plano (fiacao.go): mesma ordem de início de antes; a parada é o cancelamento de cctx.
	esperarServicos := iniciarServicos(cctx, []Servico{
		{Nome: "vigia de filha parada", Run: func(ctx context.Context) { mgr.RunStallWatcher(ctx, 30*time.Second) }},    // plano 21
		{Nome: "limpeza de worktrees", Run: func(ctx context.Context) { mgr.RunLimpezaWorktrees(ctx, 10*time.Minute) }}, // plano 63
		{Nome: "backup", Run: func(ctx context.Context) { backupVigia.Rodar(ctx, intervaloBackup) }},
		{Nome: "custo", Run: func(ctx context.Context) { cus.Rodar(ctx, mgr, accSvc) }},
		{Nome: "funcionários", Aguardar: true, Run: funcSvc.Run},                                       // mata os scripts que ainda rodam antes de sair
		{Nome: "reinício ocioso", Run: func(ctx context.Context) { vigia.Rodar(ctx, 30*time.Second) }}, // plano 93
		{Nome: "repouso", Run: func(ctx context.Context) { repouso.Run(ctx, 15*time.Second) }},
		{Nome: "tela acesa", Run: func(ctx context.Context) { tela.Run(ctx, 15*time.Second) }},
		{Nome: "anexos", Run: func(ctx context.Context) { limparAnexos(ctx, anexosDir) }},
		{Nome: "push", Run: func(ctx context.Context) {
			pushSvc.Escutar(ctx, evCh, func(id string) bool {
				s, err := mgr.Get(context.Background(), id)
				return err == nil && s.ParentID != nil && !s.Orphan
			})
		}},
		{Nome: "pós-subida", Run: vigia.PosSubida},                                                         // plano 75: confere hooks_ok e versão após reinício por dreno
		{Nome: "deploy automático", Run: func(ctx context.Context) { deploySvc.Vigiar(ctx, time.Minute) }}, // plano 181: só sessões autorizadas
	}, nil)
	pedidosSvc := pedidos.New(st, pedidos.Options{PR: mgr.PRDaSessao, Rodando: func() string { return monitor.Rodando.Revisao }}) // plano 178
	rotas := depsRotas{pedidosSvc: pedidosSvc, cus: cus, funcSvc: funcSvc, tela: tela, repouso: repouso, mgr: mgr, db: st.DB(), vigia: vigia, autoSvc: autoSvc, ajusteSvc: ajusteSvc, cicloSvc: cicloSvc,
		accSvc: accSvc, fila: fila, pushSvc: pushSvc, addr: addr, credsDir: credenciaisDir(), previas: previas, st: st, deploy: deploySvc}

	srv := listen(addr, server.New(mgr, server.Options{Token: token, MountRemote: montarRemoto(rm), Edge: rm.Edge,
		Contas: accSvc.List, ContaLivre: accSvc.Livre, // plano 259: conta da executora = a da mãe, salvo se cheia
		Saude: saude,
		OnReport: func(ctx context.Context, id string, r api.ReportRequest) {
			cicloSvc.AoReportar(ctx, id, r.Concluida, r.PR)
			cicloSvc.AoRelato(ctx, id, r)   // plano 91.10: ESTADO.md e gatilhos de decisão
			cicloSvc.AoConcluir(ctx, id, r) // plano 94: confere o "Pronto quando" mecânico (segundo plano; falha só avisa a mãe)
		},
		MountExtra:    montar(montadoresExtra(rotas)),
		AnexosDir:     anexosDir,
		MountQueue:    montar(montadoresFila(rotas)),
		MountAccounts: func(mux *http.ServeMux) { accounts.RegisterRoutes(mux, accSvc) },
		Auth: func(next http.Handler) http.Handler {
			return ajuste.EspelharLegado(ajusteSvc, orchestrator.Guard(token, scopes, mgr, next)) // plano 210: rotas antigas espelham no ajuste
		}}).Handler())
	cicloSvc.RetomarGatilhos(context.Background()) // plano 20: a fila de gatilhos pendentes sobrevive ao reinício
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-stop
		log.Printf("podiumd: encerrando (as sessões vivas voltam no próximo início)")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("podiumd %s ouvindo em %s", api.Version, addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("podiumd: %v", err)
	}
	cstop()
	previas.Fechar()  // plano 180: as prévias dos worktrees caem junto (grupo de processos pelo PID salvo)
	esperarServicos() // mata os scripts de funcionários que ainda rodam (o grupo de processos inteiro) antes de sair
	repouso.Close()
	tela.Close()
	accSvc.Logins.CancelarTodos() // login pela metade não sobrevive ao daemon (o processo morreria sem dono)
	mgr.Shutdown()
	_ = st.SetMeta(context.Background(), "last_shutdown", store.Now())
}

// limparAnexos apaga as cópias de anexos com mais de 24 h (nunca segue link simbólico; ver anexo.Limpar).
func limparAnexos(ctx context.Context, dir string) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if n, err := anexo.Limpar(dir, anexo.Validade, time.Now()); err != nil {
			log.Printf("podiumd: limpeza de anexos: %v", err)
		} else if n > 0 {
			log.Printf("podiumd: limpeza de anexos: %d arquivo(s) com mais de 24 h removidos", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// chatAsker liga o ChatRunner à fila, que só existe depois do Manager (ele publica os eventos dela).
type chatAsker func() *queue.Service

func (f chatAsker) Ask(ctx context.Context, sessionID string, r queue.Request) (api.QueueItem, func(context.Context) queue.Answer, error) {
	return f().Ask(ctx, sessionID, r)
}

// autoCiclo adapta o motor das automações à interface que o ciclo usa (o pacote automacao importa o ciclo: a ligação é aqui).
type autoCiclo struct{ *automacao.Service }

func (a autoCiclo) Decidir(ctx context.Context, tipo, sessao, alvo, esforco, porque string) (string, error) {
	d, err := a.Service.Decidir(ctx, automacao.Pedido{Tipo: tipo, Sessao: sessao, Alvo: alvo, Esforco: esforco, Porque: porque})
	return string(d), err
}

// Perguntar e DefinirPref (plano 73): o cartão "mergear lote" é pergunta avulsa (aprovar não vira preferência) e o daemon muda a
// preferência sozinho depois de 3 lotes limpos.
func (a autoCiclo) Perguntar(ctx context.Context, tipo, sessao, alvo, esforco, porque, preview string) error {
	_, err := a.Service.Decidir(ctx, automacao.Pedido{Tipo: tipo, Sessao: sessao, Alvo: alvo, Esforco: esforco, Porque: porque, Unica: true, Preview: preview})
	return err
}

func (a autoCiclo) DefinirPref(ctx context.Context, tipo, valor string) error {
	return a.Service.Definir(ctx, map[string]string{tipo: valor})
}

// credenciaisDir é onde o cartão de credencial grava (~/.config/credenciais, a convenção do dono; fora de qualquer repositório).
// PODIUM_CREDENCIAIS_DIR troca a pasta (testes de ponta a ponta com HOME temporário).
func credenciaisDir() string {
	if d := os.Getenv("PODIUM_CREDENCIAIS_DIR"); d != "" {
		return d
	}
	return expandHome("~/.config/credenciais")
}

// novoVigia liga o reinício quando ocioso (plano 93): compara o binário rodando com o instalado e conta as sessões em turno.
// O encerramento é o SIGTERM para si mesmo, o mesmo caminho limpo do launchctl: as sessões vivas voltam com resume no início seguinte.
func novoVigia(mgr *session.Manager, motor reinicio.Motor, meta reinicio.Meta) *reinicio.Vigia {
	v := &reinicio.Vigia{Motor: motor, Binario: semBinario{}, Dreno: mgr, Meta: meta, Avisar: mgr.AvisarOrquestradoras,
		Estado: func(ctx context.Context) (reinicio.Estado, error) {
			l, err := mgr.List(ctx, session.Filter{})
			if err != nil {
				return reinicio.Estado{}, err
			}
			var e reinicio.Estado
			for _, x := range l {
				switch x.Status {
				case api.StatusAtiva:
					e.Ativas++
					if x.Orchestrator && mgr.EsperandoFilhas(x.ID, 5*time.Second) { // plano 75: parada no esperar_filhas = entre turnos
						e.Esperando++
					}
				case api.StatusPrecisaVoce:
					e.PrecisaVoce++
				}
				if e.Viva == "" {
					e.Viva = x.ID
				}
			}
			return e, nil
		},
		Sair: func() { _ = syscall.Kill(os.Getpid(), syscall.SIGTERM) }}
	exe, err := os.Executable()
	if err == nil {
		if r, e2 := filepath.EvalSymlinks(exe); e2 == nil {
			exe = r
		}
		var b *reinicio.Binario
		if b, err = reinicio.NovoBinario(exe); err == nil {
			v.Binario = b
			v.Voltar = reinicio.VoltarAoAnterior(exe)
		}
	}
	if err != nil {
		log.Printf("podiumd: reinício pendente indisponível (não li o binário): %v", err)
	}
	return v
}

// semBinario nunca acusa reinício pendente (não foi possível ler o executável).
type semBinario struct{}

func (semBinario) Pendente() bool { return false }

// sessoesFuncionario liga a conversa dos funcionários (plano 69) ao session.Manager. O manager nasce depois do Service: por isso o ponteiro
// vem de uma função.
type sessoesFuncionario struct{ mgr func() *session.Manager }

func (a sessoesFuncionario) m() (*session.Manager, error) {
	if m := a.mgr(); m != nil {
		return m, nil
	}
	return nil, errors.New("daemon ainda iniciando")
}

func (a sessoesFuncionario) Criar(ctx context.Context, req api.CreateSessionRequest) (string, error) {
	m, err := a.m()
	if err != nil {
		return "", err
	}
	x, _, err := m.Create(ctx, req, "", "")
	return x.ID, err
}

func (a sessoesFuncionario) Historico(ctx context.Context, id string) ([]api.ChatEvent, error) {
	m, err := a.m()
	if err != nil {
		return nil, err
	}
	return m.ChatHistory(ctx, id)
}

func (a sessoesFuncionario) HistoricoEncerrado(ctx context.Context, id string) ([]api.ChatEvent, error) {
	m, err := a.m()
	if err != nil {
		return nil, err
	}
	return m.ChatHistoryEnded(ctx, id)
}

func (a sessoesFuncionario) Viva(ctx context.Context, id string) (bool, error) {
	m, err := a.m()
	if err != nil {
		return false, err
	}
	x, err := m.Get(ctx, id)
	if errors.Is(err, session.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return x.EndedAt == nil, nil
}

func (a sessoesFuncionario) Encerrar(ctx context.Context, id string) error {
	m, err := a.m()
	if err != nil {
		return err
	}
	return m.EncerrarPorAutomacao(ctx, id)
}
