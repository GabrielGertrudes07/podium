package funcionario

import (
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Handlers do plano 142: inbox e decisão de pedidos de aprovação. Contrato em api/funcionarios_inbox.go.

func aprovParaAPI(a Aprovacao) api.FuncionarioAprovacao {
	return api.FuncionarioAprovacao{ID: a.ID, Tipo: a.Tipo, FuncionarioID: a.FuncionarioID, FuncionarioNome: a.FuncionarioNome, ExecucaoID: a.ExecucaoID,
		Motivo: a.Motivo, Estado: a.Estado, EstimativaUSD: a.EstimativaUSD, TetoUSD: a.TetoUSD, CriadoEm: a.CriadoEm, ExpiraEm: a.ExpiraEm, DecididoEm: a.DecididoEm}
}

func (h *rotas) inbox(w http.ResponseWriter, r *http.Request) {
	in, err := h.s.Inbox(r.Context())
	if err != nil {
		erro(w, err)
		return
	}
	out := api.FuncionarioInbox{Itens: []api.FuncionarioInboxItem{}, Pendentes: in.Pendentes}
	for _, it := range in.Itens {
		x := api.FuncionarioInboxItem{Tipo: it.Tipo, FuncionarioID: it.FuncionarioID, FuncionarioNome: it.FuncionarioNome, ExecucaoID: it.ExecucaoID, Texto: it.Texto, Quando: it.Quando}
		if it.Aprovacao != nil {
			a := aprovParaAPI(*it.Aprovacao)
			x.Aprovacao = &a
		}
		out.Itens = append(out.Itens, x)
	}
	escrever(w, http.StatusOK, out)
}

func (h *rotas) decidir(w http.ResponseWriter, r *http.Request) {
	var req api.FuncionarioDecidirRequest
	if !corpo(w, r, &req, false) {
		return
	}
	d, err := h.s.Decidir(r.Context(), r.PathValue("id"), req.Decisao)
	if err != nil {
		erro(w, err)
		return
	}
	out := api.FuncionarioDecisao{Aprovacao: aprovParaAPI(d.Aprovacao), Repetido: d.Repetido}
	if d.Execucao != nil {
		e := execParaAPI(*d.Execucao, "")
		out.Execucao = &e
	}
	escrever(w, http.StatusOK, out)
}
