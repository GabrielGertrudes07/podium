package session

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 68: o aviso "[Podium] Aviso do daemon" digitado na mãe às vezes ficava no campo sem virar pedido. Prova com o claude real
// (29/11): o Enter é engolido e o texto fica no campo; o texto seguinte (ou o do dono) se funde com ele num pedido só.
// A entrega agora só vale com o UserPromptSubmit; sem ele reforça SÓ o Enter, com recuo, e nunca recola o texto.

// mgrAvisoCru: o "agente" é um terminal cru que grava os bytes recebidos (texto e Enter ficam distinguíveis).
func mgrAvisoCru(t *testing.T, mut func(*Options)) (*Manager, string, string) {
	t.Helper()
	dir := t.TempDir()
	recebido := filepath.Join(dir, "recebido.bin")
	m, _, _, _ := newMgr(t, "stty raw -echo; cat >> "+recebido, func(o *Options) {
		o.PushDebounce = 30 * time.Millisecond
		o.PushMinGap = 10 * time.Minute
		o.PushHint = func(mae string) string { return "podiumd filhas --config /x/" + mae + ".json" }
		o.AvisoConfirma = 80 * time.Millisecond
		o.AvisoDonoQuieto = 20 * time.Millisecond
		o.PendingAfter = 5 * time.Second // o PendingTimeout não é o assunto aqui
		if mut != nil {
			mut(o)
		}
	})
	return m, dir, recebido
}

func filhaParaEAvisa(t *testing.T, m *Manager, dir, mae string) {
	t.Helper()
	f := filhaTrabalhando(t, m, dir, mae)
	m.Apply(context.Background(), f.ID, status.Event{Kind: status.Stop})
}

func TestAvisoSemConfirmacaoReforcaSoOEnterNoMaximo3VezesSemRecolar(t *testing.T) {
	t.Parallel()
	m, dir, recebido := mgrAvisoCru(t, nil)
	o := novaOrq(t, m, dir)
	filhaParaEAvisa(t, m, dir, o.ID)
	// texto + Enter da 1ª tentativa e mais 3 Enter (80, 160 e 320 ms de espera); nenhum hook de confirmação chega
	waitFor(t, "texto e 4 Enter", func() bool { return strings.Count(recebeu(recebido), "\r") == 4 })
	time.Sleep(900 * time.Millisecond) // a última espera (640 ms) passa sem mais nada enviado
	got := recebeu(recebido)
	if n := strings.Count(got, "[Podium]"); n != 1 {
		t.Fatalf("o texto do aviso foi digitado %d vezes, quer 1 (recolar duplicaria o pedido): %q", n, got)
	}
	if n := strings.Count(got, "\r"); n != 4 {
		t.Fatalf("%d Enter, quer 4 (1 da digitação + 3 reforços): %q", n, got)
	}
	if !strings.HasSuffix(got, "\r\r\r\r") || strings.Contains(strings.TrimSuffix(got, "\r\r\r\r"), "\r") {
		t.Fatalf("sequência errada (quer texto, Enter e 3 Enter de reforço): %q", got)
	}
}

func TestAvisoConfirmadoPeloHookNaoRecebeReforco(t *testing.T) {
	t.Parallel()
	m, dir, recebido := mgrAvisoCru(t, nil)
	o := novaOrq(t, m, dir)
	filhaParaEAvisa(t, m, dir, o.ID)
	waitFor(t, "o aviso digitado", func() bool { return strings.Count(recebeu(recebido), "\r") == 1 })
	m.Apply(context.Background(), o.ID, status.Event{Kind: status.UserPrompt}) // o hook UserPromptSubmit chegou
	time.Sleep(700 * time.Millisecond)
	if got := recebeu(recebido); strings.Count(got, "\r") != 1 || strings.Count(got, "[Podium]") != 1 {
		t.Fatalf("aviso confirmado não pode receber reforço: %q", got)
	}
}

