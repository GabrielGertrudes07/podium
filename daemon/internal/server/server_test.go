package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

const tok = "token-de-teste"

type shLauncher struct{ script string }

func (l shLauncher) Command(s session.Spec) (session.Command, error) {
	return session.Command{Path: "/bin/sh", Args: []string{"-c", l.script}, Dir: s.Session.Folder}, nil
}

type env struct {
	t   *testing.T
	ts  *httptest.Server
	m   *session.Manager
	dir string
}

func setup(t *testing.T, script string) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	m := session.New(st, session.Options{Launcher: shLauncher{script}, PendingAfter: 200 * time.Millisecond,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second,
		CheckAccount: func(a, _ string) error {
			if a == "esgotada" {
				return &session.RateLimitedError{RetryAfter: 30, Msg: "cota esgotada"}
			}
			return nil
		}})
	ts := httptest.NewServer(New(m, Options{Token: tok}).Handler())
	t.Cleanup(func() { ts.Close(); m.Shutdown(); st.Close() })
	return &env{t: t, ts: ts, m: m, dir: dir}
}

func (e *env) do(method, path, body string, hdr ...string) (int, http.Header, []byte) {
	e.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	r, _ := http.NewRequest(method, e.ts.URL+path, rd)
	r.Header.Set("Authorization", "Bearer "+tok)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, b
}

func (e *env) body(folderOverride string) string {
	f := e.dir
	if folderOverride != "" {
		f = folderOverride
	}
	b, _ := json.Marshal(api.CreateSessionRequest{Title: "t", Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: f})
	return string(b)
}

func (e *env) create() api.Session {
	e.t.Helper()
	code, _, b := e.do("POST", "/v1/sessions", e.body(""))
	if code != 201 {
		e.t.Fatalf("create = %d %s", code, b)
	}
	var s api.Session
	json.Unmarshal(b, &s)
	return s
}

func errCode(b []byte) string {
	var env api.ErrorEnvelope
	json.Unmarshal(b, &env)
	return env.Error.Code
}

func TestAuthObrigatoriaForaDoHealthz(t *testing.T) {
	e := setup(t, "cat")
	resp, _ := http.Get(e.ts.URL + "/healthz")
	if resp.StatusCode != 200 {
		t.Fatalf("healthz = %d", resp.StatusCode)
	}
	for _, p := range []string{"/v1/sessions", "/v1/accounts", "/v1/events", "/v1/sessions/x/stream"} {
		resp, _ := http.Get(e.ts.URL + p)
		if resp.StatusCode != 401 {
			t.Errorf("%s sem token = %d, quer 401", p, resp.StatusCode)
		}
	}
	r, _ := http.NewRequest("GET", e.ts.URL+"/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer errado")
	if resp, _ := http.DefaultClient.Do(r); resp.StatusCode != 401 {
		t.Errorf("token errado = %d", resp.StatusCode)
	}
}

