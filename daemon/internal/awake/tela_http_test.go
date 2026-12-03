package awake

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func TestTelaRotasExigemTokenEFazemOQuePedem(t *testing.T) {
	c := novoCenario()
	mux := http.NewServeMux()
	RegisterRoutes(mux, c.tela, nil)
	h := api.RequireToken("tok", mux)
	do := func(method, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/v1/awake/display", strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	// defeito nomeado: qualquer um na rede ligar/desligar a tela do Mac sem token
	for _, m := range []string{"GET", "PUT"} {
		if w := do(m, `{"ligado":true}`, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s sem token: %d, quer 401", m, w.Code)
		}
		if w := do(m, `{"ligado":true}`, "errado"); w.Code != http.StatusUnauthorized {
			t.Errorf("%s com token errado: %d, quer 401", m, w.Code)
		}
	}
	if len(c.procs) != 0 {
		t.Fatal("pedido sem token subiu processo")
	}

	ler := func(w *httptest.ResponseRecorder) api.AwakeDisplay {
		t.Helper()
		var e api.AwakeDisplay
		if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
			t.Fatalf("corpo %q: %v", w.Body, err)
		}
		return e
	}
	if w := do("GET", "", "tok"); w.Code != 200 || ler(w).Ligado {
		t.Fatalf("GET inicial: %d %s", w.Code, w.Body)
	}
	w := do("PUT", `{"ligado":true}`, "tok")
	if e := ler(w); w.Code != 200 || !e.Ligado || !e.Rodando || e.Erro != "" {
		t.Fatalf("PUT ligar: %d %s", w.Code, w.Body)
	}
	if e := ler(do("GET", "", "tok")); !e.Ligado || !e.Rodando {
		t.Fatalf("GET depois de ligar: %+v", e)
	}
	for _, ruim := range []string{``, `{}`, `{"ligado":"sim"}`, `{"ligado":true,"x":1}`, `nada`} {
		if w := do("PUT", ruim, "tok"); w.Code != http.StatusBadRequest {
			t.Errorf("PUT %q: %d, quer 400", ruim, w.Code)
		}
	}
	if e := ler(do("PUT", `{"ligado":false}`, "tok")); e.Ligado || e.Rodando || c.vivos() != 0 {
		t.Fatalf("PUT desligar: %+v vivos=%d", e, c.vivos())
	}
	c.mem.falhaAo = context.DeadlineExceeded
	if w := do("PUT", `{"ligado":true}`, "tok"); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "deadline") {
		t.Errorf("falha do banco: %d %s (quer 500 sem vazar o erro interno)", w.Code, w.Body)
	}
}

func TestMetaStoreGuardaODesejoEntreReaberturasDoBanco(t *testing.T) {
	// defeito nomeado: o desejo da chave se perder ao reiniciar o daemon (mesmo mesa.db, processo novo)
	ctx := context.Background()
	dir := t.TempDir()
	abrir := func() *store.Store {
		st, err := store.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		return st
	}
	st := abrir()
	if v, err := (MetaStore{st}).Load(ctx); err != nil || v {
		t.Fatalf("banco novo: ligado=%v err=%v; quer desligado", v, err)
	}
	if err := (MetaStore{st}).Save(ctx, true); err != nil {
		t.Fatal(err)
	}
	st.Close()

	st = abrir()
	defer st.Close()
	if v, err := (MetaStore{st}).Load(ctx); err != nil || !v {
		t.Fatalf("depois de reabrir: ligado=%v err=%v; quer ligado", v, err)
	}
	(MetaStore{st}).Save(ctx, false)
	if v, _ := (MetaStore{st}).Load(ctx); v {
		t.Fatal("desligar não ficou salvo")
	}
}
