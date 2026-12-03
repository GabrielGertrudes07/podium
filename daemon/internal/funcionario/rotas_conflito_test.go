package funcionario

import (
	"net/http"
	"testing"
)

// Defeito nomeado (integração #251 x #157): registrar passos e versões no mesmo mux não pode dar panic de padrão ambíguo.
func TestRotasPassosEVersoesCoexistem(t *testing.T) {
	mux := http.NewServeMux()
	h := &rotas{}
	registrarPassos(mux, h)
	registrarVersoes(mux, h)
}
