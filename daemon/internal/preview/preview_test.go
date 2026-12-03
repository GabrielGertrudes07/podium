package preview

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestProcessoAuxiliar é o "app do worktree" dos testes: o binário de teste reexecutado (processo real, sem mock). O modo vem de
// PREVIA_AUX; sem ele o teste não faz nada.
func TestProcessoAuxiliar(t *testing.T) {
	modo := os.Getenv("PREVIA_AUX")
	if modo == "" {
		t.Skip("só roda como processo auxiliar")
	}
	porta := os.Getenv(os.Getenv("PREVIA_VAR_PORTA"))
	if os.Getenv("PREVIA_VAR_PORTA") == "" {
		porta = os.Getenv("PORT")
	}
	switch modo {
	case "morre":
		fmt.Println("erro: modulo xyz nao encontrado")
		os.Exit(3)
	case "mudo": // nunca abre a porta
		if arq := os.Getenv("PREVIA_ARQ_INICIO"); arq != "" {
			_ = os.WriteFile(arq, []byte("ok"), 0o644)
		}
		time.Sleep(time.Minute)
	case "todas": // dev server que ignora HOST: ouve em todas as interfaces (Next.js e afins)
		ln, err := net.Listen("tcp", "0.0.0.0:"+porta)
		if err != nil {
			fmt.Println("listen:", err)
			os.Exit(5)
		}
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		time.Sleep(10 * time.Minute)
	case "servidor", "ignora", "neto", "env", "cai":
		if modo == "ignora" {
			signal.Ignore(syscall.SIGTERM)
		}
		if modo == "neto" { // o neto é do mesmo grupo e guarda o pid para o teste conferir
			c := exec.Command("sleep", "120")
			if err := c.Start(); err != nil {
				os.Exit(4)
			}
			_ = os.WriteFile(os.Getenv("PREVIA_ARQ_NETO"), []byte(strconv.Itoa(c.Process.Pid)), 0o644)
		}
		if modo == "env" {
			fmt.Printf("HOST=%s PODIUM_TOKEN=%q\n", os.Getenv("HOST"), os.Getenv("PODIUM_TOKEN"))
		}
		ln, err := net.Listen("tcp", "127.0.0.1:"+porta)
		if err != nil {
			fmt.Println("listen:", err)
			os.Exit(5)
		}
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		if modo == "cai" { // serve por um tempo e cai com erro
			time.Sleep(1500 * time.Millisecond)
			fmt.Println("panic: conexao com o banco caiu")
			os.Exit(7)
		}
		time.Sleep(10 * time.Minute)
	}
}

func cmdAux(modo string, extra ...string) string {
	env := "PREVIA_AUX=" + modo
	for _, e := range extra {
		env += " " + e
	}
	return env + " exec " + strconv.Quote(os.Args[0]) + " -test.run='^TestProcessoAuxiliar$'"
}

func novo(t *testing.T, mod func(*Opcoes)) *Gerente {
	t.Helper()
	o := Opcoes{Dir: t.TempDir(), Subida: 10 * time.Second, Graca: time.Second}
	if mod != nil {
		mod(&o)
	}
	g, err := Novo(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Fechar)
	return g
}

func morto(pid int) bool {
	for i := 0; i < 50; i++ {
		if syscall.Kill(pid, 0) != nil {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func portaFechada(porta int) bool {
	for i := 0; i < 50; i++ {
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(porta), 100*time.Millisecond)
		if err != nil {
			return true
		}
		c.Close()
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func TestSobeEPara(t *testing.T) {
	g := novo(t, nil)
	p, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("servidor")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.URL, "http://127.0.0.1:") || p.PID <= 1 || p.Porta == 0 {
		t.Fatalf("prévia = %+v", p)
	}
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(p.Porta), time.Second)
	if err != nil {
		t.Fatalf("a porta deveria responder em 127.0.0.1: %v", err)
	}
	c.Close()
	// só loopback: nada escuta no endereço de fora da máquina
	if ips, _ := net.InterfaceAddrs(); len(ips) > 0 {
		for _, a := range ips {
			ip, _, _ := net.ParseCIDR(a.String())
			if ip != nil && ip.To4() != nil && !ip.IsLoopback() {
				if c, err := net.DialTimeout("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(p.Porta)), 200*time.Millisecond); err == nil {
					c.Close()
					t.Fatalf("a prévia atende em %s: deveria ser só 127.0.0.1", ip)
				}
			}
		}
	}
	// PID salvo em disco
	if _, err := os.Stat(filepath.Join(g.opt.Dir, "s1.json")); err != nil {
		t.Fatalf("PID não foi salvo: %v", err)
	}
	// idempotente
	p2, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("servidor")})
	if err != nil || p2.PID != p.PID {
		t.Fatalf("segundo Subir deveria devolver a mesma prévia: %+v %v", p2, err)
	}
	if err := g.Parar("s1"); err != nil {
		t.Fatal(err)
	}
	if !morto(p.PID) || !portaFechada(p.Porta) {
		t.Fatal("Parar deixou o processo ou a porta vivos")
	}
	if _, err := os.Stat(filepath.Join(g.opt.Dir, "s1.json")); !os.IsNotExist(err) {
		t.Fatalf("PID salvo deveria ter sido apagado: %v", err)
	}
	if err := g.Parar("s1"); !errors.Is(err, ErrNaoEncontrada) {
		t.Fatalf("Parar sem prévia = %v", err)
	}
}

