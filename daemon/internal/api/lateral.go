package api

// PerguntaLateralRequest é o corpo de POST /v1/sessions/{id}/ask (plano 153): uma pergunta numa cópia efêmera da conversa,
// que não entra no contexto da sessão. Model: "haiku" (padrão) ou "sonnet". MaxUSD: teto de gasto da pergunta (0 = padrão do
// daemon, nunca acima do teto configurado). Estimar: true só devolve a estimativa, sem rodar nada.
type PerguntaLateralRequest struct {
	Pergunta string  `json:"pergunta"`
	Model    string  `json:"model,omitempty"`
	MaxUSD   float64 `json:"max_usd,omitempty"`
	Estimar  bool    `json:"estimar,omitempty"`
}

// PerguntaLateralResponse é a resposta de POST /v1/sessions/{id}/ask. Resposta e CustoUSD vêm vazios com Estimar.
// EstimativaUSD é o custo de cache frio (contexto inteiro regravado) no modelo da pergunta; CustoUSD é o gasto real,
// registrado à parte (evento pergunta_lateral da origem), nunca somado ao custo da conversa.
type PerguntaLateralResponse struct {
	Resposta      string  `json:"resposta"`
	Model         string  `json:"model"`
	EstimativaUSD float64 `json:"estimativa_usd"`
	CustoUSD      float64 `json:"custo_usd"`
	TetoUSD       float64 `json:"teto_usd"`
}
