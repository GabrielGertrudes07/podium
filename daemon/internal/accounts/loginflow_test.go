package accounts

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// claudeFalso imita `claude auth login`: grava o ambiente e o pid, mostra o link como o claude de verdade (com \r e o convite para
// colar), lê o código da entrada e sai 0 só com o código "bom#estado". Conta cada execução.
func claudeFalso(t *testing.T) (bin, rastro string) {
	t.Helper()
	d := t.TempDir()
	rastro = filepath.Join(d, "rastro")
	script := `#!/bin/sh
echo "$$ $* CFG=${CLAUDE_CONFIG_DIR-ausente} CX=${CODEX_HOME-ausente} PODIUM=${PODIUM_SESSION_ID-ausente}" >> ` + rastro + `
printf 'Opening browser to sign in…\r\nIf the browser didn'"'"'t open, visit:\nhttps://claude.ai/oauth/authorize?code=true&state=abc\nPaste code here if prompted > '
read codigo
if [ "$codigo" = "bom#estado" ]; then echo "Login successful."; exit 0; fi
echo "Couldn't log in: That code wasn't accepted."
exit 1
`
	bin = filepath.Join(d, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, rastro
}

func fluxos(t *testing.T, bin string, depois func(string)) *LoginFlows {
	t.Helper()
	l := &LoginFlows{ClaudeBin: bin, CodexBin: bin, Depois: depois}
	t.Cleanup(func() { l.CancelarTodos(); l.Esperar() })
	return l
}

func esperarFluxo(t *testing.T, l *LoginFlows, conta string, ok func(api.AccountLoginFlow) bool) api.AccountLoginFlow {
	t.Helper()
	fim := time.Now().Add(5 * time.Second)
	for {
		f := l.Get(conta)
		if ok(f) {
			return f
		}
		if time.Now().After(fim) {
			t.Fatalf("o fluxo de %s não chegou ao estado esperado: %+v", conta, f)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func linhas(t *testing.T, p string) []string {
	t.Helper()
	b, _ := os.ReadFile(p)
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// Plano 72 (A): "Fazer login" abria uma sessão do claude com "/login" colado pelo daemon. Numa pasta nova o claude mostra primeiro a
// escolha de tema e o login dele; numa pasta já usada, o aviso "confia nesta pasta?" com "Não, sair" marcado. Nenhum dos dois dispara
// o SessionStart, então o daemon colava "/login⏎" depois de 30 s em cima da tela: o Enter escolhia "Não, sair" (a sessão morria) ou
// mandava "/login" como código de login. Agora o daemon roda `claude auth login` (sem tema, sem aviso de pasta), mostra o link e recebe
// o código colado; o fim do processo diz se deu certo.
func TestLoginClaudeMostraOLinkAceitaOCodigoETerminaOK(t *testing.T) {
	bin, rastro := claudeFalso(t)
	var concluidas atomic.Int32
	l := fluxos(t, bin, func(conta string) {
		if conta == "nova" {
			concluidas.Add(1)
		}
	})
	t.Setenv("PODIUM_SESSION_ID", "da-sessao-do-daemon")
	f, err := l.Start("nova", Entry{Name: "Nova", ClaudeConfigDir: "/contas/nova"})
	if err != nil || f.State != api.LoginFlowWaiting || !f.AcceptsCode {
		t.Fatalf("Start: %+v %v", f, err)
	}
	f = esperarFluxo(t, l, "nova", func(f api.AccountLoginFlow) bool { return f.URL != "" })
	if f.URL != "https://claude.ai/oauth/authorize?code=true&state=abc" {
		t.Fatalf("link = %q", f.URL)
	}
	if _, err := l.Code("nova", "bom#estado"); err != nil {
		t.Fatal(err)
	}
	f = esperarFluxo(t, l, "nova", func(f api.AccountLoginFlow) bool { return f.State != api.LoginFlowWaiting })
	if f.State != api.LoginFlowOK || concluidas.Load() != 1 {
		t.Fatalf("fim: %+v concluídas=%d", f, concluidas.Load())
	}
	r := linhas(t, rastro)
	if len(r) != 1 || !strings.Contains(r[0], " auth login --claudeai CFG=/contas/nova CX=ausente PODIUM=ausente") {
		t.Fatalf("argumentos/ambiente do claude: %q", r)
	}
}

// Código recusado: o fluxo termina "failed" com a frase do claude (sem o link), e Depois não roda.
func TestLoginCodigoRecusadoFalhaComAMensagemDoAgente(t *testing.T) {
	bin, _ := claudeFalso(t)
	var concluidas atomic.Int32
	l := fluxos(t, bin, func(string) { concluidas.Add(1) })
	l.Start("nova", Entry{Name: "Nova"})
	esperarFluxo(t, l, "nova", func(f api.AccountLoginFlow) bool { return f.URL != "" })
	l.Code("nova", "errado")
	f := esperarFluxo(t, l, "nova", func(f api.AccountLoginFlow) bool { return f.State != api.LoginFlowWaiting })
	if f.State != api.LoginFlowFailed || !strings.Contains(f.Message, "That code wasn't accepted") || strings.Contains(f.Message, "https://") {
		t.Fatalf("falha: %+v", f)
	}
	if concluidas.Load() != 0 {
		t.Fatal("login recusado não conclui")
	}
}

// Dois cliques em "Fazer login" (ou duas telas abertas) reaproveitam o mesmo login: um processo só por conta. Terminado, um novo
// Start começa outro.
func TestLoginSegundoStartReaproveitaOEmAndamento(t *testing.T) {
	bin, rastro := claudeFalso(t)
	l := fluxos(t, bin, nil)
	a, _ := l.Start("nova", Entry{Name: "Nova"})
	esperarFluxo(t, l, "nova", func(f api.AccountLoginFlow) bool { return f.URL != "" })
	b, _ := l.Start("nova", Entry{Name: "Nova"})
	if a.StartedAt != b.StartedAt || len(linhas(t, rastro)) != 1 {
		t.Fatalf("segundo Start abriu outro login: %+v %+v %q", a, b, linhas(t, rastro))
	}
	l.Code("nova", "errado")
	esperarFluxo(t, l, "nova", func(f api.AccountLoginFlow) bool { return f.State == api.LoginFlowFailed })
	l.Start("nova", Entry{Name: "Nova"})
	esperarFluxo(t, l, "nova", func(f api.AccountLoginFlow) bool { return f.State == api.LoginFlowWaiting && f.URL != "" })
	if n := len(linhas(t, rastro)); n != 2 {
		t.Fatalf("depois do fim, novo Start roda de novo: %d execuções", n)
	}
}

// Cancelar mata o processo do login (pelo pid que o daemon guardou, nunca por nome) e o fluxo fica "canceled".
func TestLoginCancelarMataOProcesso(t *testing.T) {
	bin, rastro := claudeFalso(t)
	l := fluxos(t, bin, nil)
	l.Start("nova", Entry{Name: "Nova"})
	esperarFluxo(t, l, "nova", func(f api.AccountLoginFlow) bool { return f.URL != "" })
	pid, _ := strconv.Atoi(strings.Fields(linhas(t, rastro)[0])[0])
	f, err := l.Cancel("nova")
	if err != nil {
		t.Fatal(err)
	}
	f = esperarFluxo(t, l, "nova", func(f api.AccountLoginFlow) bool { return f.State != api.LoginFlowWaiting })
	if f.State != api.LoginFlowCanceled {
		t.Fatalf("cancelar: %+v", f)
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatalf("o processo %d do login continua vivo", pid)
	}
}

// Passou do prazo (o dono abandonou o navegador): o processo morre e a tela diz o que aconteceu.
func TestLoginPassouDoPrazo(t *testing.T) {
	bin, _ := claudeFalso(t)
	l := fluxos(t, bin, nil)
	l.Timeout = 300 * time.Millisecond
	l.Start("nova", Entry{Name: "Nova"})
	f := esperarFluxo(t, l, "nova", func(f api.AccountLoginFlow) bool { return f.State != api.LoginFlowWaiting })
	if f.State != api.LoginFlowFailed || !strings.Contains(f.Message, "tempo") {
		t.Fatalf("prazo: %+v", f)
	}
}

// Codex: `codex login` com CODEX_HOME da conta; não aceita código colado (o login termina pelo navegador).
func TestLoginCodexNaoAceitaCodigo(t *testing.T) {
	bin, rastro := claudeFalso(t)
	l := fluxos(t, bin, nil)
	f, err := l.Start("cx", Entry{Name: "Codex", Provider: api.ProviderOpenAI, CodexHome: "/contas/cx"})
	if err != nil || f.AcceptsCode {
		t.Fatalf("Start codex: %+v %v", f, err)
	}
	esperarFluxo(t, l, "cx", func(f api.AccountLoginFlow) bool { return f.URL != "" })
	var conf *ConflictError
	if _, err := l.Code("cx", "bom#estado"); !errors.As(err, &conf) {
		t.Fatalf("Code no Codex: %v", err)
	}
	if r := linhas(t, rastro); !strings.Contains(r[0], " login CFG=ausente CX=/contas/cx") {
		t.Fatalf("argumentos do codex: %q", r)
	}
}

func TestLoginCodigoInvalidoOuSemFluxo(t *testing.T) {
	bin, _ := claudeFalso(t)
	l := fluxos(t, bin, nil)
	var conf *ConflictError
	if _, err := l.Code("nova", "bom#estado"); !errors.As(err, &conf) {
		t.Fatalf("código sem login em andamento: %v", err)
	}
	l.Start("nova", Entry{Name: "Nova"})
	for _, c := range []string{"", "   ", "linha1\nlinha2", strings.Repeat("x", 2000)} {
		if _, err := l.Code("nova", c); err == nil {
			t.Errorf("código %q deveria ser recusado", c)
		}
	}
	if g := l.Get("outra"); g.State != api.LoginFlowIdle || g.Account != "outra" {
		t.Fatalf("Get sem fluxo: %+v", g)
	}
}

// As rotas: POST começa (202), GET acompanha, /code manda o código, DELETE cancela; conta desconhecida = 404.
func TestRotasDoLogin(t *testing.T) {
	bin, _ := claudeFalso(t)
	s, _, _ := casa(t)
	s.Add(ctx(), api.CreateAccountRequest{Name: "Nova", Provider: "claude", OwnFolder: true})
	s.Logins = fluxos(t, bin, nil)
	mux := http.NewServeMux()
	RegisterRoutes(mux, s)
	do := func(method, path, body string) (int, api.AccountLoginFlow) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewBufferString(body)))
		var f api.AccountLoginFlow
		json.Unmarshal(rec.Body.Bytes(), &f)
		return rec.Code, f
	}
	if c, _ := do("POST", "/v1/accounts/fantasma/login", ""); c != 404 {
		t.Fatalf("conta desconhecida: %d", c)
	}
	if c, f := do("POST", "/v1/accounts/nova/login", ""); c != 202 || f.State != api.LoginFlowWaiting {
		t.Fatalf("POST: %d %+v", c, f)
	}
	esperarFluxo(t, s.Logins, "nova", func(f api.AccountLoginFlow) bool { return f.URL != "" })
	if c, f := do("GET", "/v1/accounts/nova/login", ""); c != 200 || f.URL == "" {
		t.Fatalf("GET: %d %+v", c, f)
	}
	if c, _ := do("POST", "/v1/accounts/nova/login/code", `{"code":""}`); c != 400 {
		t.Fatalf("código vazio: %d", c)
	}
	if c, f := do("DELETE", "/v1/accounts/nova/login", ""); c != 200 || (f.State != api.LoginFlowWaiting && f.State != api.LoginFlowCanceled) {
		t.Fatalf("DELETE: %d %+v", c, f)
	}
	esperarFluxo(t, s.Logins, "nova", func(f api.AccountLoginFlow) bool { return f.State == api.LoginFlowCanceled })
	if c, _ := do("POST", "/v1/accounts/nova/login/code", `{"code":"bom#estado"}`); c != 409 {
		t.Fatalf("código depois de cancelar: %d", c)
	}
}

// Trava do dono (plano 72): o código colado do login nunca aparece em log, resposta de API ou mensagem de erro, nem quando o agente o
// repete na própria saída. Aqui o "claude" ecoa o código recusado na saída padrão e na de erro, e o JSON malformado leva o código.
func TestLoginCodigoNuncaApareceEmLogNemEmResposta(t *testing.T) {
	d := t.TempDir()
	bin := filepath.Join(d, "claude")
	script := `#!/bin/sh
echo "https://claude.ai/oauth/authorize?code=true&state=abc"
read codigo
echo "Invalid code: $codigo"
echo "erro: o código $codigo não vale" >&2
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	velho := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(velho) })

	const segredo = "SEGREDO-abc123#estado-xyz"
	s, _, _ := casa(t)
	s.Add(ctx(), api.CreateAccountRequest{Name: "Nova", Provider: "claude", OwnFolder: true})
	s.Logins = fluxos(t, bin, nil)
	mux := http.NewServeMux()
	RegisterRoutes(mux, s)
	var respostas bytes.Buffer
	do := func(method, path, body string) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewBufferString(body)))
		respostas.Write(rec.Body.Bytes())
		return rec.Code
	}
	do("POST", "/v1/accounts/nova/login", "")
	esperarFluxo(t, s.Logins, "nova", func(f api.AccountLoginFlow) bool { return f.URL != "" })
	if c := do("POST", "/v1/accounts/nova/login/code", `{"code":"`+segredo+`", "extra": "`+segredo+`"}`); c != 400 {
		t.Fatalf("campo desconhecido: %d", c)
	}
	if c := do("POST", "/v1/accounts/nova/login/code", `{"code":"`+segredo+`"`); c != 400 {
		t.Fatalf("JSON cortado: %d", c)
	}
	if c := do("POST", "/v1/accounts/nova/login/code", `{"code":"`+segredo+`"}`); c != 200 {
		t.Fatalf("código: %d", c)
	}
	f := esperarFluxo(t, s.Logins, "nova", func(f api.AccountLoginFlow) bool { return f.State != api.LoginFlowWaiting })
	do("GET", "/v1/accounts/nova/login", "")
	do("POST", "/v1/accounts/nova/login/code", `{"code":"`+segredo+`"}`) // 409 depois do fim
	s.Logins.Esperar()
	if f.State != api.LoginFlowFailed || !strings.Contains(f.Message, "[código omitido]") {
		t.Fatalf("a falha ainda diz o que houve: %+v", f)
	}
	for _, onde := range []struct{ nome, txt string }{{"log", logs.String()}, {"respostas", respostas.String()}, {"mensagem", f.Message}} {
		if strings.Contains(onde.txt, "SEGREDO") || strings.Contains(onde.txt, "abc123") {
			t.Errorf("o código colado apareceu em %s: %q", onde.nome, onde.txt)
		}
	}
}
