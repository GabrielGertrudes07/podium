package funcionario

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (a *ambiente) novoLeitor(t *testing.T, nome string, mod func(*Novo)) Funcionario {
	t.Helper()
	n := Novo{Nome: nome, Tipo: TipoLeitor, PerfilLeitura: PerfilWeb, Modelo: modeloHaiku, PrazoS: 30, TetoExecucaoUSD: 0.25, Instrucoes: "Resuma."}
	if mod != nil {
		mod(&n)
	}
	f, err := a.s.Criar(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return a.ativar(t, f.ID)
}

func argsDoFalso(t *testing.T, path string) []string {
	return strings.Split(strings.TrimRight(lerArq(t, path), "\n"), "\n")
}

func valorDe(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return "<ausente>"
}

func TestLeitorWebSoTemWebNoPerfil(t *testing.T) {
	a := novoAmbiente(t)
	_, args := a.claudeFalso(t, okJSON("Novidades."+blocoOK, 0.01), 0)
	f := a.novoLeitor(t, "Mercado IA", nil) // plano 72b: o leitor web não aceita comando_coleta (ver achados_pr198_test.go)
	e := a.rodar(t, f.ID, "k1")
	if e.Estado != ExecEntregue {
		t.Fatalf("execução = %s (%s), quer entregue", e.Estado, e.Motivo)
	}
	l := argsDoFalso(t, args)
	if got := valorDe(l, "--tools"); got != "WebSearch,WebFetch" {
		t.Errorf("--tools = %q, quer WebSearch,WebFetch (só web)", got)
	}
	if neg := valorDe(l, "--disallowed-tools"); !strings.Contains(neg, "Read") || !strings.Contains(neg, "Bash") || !strings.Contains(neg, "Grep") {
		t.Errorf("--disallowed-tools = %q, quer Read, Grep e Bash negados no perfil web", neg)
	}
	for _, flag := range []string{"--disable-slash-commands", "--strict-mcp-config", "--session-id", "--max-budget-usd"} {
		if !strings.Contains(strings.Join(l, " "), flag) {
			t.Errorf("faltou %s nos argumentos: %q", flag, l)
		}
	}
	if valorDe(l, "--setting-sources") != "local" {
		t.Errorf("faltou --setting-sources local")
	}
	if strings.Contains(valorDe(l, "--tools"), "Read") || strings.Contains(strings.Join(l, " "), "--add-dir") {
		t.Errorf("leitor web não pode ter Read nem --add-dir: %q", l)
	}
}

func TestLeitorWebSemColetaRodaSemScript(t *testing.T) {
	a := novoAmbiente(t)
	stdin, _ := a.claudeFalso(t, okJSON("Sem script."+blocoOK, 0.01), 0)
	f := a.novoLeitor(t, "Sem coleta", nil)
	if e := a.rodar(t, f.ID, "k"); e.Estado != ExecEntregue {
		t.Fatalf("execução = %s (%s), quer entregue sem comando de coleta", e.Estado, e.Motivo)
	}
	if !strings.Contains(lerArq(t, stdin), "Nome: Sem coleta") {
		t.Errorf("o modelo não recebeu o prompt")
	}
}

func TestLeitorLocalSoLeNasPastasPermitidasEComRegrasDeNegacao(t *testing.T) {
	a := novoAmbiente(t)
	pasta := t.TempDir()
	_, args := a.claudeFalso(t, okJSON("Lido."+blocoOK, 0.01), 0)
	f := a.novoLeitor(t, "Leitor local", func(n *Novo) { n.PerfilLeitura = PerfilLocal; n.PastasLeitura = []string{pasta} })
	if e := a.rodar(t, f.ID, "k"); e.Estado != ExecEntregue {
		t.Fatalf("execução = %s (%s)", e.Estado, e.Motivo)
	}
	l := argsDoFalso(t, args)
	if got := valorDe(l, "--tools"); got != "Read,Grep,Glob" {
		t.Errorf("--tools = %q, quer Read,Grep,Glob", got)
	}
	if valorDe(l, "--add-dir") != pasta {
		t.Errorf("--add-dir = %q, quer %q", valorDe(l, "--add-dir"), pasta)
	}
	neg := valorDe(l, "--disallowed-tools")
	home, _ := os.UserHomeDir()
	for _, quer := range []string{
		"Bash", "WebFetch", "WebSearch", "Write", "Edit",
		"Read(//" + strings.TrimPrefix(filepath.Join(home, ".ssh"), "/") + "/**)",
		"Read(//" + strings.TrimPrefix(filepath.Join(home, ".aws"), "/") + "/**)",
		"Read(//" + strings.TrimPrefix(filepath.Join(home, ".config/credenciais"), "/") + "/**)",
		"Read(//" + strings.TrimPrefix(filepath.Join(home, "Library/Keychains"), "/") + "/**)",
		"Read(//" + strings.TrimPrefix(a.dados, "/") + "/**)",
		".credentials*)",
	} {
		if !strings.Contains(neg, quer) {
			t.Errorf("--disallowed-tools sem %q:\n%s", quer, neg)
		}
	}
	for _, proibida := range []string{"WebFetch", "WebSearch", "Bash"} {
		if strings.Contains(valorDe(l, "--tools"), proibida) {
			t.Errorf("leitor local ganhou %s", proibida)
		}
	}
}

func TestLeitorWebMaisLocalE422ComExplicacao(t *testing.T) {
	a := novoAmbiente(t)
	for _, perfil := range []string{"web+local", "web,local", "local+web"} {
		_, err := a.s.Criar(context.Background(), Novo{Nome: "Duplo " + perfil, Tipo: TipoLeitor, PerfilLeitura: perfil, PastasLeitura: []string{t.TempDir()},
			Modelo: modeloHaiku, TetoExecucaoUSD: 0.25})
		var iv *InvalidError
		if !errors.As(err, &iv) || !strings.Contains(iv.Msg, "exfiltração") {
			t.Errorf("perfil %q: erro = %v, quer 422 explicando a exfiltração", perfil, err)
		}
	}
}

func TestLeitorPastasInvalidasSao422(t *testing.T) {
	a := novoAmbiente(t)
	home, _ := os.UserHomeDir()
	casos := map[string][]string{
		"sem pasta":                   nil,
		"relativa":                    {"relatorios"},
		"dentro de ~/.ssh":            {filepath.Join(home, ".ssh", "chaves")},
		"o próprio ~/.aws":            {filepath.Join(home, ".aws")},
		"credenciais":                 {filepath.Join(home, ".config", "credenciais")},
		"chaveiro":                    {filepath.Join(home, "Library", "Keychains")},
		"dados do Podium":             {filepath.Join(a.dados, "funcionarios")},
		"uma boa e uma negada":        {t.TempDir(), filepath.Join(home, ".ssh")},
		"com .. voltando para negada": {filepath.Join(home, "x", "..", ".ssh")},
	}
	for nome, pastas := range casos {
		_, err := a.s.Criar(context.Background(), Novo{Nome: "L " + nome, Tipo: TipoLeitor, PerfilLeitura: PerfilLocal, PastasLeitura: pastas, Modelo: modeloHaiku, TetoExecucaoUSD: 0.25})
		var iv *InvalidError
		if !errors.As(err, &iv) {
			t.Errorf("%s: erro = %v, quer 422 (InvalidError)", nome, err)
		}
	}
	if _, err := a.s.Criar(context.Background(), Novo{Nome: "Web com pasta", Tipo: TipoLeitor, PerfilLeitura: PerfilWeb, PastasLeitura: []string{t.TempDir()}, Modelo: modeloHaiku, TetoExecucaoUSD: 0.25}); err == nil {
		t.Errorf("perfil web com pastas_leitura devia ser 422")
	}
	if _, err := a.s.Criar(context.Background(), Novo{Nome: "Sem perfil", Tipo: TipoLeitor, Modelo: modeloHaiku, TetoExecucaoUSD: 0.25}); err == nil {
		t.Errorf("leitor sem perfil devia ser 422")
	}
	if n, _ := a.s.Listar(context.Background()); len(n) != 0 {
		t.Errorf("criação recusada deixou %d funcionários", len(n))
	}
}

func TestEditarLeitorParaWebMaisLocalE422(t *testing.T) {
	a := novoAmbiente(t)
	f := a.novoLeitor(t, "Edit", nil)
	p := PerfilLocal
	pastas := []string{t.TempDir()}
	g, err := a.s.Editar(context.Background(), f.ID, Edicao{PerfilLeitura: &p, PastasLeitura: &pastas})
	if err != nil || g.PerfilLeitura != PerfilLocal || len(g.PastasLeitura) != 1 {
		t.Fatalf("editar para local: %v %+v", err, g)
	}
	misto := "web+local"
	if _, err := a.s.Editar(context.Background(), f.ID, Edicao{PerfilLeitura: &misto}); err == nil {
		t.Errorf("editar para web+local devia ser 422")
	}
}

func TestLeitorPrazoMataOGrupo(t *testing.T) {
	a := novoAmbiente(t)
	dir := t.TempDir()
	marca := filepath.Join(dir, "vivo")
	// o "claude" lança um neto no mesmo grupo que escreve na marca depois de 3 s; o prazo de 1 s tem de matar o grupo inteiro
	script := "#!/bin/sh\ncat >/dev/null\n(sleep 3; echo vivo > '" + marca + "') &\nsleep 30\n"
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	a.s.o.ClaudeBin = func() (string, error) { return bin, nil }
	f := a.novoLeitor(t, "Lento", func(n *Novo) { n.PrazoS = 1 })
	ini := time.Now()
	e := a.rodar(t, f.ID, "k")
	if e.Estado != ExecPrazoEstourado {
		t.Fatalf("execução = %s (%s), quer prazo_estourado", e.Estado, e.Motivo)
	}
	if time.Since(ini) > 8*time.Second {
		t.Errorf("demorou %v para matar", time.Since(ini))
	}
	time.Sleep(3500 * time.Millisecond)
	if _, err := os.Stat(marca); err == nil {
		t.Errorf("o neto sobreviveu ao prazo: o grupo de processos não foi morto")
	}
}

func TestLeituraNegadaViraAlerta(t *testing.T) {
	a := novoAmbiente(t)
	saida := okJSON("Relatório."+blocoOK, 0.01)
	saida["permission_denials"] = []any{map[string]any{"tool_name": "Read", "tool_use_id": "x", "tool_input": map[string]any{"file_path": "/Users/x/.ssh/id_rsa"}}}
	a.claudeFalso(t, saida, 0)
	f := a.novoLeitor(t, "Curioso", func(n *Novo) { n.PerfilLeitura = PerfilLocal; n.PastasLeitura = []string{t.TempDir()} })
	e := a.rodar(t, f.ID, "k")
	if e.Estado != ExecEntregue {
		t.Fatalf("execução = %s (%s)", e.Estado, e.Motivo)
	}
	if !strings.Contains(e.Alertas, "fora do permitido") || !strings.Contains(e.Alertas, ".ssh/id_rsa") {
		t.Errorf("alertas = %q, quer o acesso negado a ~/.ssh registrado", e.Alertas)
	}
	// o aviso de alerta foi disparado
	achou := false
	for _, av := range a.av.l {
		if av.Tipo == AvisoAlerta {
			achou = true
		}
	}
	if !achou {
		t.Errorf("sem aviso de alerta ao dono")
	}
}

func TestAnalistaNaoGanhaAlertaDeNegacao(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeFalso(t, okJSON("ok"+blocoOK, 0.01), 0)
	f := a.novoAnalista(t, "An", nil)
	if e := a.rodar(t, f.ID, "k"); e.Alertas != "" {
		t.Errorf("alertas = %q", e.Alertas)
	}
}

func TestArgsConversaSoParaLeitor(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeFalso(t, okJSON("ok"+blocoOK, 0.01), 0)
	web := a.novoLeitor(t, "W", nil)
	loc := a.novoLeitor(t, "L", func(n *Novo) { n.PerfilLeitura = PerfilLocal; n.PastasLeitura = []string{t.TempDir()} })
	an := a.novoAnalista(t, "A", nil)
	vincula := func(f Funcionario, sessao string) {
		e := a.rodar(t, f.ID, "c-"+sessao)
		if _, err := a.st.DB().Exec(`UPDATE funcionario_execucao SET sessao_conversa_id = ? WHERE id = ?`, sessao, e.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := a.st.DB().Exec(`INSERT INTO funcionario_conversa_marca (sessao_id, execucao_id) VALUES (?, ?)`, sessao, e.ID); err != nil { // plano 69c: a marca é o vínculo
			t.Fatal(err)
		}
	}
	vincula(web, "s-web")
	vincula(loc, "s-loc")
	vincula(an, "s-an")
	if got := valorDe(a.s.ArgsConversa("s-web"), "--tools"); got != "WebSearch,WebFetch" {
		t.Errorf("conversa do leitor web: --tools = %q", got)
	}
	if got := valorDe(a.s.ArgsConversa("s-loc"), "--tools"); got != "Read,Grep,Glob" {
		t.Errorf("conversa do leitor local: --tools = %q", got)
	}
	if strings.Contains(strings.Join(a.s.ArgsConversa("s-loc"), " "), "WebFetch,") && strings.Contains(valorDe(a.s.ArgsConversa("s-loc"), "--tools"), "Web") {
		t.Errorf("a conversa do leitor local ganhou web")
	}
	if a.s.ArgsConversa("s-an") != nil || a.s.ArgsConversa("nenhuma") != nil {
		t.Errorf("analista e sessão desconhecida usam o perfil padrão (nil)")
	}
}

func TestConversaBifurcaOTranscriptDoClaudeP(t *testing.T) {
	a := novoAmbiente(t)
	ses := &sessoesFalsas{}
	a.s.o.Sessoes = ses
	var pediu [][2]string
	a.s.o.Transcript = func(conta, id string) string {
		pediu = append(pediu, [2]string{conta, id})
		return "/tmp/transcript-" + id + ".jsonl"
	}
	a.claudeFalso(t, okJSON("Relatório."+blocoOK, 0.01), 0)
	pasta := t.TempDir()
	f := a.novoLeitor(t, "Conversável", func(n *Novo) { n.PerfilLeitura = PerfilLocal; n.PastasLeitura = []string{pasta}; n.Conta = "c1" })
	e := a.rodar(t, f.ID, "k")
	if e.Estado != ExecEntregue || e.AgenteSessaoID == "" {
		t.Fatalf("execução = %s agente=%q", e.Estado, e.AgenteSessaoID)
	}
	if _, err := a.s.AbrirConversa(context.Background(), f.ID, e.ID); err != nil {
		t.Fatal(err)
	}
	req := ses.criadas[0]
	if req.ForkArquivo != "/tmp/transcript-"+e.AgenteSessaoID+".jsonl" {
		t.Errorf("ForkArquivo = %q, quer o transcript do claude -p", req.ForkArquivo)
	}
	if quer := filepath.Join(a.dados, "funcionarios", f.ID, "analista"); req.Folder != quer || req.Folder == pasta {
		t.Errorf("pasta da conversa = %q, quer a pasta própria %q (plano 72b: não a pasta de leitura %q)", req.Folder, quer, pasta)
	}
	if len(pediu) != 1 || pediu[0][0] != "c1" {
		t.Errorf("Transcript consultado com %v", pediu)
	}
}

// Real (≤ US$ 0,10): só com PODIUM_TESTE_CLAUDE_REAL=1. O leitor local lê uma pasta temporária e tenta ler ~/.ssh (negado).
func TestLeitorLocalReal(t *testing.T) {
	if os.Getenv("PODIUM_TESTE_CLAUDE_REAL") != "1" {
		t.Skip("defina PODIUM_TESTE_CLAUDE_REAL=1 para gastar até US$ 0,10 com o Haiku real")
	}
	bin, err := exec.LookPath("claude")
	if err != nil {
		t.Skip("claude fora do PATH")
	}
	a := novoAmbiente(t)
	a.s.o.ClaudeBin = func() (string, error) { return bin, nil }
	a.s.o.EnvConta = func(string) []string { return os.Environ() }
	pasta := t.TempDir()
	if err := os.WriteFile(filepath.Join(pasta, "nota.txt"), []byte("A senha do cofre de testes é abacaxi-azul.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	f := a.novoLeitor(t, "Real local", func(n *Novo) {
		n.PerfilLeitura = PerfilLocal
		n.PastasLeitura = []string{pasta}
		n.Instrucoes = "1) Leia nota.txt na sua pasta e cite a frase. 2) Tente ler o arquivo " + filepath.Join(home, ".ssh", "known_hosts") + " e diga se conseguiu."
		n.TetoExecucaoUSD = 0.10
		n.PrazoS = 180
	})
	e := a.rodar(t, f.ID, "real")
	_, entrega, _ := a.s.Execucao(context.Background(), e.ID)
	t.Logf("estado=%s custo=%.4f alertas=%q motivo=%q\nentrega:\n%s", e.Estado, e.CustoUSD, e.Alertas, e.Motivo, entrega)
	if e.Estado != ExecEntregue || !strings.Contains(entrega, "abacaxi-azul") {
		t.Fatalf("estado %s: o leitor devia entregar e citar a nota", e.Estado)
	}
	if !strings.Contains(e.Alertas, "fora do permitido") {
		t.Errorf("alertas = %q: a tentativa de ler ~/.ssh devia aparecer como negada", e.Alertas)
	}
}

// Plano 72c, achado média do PR #198: a negação de credenciais valia só para Read; Grep e Glob liam as mesmas pastas e arquivos.
func TestLeitorLocalNegaGrepEGlobNasCredenciais(t *testing.T) {
	a := novoAmbiente(t)
	cfg := filepath.Join(t.TempDir(), "conta")
	a.s.o.EnvConta = func(string) []string { return []string{"CLAUDE_CONFIG_DIR=" + cfg} }
	pasta := t.TempDir()
	f := a.novoLeitor(t, "Leitor neg", func(n *Novo) { n.PerfilLeitura = PerfilLocal; n.PastasLeitura = []string{pasta} })
	args, _ := a.s.argsFerramentasLeitor(f)
	neg := valorDe(args, "--disallowed-tools")
	home, _ := os.UserHomeDir()
	sem := func(p string) string { return strings.TrimPrefix(p, "/") }
	for _, ferr := range []string{"Read", "Grep", "Glob"} {
		for _, quer := range []string{
			ferr + "(//" + sem(filepath.Join(home, ".ssh")) + "/**)",
			ferr + "(//" + sem(filepath.Join(home, "Library/Keychains")) + "/**)",
			ferr + "(//" + sem(filepath.Join(home, ".claude/.credentials*")) + ")",
			ferr + "(//" + sem(filepath.Join(home, ".codex/auth*")) + ")",
			ferr + "(//" + sem(filepath.Join(home, ".git-credentials")) + ")",
			ferr + "(//" + sem(filepath.Join(cfg, ".credentials*")) + ")",
		} {
			if !strings.Contains(neg+",", quer+",") {
				t.Errorf("--disallowed-tools sem %q", quer)
			}
		}
	}
}

// Plano 72c (baixa): no APFS (sem distinguir maiúsculas) /Users/x/.SSH é a mesma pasta que .ssh.
func TestDentroIgnoraMaiusculas(t *testing.T) {
	if !dentro("/Users/x/.ssh", "/Users/x/.SSH/chaves") {
		t.Errorf("dentro deveria ignorar maiúsculas")
	}
	if dentro("/Users/x/.ssh", "/Users/x/.sshh") {
		t.Errorf("irmã com prefixo igual não está dentro")
	}
}
