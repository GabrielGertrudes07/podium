package funcionario

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 140: métricas por agente. Só leitura, sem migration: uma varredura da janela em funcionario_execucao (o mesmo recorte de tempo
// do gasto(): COALESCE(iniciou_em, agendada_para)) e uma agregação da última entrega. Dia civil em São Paulo, banco em UTC.

type (
	MetricaFuncionario = api.FuncionarioMetrica
	MetricasResultado  = api.FuncionariosMetricas
)

const (
	metricasDiasPadrao = 14
	metricasDiasMax    = 365
)

// estados em que a execução de fato rodou até o fim: base da taxa de sucesso (pulada, adiada, perdida, cancelada e em andamento ficam fora).
func rodouAteOFim(estado string) (rodou, sucesso bool) {
	switch estado {
	case ExecEntregue, ExecSemNovidade:
		return true, true
	case ExecFalhouTemp, ExecFalhouDef, ExecTetoEstourado, ExecPrazoEstourado, ExecInterrompida:
		return true, false
	}
	return false, false
}

type acumulado struct {
	m   *api.FuncionarioMetrica
	idx map[string]int
	dur []float64
	rod int
	suc int
}

// Metricas devolve as métricas dos últimos `dias` dias (hoje incluído, dia de São Paulo) de todos os funcionários.
func (s *Service) Metricas(ctx context.Context, dias int) (MetricasResultado, error) {
	if dias < 1 || dias > metricasDiasMax {
		return MetricasResultado{}, &InvalidError{Msg: fmt.Sprintf("dias deve ficar entre 1 e %d", metricasDiasMax)}
	}
	loc := s.saoPaulo()
	hoje := s.inicioDia()
	de := hoje.AddDate(0, 0, -(dias - 1))
	nomes := make([]string, dias)
	idx := make(map[string]int, dias)
	for i := range nomes {
		nomes[i] = de.AddDate(0, 0, i).Format("2006-01-02")
		idx[nomes[i]] = i
	}
	out := MetricasResultado{Dias: dias, De: nomes[0], Ate: nomes[dias-1], Funcionarios: []api.FuncionarioMetrica{}}

	rows, err := s.o.DB.QueryContext(ctx, `SELECT id FROM funcionario ORDER BY nome`)
	if err != nil {
		return out, err
	}
	acc := map[string]*acumulado{}
	var ordem []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return out, err
		}
		a := &acumulado{m: &api.FuncionarioMetrica{FuncionarioID: id, Serie: make([]api.FuncionarioMetricaDia, dias)}}
		for i := range a.m.Serie {
			a.m.Serie[i] = api.FuncionarioMetricaDia{Dia: nomes[i], PorEstado: map[string]int{}}
		}
		acc[id] = a
		ordem = append(ordem, id)
	}
	if err := rows.Close(); err != nil {
		return out, err
	}

	rows, err = s.o.DB.QueryContext(ctx, `SELECT funcionario_id, estado, custo_usd, COALESCE(iniciou_em, agendada_para), COALESCE(iniciou_em,''), COALESCE(terminou_em,'')
		FROM funcionario_execucao WHERE COALESCE(iniciou_em, agendada_para) >= ?`, fmtT(de))
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var fid, estado, ref, ini, fim string
		var custo float64
		if err := rows.Scan(&fid, &estado, &custo, &ref, &ini, &fim); err != nil {
			rows.Close()
			return out, err
		}
		a := acc[fid]
		if a == nil {
			continue
		}
		t := parseT(ref)
		if t.IsZero() {
			continue
		}
		i, ok := idx[t.In(loc).Format("2006-01-02")]
		if !ok { // depois de hoje (relógio adiantado ou agendada no futuro): fora da janela
			continue
		}
		d := &a.m.Serie[i]
		d.PorEstado[estado]++
		d.Total++
		d.CustoUSD += custo
		a.m.Execucoes++
		a.m.CustoUSD += custo
		if r, sc := rodouAteOFim(estado); r {
			a.rod++
			if sc {
				a.suc++
			}
		}
		if ini != "" && fim != "" {
			if ti, tf := parseT(ini), parseT(fim); !ti.IsZero() && !tf.IsZero() && !tf.Before(ti) {
				a.dur = append(a.dur, tf.Sub(ti).Seconds())
			}
		}
	}
	if err := rows.Close(); err != nil {
		return out, err
	}

	ent, err := s.o.DB.QueryContext(ctx, `SELECT funcionario_id, MAX(terminou_em) FROM funcionario_execucao WHERE estado = 'entregue' AND terminou_em IS NOT NULL GROUP BY funcionario_id`)
	if err != nil {
		return out, err
	}
	for ent.Next() {
		var fid, em string
		if err := ent.Scan(&fid, &em); err != nil {
			ent.Close()
			return out, err
		}
		if a := acc[fid]; a != nil {
			a.m.UltimaEntregaEm = em
		}
	}
	if err := ent.Close(); err != nil {
		return out, err
	}

	for _, id := range ordem {
		a := acc[id]
		if a.rod > 0 {
			a.m.TaxaSucesso = float64(a.suc) / float64(a.rod)
		}
		a.m.DuracaoMedianaS, a.m.DuracaoP95S = medianaP95(a.dur)
		out.Funcionarios = append(out.Funcionarios, *a.m)
	}
	return out, nil
}

// medianaP95: mediana (média dos dois do meio em quantidade par) e p95 por posição (ceil(0,95×n), 1-based). Vazio = zeros.
func medianaP95(v []float64) (float64, float64) {
	n := len(v)
	if n == 0 {
		return 0, 0
	}
	sort.Float64s(v)
	med := v[n/2]
	if n%2 == 0 {
		med = (v[n/2-1] + v[n/2]) / 2
	}
	return med, v[int(math.Ceil(0.95*float64(n)))-1]
}

func (h *rotas) metricas(w http.ResponseWriter, r *http.Request) {
	dias := metricasDiasPadrao
	if v := r.URL.Query().Get("dias"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > metricasDiasMax {
			falhar(w, http.StatusUnprocessableEntity, api.FuncErrInvalido, "dias deve ficar entre 1 e 365")
			return
		}
		dias = n
	}
	m, err := h.s.Metricas(r.Context(), dias)
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusOK, m)
}
