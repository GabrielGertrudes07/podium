package ajuste

import (
	"strconv"
	"strings"
)

// Gravação dupla (desenho das Configurações): por UMA versão, todo ajuste que já tinha chave na tabela meta continua escrito lá com o
// formato antigo. O código que ainda lê a meta (automacao, session/consumo, orquestracao_auto, autoretomada, manager, funcionario)
// não muda, e um binário anterior, depois de um rollback, enxerga o valor atual. A versão seguinte para de gravar na meta.
//
// No sentido contrário, as rotas antigas (e o próprio daemon, ao gravar "sempre"/"nunca" na primeira decisão) ainda escrevem direto
// na meta: Service.Sincronizar traz essas mudanças para a tabela ajuste (também ao subir, o que cobre um rollback seguido de avanço).

type legado struct {
	Meta string // chave na tabela meta
	// Para converte o valor do ajuste (normalizado) no texto antigo da meta.
	Para func(v any) string
	// De converte o texto da meta no valor; ok=false quando o texto é ilegível (o daemon já o trata como padrão).
	De func(s string) (any, bool)
}

func textoIgual(v any) string { s, _ := v.(string); return s }

var legados = func() map[string]legado {
	m := map[string]legado{}
	for _, a := range automacoes {
		m["automacao."+a.tipo] = legado{Meta: "automacao:" + a.tipo, Para: textoIgual, De: func(s string) (any, bool) { return s, true }}
	}
	m["sessoes.orquestracao_auto"] = legado{Meta: "orquestracao_auto", Para: textoIgual, De: func(s string) (any, bool) { return s, true }}
	m["sessoes.retomada_auto"] = legado{
		Meta: "retomada_auto",
		Para: func(v any) string {
			if b, _ := v.(bool); b {
				return "1"
			}
			return "0"
		},
		De: func(s string) (any, bool) { return s != "0", s == "0" || s == "1" },
	}
	dec := func(s string) (any, bool) {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return f, err == nil
	}
	m["sessoes.tolerancia_orcamento"] = legado{Meta: "consumo_tolerancia", Para: func(v any) string { return strconv.FormatFloat(v.(float64), 'f', -1, 64) }, De: dec}
	inteiro := func(s string) (any, bool) {
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		return n, err == nil
	}
	int64Para := func(v any) string { return strconv.FormatInt(v.(int64), 10) }
	m["sessoes.teto_contexto"] = legado{Meta: "consumo_teto_contexto", Para: int64Para, De: inteiro}
	m["sessoes.teto_executora"] = legado{Meta: "consumo_teto_executora", Para: int64Para, De: inteiro}
	m["notificacoes.janela_aviso_s"] = legado{Meta: "aviso_janela_s", Para: int64Para, De: inteiro}
	m["notificacoes.aviso_urgente_s"] = legado{Meta: "aviso_urgente_s", Para: int64Para, De: inteiro}
	m["sessoes.busca_ferramentas_papeis"] = legado{
		Meta: "tool_search_papeis",
		Para: func(v any) string {
			l, _ := v.([]string)
			if len(l) == 0 {
				return "nenhum"
			}
			return strings.Join(l, ",")
		},
		De: func(s string) (any, bool) {
			if s == "nenhum" {
				return []string{}, true
			}
			out := []string{}
			for _, p := range strings.Split(s, ",") {
				out = append(out, strings.TrimSpace(p))
			}
			return out, true // papel desconhecido é recusado pela validação do catálogo
		},
	}
	m["custo.funcionarios_teto_global_mes_usd"] = legado{Meta: "funcionario:teto_global_mes_usd", Para: func(v any) string { return strconv.FormatFloat(v.(float64), 'f', -1, 64) }, De: dec}
	return m
}()

// ChavesLegado devolve as chaves do catálogo que também vivem na meta, com a chave antiga.
func ChavesLegado() map[string]string {
	out := map[string]string{}
	for k, l := range legados {
		out[k] = l.Meta
	}
	return out
}

// RotasLegado são as rotas antigas que gravam na meta: depois de uma resposta 2xx delas o daemon chama Sincronizar (EspelharLegado).
var RotasLegado = map[string]bool{
	"PUT /v1/automations":              true,
	"PUT /v1/consumo":                  true,
	"PUT /v1/auto-orchestration":       true,
	"PUT /v1/auto-resume":              true,
	"PUT /v1/funcionarios/teto-global": true,
}
