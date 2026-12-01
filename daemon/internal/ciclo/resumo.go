package ciclo

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 94, itens C e D: o estado vivo do esforço que o daemon deriva (planos: id, branch, PR, estado, próximo passo; decisões do dono)
// a partir do que ele já sabe (proposta, sessões, relatos, verificações) e do COORDENACAO.md. É a base do handover da orquestradora
// (plano 91.5): ela lê estado_esforco em vez de reescrever tudo.

var (
	reEntradaCoord = regexp.MustCompile(`^- (\d{4}-\d{2}-\d{2})(?: (\d{2}:\d{2})Z)?[ \t]+(.*)$`)
	rePRPlano      = regexp.MustCompile(`(?i)\bplano (\d+)\b[^\n]*?\bPR #(\d+)`)
)

type entradaCoord struct {
	At, Texto string
}

// entradasCoordenacao lê o COORDENACAO.md: cada "- AAAA-MM-DD [HH:MMZ] texto" é uma entrada; linhas seguintes que começam com espaço
// continuam a anterior. Linhas que não seguem o formato (títulos, prosa) são ignoradas.
func entradasCoordenacao(md string) []entradaCoord {
	var out []entradaCoord
	for _, l := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		if m := reEntradaCoord.FindStringSubmatch(l); m != nil {
			at := m[1]
			if m[2] != "" {
				at += " " + m[2] + "Z"
			}
			out = append(out, entradaCoord{At: at, Texto: strings.TrimSpace(m[3])})
			continue
		}
		if len(out) > 0 && strings.HasPrefix(l, "  ") && strings.TrimSpace(l) != "" {
			out[len(out)-1].Texto += " " + strings.TrimSpace(l)
		}
	}
	return out
}

func ehDecisaoDoDono(t string) bool {
	l := strings.ToLower(t)
	return strings.HasPrefix(l, "dono") || strings.HasPrefix(l, "decisão do dono") || strings.HasPrefix(l, "decisões do dono")
}

// DerivarResumo monta o resumo vivo (puro: sem disco nem git). branches e verifs são por número de plano; coord é o COORDENACAO.md inteiro.
func DerivarResumo(ef api.Effort, coord string, branches map[int]string, verifs map[int]*api.VerificacaoPronto) api.EffortResumo {
	r := api.EffortResumo{Planos: []api.ResumoPlano{}, Decisoes: []api.ResumoDecisao{}}
	ents := entradasCoordenacao(coord)
	prCoord := map[int]string{}
	for _, e := range ents {
		if m := rePRPlano.FindStringSubmatch(e.Texto); m != nil {
			var n int
			fmt.Sscanf(m[1], "%d", &n)
			prCoord[n] = "#" + m[2]
		}
	}
	feitos := map[int]bool{}
	if ef.Proposal != nil {
		for _, pl := range ef.Proposal.Plans {
			if pl.State == "concluido" {
				feitos[pl.N] = true
			}
		}
		for _, pl := range ef.Proposal.Plans {
			rp := api.ResumoPlano{N: pl.N, Title: pl.Title, Branch: branches[pl.N], PR: pl.PR, Status: pl.State, Verificacao: verifs[pl.N]}
			if rp.Status == "" {
				rp.Status = "pendente"
			}
			if rp.PR == "" && prCoord[pl.N] != "" {
				rp.PR = prCoord[pl.N] + " (COORDENACAO)"
			}
			rp.Proximo = proximoPasso(pl, rp, feitos)
			r.Planos = append(r.Planos, rp)
		}
	}
	for _, a := range ef.Approvals {
		t := fmt.Sprintf("%s da proposta v%d", a.Decision, a.Version)
		if a.Note != "" {
			t += ": " + a.Note
		}
		r.Decisoes = append(r.Decisoes, api.ResumoDecisao{Origem: "ciclo", At: a.At, Texto: clipRunas(t, 300)})
	}
	for _, e := range ents {
		if ehDecisaoDoDono(e.Texto) {
			r.Decisoes = append(r.Decisoes, api.ResumoDecisao{Origem: "coordenacao", At: e.At, Texto: clipRunas(e.Texto, 300)})
		}
	}
	const ultimas = 5
	for i := max(0, len(ents)-ultimas); i < len(ents); i++ {
		r.Registro = append(r.Registro, clipRunas(strings.TrimSpace(e2s(ents[i])), 240))
	}
	return r
}

