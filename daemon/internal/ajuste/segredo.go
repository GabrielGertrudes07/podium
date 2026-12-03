package ajuste

import "regexp"

// Padrões de segredo conhecidos (mesma lista da varredura do chat, session.MaskSecrets; cópia porque o pacote session depende de
// quem lê ajustes e importar de volta criaria um ciclo). Texto que casa não entra num ajuste nem sai no export.
var padroesSegredo = []*regexp.Regexp{
	regexp.MustCompile(`sk-ant-[A-Za-z0-9_\-]{10,}`),
	regexp.MustCompile(`sk-[A-Za-z0-9_\-]{20,}`),
	regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=\-]{16,}`),
	regexp.MustCompile(`pst_[0-9a-f]{32,}`),
	regexp.MustCompile(`\b[0-9a-f]{64}\b`),
	regexp.MustCompile(`eyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{5,}`),
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	regexp.MustCompile(`(?i)(?:api[_-]?key|token|secret|password|senha|authorization)["']?\s*[=:]\s*["']?(?:(?:basic|digest|token)\s+)?[^\s"'$]{6,}`),
}

// ContemSegredo diz se o texto parece conter uma senha, token ou chave.
func ContemSegredo(t string) bool {
	for _, re := range padroesSegredo {
		if re.MatchString(t) {
			return true
		}
	}
	return false
}
