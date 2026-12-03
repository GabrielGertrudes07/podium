package accounts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

// fakeSecurity troca o /usr/bin/security por um script: sai 0 para os serviços do Keychain listados e 44 (item não
// achado) para os demais. Os testes nunca tocam o Keychain real.
func fakeSecurity(t *testing.T, servicos ...string) {
	t.Helper()
	var casos strings.Builder
	for _, s := range servicos {
		fmt.Fprintf(&casos, "  %q) exit 0;;\n", s)
	}
	script := "#!/bin/sh\nfor a; do last=$a; done\ncase \"$last\" in\n" + casos.String() + "esac\nexit 44\n"
	p := filepath.Join(t.TempDir(), "security")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := securityBin
	securityBin = p
	t.Cleanup(func() { securityBin = old })
}

// casa cria um HOME vazio e um serviço de contas em arquivo, com a pasta de dados dentro do HOME.
func casa(t *testing.T) (*Service, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "") // o ambiente real do desenvolvedor não entra no teste
	t.Setenv("CODEX_HOME", "")
	fakeSecurity(t)
	dados := filepath.Join(home, "dados")
	reg, err := OpenRegistry(DefaultPath(dados))
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Reg: reg, DataDir: dados}, home, dados
}

func ctx() context.Context { return context.Background() }

func req(nome, prov string) api.CreateAccountRequest {
	return api.CreateAccountRequest{Name: nome, Provider: prov}
}

