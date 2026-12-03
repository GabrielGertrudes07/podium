package fake

import (
	"encoding/json"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// O fake serve /v1/config* com o mesmo núcleo do daemon: o app em modo fake vê o catálogo real e o 409 de versão.
func TestFakeConfigCatalogoE409(t *testing.T) {
	ts, _ := newTestServer(t)
	r := call(t, ts, "GET", "/v1/config/catalogo", testToken, nil, nil)
	var cat api.ConfigCatalogo
	if r.status != 200 || json.Unmarshal(r.body, &cat) != nil || len(cat.Itens) == 0 {
		t.Fatalf("catálogo: %d %s", r.status, r.body)
	}
	r = call(t, ts, "GET", "/v1/config", testToken, nil, nil)
	var v api.ConfigValores
	if r.status != 200 || json.Unmarshal(r.body, &v) != nil {
		t.Fatalf("config: %d %s", r.status, r.body)
	}
	corpo := map[string]any{"versao": v.Versao, "valores": map[string]any{"sessoes.retomada_auto": false}}
	if r = call(t, ts, "PATCH", "/v1/config", testToken, corpo, nil); r.status != 200 {
		t.Fatalf("patch: %d %s", r.status, r.body)
	}
	if r = call(t, ts, "PATCH", "/v1/config", testToken, corpo, nil); r.status != 409 {
		t.Fatalf("versão velha deveria dar 409, deu %d %s", r.status, r.body)
	}
	if r = call(t, ts, "GET", "/v1/config", "", nil, nil); r.status != 401 {
		t.Fatalf("sem token: %d", r.status)
	}
}
