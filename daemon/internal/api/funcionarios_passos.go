package api

// Plano 139: passos da execução (trace) de um funcionário/agente. Rota nova: GET /v1/funcionarios/execucoes/{eid}/passos.

// Tipos de passo.
const (
	FuncPassoFerramenta = "ferramenta" // uma chamada de ferramenta do claude -p (WebSearch, WebFetch, Read, Grep, Glob)
	FuncPassoAviso      = "aviso"      // motivo de um fallback do parse da saída do claude (não é ferramenta); o motivo vem em `erro`
)

// FuncionarioPasso é um passo de uma execução. `resumo` é curto e mascarado (a busca, a URL sem query, o caminho ou o padrão), nunca o
// conteúdo bruto da ferramenta. `custo_usd` é estimativa por tokens do turno do modelo, rateada entre as chamadas do turno; a soma dos
// passos nunca passa do `custo_usd` da execução. `erro` vazio = a ferramenta voltou sem erro; "negada por permissão: …" = o perfil recusou;
// "execução encerrada antes do retorno da ferramenta" = cancelada, prazo ou reinício no meio da chamada.
type FuncionarioPasso struct {
	Ordem     int     `json:"ordem"` // a partir de 1
	Tipo      string  `json:"tipo"`  // ferramenta | aviso
	Nome      string  `json:"nome"`
	Resumo    string  `json:"resumo,omitempty"`
	IniciouEm string  `json:"iniciou_em"` // RFC 3339 UTC, com fração de segundo
	DuracaoMS int64   `json:"duracao_ms"`
	CustoUSD  float64 `json:"custo_usd"`
	Erro      string  `json:"erro,omitempty"`
}

// FuncionarioPassos é a resposta de GET /v1/funcionarios/execucoes/{eid}/passos: em ordem; execução sem passos (script, analista) devolve `[]`.
type FuncionarioPassos struct {
	Passos []FuncionarioPasso `json:"passos"`
}
