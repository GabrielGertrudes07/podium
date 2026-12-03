package orchestrator

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
)

// avisoSobreposicao (plano 91.8) consulta o mapa de arquivos do daemon antes de abrir um plano e devolve o texto do aviso
// ("" = nada a avisar). Nunca bloqueia nem falha a criação: se a consulta falha, o aviso diz isso numa linha.
func (s *MCP) avisoSobreposicao(ctx context.Context, plano, pasta string) string {
	if plano == "" {
		return ""
	}
	q := url.Values{"session": {s.Cfg.Parent}, "plan": {plano}}
	if pasta != "" {
		q.Set("pasta", pasta)
	}
	var out api.Overlaps
	if err := s.do(ctx, http.MethodGet, "/v1/overlaps?"+q.Encode(), nil, &out, nil); err != nil {
		return "\naviso: não consegui conferir sobreposição de arquivos com outras frentes (" + err.Error() + ")"
	}
	return FormatarSobreposicao(out)
}

// FormatarSobreposicao escreve o aviso (também usado pela abertura automática de planos).
func FormatarSobreposicao(o api.Overlaps) string {
	var b strings.Builder
	if len(o.Items) > 0 {
		b.WriteString("\naviso de sobreposição (não bloqueia; combine, empilhe ou espere):")
		for _, it := range o.Items {
			var quem []string
			for _, t := range it.Touchers {
				switch {
				case t.Kind == "pr":
					quem = append(quem, fmt.Sprintf("PR #%d (%s)", t.PR, t.Branch))
				default:
					n := t.Title
					if n == "" {
						n = t.SessionID
					}
					quem = append(quem, fmt.Sprintf("%s [%s]", n, t.Branch))
				}
			}
			fmt.Fprintf(&b, "\n- %s: tocado por %s → %s", it.File, strings.Join(quem, ", "), it.Suggestion)
		}
	}
	if o.Partial {
		b.WriteString("\naviso parcial: " + o.Reason)
	}
	return b.String()
}

// avisoCamposDoPlano (plano 190) diz à orquestradora, na resposta do criar_sessao, como o daemon trata o plano: antigo (sem Recursos e
// Depende de) ou em série (sem arquivos ou sem recursos). "" = declarado por inteiro ou arquivo ilegível (o daemon decide de qualquer jeito).
func avisoCamposDoPlano(plano string) string {
	f, err := os.Open(plano)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return ""
	}
	if d := ciclo.LerCampos(string(b)).Descricao(); d != "" {
		return "\naviso: " + d
	}
	return ""
}
