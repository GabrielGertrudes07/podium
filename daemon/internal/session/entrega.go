package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 195, "pronto de verdade": antes de encerrar a executora que reportou concluida=true, o daemon confere por script (sem LLM, diferente
// da decisora conferir_entrega): (1) há commit ou diff novo em relação à base; (2) o PR citado no relato existe e o head dele é o commit local;
// (3) o "Resultado" do plano foi preenchido; (4) o comando rápido do projeto ([verificacao] rapido no worktree.toml) sai com 0.
// Faltou algo: não encerra e devolve à executora uma mensagem curta, no máximo MaxDevolucoesEntrega vezes; na seguinte avisa a mãe e
// deixa a sessão viva (a mãe decide). Desligável por projeto (conferir = false). Nada roda em shell: git, gh e o comando rápido vão como argv.

// MaxDevolucoesEntrega é quantas vezes a mesma executora é devolvida antes de a mãe ser avisada.
const MaxDevolucoesEntrega = 2

const (
	timeoutCmdEntrega   = 30 * time.Second // git e gh
	timeoutRapidoPadrao = 5 * time.Minute  // comando rápido do projeto
	maxSaidaEntrega     = 400
)

// trilhoEntrega é o estado em memória da conferência de uma executora. Perder no reinício só devolve o contador a zero (no máximo 2 devoluções a mais).
type trilhoEntrega struct {
	devolucoes int
	parada     string // a parada (StoppedAt) já tratada: o relógio e a varredura não conferem nem devolvem duas vezes a mesma
	escalou    bool
	rodando    bool // uma conferência desta executora em andamento: a outra chamada (relógio e varredura) espera o resultado dela
}

type entregaEstado struct {
	mu sync.Mutex
	m  map[string]*trilhoEntrega
}

func (e *entregaEstado) get(id string) *trilhoEntrega {
	if e.m == nil {
		e.m = map[string]*trilhoEntrega{}
	}
	t := e.m[id]
	if t == nil {
		t = &trilhoEntrega{}
		e.m[id] = t
	}
	return t
}

// rodarEntrega roda argv em dir sem shell, com teto de tempo e saída limitada. codigo = -1 quando não chegou a sair (timeout, binário ausente).
func rodarEntrega(ctx context.Context, dir string, argv []string) (string, int, error) {
	if len(argv) == 0 {
		return "", -1, errors.New("comando vazio")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	// grupo próprio: no timeout/cancelamento morre o grupo inteiro (o comando rápido da executora pode ter netos), e o WaitDelay
	// impede que um neto que ainda segura o pipe prenda a conferência depois disso (plano 253, correção do 195)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	out := buf.String()
	if err == nil {
		return out, 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out, ee.ExitCode(), nil
	}
	return out, -1, err
}

func cortaRabo(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > n {
		return "…" + string(r[len(r)-n:])
	}
	return s
}

func (m *Manager) entregaRodar() ciclo.Rodar {
	if m.opt.EntregaRodar != nil {
		return m.opt.EntregaRodar
	}
	return rodarEntrega
}

// baseDaEntrega devolve a referência da base do worktree: origin/HEAD, senão origin/main, main, origin/master, master ("" = não achou).
func (m *Manager) baseDaEntrega(ctx context.Context, dir string) string {
	run := m.entregaRodar()
	if out, c, err := run(ctx, dir, []string{"git", "symbolic-ref", "--short", "refs/remotes/origin/HEAD"}); err == nil && c == 0 && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	for _, ref := range []string{"origin/main", "main", "origin/master", "master"} {
		if _, c, err := run(ctx, dir, []string{"git", "rev-parse", "--verify", "--quiet", ref}); err == nil && c == 0 {
			return ref
		}
	}
	return ""
}

// conferirEntrega devolve o que falta na entrega da executora x (vazio = tudo certo). rel é o relato concluida=true (PR citado), se o daemon o tem.
// O que não dá para verificar (sem base, gh fora do ar) não conta como falta.
func (m *Manager) conferirEntrega(ctx context.Context, x store.Session, rel api.ReportRequest, cfg VerificacaoConfig, resultadoOK bool) []string {
	var faltas []string
	run := m.entregaRodar()
	git := func(args ...string) (string, int, error) {
		cctx, cancel := context.WithTimeout(ctx, timeoutCmdEntrega)
		defer cancel()
		return run(cctx, x.Folder, append([]string{"git"}, args...))
	}
	// 1) diff ou commit novo em relação à base
	if base := m.baseDaEntrega(ctx, x.Folder); base != "" {
		ahead, c1, e1 := git("rev-list", "--count", base+"..HEAD")
		sujo, c2, e2 := git("status", "--porcelain")
		if e1 == nil && e2 == nil && c1 == 0 && c2 == 0 && strings.TrimSpace(ahead) == "0" && strings.TrimSpace(sujo) == "" {
			faltas = append(faltas, "sem commit nem diff novo em relação a "+base+" (o worktree está igual à base)")
		}
	}
	// 2) o PR citado existe e o head dele é o commit local
	if n := numeroPR(rel.PR); n > 0 {
		cctx, cancel := context.WithTimeout(ctx, timeoutCmdEntrega)
		out, c, err := run(cctx, x.Folder, []string{"gh", "pr", "view", fmt.Sprint(n), "--json", "headRefOid", "-q", ".headRefOid"})
		cancel()
		head := strings.TrimSpace(out)
		switch {
		case err != nil: // gh ausente ou sem resposta: não dá para saber, não devolve
			log.Printf("podiumd: conferência de entrega da sessão %s: gh indisponível: %v", x.ID, err)
		case c != 0 && (strings.Contains(out, "Could not resolve") || strings.Contains(strings.ToLower(out), "no pull requests found")):
			faltas = append(faltas, fmt.Sprintf("o PR #%d citado no relato não existe", n))
		case c != 0:
			log.Printf("podiumd: conferência de entrega da sessão %s: gh saiu com %d", x.ID, c)
		default:
			local, lc, lerr := git("rev-parse", "HEAD")
			local = strings.TrimSpace(local)
			if lerr == nil && lc == 0 && local != "" && head != "" && head != local {
				faltas = append(faltas, fmt.Sprintf("o head do PR #%d (%.8s) não é o commit local (%.8s): falta git push?", n, head, local))
			}
		}
	}
	// 3) Resultado do plano
	if !resultadoOK {
		faltas = append(faltas, `a seção "Resultado" do plano não foi preenchida`)
	}
	// 4) comando rápido do projeto
	if argv := strings.Fields(cfg.Rapido); len(argv) > 0 {
		tmax := m.opt.EntregaTimeout
		if tmax <= 0 {
			tmax = timeoutRapidoPadrao
		}
		cctx, cancel := context.WithTimeout(ctx, tmax)
		out, c, err := run(cctx, x.Folder, argv)
		estourou := cctx.Err() != nil
		cancel()
		switch {
		case estourou:
			faltas = append(faltas, fmt.Sprintf("o comando rápido %q passou de %s", cfg.Rapido, tmax))
		case err != nil:
			faltas = append(faltas, fmt.Sprintf("o comando rápido %q não rodou: %v", cfg.Rapido, err))
		case c != 0:
			faltas = append(faltas, fmt.Sprintf("o comando rápido %q saiu com código %d: %s", cfg.Rapido, c, cortaRabo(out, maxSaidaEntrega)))
		}
	}
	return faltas
}

// conferirAntesDeEncerrar roda na hora de encerrar a executora que concluiu. Devolve true quando NÃO se deve encerrar agora (devolveu à
// executora, ou já escalou à mãe). since identifica a parada. A conferência só vale para executora de plano (ResultadoPlano aplica) com a opção ligada.
func (m *Manager) conferirAntesDeEncerrar(ctx context.Context, x store.Session, since string) bool {
	if m.opt.ResultadoPlano == nil {
		return false
	}
	resultadoOK, aplica := m.opt.ResultadoPlano(ctx, x.ID)
	if !aplica {
		return false
	}
	cfg := LerVerificacao(x.Folder)
	if !cfg.Conferir {
		return false
	}
	m.entrega.mu.Lock()
	t := m.entrega.get(x.ID)
	if t.parada == since && (t.escalou || t.devolucoes > 0) {
		m.entrega.mu.Unlock()
		return true // esta parada já foi tratada (devolvida ou escalada)
	}
	if t.rodando {
		m.entrega.mu.Unlock()
		return true
	}
	t.rodando = true
	m.entrega.mu.Unlock()

	var rel api.ReportRequest
	if v, ok := m.relatoFinal.Load(x.ID); ok {
		rel = v.(api.ReportRequest)
	}
	faltas := m.conferirEntrega(ctx, x, rel, cfg, resultadoOK)

	m.entrega.mu.Lock()
	defer m.entrega.mu.Unlock()
	t = m.entrega.get(x.ID)
	t.rodando = false
	if len(faltas) == 0 {
		return false
	}
	if t.devolucoes < MaxDevolucoesEntrega {
		t.devolucoes++
		t.parada = since
		texto := fmt.Sprintf("[Podium] Conferência de entrega (devolução %d/%d): ainda não está pronto. Falta: %s. Corrija e chame reportar_status com concluida=true de novo.",
			t.devolucoes, MaxDevolucoesEntrega, strings.Join(faltas, "; "))
		_ = m.st.AddEvent(ctx, x.ID, "entrega_devolvida", mustJSON(map[string]any{"n": t.devolucoes, "faltas": faltas}), store.Now())
		go func() { // fora da trava: o envio pode esperar o terminal
			sctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			envia := m.opt.EntregaEnviar
			if envia == nil {
				envia = m.Input
			}
			if err := envia(sctx, x.ID, texto); err != nil {
				log.Printf("podiumd: devolução da entrega da sessão %s não chegou: %v", x.ID, err)
				m.entrega.mu.Lock() // não contou: a próxima varredura tenta de novo
				if t := m.entrega.get(x.ID); t.devolucoes > 0 {
					t.devolucoes--
					t.parada = ""
				}
				m.entrega.mu.Unlock()
			}
		}()
		return true
	}
	t.escalou, t.parada = true, since
	_ = m.st.AddEvent(ctx, x.ID, "entrega_escalada", mustJSON(map[string]any{"faltas": faltas}), store.Now())
	m.escalarEntrega(ctx, x, since)
	return true
}

// escalarEntrega avisa a mãe que a executora não fechou a entrega depois das devoluções. O motivo é texto do daemon (fixo): o que falta
// está no evento entrega_escalada da sessão. Sai como parada longa (child_stalled), que acorda a mãe; o relato de PR pronto é descartado
// para o aviso não ser só registrado.
func (m *Manager) escalarEntrega(ctx context.Context, x store.Session, since string) {
	if x.ParentID == nil {
		return
	}
	m.prRelato.Delete(x.ID)
	ev := api.ChildEvent{Kind: store.ChildStalled, ChildID: x.ID, Title: x.Title, From: api.StatusParada, To: api.StatusParada,
		StoppedReason: fmt.Sprintf("a conferência de entrega falhou %d vezes: sessão mantida viva (veja os eventos entrega_devolvida e entrega_escalada)", MaxDevolucoesEntrega+1),
		At:            store.Now()}
	if evID, novo := m.gravarAviso(ctx, *x.ParentID, ev, "entrega:"+x.ID+":"+since); novo {
		m.enfileirarAviso(ctx, *x.ParentID, evID, ev, false)
	}
}

// LigarEntrega liga, depois de New e antes de servir, a conferência de entrega (plano 195): fn diz se o "Resultado" do plano da executora foi
// preenchido (aplica=false: não é executora de plano). Sem isto a conferência fica desligada.
func (m *Manager) LigarEntrega(fn func(ctx context.Context, id string) (preenchido, aplica bool)) {
	m.opt.ResultadoPlano = fn
}
