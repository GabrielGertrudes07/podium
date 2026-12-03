// Package preview sobe o app de um worktree ("Rodar", plano 180): o comando do [run] do .podium/worktree.toml roda no
// worktree, numa porta livre, ouvindo só em 127.0.0.1; o PID fica salvo em disco e o grupo de processos inteiro cai quando a
// sessão encerra, quando o dono manda parar e quando o daemon desliga. Nunca se mata por nome (pkill/killall): só pelo PID salvo.
package preview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Host é o único endereço em que a prévia é procurada e anunciada. O daemon nunca monta URL com outro.
const Host = "127.0.0.1"

// Erros que a API traduz para resposta ao dono.
var (
	ErrLimite        = errors.New("limite de prévias simultâneas atingido")
	ErrPortaOcupada  = errors.New("porta ocupada")
	ErrSemComando    = errors.New("comando vazio")
	ErrNaoEncontrada = errors.New("não há prévia rodando nesta sessão")
)

// FalhaError é a prévia que não subiu: morreu no início ou estourou o tempo. Log é o fim da saída do processo.
type FalhaError struct {
	Motivo string
	Log    string
}

func (e *FalhaError) Error() string {
	if e.Log == "" {
		return e.Motivo
	}
	return e.Motivo + "\n" + e.Log
}

// Config é o que o [run] pede.
type Config struct {
	Comando  string // sh -c, no Dir
	Porta    int    // 0 = porta livre escolhida pelo daemon
	Variavel string // variável de ambiente da porta (padrão PORT)
}

// Previa é uma prévia rodando (ou a última que parou, com o fim do log).
type Previa struct {
	SessionID string
	URL       string
	Porta     int
	PID       int
	Comando   string
	Desde     time.Time
	Log       string // fim da saída; ao vivo enquanto roda
}

// Opcoes ajusta o gerente (zero = padrões).
type Opcoes struct {
	Dir         string        // onde ficam os PIDs salvos (obrigatório); uma pasta por daemon
	Max         int           // prévias simultâneas (padrão 3: cada dev server come RAM)
	Subida      time.Duration // quanto esperar a porta abrir (padrão 60 s)
	Graca       time.Duration // SIGTERM → SIGKILL (padrão 3 s)
	LogMax      int           // bytes do fim do log guardados (padrão 4 KiB)
	EnvProibido []string      // prefixos de variáveis que o filho não herda (padrão PODIUM_, XPC_)
}

// Gerente guarda as prévias vivas. Seguro para uso concorrente.
type Gerente struct {
	opt     Opcoes
	mu      sync.Mutex
	vivas   map[string]*proc
	paradas map[string]Previa // última prévia de cada sessão que morreu sozinha (para mostrar o fim do log)
	fechado bool
}

type proc struct {
	Previa
	cmd    *exec.Cmd
	log    *cauda
	done   chan struct{} // fecha quando o processo foi recolhido (Wait)
	pronto chan struct{} // fecha quando a subida terminou (porta aberta ou falha)
	// iniciado fecha quando o processo existe (PID e cmd preenchidos) ou a reserva foi desfeita; Parar/Fechar esperam por ele
	iniciado chan struct{}
	erro     error // por que a subida falhou; escrito antes de fechar pronto
}

// Novo cria o gerente e recolhe as prévias órfãs de um daemon anterior (PID salvo, mesmo processo).
func Novo(opt Opcoes) (*Gerente, error) {
	if opt.Dir == "" {
		return nil, errors.New("preview: Dir é obrigatório")
	}
	if opt.Max <= 0 {
		opt.Max = 3
	}
	if opt.Subida <= 0 {
		opt.Subida = 60 * time.Second
	}
	if opt.Graca <= 0 {
		opt.Graca = 3 * time.Second
	}
	if opt.LogMax <= 0 {
		opt.LogMax = 4 << 10
	}
	if opt.EnvProibido == nil {
		opt.EnvProibido = []string{"PODIUM_", "XPC_"}
	}
	if err := os.MkdirAll(opt.Dir, 0o700); err != nil {
		return nil, err
	}
	g := &Gerente{opt: opt, vivas: map[string]*proc{}, paradas: map[string]Previa{}}
	g.recolherOrfas()
	return g, nil
}