func TestAddPastaPadraoVsPropriaVsExistente(t *testing.T) {
	s, home, dados := casa(t)
	existente := filepath.Join(home, ".claude-trabalho")
	os.Mkdir(existente, 0o700)
	arquivo := filepath.Join(home, "arquivo.txt")
	os.WriteFile(arquivo, []byte("x"), 0o600)

	casos := []struct {
		nome   string
		r      api.CreateAccountRequest
		folder string
		erro   string // "invalid" | "conflict" | ""
		id     string
	}{
		{"padrão do Claude", req("Pessoal", "claude"), api.FolderDefault, "", "pessoal"},
		{"padrão do Codex", req("Codex", "codex"), api.FolderDefault, "", "codex"},
		{"pasta própria", api.CreateAccountRequest{Name: "Trabalho", Provider: "claude", OwnFolder: true}, api.FolderOwn, "", "trabalho"},
		{"pasta existente", api.CreateAccountRequest{Name: "Outra", Provider: "anthropic", Dir: existente}, api.FolderCustom, "", "outra"},
		{"pasta própria do codex", api.CreateAccountRequest{Name: "Codex 2", Provider: "openai", OwnFolder: true}, api.FolderOwn, "", "codex-2"},
		{"segunda conta na pasta padrão do Claude", req("Pessoal 2", "claude"), "", "conflict", ""},
		{"mesma pasta existente", api.CreateAccountRequest{Name: "Repetida", Provider: "claude", Dir: existente}, "", "conflict", ""},
		{"pasta que não existe", api.CreateAccountRequest{Name: "Fantasma", Provider: "claude", Dir: filepath.Join(home, "nao-existe")}, "", "invalid", ""},
		{"pasta é arquivo", api.CreateAccountRequest{Name: "Arq", Provider: "claude", Dir: arquivo}, "", "invalid", ""},
		{"caminho relativo", api.CreateAccountRequest{Name: "Rel", Provider: "claude", Dir: "pasta/x"}, "", "invalid", ""},
		{"dir e own_folder juntos", api.CreateAccountRequest{Name: "Dois", Provider: "claude", Dir: existente, OwnFolder: true}, "", "invalid", ""},
		{"provedor inválido", req("Gemini", "google"), "", "invalid", ""},
		{"nome vazio", req("   ", "claude"), "", "invalid", ""},
		{"nome sem letra nem número", req("!!!", "claude"), "", "invalid", ""},
		{"nome com 61 caracteres", req(strings.Repeat("a", 61), "claude"), "", "invalid", ""},
		{"nome duplicado (maiúsculas não contam)", req("TRABALHO", "codex"), "", "conflict", ""},
	}
	for _, c := range casos {
		a, err := s.Add(ctx(), c.r)
		var inv *session.InvalidError
		var conf *ConflictError
		switch c.erro {
		case "":
			if err != nil {
				t.Errorf("%s: %v", c.nome, err)
				continue
			}
			if a.ID != c.id || a.Folder != c.folder {
				t.Errorf("%s: id=%q folder=%q, esperado %q %q", c.nome, a.ID, a.Folder, c.id, c.folder)
			}
		case "invalid":
			if !errors.As(err, &inv) {
				t.Errorf("%s: esperado InvalidError, veio %v", c.nome, err)
			}
		case "conflict":
			if !errors.As(err, &conf) {
				t.Errorf("%s: esperado ConflictError, veio %v", c.nome, err)
			}
		}
	}
	if n := len(s.Reg.Snapshot()); n != 5 {
		t.Errorf("recusadas não podem gravar: %d contas, esperado 5", n)
	}
	// pasta própria: criada com modo 700 dentro dos dados, e é o que a conta guarda
	e, _ := s.Reg.Get("trabalho")
	if !strings.HasPrefix(e.ClaudeConfigDir, filepath.Join(dados, "contas")) && !strings.Contains(e.ClaudeConfigDir, "contas/trabalho") {
		t.Errorf("pasta própria fora de <dados>/contas: %q", e.ClaudeConfigDir)
	}
	if st, err := os.Stat(e.ClaudeConfigDir); err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Errorf("pasta própria deve existir com modo 700: %v %v", st, err)
	}
	if st, _ := os.Stat(filepath.Join(dados, "contas")); st.Mode().Perm() != 0o700 {
		t.Errorf("contas/ com modo %v", st.Mode().Perm())
	}
	// o codex de pasta própria guarda codex_home, não claude_config_dir
	if c2, _ := s.Reg.Get("codex-2"); c2.CodexHome == "" || c2.ClaudeConfigDir != "" {
		t.Errorf("codex com pasta própria: %+v", c2)
	}
	// pasta padrão: campos vazios (o launcher não exporta variável nenhuma)
	if p, _ := s.Reg.Get("pessoal"); p.ClaudeConfigDir != "" || p.CodexHome != "" {
		t.Errorf("padrão deve ficar vazio: %+v", p)
	}
	if st, _ := os.Stat(DefaultPath(dados)); st.Mode().Perm() != 0o600 {
		t.Errorf("accounts.json com modo %v", st.Mode().Perm())
	}
}