// Plano 33: o Enter de reforço só vale com a mãe ainda PARADA por evento. Se um hook mostra que o turno abriu (aqui, um diálogo de
// permissão), um Enter a mais aprovaria o diálogo.
func TestReforcoDeEnterParaQuandoAMaeAbriuUmDialogoDePermissao(t *testing.T) {
	t.Parallel()
	m, dir, recebido := mgrAvisoCru(t, nil)
	o := novaOrq(t, m, dir)
	filhaParaEAvisa(t, m, dir, o.ID)
	waitFor(t, "o aviso digitado", func() bool { return strings.Count(recebeu(recebido), "\r") == 1 })
	m.Apply(context.Background(), o.ID, status.Event{Kind: status.Permission}) // o turno abriu um diálogo; o UserPromptSubmit foi perdido
	time.Sleep(900 * time.Millisecond)
	if got := recebeu(recebido); strings.Count(got, "\r") != 1 {
		t.Fatalf("Enter de reforço com a mãe em diálogo de permissão (aprovaria o diálogo): %q", got)
	}
}

func donoDigita(t *testing.T, m *Manager, id, teclas string) {
	t.Helper()
	p, err := m.Attach(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.WriteDono([]byte(teclas)); err != nil {
		t.Fatal(err)
	}
}

// Caso real do dono: ele digitava na orquestradora e o aviso foi colado NO MEIO da frase dele.
func TestAvisoNaoEntraNoPTYEnquantoODonoDigita(t *testing.T) {
	t.Parallel()
	const janela = 300 * time.Millisecond
	m, dir, recebido := mgrAvisoCru(t, func(o *Options) { o.AvisoDonoQuieto = janela })
	o := novaOrq(t, m, dir)
	t0 := time.Now() // antes da tecla: o aviso só pode sair a partir de t0+janela, por mais lenta que a máquina esteja
	donoDigita(t, m, o.ID, "meu texto")
	filhaParaEAvisa(t, m, dir, o.ID)
	// o dono segue com texto no campo, sem Enter: passa muito mais que a janela e o aviso não pode entrar
	time.Sleep(3 * janela)
	if got := recebeu(recebido); strings.Contains(got, "[Podium]") {
		t.Fatalf("o aviso foi colado com texto do dono no campo (as frases se fundem): %q", got)
	}
	donoDigita(t, m, o.ID, " e mais\r") // o dono envia
	var visto time.Time
	waitFor(t, "o aviso depois do Enter do dono", func() bool {
		if strings.Contains(recebeu(recebido), "[Podium]") {
			visto = time.Now()
			return true
		}
		return false
	})
	got := recebeu(recebido)
	if !strings.HasPrefix(got, "meu texto e mais\r[Podium]") {
		t.Errorf("o aviso tem de vir inteiro DEPOIS da mensagem do dono: %q", got)
	}
	if d := visto.Sub(t0); d < 3*janela+janela {
		t.Errorf("o aviso saiu %s depois da 1ª tecla, antes da janela de ociosidade depois do Enter", d)
	}
}

func TestAvisoComTextoPendenteDoDonoSoSaiDepoisDoEnterMesmoPassandoAJanela(t *testing.T) {
	t.Parallel()
	m, dir, recebido := mgrAvisoCru(t, func(o *Options) { o.AvisoDonoQuieto = 40 * time.Millisecond; o.AvisoDonoMax = time.Minute })
	o := novaOrq(t, m, dir)
	donoDigita(t, m, o.ID, "frase sem enter")
	filhaParaEAvisa(t, m, dir, o.ID)
	time.Sleep(600 * time.Millisecond) // ~15 janelas de ociosidade: sem Enter continua sendo texto pendente
	if strings.Contains(recebeu(recebido), "[Podium]") {
		t.Fatal("o aviso foi colado por cima do texto pendente do dono só porque ele parou de digitar")
	}
	donoDigita(t, m, o.ID, "\r")
	waitFor(t, "o aviso depois do Enter", func() bool { return strings.Contains(recebeu(recebido), "[Podium]") })
}

func TestAvisoComTextoPendenteParadoMuitoTempoEAbandonadoSemColar(t *testing.T) {
	t.Parallel()
	m, dir, recebido := mgrAvisoCru(t, func(o *Options) { o.AvisoDonoQuieto = 30 * time.Millisecond; o.AvisoDonoMax = 200 * time.Millisecond })
	o := novaOrq(t, m, dir)
	donoDigita(t, m, o.ID, "rascunho esquecido")
	filhaParaEAvisa(t, m, dir, o.ID)
	time.Sleep(700 * time.Millisecond)
	if strings.Contains(recebeu(recebido), "[Podium]") {
		t.Fatal("o aviso foi colado por cima de um rascunho do dono parado")
	}
	// abandonado: a fila foi esvaziada (os eventos seguem em child-events); nem depois do Enter do dono o aviso velho aparece
	if m.push.temPendente(o.ID) {
		t.Error("o aviso abandonado continua na fila (voltaria a ser tentado)")
	}
	donoDigita(t, m, o.ID, "\r")
	time.Sleep(300 * time.Millisecond)
	if got := recebeu(recebido); strings.Contains(got, "[Podium]") {
		t.Fatalf("aviso abandonado apareceu depois: %q", got)
	}
}

func TestRespostasDoTerminalNaoContamComoDonoDigitando(t *testing.T) {
	t.Parallel()
	m, dir, recebido := mgrAvisoCru(t, func(o *Options) { o.AvisoDonoQuieto = time.Hour })
	o := novaOrq(t, m, dir)
	donoDigita(t, m, o.ID, "\x1b[I\x1b[12;40R") // foco e posição do cursor: o xterm responde sozinho
	filhaParaEAvisa(t, m, dir, o.ID)
	waitFor(t, "o aviso (o xterm não é o dono)", func() bool { return strings.Contains(recebeu(recebido), "[Podium]") })
}

func TestTextoAposTeclas(t *testing.T) {
	t.Parallel()
	casos := []struct {
		nome   string
		antes  bool
		teclas string
		quer   bool
	}{
		{"letra enche o campo", false, "o", true},
		{"Enter esvazia", true, "\r", false},
		{"texto e Enter no mesmo envio esvazia", false, "oi\r", false},
		{"Enter e depois texto enche", false, "\roi", true},
		{"Ctrl+C esvazia", true, "\x03", false},
		{"Ctrl+U esvazia", true, "\x15", false},
		{"seta não muda (vazio)", false, "\x1b[A", false},
		{"seta não muda (cheio)", true, "\x1b[D", true},
		{"resposta do terminal não enche", false, "\x1b[I\x1b[12;40R", false},
		{"backspace não esvazia (lado seguro)", true, "\x7f", true},
		{"colagem com quebra de linha enche (a quebra é texto)", false, "\x1b[200~a\nb\x1b[201~", true},
		{"colagem seguida de Enter esvazia", false, "\x1b[200~a\nb\x1b[201~\r", false},
		{"acento (UTF-8) enche", false, "ç", true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := textoAposTeclas(c.antes, []byte(c.teclas)); got != c.quer {
				t.Errorf("textoAposTeclas(%v, %q) = %v, quer %v", c.antes, c.teclas, got, c.quer)
			}
		})
	}
}