func TestCicloCompletoDaSessaoPelaAPI(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	if s.Status != "parada" || s.EndedAt != nil || s.ParentID != nil {
		t.Fatalf("criada: %+v", s)
	}
	if code, _, b := e.do("GET", "/v1/sessions/"+s.ID, ""); code != 200 || !bytes.Contains(b, []byte(`"parent_id":null`)) {
		t.Fatalf("get = %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/input", `{"text":"olá"}`); code != 202 || !bytes.Contains(b, []byte(`"accepted":true`)) {
		t.Fatalf("input = %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/rename", `{"title":"novo nome"}`); code != 200 || !bytes.Contains(b, []byte("novo nome")) {
		t.Fatalf("rename = %d %s", code, b)
	}
	if code, _, _ := e.do("DELETE", "/v1/sessions/"+s.ID, ""); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code, _, _ := e.do("DELETE", "/v1/sessions/"+s.ID, ""); code != 204 {
		t.Fatalf("delete repetido = %d, quer 204", code)
	}
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/input", `{"text":"x"}`); code != 409 || errCode(b) != "session_ended" {
		t.Fatalf("input em encerrada = %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/resume", ``); code != 200 || !bytes.Contains(b, []byte(`"status":"parada"`)) {
		t.Fatalf("resume sem corpo = %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/resume", `{}`); code != 409 || errCode(b) != "session_not_ended" {
		t.Fatalf("resume de viva = %d %s", code, b)
	}
}

func TestErrosDoContrato(t *testing.T) {
	e := setup(t, "cat")
	casos := []struct {
		nome, metodo, path, corpo string
		code                      int
		erro                      string
	}{
		{"get inexistente", "GET", "/v1/sessions/nao-existe", "", 404, "not_found"},
		{"delete inexistente", "DELETE", "/v1/sessions/nao-existe", "", 404, "not_found"},
		{"input inexistente", "POST", "/v1/sessions/nao-existe/input", `{"text":"x"}`, 404, "not_found"},
		{"tree inexistente", "GET", "/v1/sessions/nao-existe/tree", "", 404, "not_found"},
		{"rota inexistente", "GET", "/v1/nada", "", 404, "not_found"},
		{"corpo inválido", "POST", "/v1/sessions", `{`, 400, "invalid_request"},
		{"campo desconhecido", "POST", "/v1/sessions", `{"foo":1}`, 400, "invalid_request"},
		{"enum inválido", "POST", "/v1/sessions", `{"area":"x","agent":"claude","model":"m","effort":"low","account":"a","folder":"/tmp"}`, 400, "invalid_request"},
		{"cota esgotada", "POST", "/v1/sessions", `{"area":"pessoal","agent":"claude","model":"m","effort":"low","account":"esgotada","folder":"` + e.dir + `"}`, 429, "rate_limited"},
		{"status de filtro inválido", "GET", "/v1/sessions?status=voando", "", 400, "invalid_request"},
		{"input vazio", "POST", "/v1/sessions/x/input", `{"text":""}`, 400, "invalid_request"},
	}
	// "input vazio" precisa de sessão real para chegar na validação
	s := e.create()
	casos[len(casos)-1].path = "/v1/sessions/" + s.ID + "/input"
	for _, c := range casos {
		code, hdr, b := e.do(c.metodo, c.path, c.corpo)
		if code != c.code || errCode(b) != c.erro {
			t.Errorf("%s: %d %s, quer %d %s", c.nome, code, b, c.code, c.erro)
		}
		if c.code == 429 && hdr.Get("Retry-After") != "30" {
			t.Errorf("%s: Retry-After = %q", c.nome, hdr.Get("Retry-After"))
		}
	}
}

func TestRotasDeOutrosPlanosRespondem501(t *testing.T) {
	e := setup(t, "cat")
	for _, r := range [][2]string{{"GET", "/v1/accounts"}, {"GET", "/v1/queue"}, {"POST", "/v1/queue/x/decide"},
		{"GET", "/v1/cost/summary"}, {"GET", "/v1/cost/sessions/x"}} {
		code, _, b := e.do(r[0], r[1], "")
		if code != 501 || errCode(b) != "not_implemented" {
			t.Errorf("%s %s = %d %s", r[0], r[1], code, b)
		}
	}
}

func TestIdempotencyKeyPelaAPI(t *testing.T) {
	e := setup(t, "cat")
	code, _, b1 := e.do("POST", "/v1/sessions", e.body(""), "Idempotency-Key", "abc")
	code2, hdr, b2 := e.do("POST", "/v1/sessions", e.body(""), "Idempotency-Key", "abc")
	if code != 201 || code2 != 200 || hdr.Get("Idempotent-Replay") != "true" || !bytes.Equal(b1, b2) {
		t.Fatalf("replay: %d/%d %q\n%s\n%s", code, code2, hdr.Get("Idempotent-Replay"), b1, b2)
	}
	if code, _, b := e.do("POST", "/v1/sessions", strings.Replace(e.body(""), `"t"`, `"outro"`, 1), "Idempotency-Key", "abc"); code != 409 || errCode(b) != "idempotency_conflict" {
		t.Fatalf("corpo diferente = %d %s", code, b)
	}
	if e.m.LiveCount() != 1 {
		t.Fatalf("subiram %d processos", e.m.LiveCount())
	}
	if code, _, b := e.do("POST", "/v1/sessions", e.body(""), "Idempotency-Key", strings.Repeat("k", 201)); code != 400 {
		t.Fatalf("chave longa = %d %s", code, b)
	}
}

func TestCriacoesSimultaneasComAMesmaChaveCriamUmaSo(t *testing.T) {
	e := setup(t, "cat")
	var wg sync.WaitGroup
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _, _ := e.do("POST", "/v1/sessions", e.body(""), "Idempotency-Key", "mesma")
			codes <- c
		}()
	}
	wg.Wait()
	close(codes)
	n201 := 0
	for c := range codes {
		if c == 201 {
			n201++
		} else if c != 200 {
			t.Errorf("código inesperado %d", c)
		}
	}
	if n201 != 1 || e.m.LiveCount() != 1 {
		t.Fatalf("201=%d processos=%d, quer 1 e 1", n201, e.m.LiveCount())
	}
}

func TestListaEFiltros(t *testing.T) {
	e := setup(t, "cat")
	a := e.create()
	b := e.create()
	e.do("DELETE", "/v1/sessions/"+b.ID, "")
	list := func(q string) []api.Session {
		_, _, body := e.do("GET", "/v1/sessions"+q, "")
		var l api.SessionList
		if err := json.Unmarshal(body, &l); err != nil || l.Items == nil {
			t.Fatalf("lista %s: %v %s", q, err, body)
		}
		return l.Items
	}
	if got := list(""); len(got) != 1 || got[0].ID != a.ID {
		t.Errorf("padrão deveria vir sem encerradas: %+v", got)
	}
	if got := list("?status=all"); len(got) != 2 {
		t.Errorf("status=all = %d", len(got))
	}
	if got := list("?status=encerrada"); len(got) != 1 || got[0].ID != b.ID {
		t.Errorf("status=encerrada = %+v", got)
	}
	if got := list("?area=trabalho"); len(got) != 0 {
		t.Errorf("area=trabalho = %d", len(got))
	}
	if got := list("?orchestrator=true"); len(got) != 0 {
		t.Errorf("orchestrator=true = %d", len(got))
	}
}

func dial(t *testing.T, e *env, path string) (*websocket.Conn, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+path, &websocket.DialOptions{
		Subprotocols: []string{api.WSProtocol, api.WSTokenPrefix + tok},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c, ctx
}

func readUntil(t *testing.T, ctx context.Context, c *websocket.Conn, want string) string {
	t.Helper()
	var acc string
	for !strings.Contains(acc, want) {
		typ, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("lendo até %q: %v (veio %q)", want, err, acc)
		}
		if typ == websocket.MessageBinary {
			acc += string(b)
		}
	}
	return acc
}

func TestStreamDoTerminalEntradaSaidaEResize(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	c, ctx := dial(t, e, "/v1/sessions/"+s.ID+"/stream")
	if err := c.Write(ctx, websocket.MessageBinary, []byte("ping\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, ctx, c, "ping")
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatal(err)
	}
	// controle inválido fecha com 1003
	c2, ctx2 := dial(t, e, "/v1/sessions/"+s.ID+"/stream")
	c2.Write(ctx2, websocket.MessageText, []byte(`{"type":"resize","cols":0,"rows":0}`))
	var err error
	for err == nil { // o scrollback chega antes do fechamento
		_, _, err = c2.Read(ctx2)
	}
	if websocket.CloseStatus(err) != websocket.StatusUnsupportedData {
		t.Fatalf("controle inválido: %v", err)
	}
}

func TestDoisAnexosNoMesmoTerminalEScrollbackParaQuemChegaDepois(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	a, ctxA := dial(t, e, "/v1/sessions/"+s.ID+"/stream")
	a.Write(ctxA, websocket.MessageBinary, []byte("primeiro\r"))
	readUntil(t, ctxA, a, "primeiro")

	b, ctxB := dial(t, e, "/v1/sessions/"+s.ID+"/stream")
	readUntil(t, ctxB, b, "primeiro") // scrollback
	a.Write(ctxA, websocket.MessageBinary, []byte("segundo\r"))
	readUntil(t, ctxA, a, "segundo")
	readUntil(t, ctxB, b, "segundo")
}

func TestStreamFechaComExitQuandoOProcessoTermina(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	c, ctx := dial(t, e, "/v1/sessions/"+s.ID+"/stream")
	go func() { time.Sleep(100 * time.Millisecond); e.do("DELETE", "/v1/sessions/"+s.ID, "") }()
	for {
		typ, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("fechou sem o controle exit: %v", err)
		}
		if typ == websocket.MessageText {
			var ctl api.StreamControl
			json.Unmarshal(b, &ctl)
			if ctl.Type != api.StreamExit {
				t.Fatalf("controle = %s", b)
			}
			return
		}
	}
}

func TestStreamAntesDoUpgradeDaErroEmJSON(t *testing.T) {
	e := setup(t, "cat")
	if code, _, b := e.do("GET", "/v1/sessions/nao-existe/stream", ""); code != 404 || errCode(b) != "not_found" {
		t.Fatalf("stream inexistente = %d %s", code, b)
	}
	s := e.create()
	e.do("DELETE", "/v1/sessions/"+s.ID, "")
	if code, _, b := e.do("GET", "/v1/sessions/"+s.ID+"/stream", ""); code != 409 || errCode(b) != "session_ended" {
		t.Fatalf("stream de encerrada = %d %s", code, b)
	}
}

func TestEventosChegamPeloWebSocket(t *testing.T) {
	e := setup(t, "cat")
	c, ctx := dial(t, e, "/v1/events")
	time.Sleep(50 * time.Millisecond) // a assinatura nasce depois do upgrade
	s := e.create()
	e.m.Apply(ctx, s.ID, statusPrompt())
	seen := map[string]bool{}
	for !(seen[api.EventSessionCreated] && seen[api.EventSessionStatus]) {
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("eventos vistos %v: %v", seen, err)
		}
		var ev api.Event
		if json.Unmarshal(b, &ev) != nil || ev.At == "" {
			t.Fatalf("evento malformado: %s", b)
		}
		seen[ev.Type] = true
	}
}

