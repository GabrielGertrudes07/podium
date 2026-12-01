package fake

import (
	"net/url"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/artifact"
)

// A rota de artifacts do fake tem o contrato da real (plano 67d): o 67e e os e2e dependem dela.

func TestFakeArtifactServeComOsMesmosCabecalhos(t *testing.T) {
	ts, _ := chatServer(t, 0)
	sid := novaSessaoChat(t, ts, "")
	for _, c := range []struct{ path, tipo, trecho string }{
		{caminhoResumo, "md", "# Resumo"},
		{caminhoTela, "html", "Tela de login"},
		{caminhoMini, "svg", "<svg"},
	} {
		r := call(t, ts, "GET", "/v1/sessions/"+sid+"/artifacts/"+artifact.ID(c.path)+"?path="+url.QueryEscape(c.path), testToken, nil, nil)
		if r.status != 200 || !strings.Contains(string(r.body), c.trecho) {
			t.Fatalf("%s: status %d corpo %.80q", c.path, r.status, string(r.body))
		}
	}
}

func TestFakeArtifactRecusaIdForjadoVersaoInvalidaEArquivoDesconhecido(t *testing.T) {
	ts, _ := chatServer(t, 0)
	sid := novaSessaoChat(t, ts, "")
	q := "?path=" + url.QueryEscape(caminhoResumo)
	for _, c := range []struct {
		nome, caminho string
		quer          int
	}{
		{"id que não é do caminho", "/v1/sessions/" + sid + "/artifacts/" + artifact.ID(caminhoMini) + q, 400},
		{"sem path", "/v1/sessions/" + sid + "/artifacts/" + artifact.ID(caminhoResumo), 400},
		{"versão zero", "/v1/sessions/" + sid + "/artifacts/" + artifact.ID(caminhoResumo) + q + "&v=0", 400},
		{"versão não numérica", "/v1/sessions/" + sid + "/artifacts/" + artifact.ID(caminhoResumo) + q + "&v=x", 400},
		{"arquivo que o fake não conhece", "/v1/sessions/" + sid + "/artifacts/" + artifact.ID("/etc/passwd.html") + "?path=" + url.QueryEscape("/etc/passwd.html"), 404},
	} {
		if r := call(t, ts, "GET", c.caminho, testToken, nil, nil); r.status != c.quer {
			t.Errorf("%s: status %d, quer %d (%s)", c.nome, r.status, c.quer, string(r.body))
		}
	}
}

func TestFakeArtifactExigeToken(t *testing.T) {
	ts, _ := chatServer(t, 0)
	sid := novaSessaoChat(t, ts, "")
	if r := call(t, ts, "GET", "/v1/sessions/"+sid+"/artifacts/"+artifact.ID(caminhoResumo)+"?path="+url.QueryEscape(caminhoResumo), "", nil, nil); r.status != 401 {
		t.Fatalf("sem token = %d, quer 401", r.status)
	}
}
