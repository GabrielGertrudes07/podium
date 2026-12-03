package setup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/agentbin"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// contas é a fonte de contas dos testes (o pacote accounts tem os próprios).
type contas struct {
	lista []api.Account
	probe map[string]string
	mu    sync.Mutex
	n     int // quantas vezes o Keychain foi testado
}

func (c *contas) Quick(context.Context) []api.Account { return c.lista }
func (c *contas) KeychainProbe(_ context.Context, id string) (string, bool) {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	e, ok := c.probe[id]
	return e, ok
}

// bin cria um executável falso em dir com o corpo do script.
func bin(t *testing.T, dir, nome, corpo string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, nome), []byte("#!/bin/sh\n"+corpo+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// ambiente isola HOME e PATH: só o que o teste põe no PATH existe.
func ambiente(t *testing.T) (home, pathDir string) {
	t.Helper()
	home = t.TempDir()
	pathDir = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", pathDir)
	velho := agentbin.DiretoriosSistema
	agentbin.DiretoriosSistema = nil // a máquina real (Homebrew) não entra no teste
	t.Cleanup(func() { agentbin.DiretoriosSistema = velho })
	return home, pathDir
}

func item(t *testing.T, r api.SetupReport, id string) api.SetupItem {
	t.Helper()
	for _, it := range r.Items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("item %q ausente: %+v", id, r.Items)
	return api.SetupItem{}
}

func novo(c *contas) *Diagnostico {
	return &Diagnostico{Contas: c, Addr: "127.0.0.1:7777", Version: "teste", Timeout: 3 * time.Second}
}

func TestAgentesAchadosOuNao(t *testing.T) {
	home, pathDir := ambiente(t)
	c := &contas{}
	d := novo(c)

	t.Run("sem nenhum agente: essencial falta, com link", func(t *testing.T) {
		r := d.Executar(context.Background(), Opcoes{})
		if it := item(t, r, "claude"); it.Estado != api.SetupFalta || it.Essencial || it.Acao == nil || it.Acao.Tipo != api.SetupAcaoURL {
			t.Errorf("claude = %+v", it)
		}
		ag := item(t, r, "agente")
		if ag.Estado != api.SetupFalta || !ag.Essencial {
			t.Errorf("agente = %+v", ag)
		}
		if r.EssencialOK {
			t.Error("essencial_ok com agente faltando")
		}
	})
	t.Run("claude no PATH: caminho e versão; codex continua faltando sem tirar o essencial", func(t *testing.T) {
		bin(t, pathDir, "claude", `echo "2.9.1 (Claude Code)"`)
		r := d.Executar(context.Background(), Opcoes{})
		cl := item(t, r, "claude")
		if cl.Estado != api.SetupOK || !strings.Contains(cl.Detalhe, filepath.Join(pathDir, "claude")) || !strings.Contains(cl.Detalhe, "2.9.1") {
			t.Errorf("claude = %+v", cl)
		}
		if item(t, r, "codex").Estado != api.SetupFalta {
			t.Error("codex deveria faltar")
		}
		if item(t, r, "agente").Estado != api.SetupOK {
			t.Error("um agente achado basta para o essencial")
		}
	})
	t.Run("fora do PATH, em ~/.local/bin (caso do launchd)", func(t *testing.T) {
		bin(t, filepath.Join(home, ".local", "bin"), "codex", `echo "codex-cli 0.9"`)
		it := item(t, d.Executar(context.Background(), Opcoes{}), "codex")
		if it.Estado != api.SetupOK || !strings.Contains(it.Detalhe, ".local/bin/codex") {
			t.Errorf("codex = %+v", it)
		}
	})
	t.Run("binário que trava na versão: achado, mas a versão não impede o ok", func(t *testing.T) {
		bin(t, pathDir, "claude", `sleep 5`)
		d2 := novo(c)
		d2.Timeout = 300 * time.Millisecond
		ini := time.Now()
		it := item(t, d2.Executar(context.Background(), Opcoes{}), "claude")
		if time.Since(ini) > 3*time.Second {
			t.Errorf("o diagnóstico esperou o binário travado: %v", time.Since(ini))
		}
		if it.Estado != api.SetupOK || strings.Contains(it.Detalhe, "sleep") {
			t.Errorf("claude = %+v", it)
		}
	})
}

func TestContaLogada(t *testing.T) {
	ambiente(t)
	casos := []struct {
		nome  string
		lista []api.Account
		quer  string
	}{
		{"nenhuma conta", nil, api.SetupFalta},
		{"conta sem login", []api.Account{{ID: "a", Name: "A", Provider: "anthropic", Login: api.LoginOut}}, api.SetupFalta},
		{"login ilegível não conta como logada", []api.Account{{ID: "a", Provider: "anthropic", Login: api.LoginUnknown}}, api.SetupDesconhecido},
		{"uma logada entre duas", []api.Account{{ID: "a", Login: api.LoginOut}, {ID: "b", Provider: "openai", Login: api.LoginOK}}, api.SetupOK},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			r := novo(&contas{lista: c.lista}).Executar(context.Background(), Opcoes{})
			it := item(t, r, "conta")
			if it.Estado != c.quer || !it.Essencial {
				t.Fatalf("conta = %+v, quer estado %s", it, c.quer)
			}
			if c.quer != api.SetupOK && (it.Acao == nil || it.Acao.Tipo != api.SetupAcaoAba || it.Acao.Valor != "contas") {
				t.Errorf("a ação deveria abrir a aba Contas: %+v", it.Acao)
			}
		})
	}
}