func TestPortaFixaEVariavelPropria(t *testing.T) {
	g := novo(t, nil)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	ocupada := ln.Addr().(*net.TCPAddr).Port
	defer ln.Close()
	_, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("servidor"), Porta: ocupada})
	if !errors.Is(err, ErrPortaOcupada) {
		t.Fatalf("porta ocupada: erro = %v", err)
	}
	if g.Ativas() != 0 {
		t.Fatal("porta ocupada não pode deixar prévia viva nem gastar vaga")
	}
	ln2, _ := net.Listen("tcp", "127.0.0.1:0")
	livre := ln2.Addr().(*net.TCPAddr).Port
	ln2.Close()
	p, err := g.Subir(context.Background(), "s2", t.TempDir(), Config{Comando: cmdAux("servidor", "PREVIA_VAR_PORTA=MINHA_PORTA"), Porta: livre, Variavel: "MINHA_PORTA"})
	if err != nil || p.Porta != livre {
		t.Fatalf("porta fixa: %+v %v", p, err)
	}
}

func TestMorreNoInicioMostraOFimDoLog(t *testing.T) {
	g := novo(t, nil)
	_, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("morre")})
	var f *FalhaError
	if !errors.As(err, &f) || !strings.Contains(f.Log, "modulo xyz nao encontrado") || !strings.Contains(f.Motivo, "terminou antes") {
		t.Fatalf("erro = %v", err)
	}
	if g.Ativas() != 0 {
		t.Fatal("prévia que morreu no início não pode ocupar vaga")
	}
	if _, _, ok := g.Consultar("s1"); ok {
		t.Fatal("falha de subida já foi devolvida ao chamador; não precisa ficar como 'parada'")
	}
}

func TestTimeoutDeSubida(t *testing.T) {
	g := novo(t, func(o *Opcoes) { o.Subida = 400 * time.Millisecond })
	ini := time.Now()
	_, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("mudo")})
	var f *FalhaError
	if !errors.As(err, &f) || !strings.Contains(f.Motivo, "não abriu") {
		t.Fatalf("erro = %v", err)
	}
	if time.Since(ini) > 8*time.Second {
		t.Fatalf("demorou %s", time.Since(ini))
	}
	if g.Ativas() != 0 {
		t.Fatal("timeout não pode deixar prévia viva")
	}
	ents, _ := os.ReadDir(g.opt.Dir)
	if len(ents) != 0 {
		t.Fatalf("PID salvo sobrou: %v", ents)
	}
}

func TestLimiteDePrevias(t *testing.T) {
	g := novo(t, func(o *Opcoes) { o.Max = 2 })
	sobe := func(id string) error {
		_, err := g.Subir(context.Background(), id, t.TempDir(), Config{Comando: cmdAux("servidor")})
		return err
	}
	if err := sobe("a"); err != nil {
		t.Fatal(err)
	}
	if err := sobe("b"); err != nil {
		t.Fatal(err)
	}
	if err := sobe("c"); !errors.Is(err, ErrLimite) {
		t.Fatalf("terceira prévia: erro = %v", err)
	}
	if err := g.Parar("a"); err != nil {
		t.Fatal(err)
	}
	if err := sobe("c"); err != nil {
		t.Fatalf("com vaga liberada deveria subir: %v", err)
	}
}

func TestEncerrarSessaoDerrubaOGrupoInteiro(t *testing.T) {
	g := novo(t, nil)
	arq := filepath.Join(t.TempDir(), "neto.pid")
	p, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("neto", "PREVIA_ARQ_NETO="+arq)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(arq)
	if err != nil {
		t.Fatal(err)
	}
	neto, _ := strconv.Atoi(string(b))
	if neto <= 1 || !(syscall.Kill(neto, 0) == nil) {
		t.Fatalf("neto não está vivo: %d", neto)
	}
	g.AoEncerrarSessao("s1")
	if !morto(p.PID) || !morto(neto) {
		t.Fatalf("o grupo inteiro deveria cair (líder %d, neto %d)", p.PID, neto)
	}
}

