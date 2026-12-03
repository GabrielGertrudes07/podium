package deploy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func chamar(t *testing.T, a *amb, escopo, metodo, path, corpo string) (int, []byte) {
	t.Helper()
	mux := http.NewServeMux()
	RegisterRoutes(mux, a.s, func(context.Context) string { return escopo }, nil)
	req := httptest.NewRequest(metodo, path, strings.NewReader(corpo))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func TestRotasSoODonoDispara(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	for _, c := range [][3]string{
		{"GET", "/v1/sessions/s1/deploy", ""},
		{"POST", "/v1/sessions/s1/deploy", `{"confirmar":true}`},
		{"POST", "/v1/sessions/s1/deploy/autorizar", `{"automatico":true}`},
	} {
		if code, _ := chamar(t, a, "s1", c[0], c[1], c[2]); code != http.StatusForbidden { // token de escopo da própria sessão
			t.Errorf("%s %s com token de escopo = %d, quer 403", c[0], c[1], code)
		}
	}
	if a.execucoes() != 0 {
		t.Fatal("token de escopo disparou deploy")
	}
}

func TestRotaDeployExigeConfirmacaoEDevolve202(t *testing.T) {
	a := novo(t, `echo rodou >> marca`, nil)
	if code, _ := chamar(t, a, "", "POST", "/v1/sessions/s1/deploy", `{}`); code != http.StatusBadRequest {
		t.Errorf("sem confirmar = %d, quer 400", code)
	}
	if code, _ := chamar(t, a, "", "POST", "/v1/sessions/s1/deploy", `lixo`); code != http.StatusBadRequest {
		t.Errorf("corpo inválido = %d", code)
	}
	if a.execucoes() != 0 {
		t.Fatal("rodou sem confirmação")
	}
	code, b := chamar(t, a, "", "POST", "/v1/sessions/s1/deploy", `{"confirmar":true}`)
	var ex Execucao
	if code != http.StatusAccepted || json.Unmarshal(b, &ex) != nil || ex.Estado != EstRodando || ex.Alvo != "vps" {
		t.Fatalf("POST = %d %s", code, b)
	}
	_, _ = a.s.Aguardar(context.Background(), ex)
	code, b = chamar(t, a, "", "GET", "/v1/sessions/s1/deploy", "")
	var v Visao
	if code != 200 || json.Unmarshal(b, &v) != nil || v.NoAr == nil || v.NoAr.Commit != "abc123" {
		t.Fatalf("GET = %d %s", code, b)
	}
}

func TestRotasMapeiamErros(t *testing.T) {
	a := novo(t, `sleep 0.3`, nil)
	if code, _ := chamar(t, a, "", "POST", "/v1/sessions/s1/deploy", `{"confirmar":true}`); code != 202 {
		t.Fatal(code)
	}
	if code, b := chamar(t, a, "", "POST", "/v1/sessions/s2/deploy", `{"confirmar":true}`); code != http.StatusConflict || !strings.Contains(string(b), "trava") {
		t.Errorf("trava ocupada = %d %s", code, b)
	}
	a.f.mu.Lock()
	a.f.merge = false
	a.f.mu.Unlock()
	if code, _ := chamar(t, a, "", "POST", "/v1/sessions/s2/deploy", `{"confirmar":true}`); code != http.StatusConflict {
		t.Errorf("sem merge verde = %d", code)
	}
	a.f.mu.Lock()
	a.f.semCfg = true
	a.f.mu.Unlock()
	if code, _ := chamar(t, a, "", "POST", "/v1/sessions/s2/deploy", `{"confirmar":true}`); code != http.StatusNotFound {
		t.Errorf("sem [deploy] = %d", code)
	}
	a.f.morre("s2")
	if code, _ := chamar(t, a, "", "POST", "/v1/sessions/s2/deploy", `{"confirmar":true}`); code != http.StatusConflict {
		t.Errorf("sessão encerrada = %d", code)
	}
}

func TestRotaAutorizarLigaEDesliga(t *testing.T) {
	a := novo(t, `true`, nil)
	code, b := chamar(t, a, "", "POST", "/v1/sessions/s1/deploy/autorizar", `{"automatico":true}`)
	var v Visao
	if code != 200 || json.Unmarshal(b, &v) != nil || v.Autorizacao == nil || !v.Autorizacao.Automatico {
		t.Fatalf("ligar = %d %s", code, b)
	}
	code, b = chamar(t, a, "", "POST", "/v1/sessions/s1/deploy/autorizar", `{"automatico":false}`)
	v = Visao{}
	if code != 200 || json.Unmarshal(b, &v) != nil || v.Autorizacao != nil {
		t.Fatalf("desligar = %d %s", code, b)
	}
}