func TestKeychainSoSobDemanda(t *testing.T) {
	ambiente(t)
	c := &contas{
		lista: []api.Account{{ID: "a", Name: "A", Provider: "anthropic"}, {ID: "b", Name: "B", Provider: "anthropic"}, {ID: "x", Name: "X", Provider: "openai"}},
		probe: map[string]string{"a": api.SetupOK, "b": api.SetupNegado},
	}
	d := novo(c)
	r := d.Executar(context.Background(), Opcoes{})
	if c.n != 0 {
		t.Fatalf("sem ?keychain=1 o Keychain foi tocado %d vez(es): repetiria o aviso do macOS", c.n)
	}
	if it := item(t, r, "keychain:a"); it.Estado != api.SetupDesconhecido || it.Essencial || !strings.Contains(it.Mensagem, "Testar") {
		t.Errorf("keychain:a sem teste = %+v", it)
	}
	for _, it := range r.Items {
		if it.ID == "keychain:x" {
			t.Error("conta Codex não tem item de Keychain")
		}
	}
	r = d.Executar(context.Background(), Opcoes{Keychain: true})
	if c.n != 2 {
		t.Errorf("probes = %d, esperado 2 (uma por conta Claude)", c.n)
	}
	if it := item(t, r, "keychain:a"); it.Estado != api.SetupOK {
		t.Errorf("keychain:a = %+v", it)
	}
	if it := item(t, r, "keychain:b"); it.Estado != api.SetupNegado || it.Acao == nil {
		t.Errorf("keychain:b = %+v", it)
	}
}

func TestGitEGh(t *testing.T) {
	_, pathDir := ambiente(t)
	d := novo(&contas{})
	t.Run("nada instalado", func(t *testing.T) {
		r := d.Executar(context.Background(), Opcoes{})
		for _, id := range []string{"git", "gh"} {
			if it := item(t, r, id); it.Estado != api.SetupFalta || it.Essencial || it.Acao == nil || it.Acao.Tipo != api.SetupAcaoComando {
				t.Errorf("%s = %+v", id, it)
			}
		}
		if it := item(t, r, "gh_login"); it.Estado == api.SetupOK {
			t.Errorf("gh_login sem gh: %+v", it)
		}
	})
	t.Run("git e gh instalados, gh sem login", func(t *testing.T) {
		bin(t, pathDir, "git", `echo "git version 2.50.0"`)
		bin(t, pathDir, "gh", `case "$1" in --version) echo "gh version 2.70.0";; auth) echo "You are not logged into any GitHub hosts" >&2; exit 1;; esac`)
		r := d.Executar(context.Background(), Opcoes{})
		if it := item(t, r, "git"); it.Estado != api.SetupOK || !strings.Contains(it.Detalhe, "2.50.0") {
			t.Errorf("git = %+v", it)
		}
		if it := item(t, r, "gh"); it.Estado != api.SetupOK {
			t.Errorf("gh = %+v", it)
		}
		if it := item(t, r, "gh_login"); it.Estado != api.SetupFalta || it.Acao == nil || it.Acao.Valor != "gh auth login" {
			t.Errorf("gh_login = %+v", it)
		}
	})
	t.Run("gh logado", func(t *testing.T) {
		bin(t, pathDir, "gh", `case "$1" in --version) echo "gh version 2.70.0";; esac; exit 0`)
		if it := item(t, d.Executar(context.Background(), Opcoes{}), "gh_login"); it.Estado != api.SetupOK {
			t.Errorf("gh_login = %+v", it)
		}
	})
}

