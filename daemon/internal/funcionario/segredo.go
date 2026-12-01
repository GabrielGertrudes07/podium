package funcionario

import (
	"regexp"
	"strings"
)

// Máscara de segredo (plano 63, item 5): a saída de um script nunca vira entrega, caderno ou cursor se parecer credencial.
var padroesSegredo = []struct {
	nome string
	re   *regexp.Regexp
}{
	{"sk-", regexp.MustCompile(`sk-[A-Za-z0-9_-]{10,}`)},
	{"ghp_", regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{10,}`)},
	{"xox", regexp.MustCompile(`xox[abprso]-[A-Za-z0-9-]{8,}`)},
	{"JWT", regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)},
	{"password=", regexp.MustCompile(`(?i)(?:password|senha)\s*[=:]\s*\S+`)},
}

// acharSegredo devolve o tipo e a linha (1-based) do primeiro achado; nunca devolve o valor.
func acharSegredo(texto string) (tipo string, linha int, ok bool) {
	for i, l := range strings.Split(texto, "\n") {
		for _, p := range padroesSegredo {
			if p.re.MatchString(l) {
				return p.nome, i + 1, true
			}
		}
	}
	return "", 0, false
}

// mascarar troca os achados por [segredo] (usado no texto curto de erro que vai ao motivo e ao alerta).
func mascarar(texto string) string {
	for _, p := range padroesSegredo {
		texto = p.re.ReplaceAllString(texto, "[segredo]")
	}
	return texto
}