// Achado 2.4: ~/.claude escrito por extenso é a pasta padrão e vira vazio (com a variável o Claude Code procura o
// item do Keychain com sufixo de hash e a conta fica sem login).
func TestPastaPadraoPorExtensoViraVazia(t *testing.T) {
	s, home, _ := casa(t)
	os.Mkdir(filepath.Join(home, ".claude"), 0o700)
	a, err := s.Add(ctx(), api.CreateAccountRequest{Name: "Padrão", Provider: "claude", Dir: filepath.Join(home, ".claude") + "/"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Folder != api.FolderDefault {
		t.Errorf("folder = %q", a.Folder)
	}
	if e, _ := s.Reg.Get(a.ID); e.ClaudeConfigDir != "" {
		t.Errorf("claude_config_dir = %q, esperado vazio", e.ClaudeConfigDir)
	}
	// e já existe a conta da pasta padrão: pedir de novo, agora com o vazio, é conflito
	if _, err := s.Add(ctx(), req("Outro nome", "claude")); err == nil {
		t.Error("segunda conta na pasta padrão deveria ser recusada")
	}
	// um accounts.json antigo, escrito à mão com ~/.claude, é normalizado ao ler
	p := filepath.Join(t.TempDir(), "accounts.json")
	os.WriteFile(p, []byte(`{"x":{"claude_config_dir":"~/.claude","codex_home":"`+filepath.Join(home, ".codex")+`"}}`), 0o600)
	m, err := Load(p)
	if err != nil || m["x"].ClaudeConfigDir != "" || m["x"].CodexHome != "" {
		t.Fatalf("Load não normalizou: %+v %v", m, err)
	}
}

func TestIdComAcentoEColisao(t *testing.T) {
	s, _, _ := casa(t)
	a, _ := s.Add(ctx(), api.CreateAccountRequest{Name: "Conta Silvério", Provider: "claude", OwnFolder: true})
	b, _ := s.Add(ctx(), api.CreateAccountRequest{Name: "conta  silverio!", Provider: "claude", OwnFolder: true})
	if a.ID != "conta-silverio" || b.ID != "conta-silverio-2" {
		t.Fatalf("ids = %q e %q", a.ID, b.ID)
	}
	ea, _ := s.Reg.Get(a.ID)
	eb, _ := s.Reg.Get(b.ID)
	if ea.ClaudeConfigDir == eb.ClaudeConfigDir {
		t.Fatal("duas contas não podem dividir a pasta")
	}
}

func TestRenomearMantemIdECustoEBarraNomeRepetido(t *testing.T) {
	s, _, _ := casa(t)
	a, _ := s.Add(ctx(), api.CreateAccountRequest{Name: "Um", Provider: "claude", OwnFolder: true})
	s.Add(ctx(), api.CreateAccountRequest{Name: "Dois", Provider: "claude", OwnFolder: true})
	r, err := s.Rename(ctx(), a.ID, "  Primeira  ")
	if err != nil || r.ID != a.ID || r.Name != "Primeira" {
		t.Fatalf("renomear: %+v %v", r, err)
	}
	var conf *ConflictError
	if _, err := s.Rename(ctx(), a.ID, "dois"); !errors.As(err, &conf) {
		t.Errorf("nome repetido: %v", err)
	}
	if _, err := s.Rename(ctx(), a.ID, "primeira"); err != nil {
		t.Errorf("trocar só a caixa do próprio nome é permitido: %v", err)
	}
	if _, err := s.Rename(ctx(), "fantasma", "X"); !errors.Is(err, ErrNotFound) {
		t.Errorf("inexistente: %v", err)
	}
	var inv *session.InvalidError
	if _, err := s.Rename(ctx(), a.ID, ""); !errors.As(err, &inv) {
		t.Errorf("vazio: %v", err)
	}
}

func TestRemoverRecusaComSessaoVivaENaoApagaAPasta(t *testing.T) {
	s, _, _ := casa(t)
	viva := map[string]int{}
	s.Live = func(context.Context) (map[string]int, error) { return viva, nil }
	a, _ := s.Add(ctx(), api.CreateAccountRequest{Name: "Trabalho", Provider: "claude", OwnFolder: true})
	e, _ := s.Reg.Get(a.ID)

	viva[a.ID] = 2
	var conf *ConflictError
	err := s.Remove(ctx(), a.ID)
	if !errors.As(err, &conf) || !strings.Contains(err.Error(), "2 sessão") {
		t.Fatalf("com sessão viva: %v", err)
	}
	if _, ok := s.Reg.Get(a.ID); !ok {
		t.Fatal("a conta não pode sumir quando a remoção é recusada")
	}
	if l := s.List(ctx()); len(l) != 1 || l[0].LiveSessions != 2 {
		t.Errorf("a lista deve mostrar as sessões vivas: %+v", l)
	}

	viva[a.ID] = 0
	if err := s.Remove(ctx(), a.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Reg.Get(a.ID); ok {
		t.Error("a conta deveria ter sido removida")
	}
	if _, err := os.Stat(e.ClaudeConfigDir); err != nil {
		t.Errorf("a pasta de login não pode ser apagada: %v", err)
	}
	if err := s.Remove(ctx(), a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("remover de novo: %v", err)
	}
	// recadastrar o mesmo nome reaproveita a pasta (e o login que estava nela)
	b, err := s.Add(ctx(), api.CreateAccountRequest{Name: "Trabalho", Provider: "claude", OwnFolder: true})
	if err != nil {
		t.Fatal(err)
	}
	if e2, _ := s.Reg.Get(b.ID); e2.ClaudeConfigDir != e.ClaudeConfigDir {
		t.Errorf("a pasta deveria ser reaproveitada: %q vs %q", e2.ClaudeConfigDir, e.ClaudeConfigDir)
	}
}

// Recarregar sem reiniciar: quem grava por fora (CLI em outro processo, edição à mão) é visto pelo daemon.
func TestRegistroVeMudancaDeOutroProcessoSemReiniciar(t *testing.T) {
	s, _, dados := casa(t)
	if len(s.Reg.Snapshot()) != 0 {
		t.Fatal("começa vazio")
	}
	outro, err := OpenRegistry(DefaultPath(dados)) // "o CLI"
	if err != nil {
		t.Fatal(err)
	}
	cli := &Service{Reg: outro, DataDir: dados}
	if _, err := cli.Add(ctx(), req("Do CLI", "claude")); err != nil {
		t.Fatal(err)
	}
	if err := s.Check("do-cli", "claude"); err != nil {
		t.Fatalf("o daemon deveria ver a conta nova na hora (Check): %v", err)
	}
	if got := s.Login("do-cli"); got.Name != "Do CLI" {
		t.Errorf("Login = %+v", got)
	}
	if err := cli.Remove(ctx(), "do-cli"); err != nil {
		t.Fatal(err)
	}
	if err := s.Check("do-cli", "claude"); err == nil {
		t.Fatal("a conta removida pelo CLI não pode continuar valendo no daemon")
	}
	// arquivo editado à mão e quebrado: mantém a lista anterior em vez de zerar
	if _, err := s.Add(ctx(), req("Fica", "claude")); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(DefaultPath(dados), []byte(`{quebrado`), 0o600)
	if _, ok := s.Reg.Get("fica"); !ok {
		t.Error("arquivo ilegível não pode apagar as contas em memória")
	}
	os.WriteFile(DefaultPath(dados), []byte(`{"outra":{"name":"Outra"}}`), 0o600)
	if _, ok := s.Reg.Get("outra"); !ok {
		t.Error("arquivo corrigido deve ser relido")
	}
	if _, ok := s.Reg.Get("fica"); ok {
		t.Error("o arquivo é a fonte de verdade")
	}
}

// Dois processos cadastrando ao mesmo tempo não perdem conta (flock + releitura sob o lock).
func TestCadastroConcorrenteEntreProcessosNaoPerdeConta(t *testing.T) {
	_, _, dados := casa(t)
	const n = 24
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reg, err := OpenRegistry(DefaultPath(dados)) // cada uma como se fosse um processo
			if err != nil {
				t.Error(err)
				return
			}
			s := &Service{Reg: reg, DataDir: dados}
			if _, err := s.Add(ctx(), api.CreateAccountRequest{Name: fmt.Sprintf("conta %d", i), Provider: "claude", OwnFolder: true}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	reg, _ := OpenRegistry(DefaultPath(dados))
	if got := len(reg.Snapshot()); got != n {
		t.Fatalf("%d contas no arquivo, esperado %d", got, n)
	}
	if ents, _ := filepath.Glob(filepath.Join(dados, ".accounts-*.tmp")); len(ents) != 0 {
		t.Errorf("sobrou arquivo temporário: %v", ents)
	}
}

func TestLeituraEEscritaConcorrentesSemCorrida(t *testing.T) {
	s, _, _ := casa(t)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			s.Add(ctx(), api.CreateAccountRequest{Name: fmt.Sprintf("c%d", i), Provider: "claude", OwnFolder: true})
		}()
		go func() { defer wg.Done(); s.List(ctx()); s.Check("c1", "claude"); s.Roots() }()
	}
	wg.Wait()
}

func TestLoginClaudePeloKeychainECodexPeloAuthJSON(t *testing.T) {
	s, home, dados := casa(t)
	os.Mkdir(filepath.Join(home, ".claude"), 0o700)
	os.Mkdir(filepath.Join(home, ".codex"), 0o700)
	propria := filepath.Join(dados, "contas", "trabalho")
	fakeSecurity(t, KeychainService(""), KeychainService(propria)) // só o padrão e a pasta própria têm login

	pad, _ := s.Add(ctx(), req("Pessoal", "claude"))
	prop, _ := s.Add(ctx(), api.CreateAccountRequest{Name: "Trabalho", Provider: "claude", OwnFolder: true})
	sem, _ := s.Add(ctx(), api.CreateAccountRequest{Name: "Sem login", Provider: "claude", OwnFolder: true})
	cx, _ := s.Add(ctx(), req("Codex", "codex"))
	if pad.Login != api.LoginOK {
		t.Errorf("padrão com item no Keychain: %q", pad.Login)
	}
	// o hash vem do caminho com links resolvidos (o tmp do macOS é link): confere pelo que a conta guardou
	if e, _ := s.Reg.Get(prop.ID); e.ClaudeConfigDir != "" {
		fakeSecurity(t, KeychainService(""), KeychainService(e.ClaudeConfigDir))
	}
	byID := map[string]api.Account{}
	for _, a := range s.List(ctx()) {
		byID[a.ID] = a
	}
	if byID[prop.ID].Login != api.LoginOK || byID[sem.ID].Login != api.LoginOut {
		t.Errorf("pasta própria: %q (esperado logged_in); sem login: %q (esperado logged_out)", byID[prop.ID].Login, byID[sem.ID].Login)
	}
	if byID[cx.ID].Login != api.LoginOut {
		t.Errorf("codex sem auth.json: %q", byID[cx.ID].Login)
	}
	os.WriteFile(filepath.Join(home, ".codex", "auth.json"), []byte(`{}`), 0o600)
	if got := s.List(ctx())[3].Login; got != api.LoginOK {
		t.Errorf("codex com auth.json: %q", got)
	}
	// sem login não é "sem leitura": a cota segue degradada e o login diz por quê
	if byID[sem.ID].Quota != api.QuotaDegradada {
		t.Errorf("quota = %q", byID[sem.ID].Quota)
	}
	// Keychain que falha por outro motivo (não é "item não achado") = desconhecido, nunca "sem login"
	p := filepath.Join(t.TempDir(), "security")
	os.WriteFile(p, []byte("#!/bin/sh\nexit 36\n"), 0o755)
	securityBin = p
	if got := keychainLogin(ctx(), ""); got != api.LoginUnknown {
		t.Errorf("exit 36 = %q, esperado unknown", got)
	}
}

func TestSugestoesDetectamPadroesSemGravar(t *testing.T) {
	s, home, dados := casa(t)
	if got := s.Suggestions(ctx()); len(got) != 0 {
		t.Fatalf("sem ~/.claude nem ~/.codex: %+v", got)
	}
	os.Mkdir(filepath.Join(home, ".claude"), 0o700)
	os.Mkdir(filepath.Join(home, ".codex"), 0o700)
	os.WriteFile(filepath.Join(home, ".codex", "auth.json"), []byte(`{}`), 0o600)
	fakeSecurity(t, KeychainService(""))
	got := s.Suggestions(ctx())
	if len(got) != 2 || got[0].Provider != api.ProviderAnthropic || got[0].Login != api.LoginOK || got[0].Registered ||
		got[1].Provider != api.ProviderOpenAI || got[1].Login != api.LoginOK || got[0].Path != "~/.claude" || got[1].Path != "~/.codex" {
		t.Fatalf("sugestões: %+v", got)
	}
	if _, err := os.Stat(DefaultPath(dados)); !os.IsNotExist(err) {
		t.Fatal("sugerir nunca grava o accounts.json")
	}
	s.Add(ctx(), req("Claude", "claude"))
	if got := s.Suggestions(ctx()); !got[0].Registered || got[1].Registered {
		t.Errorf("registered depois de cadastrar o Claude: %+v", got)
	}
}

// Plano 197: conta logada numa pasta apontada por CLAUDE_CONFIG_DIR/CODEX_HOME também é detectada (com dir absoluto).
// Plano 240: ~/.codex só com tmp/ (o que `codex --version` cria) e ~/.claude sem credencial não são sugestão.
func TestSugestoesIgnoramPastaSemCredencial(t *testing.T) {
	s, home, _ := casa(t)
	os.MkdirAll(filepath.Join(home, ".codex", "tmp"), 0o700)
	os.Mkdir(filepath.Join(home, ".claude"), 0o700)
	fakeSecurity(t, "outro-servico") // Keychain sem o item do Claude: "sem login"
	if got := s.Suggestions(ctx()); len(got) != 0 {
		t.Fatalf("pasta sem credencial virou sugestão: %+v", got)
	}
	os.WriteFile(filepath.Join(home, ".codex", "auth.json"), []byte(`{}`), 0o600)
	got := s.Suggestions(ctx())
	if len(got) != 1 || got[0].Provider != api.ProviderOpenAI || got[0].Login != api.LoginOK {
		t.Fatalf("com auth.json deveria sugerir o Codex: %+v", got)
	}
}

func TestSugestoesDetectamPastasDeAmbiente(t *testing.T) {
	s, home, _ := casa(t)
	cl := filepath.Join(home, "outra-claude")
	cx := filepath.Join(home, "outro-codex")
	os.Mkdir(cl, 0o700)
	os.Mkdir(cx, 0o700)
	os.WriteFile(filepath.Join(cx, "auth.json"), []byte(`{}`), 0o600)
	t.Setenv("CLAUDE_CONFIG_DIR", cl)
	t.Setenv("CODEX_HOME", cx)
	fakeSecurity(t, KeychainService(cl))
	got := s.Suggestions(ctx())
	if len(got) != 2 || got[0].Path != cl || got[0].Login != api.LoginOK || got[1].Path != cx || got[1].Login != api.LoginOK {
		t.Fatalf("sugestões de ambiente: %+v", got)
	}
	if _, err := s.Add(ctx(), api.CreateAccountRequest{Name: "Claude", Provider: "claude", Dir: cl}); err != nil {
		t.Fatal(err)
	}
	if got := s.Suggestions(ctx()); !got[0].Registered || got[1].Registered {
		t.Errorf("registered depois de cadastrar a pasta do ambiente: %+v", got)
	}
}

func TestRootsVemDasContasMaisPadroes(t *testing.T) {
	s, home, dados := casa(t)
	s.Add(ctx(), req("Claude", "claude"))
	s.Add(ctx(), api.CreateAccountRequest{Name: "Trabalho", Provider: "claude", OwnFolder: true})
	s.Add(ctx(), api.CreateAccountRequest{Name: "Codex B", Provider: "codex", OwnFolder: true})
	cl, cx := s.Roots()
	want := func(l []string, sub string) bool {
		for _, p := range l {
			if strings.HasSuffix(p, sub) {
				return true
			}
		}
		return false
	}
	if !want(cl, filepath.Join(".claude", "projects")) || !want(cl, filepath.Join("contas", "trabalho", "projects")) || !want(cx, filepath.Join("contas", "codex-b", "sessions")) {
		t.Fatalf("roots: %v | %v (home %s, dados %s)", cl, cx, home, dados)
	}
}

// Plano 66: o coletor de custo precisa saber de qual conta é cada pasta de transcrições. Um id por conta, a pasta
// do provedor certo (Claude: projects; Codex: sessions) e a conta de login padrão apontando para ~/.claude.
func TestRootsByAccountUmaPastaPorContaEProvedor(t *testing.T) {
	s, home, _ := casa(t)
	s.Add(ctx(), req("Claude", "claude"))
	s.Add(ctx(), api.CreateAccountRequest{Name: "Trabalho", Provider: "claude", OwnFolder: true})
	s.Add(ctx(), api.CreateAccountRequest{Name: "Codex B", Provider: "codex", OwnFolder: true})
	got := s.RootsByAccount()
	if len(got) != 3 {
		t.Fatalf("contas: %v", got)
	}
	if d := got["claude"]; len(d) != 1 || d[0] != filepath.Join(home, ".claude", "projects") {
		t.Errorf("conta padrão = %v, quero ~/.claude/projects", d)
	}
	if d := got["trabalho"]; len(d) != 1 || !strings.HasSuffix(d[0], filepath.Join("contas", "trabalho", "projects")) {
		t.Errorf("trabalho = %v", d)
	}
	if d := got["codex-b"]; len(d) != 1 || !strings.HasSuffix(d[0], filepath.Join("contas", "codex-b", "sessions")) {
		t.Errorf("codex-b = %v", d)
	}
}

func TestRotasDeCadastro(t *testing.T) {
	s, _, _ := casa(t)
	mux := http.NewServeMux()
	RegisterRoutes(mux, s)
	do := func(method, path, body string) (int, string) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewBufferString(body)))
		return rec.Code, rec.Body.String()
	}
	code, b := do("POST", "/v1/accounts", `{"name":"Trabalho","provider":"claude","own_folder":true}`)
	var a api.Account
	json.Unmarshal([]byte(b), &a)
	if code != 201 || a.ID != "trabalho" || a.Folder != api.FolderOwn || a.Login != api.LoginOut {
		t.Fatalf("POST = %d %s", code, b)
	}
	if code, b := do("POST", "/v1/accounts", `{"name":"trabalho","provider":"codex"}`); code != 409 || !strings.Contains(b, `"conflict"`) {
		t.Errorf("nome repetido = %d %s", code, b)
	}
	if code, b := do("POST", "/v1/accounts", `{"name":"X","provider":"google"}`); code != 400 || !strings.Contains(b, "invalid_request") {
		t.Errorf("provedor = %d %s", code, b)
	}
	if code, _ := do("POST", "/v1/accounts", `{"name":"X","provider":"claude","extra":1}`); code != 400 {
		t.Errorf("campo desconhecido deve dar 400, deu %d", code)
	}
	if code, _ := do("POST", "/v1/accounts", `não é json`); code != 400 {
		t.Errorf("json inválido = %d", code)
	}
	if code, b := do("PATCH", "/v1/accounts/trabalho", `{"name":"Trampo"}`); code != 200 || !strings.Contains(b, "Trampo") {
		t.Errorf("PATCH = %d %s", code, b)
	}
	if code, _ := do("PATCH", "/v1/accounts/fantasma", `{"name":"Z"}`); code != 404 {
		t.Errorf("PATCH inexistente = %d", code)
	}
	s.Live = func(context.Context) (map[string]int, error) { return map[string]int{"trabalho": 1}, nil }
	if code, b := do("DELETE", "/v1/accounts/trabalho", ""); code != 409 || !strings.Contains(b, "conflict") {
		t.Errorf("DELETE com sessão viva = %d %s", code, b)
	}
	s.Live = func(context.Context) (map[string]int, error) { return nil, errors.New("banco indisponível") }
	if code, b := do("DELETE", "/v1/accounts/trabalho", ""); code != 409 || !strings.Contains(b, "contar") {
		t.Errorf("DELETE sem saber das sessões vivas deve recusar: %d %s", code, b)
	}
	s.Live = nil
	if code, _ := do("DELETE", "/v1/accounts/trabalho", ""); code != 204 {
		t.Errorf("DELETE = %d", code)
	}
	if code, _ := do("DELETE", "/v1/accounts/trabalho", ""); code != 404 {
		t.Errorf("DELETE de novo = %d", code)
	}
	if code, b := do("GET", "/v1/accounts/sugestoes", ""); code != 200 || !strings.Contains(b, `"items"`) {
		t.Errorf("sugestoes = %d %s", code, b)
	}
	if code, b := do("GET", "/v1/accounts", ""); code != 200 || strings.Contains(b, "null") {
		t.Errorf("lista = %d %s", code, b)
	}
}