func TestLaunchAgent(t *testing.T) {
	_, pathDir := ambiente(t)
	d := novo(&contas{})
	t.Run("launchctl ausente: não dá para saber", func(t *testing.T) {
		if it := item(t, d.Executar(context.Background(), Opcoes{}), "launchagent"); it.Estado != api.SetupDesconhecido {
			t.Errorf("launchagent = %+v", it)
		}
	})
	t.Run("não carregado: ensina o bootstrap", func(t *testing.T) {
		bin(t, pathDir, "launchctl", `echo "Could not find service" >&2; exit 113`)
		it := item(t, d.Executar(context.Background(), Opcoes{}), "launchagent")
		if it.Estado != api.SetupFalta || it.Essencial || it.Acao == nil || !strings.Contains(it.Acao.Valor, "launchctl bootstrap gui/") || !strings.Contains(it.Acao.Valor, "com.podium.podiumd.plist") {
			t.Errorf("launchagent = %+v", it)
		}
	})
	t.Run("carregado: confere o rótulo certo", func(t *testing.T) {
		bin(t, pathDir, "launchctl", `case "$2" in gui/*/com.podium.podiumd) echo "state = running"; exit 0;; esac; exit 113`)
		if it := item(t, d.Executar(context.Background(), Opcoes{}), "launchagent"); it.Estado != api.SetupOK {
			t.Errorf("launchagent = %+v", it)
		}
	})
}

func TestPastaProtegida(t *testing.T) {
	home, _ := ambiente(t)
	d := novo(&contas{})
	t.Run("sem pasta pedida", func(t *testing.T) {
		if it := item(t, d.Executar(context.Background(), Opcoes{}), "pasta"); it.Estado != api.SetupDesconhecido {
			t.Errorf("pasta = %+v", it)
		}
	})
	t.Run("legível", func(t *testing.T) {
		if it := item(t, d.Executar(context.Background(), Opcoes{Pasta: home}), "pasta"); it.Estado != api.SetupOK {
			t.Errorf("pasta = %+v", it)
		}
	})
	t.Run("inexistente", func(t *testing.T) {
		if it := item(t, d.Executar(context.Background(), Opcoes{Pasta: filepath.Join(home, "nao-existe")}), "pasta"); it.Estado != api.SetupFalta {
			t.Errorf("pasta = %+v", it)
		}
	})
	t.Run("EPERM: sem Acesso Total ao Disco", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root lê tudo")
		}
		fechada := filepath.Join(home, "Documents")
		if err := os.Mkdir(fechada, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(fechada, 0o700) })
		it := item(t, d.Executar(context.Background(), Opcoes{Pasta: fechada}), "pasta")
		if it.Estado != api.SetupNegado || it.Acao == nil || !strings.HasPrefix(it.Acao.Valor, "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles") {
			t.Errorf("pasta = %+v", it)
		}
		if !strings.Contains(it.Mensagem, "recompil") {
			t.Errorf("a mensagem deve avisar que recompilar pede de novo: %q", it.Mensagem)
		}
	})
	t.Run("FIFO não pendura o diagnóstico e arquivo comum não é pasta", func(t *testing.T) {
		fifo := filepath.Join(home, "fila")
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Skip("sem mkfifo: " + err.Error())
		}
		arq := filepath.Join(home, "arquivo.txt")
		if err := os.WriteFile(arq, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		feito := make(chan struct{})
		go func() {
			defer close(feito)
			for _, c := range []string{fifo, arq} {
				if it := item(t, d.Executar(context.Background(), Opcoes{Pasta: c}), "pasta"); it.Estado != api.SetupFalta || !strings.Contains(it.Mensagem, "não é uma pasta") {
					t.Errorf("%s: pasta = %+v", c, it)
				}
			}
		}()
		select {
		case <-feito:
		case <-time.After(5 * time.Second):
			t.Fatal("o diagnóstico travou numa pasta que é FIFO")
		}
	})
	t.Run("~/ expande", func(t *testing.T) {
		if it := item(t, d.Executar(context.Background(), Opcoes{Pasta: "~/"}), "pasta"); it.Estado != api.SetupOK {
			t.Errorf("pasta = %+v", it)
		}
	})
}

func TestEssencialOKSoComTudoEssencialOK(t *testing.T) {
	_, pathDir := ambiente(t)
	bin(t, pathDir, "claude", `echo 1.0`)
	ok := &contas{lista: []api.Account{{ID: "a", Provider: "anthropic", Login: api.LoginOK}}}
	r := novo(ok).Executar(context.Background(), Opcoes{})
	if !r.EssencialOK {
		t.Fatalf("daemon + agente + conta logada deveria bastar: %+v", r.Items)
	}
	for _, it := range r.Items {
		if it.Essencial && it.Estado != api.SetupOK {
			t.Errorf("essencial fora do ok: %+v", it)
		}
		if it.Titulo == "" || it.Mensagem == "" {
			t.Errorf("item sem título ou mensagem: %+v", it)
		}
	}
	if d := item(t, r, "daemon"); d.Estado != api.SetupOK || !strings.Contains(d.Detalhe, "teste") || !strings.Contains(d.Detalhe, "127.0.0.1:7777") {
		t.Errorf("daemon = %+v", d)
	}
}

