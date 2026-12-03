package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Rotas do modo chat (plano 67a) com o daemon sem PODIUM_CHAT: o contrato de erro tem que ser claro e igual ao do fake.

func TestChatRotasValidamOCorpoAntesDeTudo(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	base := "/v1/sessions/" + s.ID + "/messages"
	png := base64.StdEncoding.EncodeToString([]byte("não é png mas é base64"))
	casos := []struct{ nome, body string }{
		{"sem client_id", `{"text":"oi"}`},
		{"client_id grande demais", `{"client_id":"` + strings.Repeat("x", 101) + `","text":"oi"}`},
		{"vazia", `{"client_id":"c","text":"   "}`},
		{"texto enorme", `{"client_id":"c","text":"` + strings.Repeat("x", 100_001) + `"}`},
		{"imagem com tipo que não é imagem", `{"client_id":"c","anexos":[{"media_type":"application/pdf","data":"` + png + `"}]}`},
		{"imagem que não é base64", `{"client_id":"c","anexos":[{"media_type":"image/png","data":"@@@"}]}`},
		{"anexo vazio", `{"client_id":"c","anexos":[{"name":"x"}]}`},
		{"campo desconhecido", `{"client_id":"c","text":"oi","x":1}`},
	}
	for _, c := range casos {
		if code, _, b := e.do("POST", base, c.body); code != http.StatusBadRequest || errCode(b) != api.CodeInvalidRequest {
			t.Errorf("%s: %d %s", c.nome, code, b)
		}
	}
}

// Foto de celular em base64 passa de 1 MiB (teto do decodeBody): a mensagem do chat tem teto próprio (revisão do 67E),
// e os bytes têm que ser a imagem que o media_type declara.
func TestChatMensagemComImagemGrandeValidaTamanhoETipoNoDaemon(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	base := "/v1/sessions/" + s.ID + "/messages"
	img := func(cabeca []byte, n int) string {
		return base64.StdEncoding.EncodeToString(append(cabeca, make([]byte, n)...))
	}
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	corpo := func(mt, data string) string {
		return `{"client_id":"c","anexos":[{"media_type":"` + mt + `","data":"` + data + `"}]}`
	}
	// 2 MB de JPEG (≈2,7 MB de JSON): passa da validação (a sessão de terminal responde 409, não 400)
	if code, _, b := e.do("POST", base, corpo("image/jpeg", img(jpeg, 2<<20))); code == http.StatusBadRequest {
		t.Errorf("foto de 2 MB recusada pelo corpo: %d %s", code, b)
	}
	// 5 MB + 1: acima do teto da imagem
	if code, _, b := e.do("POST", base, corpo("image/jpeg", img(jpeg, chatImagemMax+1))); code != http.StatusBadRequest || errCode(b) != api.CodeInvalidRequest {
		t.Errorf("imagem acima de 5 MB: %d %s", code, b)
	}
	// bytes que não são a imagem declarada
	if code, _, b := e.do("POST", base, corpo("image/png", img([]byte("lixo"), 100))); code != http.StatusBadRequest {
		t.Errorf("lixo como image/png: %d %s", code, b)
	}
	if code, _, b := e.do("POST", base, corpo("image/png", img(jpeg, 100))); code != http.StatusBadRequest {
		t.Errorf("jpeg declarado como png: %d %s", code, b)
	}
	// corpo acima de 24 MiB
	if code, _, b := e.do("POST", base, `{"client_id":"c","text":"`+strings.Repeat("x", chatCorpoMax)+`"}`); code != http.StatusBadRequest {
		t.Errorf("corpo acima do teto: %d %.80s", code, b)
	}
	// anexos demais
	var muitos []string
	for i := 0; i <= chatAnexosMax; i++ {
		muitos = append(muitos, `{"name":"a","path":"/tmp/a"}`)
	}
	if code, _, b := e.do("POST", base, `{"client_id":"c","anexos":[`+strings.Join(muitos, ",")+`]}`); code != http.StatusBadRequest {
		t.Errorf("anexos demais: %d %s", code, b)
	}
}

func TestChatSessaoDeTerminalRecusaAsOperacoesDeChatComConflito(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	p := "/v1/sessions/" + s.ID
	for _, c := range []struct{ metodo, rota, body string }{
		{"POST", "/messages", `{"client_id":"c","text":"oi"}`},
		{"POST", "/interrupt", ""},
		{"GET", "/conversation", ""},
		{"GET", "/chat", ""}, // antes do upgrade: JSON, não WebSocket
	} {
		code, _, b := e.do(c.metodo, p+c.rota, c.body)
		if code != http.StatusConflict || errCode(b) != api.CodeConflict {
			t.Errorf("%s %s: %d %s", c.metodo, c.rota, code, b)
		}
	}
}

