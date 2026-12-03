package server

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 71: api.Rotas é a lista que gera a tabela do docs/API.md. Este teste prende a lista ao código: toda rota que o daemon
// registra (literal "MÉTODO /caminho" fora do fake e dos testes) precisa estar em api.Rotas ou api.RotasForaDaTabela, e toda
// rota da lista precisa estar registrada em algum lugar. Sem ele, a tabela gerada mentiria sobre o que o daemon serve.

var reRota = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE|HEAD) /`)

// Rotas registradas por padrão montado em tempo de execução (o literal inteiro não existe no fonte).
var rotasMontadasEmCodigo = map[string]string{
	"POST /v1/efforts/{id}/approve":               "ciclo/http.go monta POST /v1/efforts/{id}/<ação> num laço",
	"POST /v1/efforts/{id}/adjust":                "idem",
	"POST /v1/efforts/{id}/reject":                "idem",
	"GET /v1/funcionarios/{id}/caderno":           "funcionario/http.go monta GET /v1/funcionarios/{id}/<sub> e /execucoes/{eid}",
	"GET /v1/funcionarios/{id}/execucoes":         "idem",
	"GET /v1/funcionarios/execucoes/{eid}":        "idem",
	"GET /v1/funcionarios/{id}/gatilho":           "funcionario/http.go despacha em get2 (plano 156)",
	"GET /v1/funcionarios/{id}/encadeamento":      "idem",
	"POST /v1/funcionarios/{id}/gatilho/{token}":  "funcionario/gatilho.go despacha em POST /v1/funcionarios/{a}/{b}/{c} (conflita com execucoes/{eid}/cancelar)",
	"GET /v1/funcionarios/{id}/versoes":           "idem (plano 157: despachante get2)",
	"GET /v1/funcionarios/execucoes/{eid}/passos": "funcionario/passos_http.go despacha em GET /v1/funcionarios/{a}/{b}/{c} (conflita com {id}/versoes/{n}; planos 139 e 157)",
	"GET /v1/funcionarios/{id}/versoes/{n}":       "idem",
	"GET /.well-known/assetlinks.json":            "remoto/routes.go (caminho sem o método no literal)",
}

// Rotas que o daemon registra mas o API.md nunca descreveu (dívida anterior ao plano 71): entram na lista quando alguém escrever a linha.
var rotasSemLinhaNoAPIMd = map[string]bool{
	"DELETE /v1/regras-permissao/{id}":                    true,
	"GET /v1/regras-permissao":                            true,
	"GET /v1/sessions/{id}/child-requests":                true,
	"GET /v1/sessions/{id}/sibling":                       true,
	"POST /v1/sessions/{id}/child-approval":               true,
	"POST /v1/sessions/{id}/child-requests/{item}/decide": true,
	"POST /v1/efforts/{id}/":                              true, // prefixo do laço acima
	"GET /v1/funcionarios/{a}/{b}":                        true, // prefixo do laço acima
	"POST /v1/funcionarios/{a}/{b}/{c}":                   true, // despachante do webhook (plano 156)
	"GET /v1/funcionarios/{a}/{b}/{c}":                    true, // despachante de passos e versões (planos 139 e 157)
}

func semQuery(r string) string {
	if i := strings.Index(r, "?"); i >= 0 {
		return r[:i]
	}
	return r
}

func rotasNoCodigo(t *testing.T) map[string]string {
	t.Helper()
	raiz := ".." // daemon/internal
	achadas := map[string]string{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(raiz, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "fake" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || p == filepath.Join(raiz, "api", "rotas.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			bl, ok := n.(*ast.BasicLit)
			if !ok || bl.Kind != token.STRING {
				return true
			}
			v, err := strconv.Unquote(bl.Value)
			if err == nil && reRota.MatchString(v) && strings.Count(v, " ") == 1 && !strings.Contains(v, "\n") {
				achadas[v] = p
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return achadas
}

func TestRotasRegistradasEstaoNaLista(t *testing.T) {
	naLista := map[string]bool{}
	for _, r := range append(append([]string{}, api.Rotas...), api.RotasForaDaTabela...) {
		naLista[semQuery(r)] = true
	}
	codigo := rotasNoCodigo(t)
	for r, arq := range codigo {
		if !naLista[r] && !rotasSemLinhaNoAPIMd[r] {
			t.Errorf("o daemon registra %q (%s) e a rota não está em api.Rotas: acrescente em daemon/internal/api/rotas.go e rode `go generate ./internal/api`", r, arq)
		}
	}
	for r := range naLista {
		if _, ok := codigo[r]; !ok {
			if _, montada := rotasMontadasEmCodigo[r]; !montada {
				t.Errorf("api.Rotas lista %q, mas nenhum fonte do daemon a registra: tire a rota da lista (e rode `go generate ./internal/api`)", r)
			}
		}
	}
	// as exceções precisam continuar sendo exceções
	for r := range rotasMontadasEmCodigo {
		if _, ok := codigo[semQuery(r)]; ok {
			t.Errorf("%q agora aparece como literal no fonte: tire de rotasMontadasEmCodigo", r)
		}
	}
	for r := range rotasSemLinhaNoAPIMd {
		if naLista[r] {
			t.Errorf("%q já está em api.Rotas: tire de rotasSemLinhaNoAPIMd", r)
		}
	}
}