func TestFecharDerrubaTodasERecusaNovas(t *testing.T) {
	g := novo(t, nil)
	var pids, portas []int
	for _, id := range []string{"a", "b"} {
		p, err := g.Subir(context.Background(), id, t.TempDir(), Config{Comando: cmdAux("servidor")})
		if err != nil {
			t.Fatal(err)
		}
		pids, portas = append(pids, p.PID), append(portas, p.Porta)
	}
	g.Fechar()
	for i := range pids {
		if !morto(pids[i]) || !portaFechada(portas[i]) {
			t.Fatalf("prévia %d sobrou após Fechar", i)
		}
	}
	if _, err := g.Subir(context.Background(), "c", t.TempDir(), Config{Comando: cmdAux("servidor")}); err == nil {
		t.Fatal("Subir após Fechar deveria recusar")
	}
}

func TestSigtermIgnoradoViraSigkill(t *testing.T) {
	g := novo(t, func(o *Opcoes) { o.Graca = 300 * time.Millisecond })
	p, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("ignora")})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Parar("s1"); err != nil {
		t.Fatal(err)
	}
	if !morto(p.PID) {
		t.Fatal("processo que ignora SIGTERM deveria cair no SIGKILL")
	}
}

// O daemon morreu (ou foi reiniciado) com a prévia de pé: o próximo Novo recolhe o órfão pelo PID salvo.
func TestOrfaoDeDaemonAnteriorEhRecolhido(t *testing.T) {
	dir := t.TempDir()
	a, err := Novo(Opcoes{Dir: dir, Subida: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("servidor")})
	if err != nil {
		t.Fatal(err)
	}
	// "daemon anterior" some sem derrubar nada: o gerente novo só tem o arquivo de PID
	b, err := Novo(Opcoes{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Fechar()
	if !morto(p.PID) || !portaFechada(p.Porta) {
		t.Fatal("o órfão deveria ter sido derrubado ao subir o novo gerente")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("PID salvo deveria ter sido apagado: %v", ents)
	}
}

// PID salvo que hoje é de OUTRO processo (reaproveitado) não pode ser morto.
func TestPIDReaproveitadoNaoEhMorto(t *testing.T) {
	dir := t.TempDir()
	c := exec.Command("sleep", "60")
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL); _ = c.Wait() }()
	os.WriteFile(filepath.Join(dir, "x.json"), []byte(fmt.Sprintf(`{"pid":%d,"inicio":"Mon Jan  1 00:00:00 2001","sessao":"x"}`, c.Process.Pid)), 0o600)
	g, err := Novo(Opcoes{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Fechar()
	if syscall.Kill(c.Process.Pid, 0) != nil {
		t.Fatal("matou processo que não é a prévia salva")
	}
}

func TestMorreSozinhaLiberaVagaEGuardaLog(t *testing.T) {
	g := novo(t, nil)
	if _, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("cai")}); err != nil {
		t.Fatal(err)
	}
	if _, viva, ok := g.Consultar("s1"); !ok || !viva {
		t.Fatal("deveria estar rodando logo após subir")
	}
	deadline := time.Now().Add(8 * time.Second)
	for g.Ativas() != 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	p, viva, ok := g.Consultar("s1")
	if g.Ativas() != 0 || viva || !ok || !strings.Contains(p.Log, "conexao com o banco caiu") {
		t.Fatalf("depois de cair: ativas=%d viva=%v ok=%v log=%q", g.Ativas(), viva, ok, p.Log)
	}
}

func TestFilhoNaoHerdaSegredosDoDaemon(t *testing.T) {
	t.Setenv("PODIUM_TOKEN", "segredo-do-daemon")
	g := novo(t, nil)
	p, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("env")})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.Log, "segredo-do-daemon") || !strings.Contains(p.Log, "HOST=127.0.0.1") {
		t.Fatalf("log = %q", p.Log)
	}
}

func TestSemComando(t *testing.T) {
	g := novo(t, nil)
	if _, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: "  "}); !errors.Is(err, ErrSemComando) {
		t.Fatalf("erro = %v", err)
	}
}

