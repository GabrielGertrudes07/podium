package ajuste

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Limites dos textos digitados (o texto da pessoa vai para prompt de agente: tamanho limitado, sem segredo; desenho das Configurações).
const (
	MaxTextoCurto = 500
	MaxTextoLongo = 8000
)

// decodificar lê um JSON de valor (null vira nil).
func decodificar(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("lixo depois do valor")
	}
	return v, nil
}

// canon é a forma canônica (JSON compacto) de um valor já validado: é o que vai para a tabela e o que se compara.
func canon(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// validarValor confere v (vindo do JSON, ou do Go: int64, []string…) contra o item e o devolve normalizado: bool, int64, float64,
// string ou []string. A mensagem de erro (pt-BR, para a tela) vem vazia quando o valor é bom.
func validarValor(it Item, v any) (any, string) {
	switch it.Tipo {
	case api.ConfigTipoBool:
		b, ok := v.(bool)
		if !ok {
			return nil, "use verdadeiro ou falso"
		}
		return b, ""
	case api.ConfigTipoInteiro, api.ConfigTipoDuracao:
		n, ok := numero(v)
		if !ok || n != math.Trunc(n) || math.Abs(n) > 1e15 {
			return nil, "use um número inteiro"
		}
		if msg := faixa(it, n); msg != "" {
			return nil, msg
		}
		return int64(n), ""
	case api.ConfigTipoDecimal:
		n, ok := numero(v)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, "use um número"
		}
		if msg := faixa(it, n); msg != "" {
			return nil, msg
		}
		return n, ""
	case api.ConfigTipoEscolha, api.ConfigTipoPapel, api.ConfigTipoPredefinido:
		s, ok := v.(string)
		if !ok {
			return nil, "use uma das opções"
		}
		if len(it.Opcoes) > 0 && !temOpcao(it, s) {
			return nil, "opção inválida: use " + listaOpcoes(it)
		}
		return s, ""
	case api.ConfigTipoLista:
		var itens []string
		switch x := v.(type) {
		case []string:
			itens = x
		case []any:
			for _, e := range x {
				s, ok := e.(string)
				if !ok {
					return nil, "a lista deve ter só textos"
				}
				itens = append(itens, s)
			}
		default:
			return nil, "use uma lista"
		}
		out := []string{}
		for _, s := range itens {
			if !temOpcao(it, s) {
				return nil, fmt.Sprintf("opção %q inválida: use %s", s, listaOpcoes(it))
			}
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
		return out, ""
	case api.ConfigTipoTexto, api.ConfigTipoTextoLongo:
		s, ok := v.(string)
		if !ok {
			return nil, "use um texto"
		}
		lim := MaxTextoCurto
		if it.Tipo == api.ConfigTipoTextoLongo {
			lim = MaxTextoLongo
		}
		if !utf8.ValidString(s) {
			return nil, "texto inválido"
		}
		if utf8.RuneCountInString(s) > lim {
			return nil, fmt.Sprintf("texto longo demais (máximo %d caracteres)", lim)
		}
		for _, r := range s {
			if (r < 0x20 && !(it.Tipo == api.ConfigTipoTextoLongo && (r == '\n' || r == '\t'))) || r == 0x7f {
				return nil, "o texto tem caracteres de controle"
			}
		}
		if ContemSegredo(s) {
			return nil, "o texto parece conter uma senha, token ou chave; o Podium não guarda segredo nos ajustes (use o cofre de credenciais)"
		}
		return s, ""
	}
	return nil, "tipo de ajuste desconhecido"
}

func numero(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

func faixa(it Item, n float64) string {
	if (it.Min != nil && n < *it.Min) || (it.Max != nil && n > *it.Max) {
		un := ""
		if it.Unidade != "" {
			un = " " + it.Unidade
		}
		switch {
		case it.Min != nil && it.Max != nil:
			return fmt.Sprintf("deve ficar entre %s e %s%s", fmtNum(*it.Min), fmtNum(*it.Max), un)
		case it.Min != nil:
			return fmt.Sprintf("deve ser no mínimo %s%s", fmtNum(*it.Min), un)
		default:
			return fmt.Sprintf("deve ser no máximo %s%s", fmtNum(*it.Max), un)
		}
	}
	return ""
}

func fmtNum(f float64) string {
	if f == math.Trunc(f) {
		return fmt.Sprintf("%d", int64(f))
	}
	return strings.ReplaceAll(fmt.Sprintf("%g", f), ".", ",")
}

func temOpcao(it Item, id string) bool {
	return slices.ContainsFunc(it.Opcoes, func(o Opcao) bool { return o.ID == id })
}

func listaOpcoes(it Item) string {
	ids := make([]string, len(it.Opcoes))
	for i, o := range it.Opcoes {
		ids[i] = o.ID
	}
	return strings.Join(ids, ", ")
}