// Plano 56: o teste de acesso ao Keychain traduz o exit code do `security` e nunca devolve nem expõe o segredo.
func TestKeychainProbeTraduzExitCode(t *testing.T) {
	s, _, _ := casa(t)
	s.Add(ctx(), req("Claude", api.ProviderAnthropic))
	s.Add(ctx(), req("Codex", api.ProviderOpenAI))
	casos := []struct {
		nome   string
		script string
		quer   string
	}{
		{"legível", "echo SEGREDO-NAO-VAZAR; exit 0", api.SetupOK},
		{"sem item (44)", "exit 44", api.SetupFalta},
		{"negado (51)", "exit 51", api.SetupNegado},
		{"negado (128)", "exit 128", api.SetupNegado},
		{"outro erro", "exit 36", api.SetupDesconhecido},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "security")
			// confere que o probe usa -w (é a leitura que faz o macOS autorizar) e o serviço do Keychain da pasta padrão
			script := "#!/bin/sh\ncase \"$*\" in *\"-w -s " + KeychainService("") + "\"*) ;; *) exit 99;; esac\n" + c.script + "\n"
			if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			old := securityBin
			securityBin = p
			t.Cleanup(func() { securityBin = old })
			got, ok := s.KeychainProbe(ctx(), "claude")
			if !ok || got != c.quer {
				t.Fatalf("probe = %q, %v; quer %q", got, ok, c.quer)
			}
		})
	}
	if _, ok := s.KeychainProbe(ctx(), "inexistente"); ok {
		t.Error("conta inexistente não tem Keychain")
	}
	if _, ok := s.KeychainProbe(ctx(), "codex"); ok {
		t.Error("conta Codex não usa o Keychain")
	}
}