func TestWebSocketComOrigemNaoPermitidaERecusado(t *testing.T) {
	e := setup(t, "cat")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/v1/events", &websocket.DialOptions{
		Subprotocols: []string{api.WSProtocol, api.WSTokenPrefix + tok},
		HTTPHeader:   http.Header{"Origin": []string{"https://site-malicioso.example"}},
	})
	if err == nil {
		t.Fatal("origem estranha conseguiu abrir o WebSocket")
	}
	if resp != nil && resp.StatusCode != 403 {
		t.Errorf("status = %d, quer 403", resp.StatusCode)
	}
}

func TestArvoreOrquestradoraEExecutoras(t *testing.T) {
	e := setup(t, "cat")
	pai := e.create()
	// regra do plano 04: só orquestradora tem executoras; sessão parada (cat) é relançada com resume
	if code, _, b := e.do("POST", "/v1/sessions/"+pai.ID+"/orchestrator", `{"orchestrator":true}`); code != 200 {
		t.Fatalf("marcar orquestradora = %d %s", code, b)
	}
	r := strings.Replace(e.body(""), `"parent_id":null`, `"parent_id":"`+pai.ID+`"`, 1)
	if !strings.Contains(r, pai.ID) {
		t.Fatalf("corpo sem parent_id: %s", r)
	}
	if code, _, b := e.do("POST", "/v1/sessions", r); code != 201 {
		t.Fatalf("filha = %d %s", code, b)
	}
	if code, _, b := e.do("DELETE", "/v1/sessions/"+pai.ID, ""); code != 409 || errCode(b) != "has_active_children" {
		t.Fatalf("delete do pai = %d %s", code, b)
	}
	code, _, b := e.do("GET", "/v1/sessions/"+pai.ID+"/tree", "")
	var tr api.TreeNode
	if code != 200 || json.Unmarshal(b, &tr) != nil || len(tr.Children) != 1 || tr.Children[0].Children == nil {
		t.Fatalf("tree = %d %s", code, b)
	}
}