func TestSegundoAvisoEsperaAConfirmacaoDoPrimeiro(t *testing.T) {
	t.Parallel()
	m, dir, recebido := mgrAvisoCru(t, func(o *Options) {
		o.AvisoConfirma = 2 * time.Second
		o.PendingAfter = 100 * time.Millisecond // a mãe volta a "parada" sozinha: antes do plano 68 isso digitava por cima do texto preso
	})
	o := novaOrq(t, m, dir)
	filhaParaEAvisa(t, m, dir, o.ID)
	waitFor(t, "o 1º aviso", func() bool { return strings.Contains(recebeu(recebido), "[Podium]") })
	filhaParaEAvisa(t, m, dir, o.ID) // outra filha, outro evento, enquanto o 1º não foi confirmado
	time.Sleep(500 * time.Millisecond)
	if n := strings.Count(recebeu(recebido), "[Podium]"); n != 1 {
		t.Fatalf("%d avisos digitados enquanto o 1º não foi confirmado, quer 1 (o 2º se fundiria no campo)", n)
	}
	m.Apply(context.Background(), o.ID, status.Event{Kind: status.UserPrompt}) // o 1º virou pedido
	m.Apply(context.Background(), o.ID, status.Event{Kind: status.Stop})       // e a mãe terminou o turno
	waitFor(t, "o 2º aviso depois da confirmação", func() bool { return strings.Count(recebeu(recebido), "[Podium]") == 2 })
}
