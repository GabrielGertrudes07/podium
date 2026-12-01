package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Plano 20: a mensagem comum do dono à orquestradora vai direto a ela; o daemon não classifica texto nem abre decisora por ela. Quem abre
// é a orquestradora, com pedido_novo. Este teste pega a volta do gancho automático (OnOwnerMessage/AoPedidoDoDono) no caminho do chat.
func TestMensagemDoDonoNaoTemGanchoQueAbreDecisora(t *testing.T) {
	arqs, err := filepath.Glob("*.go")
	if err != nil || len(arqs) == 0 {
		t.Fatalf("sem fontes do pacote: %v", err)
	}
	for _, a := range arqs {
		if strings.HasSuffix(a, "_test.go") {
			continue
		}
		b, err := os.ReadFile(a)
		if err != nil {
			t.Fatal(err)
		}
		for _, proibido := range []string{"OnOwnerMessage", "AoPedidoDoDono", "mensagemDoDono"} {
			if strings.Contains(string(b), proibido) {
				t.Errorf("%s volta a ter %q: a decisora do pedido do dono só abre por chamada explícita da orquestradora", a, proibido)
			}
		}
	}
}
