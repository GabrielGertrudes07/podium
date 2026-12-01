package api

import (
	"regexp"
	"strconv"
	"strings"
)

// PedidoSalvo (plano 111) é um atalho de texto do compositor: "/atalho" abre a lista e insere o Texto.
// Variáveis no texto: {pr}, {plano}, {estado}.
type PedidoSalvo struct {
	Atalho string `json:"atalho"`
	Texto  string `json:"texto"`
	// Preenchido vem só em GET ?sessao=<id>: o Texto com as variáveis trocadas pelos valores da sessão.
	Preenchido string `json:"preenchido,omitempty"`
}

// PedidosSalvos é o corpo de GET/PUT /v1/pedidos-salvos.
type PedidosSalvos struct {
	Pedidos []PedidoSalvo `json:"pedidos"`
}

const (
	PedidosMax      = 50
	PedidoAtalhoMax = 40
	PedidoTextoMax  = 4000
)

var planoNoTitulo = regexp.MustCompile(`(?i)\bplano\s+([0-9][0-9a-z.]*)`)

// ValidarPedidos devolve a mensagem do 1º problema ("" se a lista é válida).
func ValidarPedidos(ps []PedidoSalvo) string {
	if len(ps) > PedidosMax {
		return "no máximo " + strconv.Itoa(PedidosMax) + " pedidos salvos"
	}
	vistos := map[string]bool{}
	for _, p := range ps {
		a := strings.ToLower(p.Atalho)
		switch {
		case a == "" || len(a) > PedidoAtalhoMax || strings.ContainsAny(a, " \t\n/{}"):
			return "atalho inválido: use até 40 caracteres, sem espaço, barra ou chaves"
		case vistos[a]:
			return "atalho repetido: " + p.Atalho
		case strings.TrimSpace(p.Texto) == "" || len(p.Texto) > PedidoTextoMax:
			return "texto do pedido vazio ou acima de 4000 caracteres"
		}
		vistos[a] = true
	}
	return ""
}

// PreencherPedido troca {pr}, {plano} e {estado} pelos valores da sessão. Variável sem valor continua escrita no texto
// (fica visível para o dono completar), nunca some.
func PreencherPedido(texto string, s Session) string {
	var pr, plano string
	if s.Git != nil && s.Git.PR != nil && s.Git.PR.Number > 0 {
		pr = "#" + strconv.Itoa(s.Git.PR.Number)
	}
	if m := planoNoTitulo.FindStringSubmatch(s.Title); m != nil {
		plano = m[1]
	}
	subs := []string{}
	for k, v := range map[string]string{"{pr}": pr, "{plano}": plano, "{estado}": s.Status} {
		if v != "" {
			subs = append(subs, k, v)
		}
	}
	return strings.NewReplacer(subs...).Replace(texto)
}
