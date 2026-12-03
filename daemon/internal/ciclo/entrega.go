package ciclo

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 195: o "Resultado" do plano em arquivo, para a conferência de entrega (determinística, sem LLM) antes de encerrar a executora.

var reSecaoResultado = regexp.MustCompile(`(?i)^##\s+Resultado\s*$`)

// marcaResultadoVazio abre o texto que o criar_plano deixa na seção (ver EntradaPlano.Markdown): enquanto for só isso, a executora não preencheu.
const marcaResultadoVazio = "(a executora preenche ao concluir"

// ResultadoPreenchido diz se a seção "## Resultado" do plano em markdown traz texto da executora (função pura): ausente, vazia ou só com o
// texto-modelo do plano = não preenchida.
func ResultadoPreenchido(md string) bool {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	em := false
	var corpo []string
	for _, l := range strings.Split(md, "\n") {
		t := strings.TrimRight(l, " \t")
		switch {
		case reSecaoResultado.MatchString(t):
			em = true
		case strings.HasPrefix(t, "## "):
			em = false
		case em:
			corpo = append(corpo, l)
		}
	}
	txt := strings.TrimSpace(strings.Join(corpo, "\n"))
	return txt != "" && !strings.HasPrefix(txt, marcaResultadoVazio)
}

// ResultadoDoPlano lê o arquivo do plano da executora sessionID e diz se o "Resultado" foi preenchido. aplica=false quando a conferência
// não se aplica ou não dá para fazê-la (sessão que não é executora de plano, plano sem arquivo): nunca bloqueia por não saber.
func (s *Service) ResultadoDoPlano(ctx context.Context, sessionID string) (preenchido, aplica bool) {
	x, err := s.st.EffortSessionOf(ctx, sessionID)
	if err != nil || x.Papel != api.PapelExecutar || x.PlanN <= 0 {
		return false, false
	}
	e, err := s.st.GetEffort(ctx, x.EffortID)
	if err != nil {
		return false, false
	}
	mae, err := s.st.GetSession(ctx, e.OrchestratorID)
	if err != nil {
		return false, false
	}
	dir, err := PastaDoEsforco(mae.Folder, s.opt.DataDir, e.Slug)
	if err != nil {
		return false, false
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false, false
	}
	for _, en := range ents {
		if n, ok := NumeroDoPlano(en.Name()); ok && n == x.PlanN && !en.IsDir() {
			b, err := os.ReadFile(filepath.Join(dir, en.Name()))
			if err != nil {
				return false, false
			}
			return ResultadoPreenchido(string(b)), true
		}
	}
	return false, false
}
