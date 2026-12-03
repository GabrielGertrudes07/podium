package ajuste

import (
	"context"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
)

// Plano 259: o dono diz que já escolheu "trocar de conta quando a cota acaba" e o motor perguntava mesmo assim. A escolha gravada pela
// tela de Ajustes (chave automacao.trocar_conta) precisa chegar na chave que o motor lê (meta automacao:trocar_conta), nos dois sentidos.
func TestTrocarContaDoAjusteChegaNoMotorENoSentidoContrario(t *testing.T) {
	s, db, _ := novo(t, nil)
	motor := automacao.New(automacao.Options{Prefs: prefsDB{db}})
	ctx := context.Background()

	if v, _ := motor.Pref(ctx, api.AutoTrocarConta); v != api.AutoPerguntar {
		t.Fatalf("padrão do motor = %q, quer perguntar", v)
	}
	if g := padraoAutomacao(api.AutoTrocarConta); g != api.AutoPerguntar {
		t.Fatalf("padrão do ajuste = %q, quer perguntar", g)
	}
	for _, valor := range []string{api.AutoSempre, api.AutoNunca, api.AutoPerguntar} {
		v, _ := s.Config(ctx, "")
		if _, err := s.Alterar(ctx, patch(v.Versao, map[string]any{"automacao.trocar_conta": valor}), true); err != nil {
			t.Fatal(err)
		}
		if g, ok := meta(t, db, "automacao:trocar_conta"); !ok || g != valor {
			t.Fatalf("depois de gravar %q no ajuste, meta[automacao:trocar_conta] = %q (existe=%v)", valor, g, ok)
		}
		if g, _ := motor.Pref(ctx, api.AutoTrocarConta); g != valor {
			t.Fatalf("o motor lê %q, o dono gravou %q", g, valor)
		}
	}
	// sentido contrário: o cartão da primeira vez ("sempre"/"nunca") escreve direto na meta e o ajuste enxerga
	setMeta(t, db, "automacao:trocar_conta", api.AutoSempre)
	if err := s.Sincronizar(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Config(ctx, ""); v.Valores["automacao.trocar_conta"].Valor != api.AutoSempre {
		t.Fatalf("a tela não enxergou o valor da meta: %+v", v.Valores["automacao.trocar_conta"])
	}
}
