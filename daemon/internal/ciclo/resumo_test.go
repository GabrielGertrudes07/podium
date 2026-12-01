package ciclo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 94, item C: o estado vivo derivado do COORDENACAO.md e do que o daemon sabe.

const coordFixture = `# Coordenação — esforço demo

Prosa solta que não é entrada.

- 2026-11-28 10:00Z Plano 1 aberto na branch podium/plano-1.
- 2026-11-28 11:30Z Dono respondeu: usar SQLite, sem fila.
  A decisão vale para os planos 2 e 3.
- 2026-11-29 Plano 1 entregue, PR #77 aberto.
- 2026-11-29 15:00Z Decisão do dono: o plano 3 só depois do 2.
- 2026-11-30 08:00Z Plano 2 rodando.
`

func efFixture() api.Effort {
	return api.Effort{
		Slug: "demo",
		Proposal: &api.EffortProposal{Plans: []api.EffortPlan{
			{N: 1, Title: "base", State: "concluido"},
			{N: 2, Title: "api", State: "rodando", DependsOn: []int{1}},
			{N: 3, Title: "tela", State: "", DependsOn: []int{2}},
			{N: 4, Title: "migra", Risk: api.RiscoPlanoCritico},
			{N: 5, Title: "doc"},
		}},
		Approvals: []api.EffortApproval{{Version: 1, Decision: "aprovar", By: "dono", At: "2026-11-28T09:00:00Z"}},
	}
}

func TestEntradasCoordenacaoLeFormatoEContinuacao(t *testing.T) {
	got := entradasCoordenacao(coordFixture)
	if len(got) != 5 {
		t.Fatalf("%d entradas, quer 5: %+v", len(got), got)
	}
	if got[1].At != "2026-11-28 11:30Z" || !strings.Contains(got[1].Texto, "SQLite, sem fila. A decisão vale") {
		t.Errorf("a continuação devia emendar na entrada anterior: %+v", got[1])
	}
	if got[2].At != "2026-11-29" {
		t.Errorf("entrada sem hora: %+v", got[2])
	}
}

func TestDerivarResumoReproduzCoordenacaoDeFixture(t *testing.T) {
	r := DerivarResumo(efFixture(), coordFixture, map[int]string{1: "podium/plano-1"}, map[int]*api.VerificacaoPronto{
		1: {Status: api.VerificacaoPassou},
	})
	var linhas []string
	for _, p := range r.Planos {
		linhas = append(linhas, fmt.Sprintf("%d|%s|%s|%s|%s", p.N, p.Status, p.Branch, p.PR, p.Proximo))
	}
	want := []string{
		// o PR só existe na COORDENACAO: o rótulo diz de onde veio e o próximo passo não finge que a executora informou
		"1|concluido|podium/plano-1|#77 (COORDENACAO)|conferir a entrega (a executora não informou PR)",
		"2|rodando|||esperar o relato da executora",
		"3|pendente|||esperar o(s) plano(s) 2",
		"4|pendente|||risco crítico: o dono confirma antes de abrir",
		"5|pendente|||abrir a executora (criar_sessao plano=5)",
	}
	if !reflect.DeepEqual(linhas, want) {
		t.Errorf("planos:\n got %q\nwant %q", linhas, want)
	}
	// 1 aprovação do ciclo + "Dono respondeu…" + "Decisão do dono…"
	if len(r.Decisoes) != 3 || r.Decisoes[0].Origem != "ciclo" || r.Decisoes[1].Origem != "coordenacao" ||
		!strings.HasPrefix(r.Decisoes[1].Texto, "Dono respondeu") || !strings.Contains(r.Decisoes[2].Texto, "plano 3 só depois do 2") {
		t.Errorf("decisões = %+v", r.Decisoes)
	}
	if len(r.Registro) != 5 || !strings.Contains(r.Registro[4], "Plano 2 rodando") {
		t.Errorf("registro = %q", r.Registro)
	}
}

func TestDerivarResumoPRDoRelatoVenceEVerificacaoFalhaMudaOProximo(t *testing.T) {
	ef := efFixture()
	ef.Proposal.Plans[0].PR = "#80"
	r := DerivarResumo(ef, coordFixture, nil, map[int]*api.VerificacaoPronto{1: {Status: api.VerificacaoFalhou}})
	if r.Planos[0].PR != "#80" || !strings.Contains(r.Planos[0].Proximo, "falhou") {
		t.Errorf("plano 1 = %+v", r.Planos[0])
	}
}

func TestDerivarResumoSemCoordenacaoNemProposta(t *testing.T) {
	r := DerivarResumo(api.Effort{}, "", nil, nil)
	if r.Planos == nil || r.Decisoes == nil || len(r.Planos) != 0 || len(r.Registro) != 0 {
		t.Errorf("devia ser vazio mas serializável como []: %+v", r)
	}
}

// no serviço: lê o COORDENACAO.md da pasta do esforço e a branch da executora
func TestGetCompletoTrazResumoDoDisco(t *testing.T) {
	e := novoEnv(t)
	e.svc.opt.Branch = func(_ context.Context, dir string) string { return "podium/plano-1" }
	p := plano(1, "baixo", 1)
	ef := e.executando(p)
	dir, err := PastaDoEsforco(e.pasta, e.svc.opt.DataDir, ef.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, NomeCoordenacao), []byte(coordFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.GetCompleto(context.Background(), ef.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Resumo == nil || len(got.Resumo.Planos) != 1 || got.Resumo.Planos[0].N != 1 || len(got.Resumo.Registro) != 5 {
		t.Fatalf("resumo = %+v", got.Resumo)
	}
	// o GET HTTP traz o mesmo campo
	mux := http.NewServeMux()
	RegisterRoutes(mux, e.svc, nil)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/v1/efforts/" + ef.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var viaHTTP api.Effort
	if err := json.NewDecoder(resp.Body).Decode(&viaHTTP); err != nil || viaHTTP.Resumo == nil || len(viaHTTP.Resumo.Planos) != 1 {
		t.Errorf("GET /v1/efforts/{id}: %v %+v", err, viaHTTP.Resumo)
	}
}
