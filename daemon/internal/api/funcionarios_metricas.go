package api

// Plano 140: métricas por agente (só leitura). O app não calcula agregados de histórico: o daemon devolve a série diária, a taxa de
// sucesso e as durações. Dia = dia civil em America/Sao_Paulo (o banco guarda UTC).

// FuncionarioMetricaDia é um dia da série de um agente. Dia vem como AAAA-MM-DD (São Paulo). PorEstado conta as execuções do dia por
// estado (`{}` quando não houve nenhuma); Total é a soma dessa contagem; CustoUSD soma o custo das execuções do dia.
type FuncionarioMetricaDia struct {
	Dia       string         `json:"dia"`
	CustoUSD  float64        `json:"custo_usd"`
	Total     int            `json:"total"`
	PorEstado map[string]int `json:"por_estado"`
}

// FuncionarioMetrica é o resumo de um agente na janela. TaxaSucesso = (entregue + sem_novidade) ÷ execuções que rodaram (0 a 1; 0 sem
// nenhuma). Durações em segundos, só das execuções com início e fim. UltimaEntregaEm (RFC 3339 UTC) é a última execução `entregue`
// de todo o histórico, não só da janela; vazio sem nenhuma.
type FuncionarioMetrica struct {
	FuncionarioID   string                  `json:"funcionario_id"`
	Execucoes       int                     `json:"execucoes"`
	CustoUSD        float64                 `json:"custo_usd"`
	TaxaSucesso     float64                 `json:"taxa_sucesso"`
	DuracaoMedianaS float64                 `json:"duracao_mediana_s"`
	DuracaoP95S     float64                 `json:"duracao_p95_s"`
	UltimaEntregaEm string                  `json:"ultima_entrega_em,omitempty"`
	Serie           []FuncionarioMetricaDia `json:"serie"`
}

// FuncionariosMetricas é a resposta de GET /v1/funcionarios/metricas?dias=14 (1 a 365, padrão 14): todos os agentes, por nome, cada um com
// a série completa (dias sem execução vêm zerados). De e Ate são o primeiro e o último dia da janela (AAAA-MM-DD, São Paulo).
type FuncionariosMetricas struct {
	Dias         int                  `json:"dias"`
	De           string               `json:"de"`
	Ate          string               `json:"ate"`
	Funcionarios []FuncionarioMetrica `json:"funcionarios"`
}
