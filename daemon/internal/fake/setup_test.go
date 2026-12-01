package fake

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func setupDe(t *testing.T, ts *httptest.Server, q string) api.SetupReport {
	t.Helper()
	r := call(t, ts, "GET", "/v1/setup"+q, testToken, nil, nil)
	if r.status != 200 {
		t.Fatalf("GET /v1/setup%s = %d %s", q, r.status, r.body)
	}
	var rep api.SetupReport
	if err := json.Unmarshal(r.body, &rep); err != nil {
		t.Fatal(err)
	}
	return rep
}

func estadoDe(t *testing.T, rep api.SetupReport, id string) string {
	t.Helper()
	for _, it := range rep.Items {
		if it.ID == id {
			return it.Estado
		}
	}
	t.Fatalf("item %q ausente", id)
	return ""
}

func TestSetupDoFake(t *testing.T) {
	ts, f := newTestServer(t)
	rep := setupDe(t, ts, "")
	if !rep.EssencialOK {
		t.Errorf("o fake padrão tem agente e conta logada: %+v", rep.Items)
	}
	if estadoDe(t, rep, "keychain:principal") != api.SetupDesconhecido || estadoDe(t, setupDe(t, ts, "?keychain=1"), "keychain:principal") != api.SetupOK {
		t.Error("o Keychain só é testado com ?keychain=1")
	}
	if estadoDe(t, setupDe(t, ts, "?pasta=/tmp"), "pasta") != api.SetupOK {
		t.Error("pasta pedida deveria testar ok")
	}
	if r := call(t, ts, "GET", "/v1/setup?pasta=relativa", testToken, nil, nil); r.status != http.StatusBadRequest {
		t.Errorf("pasta relativa = %d", r.status)
	}
	// sem nenhuma conta logada o essencial falta (e a ação leva à aba Contas)
	f.mu.Lock()
	for _, a := range f.st.accounts {
		a.Login = api.LoginOut
	}
	f.mu.Unlock()
	rep = setupDe(t, ts, "")
	if rep.EssencialOK || estadoDe(t, rep, "conta") != api.SetupFalta {
		t.Errorf("sem contas: %+v", rep)
	}
}

func TestSetupDoFakeSemAgente(t *testing.T) {
	f := New(Options{Token: testToken, Version: "teste", SemAgente: true})
	ts := httptest.NewServer(f.Handler())
	t.Cleanup(ts.Close)
	rep := setupDe(t, ts, "")
	if rep.EssencialOK || estadoDe(t, rep, "agente") != api.SetupFalta {
		t.Errorf("sem agente: %+v", rep)
	}
}
