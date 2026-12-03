// Package deploy (plano 181): deploy como ação do Podium. O daemon roda o comando declarado em `[deploy]` do
// .podium/worktree.toml, com trava por alvo, autorização escopada por sessão, checagem de saúde e estado "No ar".
//
// Regras que o pacote não quebra: o comando de deploy NUNCA é repetido sozinho (deploy não é idempotente; resposta
// que não chegou não é falha); nada entra em segredo no toml nem no log; só o dono (token mestre) dispara.
package deploy

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Config é a seção [deploy] do worktree.toml.
//
//	[deploy]
//	comando = "scripts/deploy.sh"          # roda com sh -c na raiz do repositório; lê segredos de ~/.config/credenciais
//	alvo    = "vps-principal"              # nome do ambiente (aparece no cartão)
//	saude   = "https://app.exemplo/health" # URL (2xx) ou comando (exit 0); opcional
//	trava   = "vps-principal"              # nome da trava (padrão: o alvo); alvos que dividem servidor dividem a trava
//	timeout = "10m"                        # opcional (padrão 15m, máximo 1h)
type Config struct {
	Comando string
	Alvo    string
	Saude   string
	Trava   string
	Timeout time.Duration
}

const (
	TimeoutPadrao = 15 * time.Minute
	TimeoutMaximo = time.Hour
)

// ErrSemDeploy: o repositório não declara [deploy].
var ErrSemDeploy = errors.New("o repositório não declara [deploy] no .podium/worktree.toml")

var nomeOK = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// Chave é o nome da trava (e do arquivo de estado do alvo).
func (c Config) Chave() string {
	if c.Trava != "" {
		return c.Trava
	}
	return c.Alvo
}

// FromKV valida as chaves já separadas da seção [deploy]. Chave desconhecida, campo obrigatório ausente, nome fora de
// [A-Za-z0-9._-] (vira nome de arquivo) e segredo no texto são erros.
func FromKV(kv map[string]string) (Config, error) {
	var c Config
	for k, v := range kv {
		switch k {
		case "comando":
			c.Comando = v
		case "alvo":
			c.Alvo = v
		case "saude":
			c.Saude = v
		case "trava":
			c.Trava = v
		case "timeout":
			d, err := time.ParseDuration(v)
			if err != nil || d <= 0 {
				return c, fmt.Errorf("timeout %q inválido (ex.: \"10m\")", v)
			}
			if d > TimeoutMaximo {
				return c, fmt.Errorf("timeout %s acima do máximo de %s", d, TimeoutMaximo)
			}
			c.Timeout = d
		default:
			return c, fmt.Errorf("[deploy]: chave desconhecida %q", k)
		}
	}
	if strings.TrimSpace(c.Comando) == "" {
		return c, errors.New("[deploy]: falta o comando")
	}
	if c.Alvo == "" {
		return c, errors.New("[deploy]: falta o alvo")
	}
	if !nomeOK.MatchString(c.Alvo) {
		return c, fmt.Errorf("[deploy]: alvo %q inválido (só letras, números, ponto, hífen e sublinhado, até 64)", c.Alvo)
	}
	if c.Trava != "" && !nomeOK.MatchString(c.Trava) {
		return c, fmt.Errorf("[deploy]: trava %q inválida (só letras, números, ponto, hífen e sublinhado, até 64)", c.Trava)
	}
	if c.Saude != "" && (strings.HasPrefix(c.Saude, "http://") || strings.HasPrefix(c.Saude, "https://")) && strings.ContainsAny(c.Saude, " \t\n") {
		return c, errors.New("[deploy]: saude parece URL mas tem espaço")
	}
	for campo, v := range map[string]string{"comando": c.Comando, "saude": c.Saude} {
		if TemSegredo(v) {
			return c, fmt.Errorf("[deploy]: %s parece conter segredo; o toml é versionado: leia de ~/.config/credenciais dentro do comando", campo)
		}
	}
	if c.Timeout == 0 {
		c.Timeout = TimeoutPadrao
	}
	return c, nil
}

// EhURL diz se a checagem de saúde é uma URL (senão é comando).
func (c Config) EhURL() bool {
	return strings.HasPrefix(c.Saude, "http://") || strings.HasPrefix(c.Saude, "https://")
}

var (
	// user:senha@host em URL.
	rxUserinfo = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^/\s:@]+:[^/\s@]+@`)
	// NOME_SEGREDO=valor / senha: valor / authorization: bearer xxx, com valor literal (não $VAR nem "$(…)").
	rxAtribuicao = regexp.MustCompile(`(?i)\b[\w-]*(token|secret|segredo|senha|password|passwd|api[_-]?key|apikey|credential)[\w-]*\s*[=:]\s*["']?([^\s"'$(][^\s"']*)`)
	rxBearer     = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	rxChaves     = regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|AKIA[0-9A-Z]{16}|xox[baprs]-[A-Za-z0-9-]{10,})`)
)

// TemSegredo é a checagem barata do que NÃO pode ficar no toml (versionado): URL com senha, atribuição literal de
// token/senha, Bearer e formatos conhecidos de chave. Referência a variável (`$TOKEN`) é permitida.
func TemSegredo(s string) bool {
	return rxUserinfo.MatchString(s) || rxAtribuicao.MatchString(s) || rxBearer.MatchString(s) || rxChaves.MatchString(s)
}

// Redigir troca por «***» o que parece segredo (saída de comando que vai para o log e para a linha do tempo).
func Redigir(s string) string {
	s = rxUserinfo.ReplaceAllStringFunc(s, func(m string) string {
		i := strings.Index(m, "://")
		return m[:i+3] + "***@"
	})
	s = rxAtribuicao.ReplaceAllStringFunc(s, func(m string) string {
		m2 := rxAtribuicao.FindStringSubmatch(m)
		return strings.TrimSuffix(m, m2[2]) + "***"
	})
	s = rxBearer.ReplaceAllStringFunc(s, func(m string) string {
		return strings.Fields(m)[0] + " ***"
	})
	return rxChaves.ReplaceAllString(s, "***")
}