// Subir roda cfg em dir para a sessão. Já rodando: devolve a que existe (idempotente). Bloqueia até a porta abrir, o processo
// morrer ou o tempo acabar; nos dois últimos casos devolve *FalhaError com o fim do log.
func (g *Gerente) Subir(ctx context.Context, sessionID, dir string, cfg Config) (Previa, error) {
	if strings.TrimSpace(cfg.Comando) == "" {
		return Previa{}, ErrSemComando
	}
	if cfg.Variavel == "" {
		cfg.Variavel = "PORT"
	}
	// Reserva a vaga no lock (limite, idempotência, fechado) e faz o trabalho lento (porta, fork, ps) fora dele: Consultar, Ativas e
	// Parar de outras sessões não esperam o ps. Quem chega para a mesma sessão enquanto isso espera o pronto da reserva.
	p := &proc{done: make(chan struct{}), pronto: make(chan struct{}), iniciado: make(chan struct{})}
	g.mu.Lock()
	if g.fechado {
		g.mu.Unlock()
		return Previa{}, errors.New("daemon desligando")
	}
	if outra, ok := g.vivas[sessionID]; ok {
		g.mu.Unlock()
		select { // outra chamada ainda está subindo esta prévia: espera o resultado dela
		case <-outra.pronto:
		case <-ctx.Done():
			return Previa{}, ctx.Err()
		}
		if outra.erro != nil {
			return Previa{}, outra.erro
		}
		select {
		case <-outra.done:
			return Previa{}, &FalhaError{Motivo: "a prévia terminou logo após subir", Log: outra.log.String()}
		default:
			return outra.snapshot(), nil
		}
	}
	if len(g.vivas) >= g.opt.Max {
		g.mu.Unlock()
		return Previa{}, fmt.Errorf("%w (%d): pare uma prévia antes de abrir outra", ErrLimite, g.opt.Max)
	}
	g.vivas[sessionID] = p
	delete(g.paradas, sessionID)
	g.mu.Unlock()

	// falhou antes de o processo existir: devolve a vaga e avisa quem esperava a reserva
	desistir := func(err error) (Previa, error) {
		g.mu.Lock()
		if g.vivas[sessionID] == p {
			delete(g.vivas, sessionID)
		}
		g.mu.Unlock()
		p.erro = err
		close(p.done)
		close(p.iniciado)
		close(p.pronto)
		return Previa{}, err
	}

	porta, reserva, err := escolherPorta(cfg.Porta)
	if err != nil {
		return desistir(err)
	}
	reserva.Close() // o filho precisa da porta; a janela até ele abrir é coberta por conferirEscuta (dono da porta)
	cmd := exec.Command("sh", "-c", cfg.Comando)
	cmd.Dir = dir
	cmd.Env = append(g.envFilho(), cfg.Variavel+"="+strconv.Itoa(porta), "HOST="+Host, "BROWSER=none")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // grupo próprio: parar derruba o comando e os netos pelo PID salvo
	log := &cauda{max: g.opt.LogMax}
	cmd.Stdout, cmd.Stderr = log, log
	cmd.WaitDelay = 2 * time.Second // neto que segura o cano da saída não prende o Wait
	if err := cmd.Start(); err != nil {
		return desistir(&FalhaError{Motivo: "não consegui iniciar o comando: " + err.Error()})
	}
	pid := cmd.Process.Pid
	g.salvarPID(sessionID, pid) // roda ps: fora do lock
	g.mu.Lock()                 // confirma a reserva: só agora Consultar vê a prévia e Parar/Fechar podem agir sobre o PID
	p.cmd, p.log = cmd, log
	p.Previa = Previa{SessionID: sessionID, URL: "http://" + Host + ":" + strconv.Itoa(porta), Porta: porta, PID: pid, Comando: cfg.Comando, Desde: time.Now().UTC()}
	g.mu.Unlock()
	close(p.iniciado)

	go func() { // recolhe o processo; morreu sozinho → guarda o fim do log e libera a vaga
		_ = cmd.Wait()
		g.mu.Lock()
		if g.vivas[sessionID] == p {
			delete(g.vivas, sessionID)
			if !g.fechado {
				out := p.Previa
				out.Log = log.String()
				g.paradas[sessionID] = out
			}
		}
		g.mu.Unlock()
		g.apagarPID(sessionID, pid)
		close(p.done) // só depois da limpeza: quem espera o done já encontra o PID salvo apagado
	}()

	err = g.esperarPorta(ctx, p)
	if err == nil {
		err = conferirEscuta(ctx, pid, porta)
	}
	if err != nil {
		var f *FalhaError
		if errors.As(err, &f) {
			f.Log = log.String()
		}
		p.erro = err
		close(p.pronto)
		g.pararProc(p) // não subiu (ou ouviu fora do loopback, ou a porta não é dele): não deixa nada vivo
		g.mu.Lock()
		delete(g.paradas, sessionID)
		g.mu.Unlock()
		return Previa{}, err
	}
	close(p.pronto)
	return p.snapshot(), nil
}

