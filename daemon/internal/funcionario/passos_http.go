package funcionario

import (
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// registrarPassos (plano 139) e registrarVersoes (plano 157) dividem GET /v1/funcionarios/{a}/{b}/{c}: o mux (Go 1.22+) recusa
// "GET .../{id}/versoes/{n}" junto de "GET .../execucoes/{eid}/passos", que casam em /execucoes/versoes/passos sem uma ser mais específica.
// Um despachante único mantém as duas URLs do contrato (docs/API.md) e decide pelo formato.
func registrarPassos(mux *http.ServeMux, h *rotas) {
	mux.HandleFunc("GET /v1/funcionarios/{a}/{b}/{c}", func(w http.ResponseWriter, r *http.Request) {
		a, b, c := r.PathValue("a"), r.PathValue("b"), r.PathValue("c")
		switch {
		case a == "execucoes" && c == "passos": // plano 139
			r.SetPathValue("eid", b)
			h.passos(w, r)
		case b == "versoes": // plano 157
			r.SetPathValue("id", a)
			r.SetPathValue("n", c)
			h.versao(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func (h *rotas) passos(w http.ResponseWriter, r *http.Request) {
	ps, err := h.s.Passos(r.Context(), r.PathValue("eid"))
	if err != nil {
		erro(w, err)
		return
	}
	out := api.FuncionarioPassos{Passos: make([]api.FuncionarioPasso, 0, len(ps))}
	for _, p := range ps {
		out.Passos = append(out.Passos, api.FuncionarioPasso{Ordem: p.Ordem, Tipo: p.Tipo, Nome: p.Nome, Resumo: p.Resumo,
			IniciouEm: p.IniciouEm, DuracaoMS: p.DuracaoMS, CustoUSD: p.CustoUSD, Erro: p.Erro})
	}
	escrever(w, http.StatusOK, out)
}
