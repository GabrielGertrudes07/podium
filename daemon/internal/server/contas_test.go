package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/accounts"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// setupContas sobe o servidor com a validação de conta e a rota /v1/accounts reais do plano 03.
func setupContas(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	svc := &accounts.Service{Reg: accounts.NewMemory(map[string]accounts.Entry{"principal": {Name: "Principal"}, "trabalho": {Name: "Trabalho"}})}
	m := session.New(st, session.Options{Launcher: shLauncher{"cat"}, PendingAfter: 200 * time.Millisecond,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second, CheckAccount: svc.Check})
	ts := httptest.NewServer(New(m, Options{Token: tok, MountAccounts: func(mux *http.ServeMux) { accounts.RegisterRoutes(mux, svc) }}).Handler())
	t.Cleanup(func() { ts.Close(); m.Shutdown(); st.Close() })
	return &env{t: t, ts: ts, m: m, dir: dir}
}

func corpoConta(e *env, conta string) string {
	return fmt.Sprintf(`{"title":"t","area":"pessoal","agent":"claude","model":"m","effort":"low","account":%q,"folder":%q}`, conta, e.dir)
}

func (e *env) total() int {
	_, _, b := e.do("GET", "/v1/sessions?status=all", "")
	var l api.SessionList
	json.Unmarshal(b, &l)
	return len(l.Items)
}

func TestContaObrigatoriaAusenteOuDesconhecidaDa400SemCriarSessao(t *testing.T) {
	e := setupContas(t)
	for _, c := range []string{"", "   ", "fantasma"} {
		code, _, b := e.do("POST", "/v1/sessions", corpoConta(e, c))
		if code != 400 || errCode(b) != "invalid_request" {
			t.Errorf("conta %q = %d %s", c, code, b)
		}
	}
	if n := e.total(); n != 0 {
		t.Fatalf("sessões criadas apesar do 400: %d", n)
	}
	if code, _, b := e.do("POST", "/v1/sessions", corpoConta(e, "principal")); code != 201 {
		t.Fatalf("conta válida = %d %s", code, b)
	}
}

func TestMesmaIdempotencyKeyNaoDuplicaComContaValidada(t *testing.T) {
	e := setupContas(t)
	c1, _, _ := e.do("POST", "/v1/sessions", corpoConta(e, "principal"), "Idempotency-Key", "k1")
	c2, h, _ := e.do("POST", "/v1/sessions", corpoConta(e, "principal"), "Idempotency-Key", "k1")
	if c1 != 201 || c2 != 200 || h.Get("Idempotent-Replay") != "true" || e.total() != 1 {
		t.Fatalf("c1=%d c2=%d replay=%q total=%d", c1, c2, h.Get("Idempotent-Replay"), e.total())
	}
}

func TestResumeMantemContaOriginalEDesconhecidaDa400(t *testing.T) {
	e := setupContas(t)
	var s api.Session
	_, _, b := e.do("POST", "/v1/sessions", corpoConta(e, "principal"))
	json.Unmarshal(b, &s)
	e.do("DELETE", "/v1/sessions/"+s.ID, "")
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/resume", `{"account":"fantasma"}`); code != 400 || errCode(b) != "invalid_request" {
		t.Fatalf("resume conta desconhecida = %d %s", code, b)
	}
	code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/resume", `{}`)
	if code != 200 {
		t.Fatalf("resume vazio = %d %s", code, b)
	}
	var r api.Session
	json.Unmarshal(b, &r)
	if r.Account != "principal" {
		t.Errorf("resume trocou a conta: %q", r.Account)
	}
}