func TestServidorQueIgnoraHostEhDerrubado(t *testing.T) {
	g := novo(t, nil)
	_, err := g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("todas")})
	var f *FalhaError
	if !errors.As(err, &f) {
		t.Fatalf("esperava FalhaError, veio %v", err)
	}
	if !strings.Contains(f.Motivo, "0.0.0.0") || !strings.Contains(f.Motivo, "127.0.0.1") {
		t.Fatalf("erro deveria explicar o 0.0.0.0 e mandar configurar 127.0.0.1: %q", f.Motivo)
	}
	if g.Ativas() != 0 {
		t.Fatal("a prévia exposta deveria ter sido derrubada e a vaga liberada")
	}
	if _, _, ok := g.Consultar("s1"); ok {
		t.Fatal("prévia derrubada por exposição não pode aparecer como parada")
	}
	entradas, _ := os.ReadDir(g.opt.Dir)
	if len(entradas) != 0 {
		t.Fatalf("PID salvo deveria ter sido apagado: %v", entradas)
	}
}

func TestPortaTomadaPorOutroProcessoNaoEhAnunciada(t *testing.T) {
	// reserva uma porta fixa e a solta; o processo "alheio" (este teste) só a pega depois que o filho começou, isto é, depois que o
	// gerente largou a reserva: é a janela real entre fechar a reserva e o filho abrir
	inicio := filepath.Join(t.TempDir(), "inicio")
	r, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	porta := r.Addr().(*net.TCPAddr).Port
	r.Close()

	alheio := make(chan net.Listener, 1)
	parar := make(chan struct{})
	defer close(parar)
	go func() {
		defer close(alheio)
		var ln net.Listener
		for ln == nil {
			select {
			case <-parar:
				return
			default:
			}
			if _, err := os.Stat(inicio); err != nil {
				time.Sleep(time.Millisecond)
				continue
			}
			l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(porta))
			if err == nil {
				ln = l
			} else {
				time.Sleep(time.Millisecond)
			}
		}
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		alheio <- ln
	}()

	g := novo(t, nil)
	// o filho nunca abre a porta: sem a conferência de dono, a conexão ao processo alheio seria anunciada como prévia
	_, err = g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("mudo", "PREVIA_ARQ_INICIO="+strconv.Quote(inicio)), Porta: porta})
	if ln := <-alheio; ln != nil {
		defer ln.Close()
	}
	var f *FalhaError
	if !errors.As(err, &f) {
		t.Fatalf("esperava FalhaError, veio %v", err)
	}
	if !strings.Contains(f.Motivo, "tomada por outro processo") {
		t.Fatalf("motivo = %q", f.Motivo)
	}
	if g.Ativas() != 0 {
		t.Fatal("a vaga deveria ter sido liberada")
	}
}

// A vaga é reservada no lock e o trabalho lento (fork, ps) roda fora dele: chamadas simultâneas da mesma sessão devolvem a mesma
// prévia, consultas e paradas no meio não correm com a subida (go test -race) e nada vaza.
func TestSubidasSimultaneasSemCorrida(t *testing.T) {
	g := novo(t, func(o *Opcoes) { o.Max = 4 })
	const n = 6
	pids := make(chan int, n)
	erros := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			p, err := g.Subir(context.Background(), "mesma", t.TempDir(), Config{Comando: cmdAux("servidor")})
			if err != nil {
				erros <- err
				return
			}
			pids <- p.PID
		}()
	}
	fim := make(chan struct{})
	go func() { // quem consulta/conta/pára outra sessão durante a subida não pode correr nem travar
		for {
			select {
			case <-fim:
				return
			default:
				g.Consultar("mesma")
				g.Ativas()
				_ = g.Parar("outra")
			}
		}
	}()
	var vistos []int
	for i := 0; i < n; i++ {
		select {
		case pid := <-pids:
			vistos = append(vistos, pid)
		case err := <-erros:
			t.Fatal(err)
		case <-time.After(20 * time.Second):
			t.Fatal("subida não terminou")
		}
	}
	close(fim)
	for _, pid := range vistos {
		if pid != vistos[0] {
			t.Fatalf("a mesma sessão deveria ter uma prévia só: pids %v", vistos)
		}
	}
	if g.Ativas() != 1 {
		t.Fatalf("ativas = %d, quer 1", g.Ativas())
	}
	if err := g.Parar("mesma"); err != nil {
		t.Fatal(err)
	}
}

func TestPararNoMeioDaSubidaNaoMataOGrupoDoDaemon(t *testing.T) {
	g := novo(t, nil)
	go func() { _, _ = g.Subir(context.Background(), "s1", t.TempDir(), Config{Comando: cmdAux("servidor")}) }()
	for i := 0; i < 2000; i++ { // se Parar pegasse a reserva sem processo, kill(-0) mataria o próprio teste
		_ = g.Parar("s1")
		time.Sleep(time.Millisecond)
	}
}