// esperarPorta espera a porta aceitar conexão em 127.0.0.1 (quem ouve ainda é conferido por conferirEscuta).
func (g *Gerente) esperarPorta(ctx context.Context, p *proc) error {
	limite := time.NewTimer(g.opt.Subida)
	defer limite.Stop()
	tk := time.NewTicker(50 * time.Millisecond)
	defer tk.Stop()
	addr := net.JoinHostPort(Host, strconv.Itoa(p.Porta))
	for {
		select {
		case <-p.done:
			return &FalhaError{Motivo: "o comando terminou antes de abrir a porta " + strconv.Itoa(p.Porta) + " (" + estadoSaida(p.cmd) + ")"}
		case <-limite.C:
			return &FalhaError{Motivo: fmt.Sprintf("a porta %d não abriu em %s; o comando usa a variável de porta certa?", p.Porta, g.opt.Subida)}
		case <-ctx.Done():
			return ctx.Err()
		case <-tk.C:
			if c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
				c.Close()
				select { // o processo pode ter aberto a porta e morrido logo em seguida
				case <-p.done:
				default:
					return nil
				}
			}
		}
	}
}

func estadoSaida(c *exec.Cmd) string {
	if c.ProcessState == nil {
		return "sem status"
	}
	return c.ProcessState.String()
}

// Consultar devolve a prévia viva da sessão; senão a última que morreu sozinha (com o fim do log); ok=false se não há nenhuma.
func (g *Gerente) Consultar(sessionID string) (p Previa, viva, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if v, o := g.vivas[sessionID]; o && v.cmd != nil { // sem cmd é a reserva da vaga, ainda sem processo
		return v.snapshot(), true, true
	}
	if v, o := g.paradas[sessionID]; o {
		return v, false, true
	}
	return Previa{}, false, false
}

// Ativas é o nº de prévias vivas.
func (g *Gerente) Ativas() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.vivas)
}

// Parar derruba a prévia da sessão (o grupo inteiro, pelo PID salvo). Sem prévia viva: ErrNaoEncontrada.
func (g *Gerente) Parar(sessionID string) error {
	g.mu.Lock()
	p, ok := g.vivas[sessionID]
	delete(g.paradas, sessionID)
	g.mu.Unlock()
	if !ok {
		return ErrNaoEncontrada
	}
	<-p.iniciado // a reserva ainda pode estar iniciando o processo (ms)
	if p.cmd == nil {
		return ErrNaoEncontrada
	}
	g.pararProc(p)
	return nil
}

// AoEncerrarSessao é o gancho do fim da sessão: derruba a prévia dela, se houver. Nunca falha.
func (g *Gerente) AoEncerrarSessao(sessionID string) {
	_ = g.Parar(sessionID)
	g.mu.Lock()
	delete(g.paradas, sessionID)
	g.mu.Unlock()
}

// Fechar derruba todas as prévias (desligar do daemon) e recusa novas.
func (g *Gerente) Fechar() {
	g.mu.Lock()
	g.fechado = true
	todas := make([]*proc, 0, len(g.vivas))
	for _, p := range g.vivas {
		todas = append(todas, p)
	}
	g.mu.Unlock()
	var wg sync.WaitGroup
	for _, p := range todas {
		wg.Add(1)
		go func(p *proc) {
			defer wg.Done()
			<-p.iniciado
			if p.cmd != nil {
				g.pararProc(p)
			}
		}(p)
	}
	wg.Wait()
}

