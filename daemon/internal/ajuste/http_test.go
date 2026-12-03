package ajuste

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

type prefsDB struct{ db *sql.DB }

func (p prefsDB) GetMeta(ctx context.Context, k string) (string, error) {
	var v string
	err := p.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`, k).Scan(&v)
	if err == sql.ErrNoRows {
		return "", store.ErrNotFound
	}
	return v, err
}

func (p prefsDB) SetMeta(ctx context.Context, k, v string) error {
	_, err := p.db.ExecContext(ctx, `INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v)
	return err
}

func servidor(t *testing.T, scope string) (*httptest.Server, *Service, *sql.DB) {
	t.Helper()
	s, db, _ := novo(t, nil)
	mux := http.NewServeMux()
	RegisterRoutes(mux, s, func(*http.Request) string { return scope })
	automacao.RegisterRoutes(mux, automacao.New(automacao.Options{Prefs: prefsDB{db}}))
	// rotas antigas que gravam direto na meta, como as reais (PUT /v1/consumo e teto global)
	mux.HandleFunc("PUT /v1/consumo", func(w http.ResponseWriter, r *http.Request) {
		_ = prefsDB{db}.SetMeta(r.Context(), "consumo_teto_contexto", "210000")
		api.WriteJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("PUT /v1/auto-resume", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "recusado", http.StatusBadRequest) // resposta de erro não sincroniza
	})
	ts := httptest.NewServer(EspelharLegado(s, mux))
	t.Cleanup(ts.Close)
	return ts, s, db
}