func TestRotaTokenEPastaRelativa(t *testing.T) {
	ambiente(t)
	mux := http.NewServeMux()
	RegisterRoutes(mux, novo(&contas{}))
	ts := httptest.NewServer(mux)
	defer ts.Close()
	get := func(q string) (int, string) {
		resp, err := http.Get(ts.URL + "/v1/setup" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		return resp.StatusCode, b.String()
	}
	code, body := get("")
	var r api.SetupReport
	if code != 200 || json.Unmarshal([]byte(body), &r) != nil || len(r.Items) == 0 {
		t.Fatalf("GET /v1/setup = %d %s", code, body)
	}
	if code, _ := get("?pasta=relativa/x"); code != 400 {
		t.Errorf("pasta relativa = %d, esperado 400", code)
	}
	if code, _ := get("?pasta=" + os.TempDir() + "&keychain=1"); code != 200 {
		t.Errorf("pasta + keychain = %d", code)
	}
}

// Plano 63: a conta só vale se o provedor dela tem agente instalado (plano 56: só Codex instalado + só conta Claude
// dava "essencial ok" e nada abria).
func TestContaItemExigeContaDoProvedorInstalado(t *testing.T) {
	claude := api.Account{ID: "c", Provider: "anthropic", Login: api.LoginOK}
	codex := api.Account{ID: "x", Provider: "openai", Login: api.LoginOK}
	casos := []struct {
		nome                string
		contas              []api.Account
		temClaude, temCodex bool
		quer                string
	}{
		{"só Codex instalado e só conta Claude", []api.Account{claude}, false, true, api.SetupFalta},
		{"só Claude instalado e só conta Codex", []api.Account{codex}, true, false, api.SetupFalta},
		{"só Codex instalado e conta Codex", []api.Account{codex}, false, true, api.SetupOK},
		{"só Claude instalado e conta Claude", []api.Account{claude}, true, false, api.SetupOK},
		{"os dois instalados e uma conta qualquer", []api.Account{codex}, true, true, api.SetupOK},
		{"só Codex instalado, conta Claude logada e conta Codex sem login", []api.Account{claude, {ID: "y", Provider: "openai", Login: api.LoginOut}}, false, true, api.SetupFalta},
		{"nenhum agente: o item do agente é que falta, a conta segue valendo", []api.Account{claude}, false, false, api.SetupOK},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			it := contaItem(c.contas, c.temClaude, c.temCodex)
			if it.Estado != c.quer {
				t.Fatalf("estado = %s (%s), quer %s", it.Estado, it.Mensagem, c.quer)
			}
			if c.quer == api.SetupFalta && (it.Acao == nil || it.Acao.Valor != "contas") {
				t.Errorf("sem ação para a aba Contas: %+v", it.Acao)
			}
		})
	}
}

// contasDetecta é um contas que também enxerga o que já está logado neste Mac (plano 197).
type contasDetecta struct {
	contas
	achadas []api.AccountSuggestion
}

func (c *contasDetecta) Suggestions(context.Context) []api.AccountSuggestion { return c.achadas }

// Plano 197: com HOME falso e o agente logado na pasta padrão, o item "conta" segue "falta" (nada foi cadastrado),
// mas passa a carregar a conta detectada para o app oferecer "usar esta conta".
func TestContaDetectadaNaoCadastrada(t *testing.T) {
	ambiente(t)
	c := &contasDetecta{achadas: []api.AccountSuggestion{
		{Provider: api.ProviderAnthropic, Name: "Claude", Path: "~/.claude", Login: api.LoginOK},
		{Provider: api.ProviderOpenAI, Name: "Codex", Path: "~/.codex", Login: api.LoginOut},
		{Provider: api.ProviderAnthropic, Name: "Já", Path: "~/.outra", Login: api.LoginOK, Registered: true},
	}}
	it := item(t, (&Diagnostico{Contas: c, Addr: "127.0.0.1:7777", Version: "teste", Timeout: 3 * time.Second}).Executar(context.Background(), Opcoes{}), "conta")
	if it.Estado != api.SetupFalta {
		t.Fatalf("estado = %q, quero falta (nada cadastrado)", it.Estado)
	}
	if len(it.Sugestoes) != 1 || it.Sugestoes[0].Name != "Claude" {
		t.Fatalf("só a conta logada e ainda não cadastrada deve ser oferecida: %+v", it.Sugestoes)
	}
	if !strings.Contains(it.Mensagem, "detectada") {
		t.Errorf("a mensagem deveria citar a conta detectada: %q", it.Mensagem)
	}
}

func TestContaSemDetectorNaoQuebra(t *testing.T) {
	ambiente(t)
	it := item(t, novo(&contas{}).Executar(context.Background(), Opcoes{}), "conta")
	if len(it.Sugestoes) != 0 {
		t.Fatalf("sem detector não há sugestão: %+v", it.Sugestoes)
	}
}