// pararProc: SIGTERM ao grupo, SIGKILL se não sair na graça. Só age se o processo ainda não foi recolhido (PID não reaproveitado).
func (g *Gerente) pararProc(p *proc) {
	if p.PID <= 1 { // kill(-0) atingiria o próprio grupo do daemon
		return
	}
	select {
	case <-p.done:
		return
	default:
	}
	_ = syscall.Kill(-p.PID, syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(g.opt.Graca):
		_ = syscall.Kill(-p.PID, syscall.SIGKILL)
		<-p.done
	}
	// o líder saiu; netos que ignoraram o SIGTERM do grupo não sobrevivem ao SIGKILL final
	_ = syscall.Kill(-p.PID, syscall.SIGKILL)
}

func (p *proc) snapshot() Previa {
	out := p.Previa
	out.Log = p.log.String()
	return out
}

func (g *Gerente) envFilho() []string {
	var out []string
	for _, kv := range os.Environ() {
		skip := false
		for _, pre := range g.opt.EnvProibido {
			if strings.HasPrefix(kv, pre) {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, kv)
		}
	}
	return out
}

// escolherPorta devolve o listener que reserva a porta em 127.0.0.1 (fixa, ou livre se want == 0).
func escolherPorta(want int) (int, net.Listener, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort(Host, strconv.Itoa(want)))
	if err != nil {
		if want != 0 {
			return 0, nil, fmt.Errorf("%w: %d já está em uso em %s", ErrPortaOcupada, want, Host)
		}
		return 0, nil, fmt.Errorf("não achei porta livre: %w", err)
	}
	return ln.Addr().(*net.TCPAddr).Port, ln, nil
}

// --- PID salvo (sobrevive ao daemon: o próximo início recolhe o que ficou) ---

type pidSalvo struct {
	PID    int    `json:"pid"`
	Inicio string `json:"inicio"` // ps -o lstart do processo: PID reaproveitado por outro programa não casa
	Sessao string `json:"sessao"`
}

func (g *Gerente) arquivoPID(sessionID string) string {
	return filepath.Join(g.opt.Dir, filepath.Base(sessionID)+".json")
}

func (g *Gerente) salvarPID(sessionID string, pid int) {
	b, _ := json.Marshal(pidSalvo{PID: pid, Inicio: inicioDoProcesso(pid), Sessao: sessionID})
	_ = os.WriteFile(g.arquivoPID(sessionID), b, 0o600)
}

// apagarPID remove o arquivo só se ainda é deste PID (uma prévia nova da mesma sessão pode já ter regravado).
func (g *Gerente) apagarPID(sessionID string, pid int) {
	f := g.arquivoPID(sessionID)
	b, err := os.ReadFile(f)
	if err != nil {
		return
	}
	var s pidSalvo
	if json.Unmarshal(b, &s) == nil && s.PID == pid {
		_ = os.Remove(f)
	}
}

// recolherOrfas derruba o grupo de quem ficou de um daemon anterior, se o PID salvo ainda é o mesmo processo.
func (g *Gerente) recolherOrfas() {
	ents, _ := os.ReadDir(g.opt.Dir)
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		f := filepath.Join(g.opt.Dir, e.Name())
		b, err := os.ReadFile(f)
		var s pidSalvo
		if err == nil && json.Unmarshal(b, &s) == nil && s.PID > 1 && s.Inicio != "" && inicioDoProcesso(s.PID) == s.Inicio {
			_ = syscall.Kill(-s.PID, syscall.SIGTERM)
			for i := 0; i < 30 && vivo(s.PID); i++ {
				time.Sleep(100 * time.Millisecond)
			}
			if vivo(s.PID) {
				_ = syscall.Kill(-s.PID, syscall.SIGKILL)
			}
		}
		_ = os.Remove(f)
	}
}

func vivo(pid int) bool { return syscall.Kill(pid, 0) == nil }

// inicioDoProcesso devolve o horário de início do processo (ps -o lstart=), "" se não existe.
func inicioDoProcesso(pid int) string {
	out, err := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// cauda guarda só o fim da saída (limite de bytes); seguro para escrita e leitura concorrentes.
type cauda struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (c *cauda) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.buf = append(c.buf, b...)
	if len(c.buf) > c.max {
		c.buf = append([]byte(nil), c.buf[len(c.buf)-c.max:]...)
	}
	return len(b), nil
}

func (c *cauda) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.ToValidUTF8(strings.TrimSpace(string(c.buf)), "")
}
