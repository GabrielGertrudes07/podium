package ciclo

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
)

// Veto é o gancho da fila de permissões (queue.Options.Veto) para o papel planejar: a planejadora é SÓ LEITURA. Escrever é
// permitido somente dentro da pasta do esforço (e o Bash só se o comando for classificado como leitura segura); qualquer outra
// escrita é negada na hora, sem ir para a fila do dono. Os demais papéis e ferramentas: sem opinião ("", ""), a fila decide como
// sempre. É a única situação em que o Podium responde "allow" sozinho: leitura segura e escrita na pasta do esforço, só nesse papel.
func (s *Service) Veto(ctx context.Context, sessionID, tool string, input json.RawMessage, cwd string) (behavior, message string) {
	v, err := s.st.EffortSessionOf(ctx, sessionID)
	if err != nil || v.Papel != api.PapelPlanejar {
		return "", ""
	}
	e, err := s.st.GetEffort(ctx, v.EffortID)
	if err != nil {
		return "", ""
	}
	mae, err := s.st.GetSession(ctx, e.OrchestratorID)
	if err != nil {
		return "", ""
	}
	dir, err := PastaDoEsforco(mae.Folder, s.opt.DataDir, e.Slug)
	if err != nil {
		return "deny", "A planejadora é só leitura e o Podium não achou a pasta do esforço para ela escrever. Entregue o resultado com entregar_planos."
	}
	var m map[string]any
	_ = json.Unmarshal(input, &m)
	str := func(k string) string { s, _ := m[k].(string); return s }
	switch tool {
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		p := str("file_path")
		if p == "" {
			p = str("notebook_path")
		}
		if p != "" && !filepath.IsAbs(p) && cwd != "" {
			p = filepath.Join(cwd, p)
		}
		if p != "" && dentro(dir, p) {
			return "allow", ""
		}
		return "deny", fmt.Sprintf("Planejar é só leitura: você só escreve dentro da pasta do esforço (%s). Não edite o repositório; entregue o resultado com entregar_planos.", dir)
	case "Bash":
		if risk, _ := queue.ClassifyBash(str("command")); risk == api.RiscoBaixo {
			return "allow", ""
		}
		return "deny", "Planejar é só leitura: este comando pode escrever ou usar a rede. Use só comandos de leitura (git log, git diff, ls, cat, grep) e entregue o resultado com entregar_planos."
	}
	return "", ""
}

// dentro diz se alvo (existente ou não) está dentro de pasta depois de resolver links simbólicos: um link dentro da pasta do
// esforço que aponte para fora não vale. Alvo com ".." que escapa também não.
func dentro(pasta, alvo string) bool {
	raiz, err := filepath.EvalSymlinks(pasta)
	if err != nil {
		return false
	}
	alvo = filepath.Clean(alvo)
	resto := ""
	cur := alvo
	for { // resolve o ancestral mais profundo que existe; o que falta é nome novo, sem link possível
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			cur = r
			break
		}
		pai := filepath.Dir(cur)
		if pai == cur {
			return false
		}
		resto = filepath.Join(filepath.Base(cur), resto)
		cur = pai
	}
	real := filepath.Join(cur, resto)
	rel, err := filepath.Rel(raiz, real)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}
