package funcionario

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"
)

func (a *ambiente) inserirExec(t *testing.T, f Funcionario, id, estado, ini, fim string, custo float64) {
	t.Helper()
	_, err := a.st.DB().Exec(`INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, agendada_para, iniciou_em, terminou_em, estado, custo_usd)
		VALUES (?, ?, 1, ?, 'agenda', ?, ?, ?, ?, ?)`, id, f.ID, "k:"+id, ini, ini, nuloSQL(fim), estado, custo)
	if err != nil {
		t.Fatal(err)
	}
}

func nuloSQL(v string) any {
	if v == "" {
		return nil
	}
	return v
}

// Agora = 07/12 10:00Z (07:00 em SP). Uma execução em 07/12 02:30Z é 06/12 23:30 em SP: conta no dia 06, não no 07.
func TestMetricasDiaNoFusoDeSaoPauloESomaComBanco(t *testing.T) {
	a := novoAmbiente(t)
	f := a.novoScript(t, "com-exec", "true", "")
	vazio := a.novoScript(t, "sem-exec", "true", "")
	a.inserirExec(t, f, "e1", "entregue", "2026-12-07T02:30:00Z", "2026-12-07T02:30:10Z", 0.5)          // dia 06 SP, 10 s
	a.inserirExec(t, f, "e2", "entregue", "2026-12-07T03:30:00Z", "2026-12-07T03:30:20Z", 0.25)         // dia 07 SP, 20 s
	a.inserirExec(t, f, "e3", "falhou_definitiva", "2026-12-07T09:00:00Z", "2026-12-07T09:00:30Z", 0.1) // dia 07, 30 s
	a.inserirExec(t, f, "e4", "sem_novidade", "2026-12-05T15:00:00Z", "2026-12-05T15:00:40Z", 0)        // dia 05, 40 s
	a.inserirExec(t, f, "e5", "pulada_sobreposicao", "2026-12-07T09:30:00Z", "", 0)                     // não conta duração
	a.inserirExec(t, f, "velha", "entregue", "2026-11-01T12:00:00Z", "2026-11-01T12:00:05Z", 9)         // fora da janela de 3 dias

	m, err := a.s.Metricas(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Funcionarios) != 2 {
		t.Fatalf("funcionários = %d, quero 2", len(m.Funcionarios))
	}
	var mf, mv *MetricaFuncionario
	for i := range m.Funcionarios {
		switch m.Funcionarios[i].FuncionarioID {
		case f.ID:
			mf = &m.Funcionarios[i]
		case vazio.ID:
			mv = &m.Funcionarios[i]
		}
	}
	if mf == nil || mv == nil {
		t.Fatal("faltou funcionário")
	}
	dias := []string{"2026-12-05", "2026-12-06", "2026-12-07"}
	custos := []float64{0, 0.5, 0.35}
	cont := []int{1, 1, 3}
	if len(mf.Serie) != 3 {
		t.Fatalf("série = %d dias", len(mf.Serie))
	}
	soma := 0.0
	for i, d := range mf.Serie {
		if d.Dia != dias[i] || math.Abs(d.CustoUSD-custos[i]) > 1e-9 || d.Total != cont[i] {
			t.Errorf("dia %d = %+v, quero %s custo %v total %d", i, d, dias[i], custos[i], cont[i])
		}
		soma += d.CustoUSD
	}
	if math.Abs(soma-mf.CustoUSD) > 1e-9 || math.Abs(soma-0.85) > 1e-9 {
		t.Errorf("custo total = %v (soma da série %v), quero 0.85", mf.CustoUSD, soma)
	}
	if mf.Serie[2].PorEstado["entregue"] != 1 || mf.Serie[2].PorEstado["falhou_definitiva"] != 1 || mf.Serie[2].PorEstado["pulada_sobreposicao"] != 1 {
		t.Errorf("por estado dia 07 = %v", mf.Serie[2].PorEstado)
	}
	// durações 10, 20, 30, 40 s: mediana 25, p95 (posição ceil(0,95×4)=4) 40.
	if mf.DuracaoMedianaS != 25 || mf.DuracaoP95S != 40 {
		t.Errorf("mediana %v p95 %v, quero 25 e 40", mf.DuracaoMedianaS, mf.DuracaoP95S)
	}
	if mf.Execucoes != 5 {
		t.Errorf("execuções = %d, quero 5", mf.Execucoes)
	}
	// sucesso = 3 (entregue ×2, sem_novidade) de 4 que rodaram; a pulada fica de fora.
	if math.Abs(mf.TaxaSucesso-0.75) > 1e-9 {
		t.Errorf("taxa de sucesso = %v, quero 0,75", mf.TaxaSucesso)
	}
	// última entrega: a mais recente por término, mesmo fora da janela não ganha da de dentro.
	if mf.UltimaEntregaEm != "2026-12-07T03:30:20Z" {
		t.Errorf("última entrega = %q", mf.UltimaEntregaEm)
	}
	// agente sem execução: zeros, série completa, sem erro.
	if mv.Execucoes != 0 || mv.CustoUSD != 0 || mv.DuracaoMedianaS != 0 || mv.DuracaoP95S != 0 || mv.UltimaEntregaEm != "" || len(mv.Serie) != 3 {
		t.Errorf("agente vazio = %+v", mv)
	}
	if mv.Serie[0].PorEstado == nil {
		t.Error("por_estado deve ser {} e não null")
	}
}

func TestMetricasDiasInvalido(t *testing.T) {
	a := novoAmbiente(t)
	for _, d := range []int{0, -1, 366} {
		if _, err := a.s.Metricas(context.Background(), d); err == nil {
			t.Errorf("dias=%d deveria falhar", d)
		}
	}
}

// Plano 140: 10 mil execuções respondem em menos de 100 ms.
func TestMetricasDezMilExecucoesAbaixoDe100ms(t *testing.T) {
	a := novoAmbiente(t)
	var fs []Funcionario
	for i := 0; i < 5; i++ {
		fs = append(fs, a.novoScript(t, fmt.Sprintf("ag%d", i), "true", ""))
	}
	tx, err := a.st.DB().Begin()
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	estados := []string{"entregue", "sem_novidade", "falhou_temporaria", "entregue"}
	for i := 0; i < 10000; i++ {
		ini := base.Add(-time.Duration(i) * 3 * time.Minute)
		_, err := tx.Exec(`INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, agendada_para, iniciou_em, terminou_em, estado, custo_usd)
			VALUES (?, ?, 1, ?, 'agenda', ?, ?, ?, ?, 0.01)`, fmt.Sprint("x", i), fs[i%5].ID, fmt.Sprint("kk", i), fmtT(ini), fmtT(ini), fmtT(ini.Add(time.Duration(i%90)*time.Second)), estados[i%4])
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	melhor := time.Hour
	for k := 0; k < 3; k++ {
		ini := time.Now()
		m, err := a.s.Metricas(context.Background(), 30)
		d := time.Since(ini)
		if err != nil {
			t.Fatal(err)
		}
		if d < melhor {
			melhor = d
		}
		n := 0
		for _, f := range m.Funcionarios {
			n += f.Execucoes
		}
		if n != 10000 {
			t.Fatalf("execuções somadas = %d, quero 10000", n)
		}
	}
	t.Logf("10 mil execuções, 30 dias: melhor de 3 = %v", melhor)
	// Com -race (10× mais lento, e máquina cheia de suítes em paralelo) só registra; o limite vale na build normal.
	if !raceAtivo && melhor > 100*time.Millisecond {
		t.Errorf("consulta levou %v, limite 100 ms", melhor)
	}
}
