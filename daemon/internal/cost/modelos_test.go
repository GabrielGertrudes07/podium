package cost

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 59A (item E): a lista de modelos e a janela de contexto vêm da tabela de preços, a única fonte.
func TestCatalogoVemDaTabelaDePrecosNaOrdemDela(t *testing.T) {
	p, err := DefaultPrices()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range p.Catalogo() {
		ids = append(ids, m.ID)
	}
	if got := strings.Join(ids, ","); got != "claude-opus-5-5,claude-sonnet-5-5,claude-haiku-5-5,claude-fable-5-2,gpt-6.2-astra" {
		t.Fatalf("ordem do catálogo = %s", got)
	}
	por := map[string]api.ModelInfo{}
	for _, m := range p.Catalogo() {
		por[m.ID] = m
	}
	if m := por["claude-sonnet-5-5"]; m.Agent != "claude" || m.ContextWindow != 200000 || !m.HasPrice || m.Label != "Sonnet 5.5" {
		t.Errorf("sonnet = %+v", m)
	}
	if m := por["gpt-6.2-astra"]; m.Agent != "codex" || m.HasPrice || m.ContextWindow != 0 {
		t.Errorf("modelo sem preço deve aparecer na lista, sem preço e sem janela: %+v", m)
	}
	// sem_preco: custa 0 e Has diz que não tem preço (o alerta modelo_sem_preco continua valendo)
	if p.Has("gpt-6.2-astra") {
		t.Error("Has(gpt-6.2-astra) = true")
	}
	if usd, ok := p.Cost("gpt-6.2-astra", Usage{In: 1_000_000}); ok || usd != 0 {
		t.Errorf("Cost do modelo sem preço = %v %v", usd, ok)
	}
	// o preço de quem tem preço não mudou (1M entrada do sonnet = US$ 2)
	if usd, ok := p.Cost("claude-sonnet-5-5", Usage{In: 1_000_000}); !ok || usd != 2 {
		t.Errorf("Cost sonnet = %v %v", usd, ok)
	}
}

func TestRotaDeModelosEModeloNovoSemPrecoApareceSemInventarPreco(t *testing.T) {
	p, err := parsePrices([]byte(`{"version":"x","modelos":{"claude-novo-9":{"rotulo":"Novo 9","contexto":1000000,"ordem":1,"in":1,"out":2,"cache_write_5m":1,"cache_read":1},"claude-sem-tabela":{"sem_preco":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterModelRoutes(mux, p)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest("GET", "/v1/models", nil))
	if rr.Code != 200 {
		t.Fatalf("status %d", rr.Code)
	}
	b := rr.Body.String()
	for _, k := range []string{`"prices_version":"x"`, `"id":"claude-novo-9"`, `"context_window":1000000`, `"agent":"claude"`, `"id":"claude-sem-tabela","agent":"claude","label":"claude-sem-tabela","context_window":0,"has_price":false`} {
		if !strings.Contains(b, k) {
			t.Errorf("resposta sem %s: %s", k, b)
		}
	}
}

// Plano 14: o catálogo expõe os esforços de cada modelo; sem o campo vale a lista padrão (sem max), retrocompatível.
func TestCatalogoExpoeEsforcosPorModelo(t *testing.T) {
	p, err := parsePrices([]byte(`{"version":"x","modelos":{"a":{"esforcos":["low","high"],"in":1,"out":1,"cache_write_5m":1,"cache_read":1},"b":{"in":1,"out":1,"cache_write_5m":1,"cache_read":1}}}`))
	if err != nil {
		t.Fatal(err)
	}
	por := map[string]api.ModelInfo{}
	for _, m := range p.Catalogo() {
		por[m.ID] = m
	}
	if got := strings.Join(por["a"].Efforts, ","); got != "low,high" {
		t.Errorf("a = %s", got)
	}
	if got := strings.Join(por["b"].Efforts, ","); got != "low,medium,high,xhigh" {
		t.Errorf("sem campo deve valer o padrão sem max: %s", got)
	}
	if l, ok := p.EsforcosDe("zzz", "claude"); ok || l != nil {
		t.Errorf("modelo fora do catálogo: %v %v", l, ok)
	}
	// a tabela real: os modelos 5.5 aceitam max (fonte: Models API, ver fonte_esforcos no prices.json)
	real, _ := DefaultPrices()
	for _, id := range []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2"} {
		if l, ok := real.EsforcosDe(id, "claude"); !ok || !api.EffortAceito(l, "max") || !api.EffortAceito(l, "xhigh") {
			t.Errorf("%s deveria aceitar xhigh e max: %v", id, l)
		}
	}
}
