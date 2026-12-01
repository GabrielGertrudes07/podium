package session

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	reCSI  = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	reOSC  = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	reEsc  = regexp.MustCompile(`\x1b[()][A-Za-z0-9]|\x1b[=>78DEHMNOPVWXZ\\^_c]`)
	reCRLF = regexp.MustCompile(`\r+\n`)
	reFwd  = regexp.MustCompile(`\x1b\[(\d*)C`) // avanço do cursor: a TUI usa isto no lugar de espaços
	reCtrl = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]`)

	// segredos: o último padrão guarda o prefixo "chave=" e mascara só o valor.
	segredos = []*regexp.Regexp{
		regexp.MustCompile(`sk-ant-[A-Za-z0-9_\-]{10,}`),
		regexp.MustCompile(`sk-[A-Za-z0-9_\-]{20,}`),
		regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=\-]{16,}`),
		regexp.MustCompile(`pst_[0-9a-f]{32,}`),
		regexp.MustCompile(`\b[0-9a-f]{64}\b`),
		regexp.MustCompile(`eyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{5,}`),
		regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	}
	reChave = regexp.MustCompile(`(?i)((?:api[_-]?key|token|secret|password|senha|authorization)["']?\s*[=:]\s*["']?(?:(?:basic|digest|token)\s+)?)[^\s"']{6,}`)
)

// MaskSecrets troca segredos conhecidos por um marcador.
func MaskSecrets(t string) string {
	for _, re := range segredos {
		t = re.ReplaceAllString(t, "[segredo omitido]")
	}
	return reChave.ReplaceAllString(t, "${1}[segredo omitido]")
}

// CleanOutput tira sequências de terminal, resolve retorno de carro, junta linhas repetidas em
// sequência (repintura da TUI) e mascara segredos. O resultado é texto para ler, nunca instrução.
func CleanOutput(raw []byte) string {
	t := string(raw)
	t = reOSC.ReplaceAllString(t, "")
	t = reFwd.ReplaceAllStringFunc(t, func(m string) string {
		n, _ := strconv.Atoi(reFwd.FindStringSubmatch(m)[1])
		return strings.Repeat(" ", min(max(n, 1), 200))
	})
	t = reCSI.ReplaceAllString(t, "")
	t = reEsc.ReplaceAllString(t, "")
	t = reCRLF.ReplaceAllString(t, "\n") // "\r\r\n" (o PTY traduz \n e o programa já mandava \r)
	lines := strings.Split(t, "\n")
	out := make([]string, 0, len(lines))
	prev := ""
	for _, ln := range lines {
		if i := strings.LastIndex(ln, "\r"); i >= 0 { // "\r" volta ao começo da linha: vale o que veio depois
			ln = ln[i+1:]
		}
		ln = strings.TrimRight(reCtrl.ReplaceAllString(ln, ""), " \t")
		if ln == "" && prev == "" {
			continue
		}
		if ln != "" && ln == prev {
			continue
		}
		out = append(out, ln)
		prev = ln
	}
	return MaskSecrets(strings.TrimSpace(strings.Join(out, "\n")))
}
