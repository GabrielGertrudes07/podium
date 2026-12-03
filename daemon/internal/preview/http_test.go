package preview

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

type sessoesFake map[string]struct {
	dir       string
	encerrada bool
}

func (f sessoesFake) Pasta(_ context.Context, id string) (string, bool, error) {
	s, ok := f[id]
	if !ok {
		return "", false, ErrSessaoNaoExiste
	}
	return s.dir, s.encerrada, nil
}

func chamar(t *testing.T, h http.Handler, metodo, rota string) (int, api.PreviaApp, string) {
	t.Helper()
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(metodo, rota, nil))
	var p api.PreviaApp
	_ = json.Unmarshal(rr.Body.Bytes(), &p)
	return rr.Code, p, rr.Body.String()
}

func TestRotasDaPrevia(t *testing.T) {
	g := novo(t, nil)
	dirA, dirSem, dirRuim := t.TempDir(), t.TempDir(), t.TempDir()
	cfgs := map[string]*Config{dirA: {Comando: cmdAux("servidor")}}
	svc := &Servico{G: g, Sessoes: sessoesFake{
		"a":   {dir: dirA},
		"sem": {dir: dirSem},
		"fim": {dir: dirA, encerrada: true},
		"mau": {dir: dirRuim},
		"cai": {dir: t.TempDir()},
	}, Config: func(dir string) (*Config, error) {
		if dir == dirRuim {
			return nil, assertErr("[run] comando: obrigatório")
		}
		return cfgs[dir], nil
	}}
	mux := http.NewServeMux()
	RegisterRoutes(mux, svc)

	if c, _, _ := chamar(t, mux, "GET", "/v1/sessions/xx/preview"); c != 404 {
		t.Fatalf("sessão inexistente = %d", c)
	}
	c, p, _ := chamar(t, mux, "GET", "/v1/sessions/sem/preview")
	if c != 200 || p.Estado != api.PreviaIndisponivel {
		t.Fatalf("sem [run]: %d %+v", c, p)
	}
	if c, _, b := chamar(t, mux, "POST", "/v1/sessions/sem/preview"); c != 400 || !strings.Contains(b, "não declara [run]") {
		t.Fatalf("POST sem [run]: %d %s", c, b)
	}
	c, p, _ = chamar(t, mux, "GET", "/v1/sessions/mau/preview")
	if c != 200 || p.Estado != api.PreviaIndisponivel || !strings.Contains(p.Erro, "comando: obrigatório") {
		t.Fatalf("[run] inválido: %d %+v", c, p)
	}
	if c, _, b := chamar(t, mux, "POST", "/v1/sessions/mau/preview"); c != 400 || !strings.Contains(b, "inválido") {
		t.Fatalf("POST [run] inválido: %d %s", c, b)
	}
	if c, _, _ := chamar(t, mux, "POST", "/v1/sessions/fim/preview"); c != 409 {
		t.Fatalf("sessão encerrada = %d", c)
	}
	c, p, _ = chamar(t, mux, "GET", "/v1/sessions/a/preview")
	if c != 200 || p.Estado != api.PreviaParada || p.Comando == "" {
		t.Fatalf("declarada e parada: %d %+v", c, p)
	}
	c, p, b := chamar(t, mux, "POST", "/v1/sessions/a/preview")
	if c != 200 || p.Estado != api.PreviaRodando || !strings.HasPrefix(p.URL, "http://127.0.0.1:") || p.Porta == 0 || p.Desde == "" {
		t.Fatalf("POST: %d %s", c, b)
	}
	if c, p2, _ := chamar(t, mux, "GET", "/v1/sessions/a/preview"); c != 200 || p2.Estado != api.PreviaRodando || p2.URL != p.URL {
		t.Fatalf("GET rodando: %d %+v", c, p2)
	}
	c, p, _ = chamar(t, mux, "DELETE", "/v1/sessions/a/preview")
	if c != 200 || p.Estado != api.PreviaParada || p.URL != "" || g.Ativas() != 0 {
		t.Fatalf("DELETE: %d %+v ativas=%d", c, p, g.Ativas())
	}
	if c, _, _ := chamar(t, mux, "DELETE", "/v1/sessions/a/preview"); c != 200 {
		t.Fatalf("DELETE repetido deveria ser 200, veio %d", c)
	}
	// morre no início → 424 com o fim do log
	cfgs[dirA] = &Config{Comando: cmdAux("morre")}
	c, _, b = chamar(t, mux, "POST", "/v1/sessions/a/preview")
	if c != http.StatusFailedDependency || !strings.Contains(b, "preview_failed") || !strings.Contains(b, "modulo xyz nao encontrado") {
		t.Fatalf("morre no início: %d %s", c, b)
	}
}

type assertErr string

func (e assertErr) Error() string { return string(e) }
