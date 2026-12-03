package ajuste

import (
	"context"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func TestCatalogoRealEhValido(t *testing.T) {
	if erros := ValidarCatalogo(Catalogo(), Secoes()); len(erros) > 0 {
		t.Fatalf("catálogo inválido:\n%s", strings.Join(erros, "\n"))
	}
}

func TestValidarCatalogoPegaTextosRuins(t *testing.T) {
	base := func() Item {
		return Item{Chave: "projeto.x", Secao: "projeto", Grupo: "G", Tipo: api.ConfigTipoTexto, Padrao: "", Escopos: []string{"instalacao"},
			Nivel: "basico", Aplica: "agora", Requer: []string{}, Rotulo: "Rótulo", Explicacao: "Explica.", Efeito: "Efeito.", Custo: "Nenhum."}
	}
	casos := []struct {
		nome string
		mod  func(*Item)
		quer string
	}{
		{"texto vazio", func(i *Item) { i.Efeito = " " }, "texto efeito vazio"},
		{"rótulo longo", func(i *Item) { i.Rotulo = strings.Repeat("a", 41) }, "texto rotulo com 41"},
		{"padrão fora do intervalo", func(i *Item) {
			i.Tipo, i.Padrao, i.Min, i.Max = api.ConfigTipoInteiro, int64(5), f(10), f(20)
		}, "o padrão é inválido"},
		{"chave fora da seção", func(i *Item) { i.Chave = "sessoes.x" }, "a chave deve começar com a seção"},
		{"seção inexistente", func(i *Item) { i.Secao = "nada" }, "não existe"},
		{"jargão", func(i *Item) { i.Explicacao = "Usa o webhook do daemon." }, "termo interno"},
		{"requer nulo", func(i *Item) { i.Requer = nil }, "requer deve ser lista"},
		{"escolha sem opção", func(i *Item) { i.Tipo, i.Padrao = api.ConfigTipoEscolha, "a" }, "sem opções"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			it := base()
			c.mod(&it)
			erros := strings.Join(ValidarCatalogo([]Item{it}, Secoes()), "\n")
			if !strings.Contains(erros, c.quer) {
				t.Fatalf("esperava erro com %q; veio:\n%s", c.quer, erros)
			}
		})
	}
	if e := ValidarCatalogo([]Item{base()}, Secoes()); len(e) > 0 {
		t.Fatalf("item bom foi recusado: %v", e)
	}
}

type metaVazia struct{}

func (metaVazia) GetMeta(context.Context, string) (string, error) { return "", store.ErrNotFound }
func (metaVazia) SetMeta(context.Context, string, string) error   { return nil }

// Os 11 tipos de automação do catálogo e o padrão de cada um são os do motor (automacao.padraoDe): se o motor ganhar um tipo, falha aqui.
func TestCatalogoAutomacaoIgualAoMotor(t *testing.T) {
	svc := automacao.New(automacao.Options{Prefs: metaVazia{}})
	visto := map[string]bool{}
	for _, it := range Catalogo() {
		if !strings.HasPrefix(it.Chave, "automacao.") {
			continue
		}
		tipo := strings.TrimPrefix(it.Chave, "automacao.")
		visto[tipo] = true
		quer, err := svc.Pref(context.Background(), tipo)
		if err != nil {
			t.Fatalf("%s: o motor não conhece o tipo: %v", tipo, err)
		}
		if it.Padrao != quer {
			t.Errorf("%s: padrão do catálogo %v, do motor %v", tipo, it.Padrao, quer)
		}
	}
	for _, tipo := range automacao.Tipos {
		if !visto[tipo] {
			t.Errorf("o tipo %s do motor não está no catálogo", tipo)
		}
	}
	if len(visto) != 11 {
		t.Errorf("esperava 11 automações, vieram %d", len(visto))
	}
}

func TestChavesLegadoSaoDoCatalogo(t *testing.T) {
	for chave, m := range ChavesLegado() {
		if _, ok := novoMapa()[chave]; !ok {
			t.Errorf("a chave %s (meta %s) não existe no catálogo", chave, m)
		}
	}
	if len(ChavesLegado()) != 20 {
		t.Errorf("esperava 20 chaves com formato antigo na meta, vieram %d", len(ChavesLegado()))
	}
}

func novoMapa() map[string]Item {
	m := map[string]Item{}
	for _, it := range Catalogo() {
		m[it.Chave] = it
	}
	return m
}

// Inventário do painel Preferências antigo (plano 217): cada opção que o app migrou para a tela de Configurações e que mora
// no catálogo tem de existir aqui; o teste do app confere o outro lado (a tela desenha cada `data-ajuste`).
func TestCatalogoTemAsOpcoesDoPainelPreferencias(t *testing.T) {
	existentes := map[string]Item{}
	for _, it := range Catalogo() {
		existentes[it.Chave] = it
	}
	for _, chave := range []string{
		"sessoes.retomada_auto",
		"sessoes.orquestracao_auto",
		"sessoes.busca_ferramentas_papeis",
		"automacao.reiniciar_ocioso",
		"automacao.trocar_conta",
		"automacao.via_rapida",
		"sistema.repouso_automatico",
	} {
		if _, ok := existentes[chave]; !ok {
			t.Errorf("a opção %q do painel Preferências não está no catálogo", chave)
		}
	}
}
