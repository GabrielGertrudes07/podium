package api

// Plano 142: aprovação humana e inbox dos funcionários. Contrato de GET /v1/funcionarios/inbox e de
// POST /v1/funcionarios/aprovacoes/{id}/decidir. Os handlers ficam em internal/funcionario/aprovacao_http.go (o pacote api não importa o
// núcleo). Erros: FuncionarioErro, com os códigos novos FuncErrExpirado e FuncErrJaDecidido.

// FuncExecAguardando é o estado de uma execução parada à espera do dono (estimativa acima do teto por execução): não consome custo,
// não conta como falha e ocupa a vez do funcionário até a decisão ou a expiração (24 h).
const FuncExecAguardando = "aguardando_aprovacao"

// Tipos de pedido de aprovação.
const (
	FuncAprovTetoExecucao = "estimativa_teto" // a estimativa passou do teto por execução: aprovar libera UMA execução
	FuncAprovRetomarPausa = "retomar_pausa"   // o funcionário pausou por teto: aprovar reativa (se houver saldo)
)

// Estados de um pedido de aprovação.
const (
	FuncAprovPendente = "pendente"
	FuncAprovAprovado = "aprovado"
	FuncAprovRecusado = "recusado"
	FuncAprovExpirado = "expirado" // sem decisão em 24 h: a execução ligada vira cancelada
)

// Decisões aceitas em POST /v1/funcionarios/aprovacoes/{id}/decidir.
const (
	FuncDecAprovar = "aprovar"
	FuncDecRecusar = "recusar"
)

// Tipos de item da inbox.
const (
	FuncInboxAprovacao = "aprovacao" // pedido pendente (traz `aprovacao`)
	FuncInboxPausa     = "pausa"     // funcionário pausado sem pedido pendente
	FuncInboxAlerta    = "alerta"    // execução entregue com alertas (últimos 7 dias)
	FuncInboxFalha     = "falha"     // execução que falhou (últimos 7 dias)
)

// Códigos de erro destas rotas (além dos de FuncionarioErro já existentes).
const (
	FuncErrExpirado   = "expirado"    // 410: o pedido venceu sem decisão
	FuncErrJaDecidido = "ja_decidido" // 409: o pedido já foi decidido no sentido oposto (o mesmo sentido é idempotente: 200 com repetido)
)

// FuncionarioAprovacao é um pedido de aprovação. `execucao_id` só vem quando há execução ligada; `decidido_em` só depois da decisão.
type FuncionarioAprovacao struct {
	ID              string  `json:"id"`
	Tipo            string  `json:"tipo"`
	FuncionarioID   string  `json:"funcionario_id"`
	FuncionarioNome string  `json:"funcionario_nome"`
	ExecucaoID      string  `json:"execucao_id,omitempty"`
	Motivo          string  `json:"motivo"`
	Estado          string  `json:"estado"`
	EstimativaUSD   float64 `json:"estimativa_usd"`
	TetoUSD         float64 `json:"teto_usd"`
	CriadoEm        string  `json:"criado_em"`
	ExpiraEm        string  `json:"expira_em"`
	DecididoEm      string  `json:"decidido_em,omitempty"`
}

// FuncionarioInboxItem é uma linha da inbox. `aprovacao` só vem no tipo "aprovacao".
type FuncionarioInboxItem struct {
	Tipo            string                `json:"tipo"`
	FuncionarioID   string                `json:"funcionario_id"`
	FuncionarioNome string                `json:"funcionario_nome"`
	ExecucaoID      string                `json:"execucao_id,omitempty"`
	Texto           string                `json:"texto"`
	Quando          string                `json:"quando,omitempty"`
	Aprovacao       *FuncionarioAprovacao `json:"aprovacao,omitempty"`
}

// FuncionarioInbox é a resposta de GET /v1/funcionarios/inbox: pedidos pendentes primeiro, depois pausas, depois alertas e falhas dos
// últimos 7 dias. `pendentes` conta só os pedidos (o selo do app).
type FuncionarioInbox struct {
	Itens     []FuncionarioInboxItem `json:"itens"`
	Pendentes int                    `json:"pendentes"`
}

// FuncionarioDecidirRequest é o corpo de POST /v1/funcionarios/aprovacoes/{id}/decidir.
type FuncionarioDecidirRequest struct {
	Decisao string `json:"decisao"` // aprovar | recusar
}

// FuncionarioDecisao é a resposta de decidir. Decidir de novo no mesmo sentido é idempotente (200, `repetido` = true, nada novo
// acontece); no sentido oposto é 409 ja_decidido. `execucao` vem quando o pedido tem execução (rodando se aprovado, cancelada se recusado).
type FuncionarioDecisao struct {
	Aprovacao FuncionarioAprovacao `json:"aprovacao"`
	Execucao  *FuncionarioExecucao `json:"execucao,omitempty"`
	Repetido  bool                 `json:"repetido"`
}