func e2s(e entradaCoord) string { return e.At + " " + e.Texto }

func clipRunas(t string, n int) string {
	if r := []rune(t); len(r) > n {
		return string(r[:n]) + "…"
	}
	return t
}

func proximoPasso(pl api.EffortPlan, rp api.ResumoPlano, feitos map[int]bool) string {
	switch rp.Status {
	case "rodando":
		return "esperar o relato da executora"
	case "encerrado":
		return "a executora encerrou sem concluir: decidir se reabre o plano"
	case "concluido":
		switch {
		case rp.Verificacao != nil && rp.Verificacao.Status == api.VerificacaoFalhou:
			return "a verificação do \"Pronto quando\" falhou: conferir a saída e decidir"
		case pl.PR != "":
			return "conferir o PR e entregar à integradora"
		default:
			return "conferir a entrega (a executora não informou PR)"
		}
	}
	var faltam []string
	for _, d := range pl.DependsOn {
		if !feitos[d] {
			faltam = append(faltam, fmt.Sprint(d))
		}
	}
	switch {
	case len(faltam) > 0:
		return "esperar o(s) plano(s) " + strings.Join(faltam, ", ")
	case pl.Risk == api.RiscoPlanoCritico:
		return "risco crítico: o dono confirma antes de abrir"
	}
	return "abrir a executora (criar_sessao plano=" + fmt.Sprint(pl.N) + ")"
}

// enriquecer preenche o resumo vivo e a caixa de pedidos de um esforço montado. Falha em ler um dos insumos não derruba a leitura:
// o campo fica de fora (o resto do esforço continua valendo).
func (s *Service) enriquecer(ctx context.Context, ef *api.Effort) {
	e, err := s.st.GetEffort(ctx, ef.ID)
	if err != nil {
		return
	}
	var coord string
	if mae, err := s.st.GetSession(ctx, ef.OrchestratorID); err == nil {
		if dir, err := PastaDoEsforco(mae.Folder, s.opt.DataDir, ef.Slug); err == nil {
			if b, err := os.ReadFile(filepath.Join(dir, NomeCoordenacao)); err == nil {
				coord = string(b)
			}
		}
	}
	branches := map[int]string{}
	verifs := map[int]*api.VerificacaoPronto{}
	if ef.Proposal != nil {
		for _, pl := range ef.Proposal.Plans {
			if pl.SessionID != "" {
				if x, err := s.st.GetSession(ctx, pl.SessionID); err == nil {
					branches[pl.N] = s.branchDe(ctx, x.Folder)
				}
			}
			if v, err := s.st.UltimaVerificacaoDoPlano(ctx, e.ID, pl.N); err == nil {
				var vp api.VerificacaoPronto
				if json.Unmarshal([]byte(v.Data), &vp) == nil {
					verifs[pl.N] = &vp
				}
			}
		}
	}
	r := DerivarResumo(*ef, coord, branches, verifs)
	ef.Resumo = &r
	ef.Lotes = s.lotesDoEsforco(ctx, ef.ID)
	if ps, err := s.st.PedidosDoEsforco(ctx, e.ID); err == nil {
		ef.Pedidos = nil
		for _, p := range ps {
			ef.Pedidos = append(ef.Pedidos, api.EffortPedido{ID: p.ID, Texto: p.Texto, Estado: p.Estado, CriadoEm: p.CriadoEm, EntregueEm: p.EntregueEm})
		}
	}
}

func (s *Service) branchDe(ctx context.Context, dir string) string {
	if s.opt.Branch != nil {
		return s.opt.Branch(ctx, dir)
	}
	if dir == "" {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