func TestFiltrosAreaEContaCombinados(t *testing.T) {
	e := setupContas(t)
	mk := func(area, conta string) {
		b := strings.Replace(corpoConta(e, conta), `"pessoal"`, `"`+area+`"`, 1)
		if code, _, body := e.do("POST", "/v1/sessions", b); code != 201 {
			t.Fatalf("%d %s", code, body)
		}
	}
	mk("pessoal", "principal")
	mk("trabalho", "principal")
	mk("trabalho", "trabalho")
	n := func(q string) int {
		_, _, b := e.do("GET", "/v1/sessions"+q, "")
		var l api.SessionList
		json.Unmarshal(b, &l)
		return len(l.Items)
	}
	for q, want := range map[string]int{"": 3, "?area=trabalho": 2, "?area=pessoal": 1, "?account=principal": 2, "?account=trabalho": 1,
		"?area=trabalho&account=principal": 1, "?area=pessoal&account=trabalho": 0, "?account=nao-existe": 0} {
		if got := n(q); got != want {
			t.Errorf("GET /v1/sessions%s = %d, esperado %d", q, got, want)
		}
	}
}

func TestAccountsRealExigeTokenEListaAsContas(t *testing.T) {
	e := setupContas(t)
	r, _ := http.NewRequest("GET", e.ts.URL+"/v1/accounts", nil)
	resp, _ := http.DefaultClient.Do(r)
	if resp.StatusCode != 401 {
		t.Fatalf("sem token = %d", resp.StatusCode)
	}
	code, _, b := e.do("GET", "/v1/accounts", "")
	var l api.AccountList
	if code != 200 || json.Unmarshal(b, &l) != nil || len(l.Items) != 2 {
		t.Fatalf("accounts = %d %s", code, b)
	}
}

// Plano 53, prova de ponta a ponta no servidor: conta cadastrada pela API vale na criação de sessão sem reiniciar nada;
// com sessão viva a remoção dá 409; encerrada a sessão, remove, e a conta deixa de valer.
func TestContaCadastradaPelaAPIValeSemReiniciarERemoverRespeitaSessaoViva(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	reg, err := accounts.OpenRegistry(accounts.DefaultPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	svc := &accounts.Service{Reg: reg, DataDir: dir}
	m := session.New(st, session.Options{Launcher: shLauncher{"cat"}, PendingAfter: 200 * time.Millisecond,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second, CheckAccount: svc.Check})
	svc.Live = func(ctx context.Context) (map[string]int, error) {
		l, _ := m.List(ctx, session.Filter{})
		n := map[string]int{}
		for _, x := range l {
			n[x.Account]++
		}
		return n, nil
	}
	ts := httptest.NewServer(New(m, Options{Token: tok, MountAccounts: func(mux *http.ServeMux) { accounts.RegisterRoutes(mux, svc) }}).Handler())
	t.Cleanup(func() { ts.Close(); m.Shutdown(); st.Close() })
	e := &env{t: t, ts: ts, m: m, dir: dir}

	if code, _, b := e.do("POST", "/v1/sessions", corpoConta(e, "nova")); code != 400 {
		t.Fatalf("antes de cadastrar a conta não existe: %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/accounts", `{"name":"Nova","provider":"claude","own_folder":true}`); code != 201 {
		t.Fatalf("cadastro = %d %s", code, b)
	}
	code, _, b := e.do("POST", "/v1/sessions", corpoConta(e, "nova"))
	var s api.Session
	json.Unmarshal(b, &s)
	if code != 201 {
		t.Fatalf("sessão na conta recém-cadastrada = %d %s", code, b)
	}
	if code, _, b := e.do("DELETE", "/v1/accounts/nova", ""); code != 409 || errCode(b) != "conflict" {
		t.Fatalf("remover com sessão viva = %d %s", code, b)
	}
	if code, _, _ := e.do("DELETE", "/v1/sessions/"+s.ID, ""); code != 204 && code != 200 {
		t.Fatalf("encerrar a sessão = %d", code)
	}
	if code, _, b := e.do("DELETE", "/v1/accounts/nova", ""); code != 204 {
		t.Fatalf("remover sem sessão viva = %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions", corpoConta(e, "nova")); code != 400 {
		t.Fatalf("conta removida deixa de valer: %d %s", code, b)
	}
}
