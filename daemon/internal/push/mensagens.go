package push

import "encoding/json"

// Kind é o motivo do aviso. O corpo do push é SEMPRE um destes textos fixos: o Notify recebe só o Kind, então comando,
// caminho, prompt e título de sessão não têm por onde entrar (e o teste confere os bytes decifrados).
type Kind int

const (
	// PrecisaDeVoce: pedido novo na fila ou sessão que passou a esperar o dono.
	PrecisaDeVoce Kind = iota + 1
	// SessaoTerminou: sessão que acabou o turno ou foi encerrada.
	SessaoTerminou
	// AprovarEsforco (plano 59B): um plano ou corte de orçamento espera a decisão do dono (texto fixo, sem título nem valores).
	AprovarEsforco
	// HooksCaidos (plano 28): o canal de hooks caiu e o daemon não conseguiu recriá-lo; status e avisos não são confiáveis.
	HooksCaidos
	// Plano 66: avisos dos funcionários. Texto fixo e genérico: nome, entrega e erro NUNCA vão no push (o detalhe fica no app).
	FuncionarioEntregou
	FuncionarioAlerta
	FuncionarioFalhou
	FuncionarioPausado
	FuncionarioNaoRodou
	// Plano 142: um agente espera a aprovação do dono. Texto fixo: o valor, o nome e o motivo ficam no app.
	FuncionarioAprovar
)

// Mensagem é o corpo do push (lido pelo service worker, que mostra título/corpo e abre `url` no clique).
type Mensagem struct {
	Titulo string `json:"titulo"`
	Corpo  string `json:"corpo"`
	URL    string `json:"url"`
	// Plano 105: só no aviso de item de fila de risco baixo/médio. O token é de uso único, vale só para este item e expira
	// (ver acoes.go); vai dentro do push cifrado de ponta a ponta, nunca em log.
	QueueID string `json:"queue_id,omitempty"`
	Risco   string `json:"risco,omitempty"`
	Token   string `json:"token,omitempty"`
	Actions []Acao `json:"actions,omitempty"`
}

// Acao é um botão do aviso (Aprovar/Recusar).
type Acao struct {
	Action string `json:"action"`
	Title  string `json:"title"`
}

// Mensagens é a lista fechada.
var Mensagens = map[Kind]Mensagem{
	PrecisaDeVoce:  {Titulo: "Podium", Corpo: "Precisa de você", URL: "/"},
	SessaoTerminou: {Titulo: "Podium", Corpo: "Sessão terminou", URL: "/"},
	AprovarEsforco: {Titulo: "Podium", Corpo: "Plano para aprovar", URL: "/#esforcos"},
	HooksCaidos:    {Titulo: "Podium", Corpo: "Hooks fora do ar: status e avisos não confiáveis", URL: "/"},

	FuncionarioEntregou: {Titulo: "Podium", Corpo: "Um agente entregou um relatório", URL: "/#funcionarios"},
	FuncionarioAlerta:   {Titulo: "Podium", Corpo: "Um agente precisa de você", URL: "/#funcionarios"},
	FuncionarioFalhou:   {Titulo: "Podium", Corpo: "Um agente falhou", URL: "/#funcionarios"},
	FuncionarioPausado:  {Titulo: "Podium", Corpo: "Um agente foi pausado", URL: "/#funcionarios"},
	FuncionarioNaoRodou: {Titulo: "Podium", Corpo: "Um agente não rodou", URL: "/#funcionarios"},
	FuncionarioAprovar:  {Titulo: "Podium", Corpo: "Um agente espera sua aprovação", URL: "/#funcionarios"},
}

// urlDaSessao é o deep link do aviso (plano 175): abre a sessão que espera o dono, não uma tela de fila. Só o id (UUID) entra na
// URL; qualquer outra coisa cai em "/".
func urlDaSessao(id string) string {
	if id == "" {
		return "/"
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c == '-') {
			return "/"
		}
	}
	return "/#sessao=" + id
}

func (k Kind) payload() ([]byte, bool) {
	m, ok := Mensagens[k]
	if !ok {
		return nil, false
	}
	b, _ := json.Marshal(m)
	return b, true
}
