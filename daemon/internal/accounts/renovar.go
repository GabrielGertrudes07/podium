package accounts

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/agentbin"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// renovarIntervaloPadrao é o mínimo entre duas tentativas de renovar o login da mesma conta (trava do dono: no máximo 1 vez por conta a cada
// 6 h). Com o token de acesso durando ~8 h, conta parada renova no máximo ~4 vezes por dia; renovação que falhou espera as 6 h (a tela pede
// login de novo nesse meio tempo).
const renovarIntervaloPadrao = 6 * time.Hour

// Renovador renova o token de acesso vencido de uma conta Claude (plano 72). O token de acesso dura ~8 h e só o claude o renova, usando
// o refresh token, quando faz uma chamada; conta parada fica com o token vencido e a cota sem leitura. O daemon nunca usa nem grava o
// refresh token: ele roda o próprio claude da conta com um pedido mínimo (`claude -p`, Haiku, sem ferramentas, sem MCP, sem
// configurações do usuário, sem gravar sessão), e é o claude quem renova e grava no Keychain, como faria numa sessão normal. Custa uma
// chamada mínima ao Haiku (medido: US$ 0,00014, ~4 s), no máximo uma por conta a cada Intervalo (6 h), e só quando a cota é lida com o
// token vencido.
type Renovador struct {
	Bin       string        // caminho do claude (vazio: agentbin.Resolve, o mesmo do launcher)
	Timeout   time.Duration // teto de uma renovação (padrão 60 s)
	Intervalo time.Duration // mínimo entre tentativas na mesma conta (padrão renovarIntervaloPadrao)
	// Run roda a renovação na pasta da conta (vazio = pasta padrão). nil = o claude de verdade; os testes trocam.
	Run func(ctx context.Context, configDir string) error
	Now func() time.Time

	mu     sync.Mutex
	contas map[string]*renovacao
	wg     sync.WaitGroup
}

type renovacao struct {
	emCurso bool
	ultima  time.Time
}

func (r *Renovador) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Pedir começa a renovação da conta em segundo plano, se não há uma em curso e a última tentativa foi há mais de Intervalo. depois roda
// ao fim (deu certo ou não): quem chama libera o recuo da cota, e a leitura seguinte relê o Keychain. true = começou agora.
func (r *Renovador) Pedir(account, configDir string, depois func()) bool {
	intervalo := r.Intervalo
	if intervalo <= 0 {
		intervalo = renovarIntervaloPadrao
	}
	r.mu.Lock()
	if r.contas == nil {
		r.contas = map[string]*renovacao{}
	}
	c := r.contas[account]
	if c == nil {
		c = &renovacao{}
		r.contas[account] = c
	}
	agora := r.now()
	if c.emCurso || (!c.ultima.IsZero() && agora.Sub(c.ultima) < intervalo) {
		r.mu.Unlock()
		return false
	}
	c.emCurso, c.ultima = true, agora
	r.wg.Add(1)
	r.mu.Unlock()
	go func() {
		defer r.wg.Done()
		to := r.Timeout
		if to <= 0 {
			to = 60 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), to)
		run := r.Run
		if run == nil {
			run = r.rodarClaude
		}
		err := run(ctx, configDir)
		cancel()
		if err != nil {
			log.Printf("podiumd: conta %s: a renovação automática do login não terminou bem (%v; a cota relê o Keychain mesmo assim)", account, err)
		}
		r.mu.Lock()
		c.emCurso = false
		r.mu.Unlock()
		if depois != nil {
			depois()
		}
	}()
	return true
}

// EmCurso diz se há uma renovação rodando para a conta.
func (r *Renovador) EmCurso(account string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.contas[account]
	return c != nil && c.emCurso
}

// Esperar aguarda as renovações em curso (testes e encerramento).
func (r *Renovador) Esperar() { r.wg.Wait() }

// rodarClaude é a renovação de verdade. A saída é descartada (não tem segredo, mas também não tem uso); o resultado que vale é o Keychain,
// relido na leitura seguinte da cota: o claude renova o token antes da chamada, então mesmo uma chamada recusada (cota esgotada) renova.
func (r *Renovador) rodarClaude(ctx context.Context, configDir string) error {
	bin, err := agentbin.Resolve("claude", r.Bin)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "podium-renova-") // pasta vazia: nada de CLAUDE.md nem configuração de projeto
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, bin, "-p", "--model", "haiku", "--output-format", "json", "--no-session-persistence",
		"--tools", "", "--strict-mcp-config", "--setting-sources", "", "--disable-slash-commands", "--system-prompt", "Responda apenas: ok.")
	cmd.Dir = dir
	cmd.Env = ambienteDoAgente(os.Environ(), api.ProviderAnthropic, configDir)
	cmd.Stdin = strings.NewReader("ok")
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	cmd.WaitDelay = 2 * time.Second
	return cmd.Run()
}

// ambienteDoAgente tira do ambiente do daemon o que ligaria o agente a outra conta ou a uma chave de API (CLAUDE_*, ANTHROPIC_*,
// CODEX_HOME, OPENAI_*, PODIUM_*) e fixa a pasta da conta. Pasta vazia = pasta padrão: sem a variável (o claude só acha o login do
// padrão com CLAUDE_CONFIG_DIR ausente).
func ambienteDoAgente(base []string, provider, dir string) []string {
	out := make([]string, 0, len(base)+1)
	for _, e := range base {
		k, _, _ := strings.Cut(e, "=")
		if strings.HasPrefix(k, "CLAUDE_") || strings.HasPrefix(k, "ANTHROPIC_") || strings.HasPrefix(k, "PODIUM_") ||
			strings.HasPrefix(k, "OPENAI_") || strings.HasPrefix(k, "XPC_") || k == "CODEX_HOME" {
			continue
		}
		out = append(out, e)
	}
	if dir != "" {
		if provider == api.ProviderOpenAI {
			out = append(out, "CODEX_HOME="+dir)
		} else {
			out = append(out, "CLAUDE_CONFIG_DIR="+dir)
		}
	}
	return out
}