func TestQuickNaoConsultaCota(t *testing.T) {
	s, _, _ := casa(t)
	s.Add(ctx(), req("Claude", api.ProviderAnthropic))
	s.Quota = nil
	got := s.Quick(ctx())
	if len(got) != 1 || got[0].ID != "claude" || got[0].Login != api.LoginOut {
		t.Fatalf("Quick = %+v", got)
	}
}

// Plano 64 (B): o nome é único entre TODAS as contas (Claude e Codex). Quem tenta "Trabalho" no Codex com um "Trabalho"
// do Claude já cadastrado precisa ler de qual agente é a conta existente, senão acha que a lista está errada.
func TestNomeRepetidoEntreAgentesDizQualAgenteJaTemONome(t *testing.T) {
	s, _, _ := casa(t)
	if _, err := s.Add(ctx(), api.CreateAccountRequest{Name: "Trabalho", Provider: "claude", OwnFolder: true}); err != nil {
		t.Fatal(err)
	}
	var conf *ConflictError
	_, err := s.Add(ctx(), api.CreateAccountRequest{Name: "trabalho", Provider: "codex", OwnFolder: true})
	if !errors.As(err, &conf) || !strings.Contains(conf.Msg, "Claude") {
		t.Fatalf("Add repetido entre agentes: %v", err)
	}
	b, _ := s.Add(ctx(), api.CreateAccountRequest{Name: "Outra", Provider: "codex", OwnFolder: true})
	_, err = s.Rename(ctx(), b.ID, "Trabalho")
	if !errors.As(err, &conf) || !strings.Contains(conf.Msg, "Claude") {
		t.Fatalf("Rename repetido entre agentes: %v", err)
	}
}