// Plano 57 (A): desvirar com executoras vivas pergunta ao dono (409 com código próprio); "keep" só desmarca e "end" encerra as filhas.
// Plano 71: com executora viva "voltar a normal" é sempre recusado (409 orchestrator_has_children). O campo
// `children` do plano 57 é ignorado: nem "manter" nem "encerrar" desmarca, e nada muda na mãe nem na filha.
func TestDesvirarOrquestradoraComExecutorasVivasPeloHTTP(t *testing.T) {
	casos := []struct {
		nome, corpo string
		code        int
		errCodigo   string
		filhaViva   bool
		orq         bool
	}{
		{"sem escolha", `{"orchestrator":false}`, 409, "orchestrator_has_children", true, true},
		{"children manter é ignorado", `{"orchestrator":false,"children":"keep"}`, 409, "orchestrator_has_children", true, true},
		{"children encerrar não encerra", `{"orchestrator":false,"children":"end"}`, 409, "orchestrator_has_children", true, true},
		{"children inválido também é ignorado", `{"orchestrator":false,"children":"talvez"}`, 409, "orchestrator_has_children", true, true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			e := setup(t, "cat")
			pai := e.create()
			if code, _, b := e.do("POST", "/v1/sessions/"+pai.ID+"/orchestrator", `{"orchestrator":true}`); code != 200 {
				t.Fatalf("marcar = %d %s", code, b)
			}
			r := strings.Replace(e.body(""), `"parent_id":null`, `"parent_id":"`+pai.ID+`"`, 1)
			code, _, b := e.do("POST", "/v1/sessions", r)
			if code != 201 {
				t.Fatalf("filha = %d %s", code, b)
			}
			var filha api.Session
			_ = json.Unmarshal(b, &filha)
			code, _, b = e.do("POST", "/v1/sessions/"+pai.ID+"/orchestrator", c.corpo)
			if code != c.code || (c.errCodigo != "" && errCode(b) != c.errCodigo) {
				t.Fatalf("desvirar = %d %s, quer %d %s", code, b, c.code, c.errCodigo)
			}
			_, _, b = e.do("GET", "/v1/sessions/"+pai.ID, "")
			var got api.Session
			_ = json.Unmarshal(b, &got)
			if got.Orchestrator != c.orq {
				t.Errorf("orchestrator = %v, quer %v", got.Orchestrator, c.orq)
			}
			_, _, b = e.do("GET", "/v1/sessions/"+filha.ID, "")
			var f api.Session
			_ = json.Unmarshal(b, &f)
			if (f.EndedAt == nil) != c.filhaViva {
				t.Errorf("filha viva = %v, quer %v", f.EndedAt == nil, c.filhaViva)
			}
		})
	}
}

// Plano 35: o tamanho do xterm vai na URL do stream e o daemon o aplica ao PTY antes de enviar o primeiro byte.
// Sem isso o agente (Codex principalmente) desenha a primeira tela em 120x32 e a cauda dela fica fora do xterm.
func TestStreamAplicaOTamanhoDaURLAntesDoPrimeiroByte(t *testing.T) {
	casos := []struct {
		nome, query, quer string
	}{
		{"tamanho do xterm", "?cols=100&rows=30", "30 100"},
		{"sem tamanho: padrão do daemon", "", "32 120"},
		{"tamanho inválido é ignorado", "?cols=0&rows=abc", "32 120"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			e := setup(t, `read x; echo "tam=$(stty size)"; cat`)
			s := e.create()
			ws, ctx := dial(t, e, "/v1/sessions/"+s.ID+"/stream"+c.query)
			if err := ws.Write(ctx, websocket.MessageBinary, []byte("go\r")); err != nil {
				t.Fatal(err)
			}
			readUntil(t, ctx, ws, "tam="+c.quer)
		})
	}
}
