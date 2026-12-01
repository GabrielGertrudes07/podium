package orchestrator

import "testing"

// Plano 103: a ferramenta existe só na orquestradora e a descrição fica curta (o 91.10 enxuga as ferramentas).
func TestAjustarSessaoSoNaOrquestradoraEDescricaoCurta(t *testing.T) {
	achou := false
	for _, f := range listaDeFerramentas(t, "orquestradora") {
		if f.Name == "ajustar_sessao" {
			achou = true
			if len(f.Description) > 300 {
				t.Errorf("descrição com %d bytes, máximo 300", len(f.Description))
			}
		}
	}
	if !achou {
		t.Error("a orquestradora não tem ajustar_sessao")
	}
	for _, f := range listaDeFerramentas(t, "filha") {
		if f.Name == "ajustar_sessao" {
			t.Error("a executora (token filha) tem ajustar_sessao")
		}
	}
}