func req(t *testing.T, ts *httptest.Server, method, path string, body any, h map[string]string) (int, []byte, http.Header) {
	t.Helper()
	var rd *bytes.Reader
	switch b := body.(type) {
	case nil:
		rd = bytes.NewReader(nil)
	case []byte:
		rd = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	rq, _ := http.NewRequest(method, ts.URL+path, rd)
	for k, v := range h {
		rq.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(rq)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return resp.StatusCode, buf.Bytes(), resp.Header
}

func TestRotasConfigExigemTokenMestre(t *testing.T) {
	ts, _, _ := servidor(t, "sessao-mae")
	for _, c := range [][2]string{{"GET", "/v1/config"}, {"GET", "/v1/config/catalogo"}, {"PATCH", "/v1/config"}, {"POST", "/v1/config/simular"},
		{"GET", "/v1/config/historico"}, {"POST", "/v1/config/historico/x/desfazer"}, {"GET", "/v1/config/export"}, {"POST", "/v1/config/import?modo=simular"}} {
		if st, _, _ := req(t, ts, c[0], c[1], map[string]any{}, nil); st != http.StatusForbidden {
			t.Errorf("%s %s com token de escopo: %d, esperava 403", c[0], c[1], st)
		}
	}
}

func TestCatalogoETag304(t *testing.T) {
	ts, _, _ := servidor(t, "")
	st, corpo, h := req(t, ts, "GET", "/v1/config/catalogo", nil, nil)
	var cat api.ConfigCatalogo
	if st != 200 || json.Unmarshal(corpo, &cat) != nil || len(cat.Itens) < 20 || len(cat.Secoes) == 0 || h.Get("ETag") == "" {
		t.Fatalf("catálogo: %d etag=%q itens=%d", st, h.Get("ETag"), len(cat.Itens))
	}
	if st, _, _ := req(t, ts, "GET", "/v1/config/catalogo", nil, map[string]string{"If-None-Match": h.Get("ETag")}); st != http.StatusNotModified {
		t.Fatalf("mesmo ETag deveria dar 304, deu %d", st)
	}
}

func TestPatchCodigosHTTP(t *testing.T) {
	ts, _, _ := servidor(t, "")
	_, corpo, _ := req(t, ts, "GET", "/v1/config", nil, nil)
	var v api.ConfigValores
	_ = json.Unmarshal(corpo, &v)
	// 400 com erros por chave
	st, corpo, _ := req(t, ts, "PATCH", "/v1/config", map[string]any{"versao": v.Versao, "valores": map[string]any{"sessoes.teto_executora": 1}}, nil)
	var e400 api.ConfigErros
	if st != 400 || json.Unmarshal(corpo, &e400) != nil || e400.Erros["sessoes.teto_executora"] == "" {
		t.Fatalf("400: %d %s", st, corpo)
	}
	// campo desconhecido no corpo
	if st, _, _ := req(t, ts, "PATCH", "/v1/config", []byte(`{"versao":0,"valores":{"sessoes.retomada_auto":true},"x":1}`), nil); st != 400 {
		t.Fatalf("campo desconhecido: %d", st)
	}
	// 200
	st, corpo, _ = req(t, ts, "PATCH", "/v1/config", map[string]any{"versao": v.Versao, "valores": map[string]any{"sessoes.retomada_auto": false}}, nil)
	var ok api.ConfigPatchResponse
	if st != 200 || json.Unmarshal(corpo, &ok) != nil || ok.Versao != v.Versao+1 || ok.Lote == "" {
		t.Fatalf("200: %d %s", st, corpo)
	}
	// 409 versão
	st, corpo, _ = req(t, ts, "PATCH", "/v1/config", map[string]any{"versao": v.Versao, "valores": map[string]any{"sessoes.teto_contexto": 200000}}, nil)
	var c409 api.ConfigConflito
	if st != 409 || json.Unmarshal(corpo, &c409) != nil || c409.Error.Code != api.CodeVersaoDesatualizada || c409.Versao != ok.Versao || c409.Valores["sessoes.retomada_auto"].Valor != false {
		t.Fatalf("409: %d %s", st, corpo)
	}
	// simular: erros vêm no corpo 200, sem gravar
	st, corpo, _ = req(t, ts, "POST", "/v1/config/simular", map[string]any{"versao": ok.Versao, "valores": map[string]any{"sessoes.teto_executora": 1}}, nil)
	var sim api.ConfigSimulacao
	if st != 200 || json.Unmarshal(corpo, &sim) != nil || sim.Erros["sessoes.teto_executora"] == "" {
		t.Fatalf("simular: %d %s", st, corpo)
	}
	// desfazer: 404 e 200
	if st, _, _ := req(t, ts, "POST", "/v1/config/historico/nao-existe/desfazer", nil, nil); st != 404 {
		t.Fatalf("lote inexistente: %d", st)
	}
	if st, _, _ := req(t, ts, "POST", "/v1/config/historico/"+ok.Lote+"/desfazer", nil, nil); st != 200 {
		t.Fatalf("desfazer: %d", st)
	}
	// histórico e export
	if st, corpo, _ := req(t, ts, "GET", "/v1/config/historico?limite=5", nil, nil); st != 200 || !strings.Contains(string(corpo), `"lotes"`) {
		t.Fatalf("histórico: %d %s", st, corpo)
	}
	st, corpo, h := req(t, ts, "GET", "/v1/config/export", nil, nil)
	if st != 200 || !strings.Contains(h.Get("Content-Disposition"), "podium-config.json") || !strings.Contains(string(corpo), `"formato":"podium-config"`) {
		t.Fatalf("export: %d %s %v", st, corpo, h)
	}
	// import: modo obrigatório, 400 com inválido ao aplicar
	if st, _, _ := req(t, ts, "POST", "/v1/config/import", corpo, nil); st != 400 {
		t.Fatalf("import sem modo: %d", st)
	}
	if st, corpo, _ := req(t, ts, "POST", "/v1/config/import?modo=simular", corpo, nil); st != 200 {
		t.Fatalf("import simular: %d %s", st, corpo)
	}
	_, corpo, _ = req(t, ts, "GET", "/v1/config", nil, nil)
	_ = json.Unmarshal(corpo, &v)
	bad := arquivo(t, func(m map[string]any) {
		m["versao"] = v.Versao
		m["instalacao"] = map[string]any{"sessoes.teto_executora": 1}
	})
	if st, _, _ := req(t, ts, "POST", "/v1/config/import?modo=aplicar", bad, nil); st != 400 {
		t.Fatalf("import aplicar inválido: %d", st)
	}
}

// Rotas antigas iguais: respondem o mesmo JSON de sempre e o ajuste as enxerga logo depois; o PATCH novo aparece nas rotas antigas.
func TestRotasAntigasContinuamIguaisEEspelhamNoAjuste(t *testing.T) {
	ts, _, _ := servidor(t, "")
	st, corpo, _ := req(t, ts, "PUT", "/v1/automations", api.AutomationsRequest{Preferencias: map[string]string{api.AutoTrocarConta: api.AutoSempre}}, nil)
	var auto api.Automations
	if st != 200 || json.Unmarshal(corpo, &auto) != nil || auto.Preferencias[api.AutoTrocarConta] != api.AutoSempre {
		t.Fatalf("rota antiga mudou de resposta: %d %s", st, corpo)
	}
	_, corpo, _ = req(t, ts, "GET", "/v1/config", nil, nil)
	var v api.ConfigValores
	_ = json.Unmarshal(corpo, &v)
	if g := v.Valores["automacao.trocar_conta"]; g.Valor != "sempre" || g.Origem != api.ConfigOrigemInstalacao || v.Versao == 0 {
		t.Fatalf("o ajuste deveria espelhar a rota antiga: %+v versão %d", g, v.Versao)
	}
	// rota antiga que escreve direto na meta
	req(t, ts, "PUT", "/v1/consumo", nil, nil)
	_, corpo, _ = req(t, ts, "GET", "/v1/config", nil, nil)
	_ = json.Unmarshal(corpo, &v)
	if v.Valores["sessoes.teto_contexto"].Valor != float64(210000) {
		t.Fatalf("espelho do /v1/consumo: %+v", v.Valores["sessoes.teto_contexto"])
	}
	// PATCH novo vira leitura nas rotas antigas
	req(t, ts, "PATCH", "/v1/config", map[string]any{"versao": v.Versao, "valores": map[string]any{"automacao.rotacionar": "nunca"}}, nil)
	_, corpo, _ = req(t, ts, "GET", "/v1/automations", nil, nil)
	_ = json.Unmarshal(corpo, &auto)
	if auto.Preferencias[api.AutoRotacionar] != api.AutoNunca {
		t.Fatalf("GET /v1/automations não enxergou o PATCH novo: %v", auto.Preferencias)
	}
	// resposta de erro da rota antiga não sincroniza
	_, corpo, _ = req(t, ts, "GET", "/v1/config", nil, nil)
	_ = json.Unmarshal(corpo, &v)
	antes := v.Versao
	req(t, ts, "PUT", "/v1/auto-resume", nil, nil)
	_, corpo, _ = req(t, ts, "GET", "/v1/config", nil, nil)
	_ = json.Unmarshal(corpo, &v)
	if v.Versao != antes {
		t.Fatalf("a versão subiu sem mudança: %d → %d", antes, v.Versao)
	}
}
