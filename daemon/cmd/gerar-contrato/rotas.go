package main

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	marcaIni = "<!-- gerado: rotas -->"
	marcaFim = "<!-- fim: rotas -->"
	semTexto = "(sem descrição: escreva à mão no docs/API.md; o gerador preserva)"
)

var (
	reLinhaRota = regexp.MustCompile("^\\| `((?:GET|POST|PUT|PATCH|DELETE|HEAD) [^`]+)` \\|")
	// linha de uma rota que já tem a sua: "| `GET /x` (aditivo) | ..."; fica colada depois da linha anterior.
	reLinhaExtra = regexp.MustCompile("^\\| `(?:GET|POST|PUT|PATCH|DELETE|HEAD) [^`]+` ")
)

// gerarRotas reescreve a tabela entre os marcadores: as rotas vêm da lista (ordem da lista), as 3 colunas de texto
// (sucesso, erros, o que faz) são as que já estão no API.md para a mesma rota; rota nova ganha texto vazio marcado.
func gerarRotas(api string, rotas []string) (string, error) {
	i := strings.Index(api, marcaIni)
	j := strings.Index(api, marcaFim)
	if i < 0 || j < 0 || j < i {
		return "", fmt.Errorf("API.md sem os marcadores %q e %q (nessa ordem)", marcaIni, marcaFim)
	}
	if strings.Count(api, marcaIni) != 1 || strings.Count(api, marcaFim) != 1 {
		return "", fmt.Errorf("API.md com marcadores de rotas repetidos")
	}
	antigo := api[i+len(marcaIni) : j]
	textos := map[string]string{}   // rota -> resto da linha depois da 1ª coluna
	extras := map[string][]string{} // rota -> linhas extras coladas depois dela
	ultima := ""
	cabecalho := "| Método e rota | Sucesso | Erros | O que faz |\n|---|---|---|---|"
	for _, l := range strings.Split(antigo, "\n") {
		m := reLinhaRota.FindStringSubmatch(l)
		if m == nil {
			if reLinhaExtra.MatchString(l) && ultima != "" {
				extras[ultima] = append(extras[ultima], l)
			}
			continue
		}
		ultima = m[1]
		if _, dup := textos[m[1]]; dup {
			return "", fmt.Errorf("API.md repete a rota %s na tabela", m[1])
		}
		textos[m[1]] = l[len(m[0]):]
	}
	vistas := map[string]bool{}
	var b strings.Builder
	b.WriteString("\n" + cabecalho + "\n")
	for _, r := range rotas {
		if vistas[r] {
			return "", fmt.Errorf("a lista de rotas repete %s", r)
		}
		vistas[r] = true
		resto, ok := textos[r]
		if !ok {
			resto = " — | — | " + semTexto + " |"
		}
		fmt.Fprintf(&b, "| `%s` |%s\n", r, resto)
		for _, x := range extras[r] {
			b.WriteString(x + "\n")
		}
	}
	return api[:i+len(marcaIni)] + b.String() + api[j:], nil
}
