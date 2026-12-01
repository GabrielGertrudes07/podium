package accounts

import (
	"context"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 108: quem recebe sozinha a sessão sem cota. Conta marcada "não usar em automação" nunca é escolhida.
func TestLivreEscolheMenorUsoEIgnoraMarcadaCheiaEOutroProvedor(t *testing.T) {
	f := newFetcher()
	f.pct["b"], f.pct["c"], f.pct["d"], f.pct["a"] = 30, 10, 95, 5
	svc, _ := newSvc(t, f, map[string]Entry{
		"a": {Name: "A"}, "b": {Name: "B", Order: 1}, "c": {Name: "C", Order: 2, NoAutomation: true}, "d": {Name: "D", Order: 3},
	})
	ctx := context.Background()
	id, _, ok := svc.Livre(ctx, api.ProviderAnthropic, "a")
	if !ok || id != "b" {
		t.Fatalf("Livre = %q %v, quer b (c é a mais livre mas está marcada; d passou de 90%%; a é a de origem)", id, ok)
	}
	if _, _, ok := svc.Livre(ctx, api.ProviderOpenAI, "a"); ok {
		t.Fatal("escolheu conta de outro provedor")
	}
}

func TestLivreSemNenhumaElegivelNaoEscolhe(t *testing.T) {
	f := newFetcher()
	f.pct["b"] = 99
	svc, _ := newSvc(t, f, map[string]Entry{"a": {Name: "A"}, "b": {Name: "B", Order: 1}, "c": {Name: "C", Order: 2, NoAutomation: true}})
	if id, _, ok := svc.Livre(context.Background(), api.ProviderAnthropic, "a"); ok {
		t.Fatalf("Livre = %q: sem folga (ou marcada) não escolhe", id)
	}
}

func TestSetNoAutomationPersisteEAparece(t *testing.T) {
	svc, _ := newSvc(t, newFetcher(), map[string]Entry{"a": {Name: "A"}})
	a, err := svc.SetNoAutomation(context.Background(), "a", true)
	if err != nil || !a.NoAutomation {
		t.Fatalf("SetNoAutomation = %+v, %v", a, err)
	}
	if e, _ := svc.Reg.Get("a"); !e.NoAutomation {
		t.Fatal("marca não ficou no registro")
	}
	if _, err := svc.SetNoAutomation(context.Background(), "x", true); err == nil {
		t.Fatal("conta inexistente deveria falhar")
	}
}