func TestPermissionModeValidaValorESessaoSemChat(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/permission-mode", `{"mode":"qualquer"}`); code != http.StatusBadRequest || errCode(b) != api.CodeInvalidRequest {
		t.Errorf("valor inválido: %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/permission-mode", `{"mode":"plan"}`); code != http.StatusConflict {
		t.Errorf("sessão sem chat: %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions/naoexiste/permission-mode", `{"mode":"plan"}`); code != http.StatusNotFound {
		t.Errorf("sessão inexistente: %d %s", code, b)
	}
}

func TestChatDesligadoErroClaroNoModoENaCriacao(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/mode", `{"mode":"chat"}`)
	if code != http.StatusFailedDependency || errCode(b) != api.CodeChatUnsupported || !strings.Contains(string(b), "PODIUM_CHAT") {
		t.Errorf("mode chat com a flag desligada: %d %s", code, b)
	}
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/mode", `{"mode":"outro"}`); code != http.StatusBadRequest {
		t.Errorf("modo inválido: %d %s", code, b)
	}
	var r api.CreateSessionRequest
	_ = json.Unmarshal([]byte(e.body("")), &r)
	r.Mode = api.ModeChat
	body, _ := json.Marshal(r)
	if code, _, b := e.do("POST", "/v1/sessions", string(body)); code != http.StatusFailedDependency || errCode(b) != api.CodeChatUnsupported {
		t.Errorf("criar em chat com a flag desligada: %d %s", code, b)
	}
	// repetir o modo atual é idempotente
	if code, _, b := e.do("POST", "/v1/sessions/"+s.ID+"/mode", `{"mode":"terminal"}`); code != http.StatusOK {
		t.Errorf("terminal→terminal: %d %s", code, b)
	}
}

func TestChatConversaComCursorOuLimiteInvalidoE400(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	for _, q := range []string{"?before=abc", "?before=0", "?limit=0", "?limit=501"} {
		if code, _, b := e.do("GET", "/v1/sessions/"+s.ID+"/conversation"+q, ""); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", q, code, b)
		}
	}
	if code, _, b := e.do("GET", "/v1/sessions/"+s.ID+"/chat?since=-1", ""); code != http.StatusBadRequest {
		t.Errorf("since inválido: %d %s", code, b)
	}
}

// Plano 88: PATCH /v1/sessions/{id} valida o corpo (400) e a sessão inexistente (404) antes de qualquer reinício.
func TestPatchSessaoValidaOCorpo(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	for nome, body := range map[string]string{"corpo vazio": `{}`, "esforço inválido": `{"effort":"enorme"}`, "modelo vazio": `{"model":" "}`} {
		if code, _, b := e.do("PATCH", "/v1/sessions/"+s.ID, body); code != http.StatusBadRequest || errCode(b) != api.CodeInvalidRequest {
			t.Errorf("%s: %d %s", nome, code, b)
		}
	}
	if code, _, b := e.do("PATCH", "/v1/sessions/nao-existe", `{"effort":"low"}`); code != http.StatusNotFound {
		t.Errorf("sessão inexistente: %d %s", code, b)
	}
}

// Plano 199: GET /anteriores é só leitura. Sessão que não continua nenhuma devolve a lista vazia (nunca null); inexistente é 404;
// e a conversa de sessão encerrada que não é chat segue 409 (o caminho de leitura do arquivo só vale para chat).
func TestAnterioresDaSessaoSemTrocaVemVaziaE404SeNaoExiste(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	code, _, b := e.do("GET", "/v1/sessions/"+s.ID+"/anteriores", "")
	if code != http.StatusOK || !strings.Contains(string(b), `"items":[]`) {
		t.Errorf("sem troca: %d %s", code, b)
	}
	if code, _, b := e.do("GET", "/v1/sessions/nao-existe/anteriores", ""); code != http.StatusNotFound {
		t.Errorf("inexistente: %d %s", code, b)
	}
	if code, _, b := e.do("DELETE", "/v1/sessions/"+s.ID, ""); code != http.StatusNoContent && code != http.StatusOK {
		t.Fatalf("encerrar: %d %s", code, b)
	}
	if code, _, b := e.do("GET", "/v1/sessions/"+s.ID+"/conversation", ""); code != http.StatusConflict {
		t.Errorf("conversa de encerrada sem chat: %d %s", code, b)
	}
}
