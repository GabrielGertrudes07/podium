package ciclo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// O plano em disco (plano 58, extraído para cá no 91.6 para o daemon abrir executoras sozinho com o mesmo arquivo que o MCP gera).
// Fica em <pasta do esforço>/NN-plano.md. Só arquivos novos: nunca sobrescreve.

var reNomePlano = regexp.MustCompile(`^(\d{2,3})-plano\.md$`)

// EntradaPlano é o conteúdo de um NN-plano.md.
type EntradaPlano struct {
	Esforco, Titulo, Contexto, ProntoQuando, Risco, Modelo, Effort string
	Itens                                                          []string
	Arquivos                                                       []string // plano 91.8: o que o plano toca (vira a linha "Arquivos:" do contexto)
	Numero                                                         int      // plano 67: opcional; 0 = o próximo livre. Número já tomado no esforço é erro
	// Plano 190: Campos liga o formato novo (seções Arquivos, Recursos e Depende de). Arquivos/Recursos nil = "(não declarado)" (plano
	// em série); lista vazia não nula = "nenhum" (declarado, vale). DependeDe: números de planos do mesmo esforço.
	Campos    bool
	Recursos  []string
	DependeDe []int
}

// secaoLista escreve uma seção do formato novo: itens, "nenhum" (vazia explícita) ou "(não declarado)" (nil).
func secaoLista(nome string, itens []string) string {
	switch {
	case itens == nil:
		return "## " + nome + "\n\n(não declarado)\n\n"
	case len(itens) == 0:
		return "## " + nome + "\n\nnenhum\n\n"
	}
	var b strings.Builder
	b.WriteString("## " + nome + "\n\n")
	for _, it := range itens {
		fmt.Fprintf(&b, "- %s\n", strings.ReplaceAll(it, "\n", " "))
	}
	return b.String() + "\n"
}

// Markdown é o formato do arquivo do plano nn (não muda: o criar_plano e a abertura automática produzem o mesmo texto).
func (e EntradaPlano) Markdown(nn int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Plano %02d — %s\n\nEsforço: %s\n\n", nn, e.Titulo, e.Esforco)
	fmt.Fprintf(&b, "## Contexto\n\n%s\n\n", e.Contexto)
	if e.Campos { // plano 190: formato novo; sem a seção "Recursos" o plano é tratado como antigo
		b.WriteString(secaoLista("Arquivos", e.Arquivos))
		b.WriteString(secaoLista("Recursos", e.Recursos))
		var dep []string
		for _, d := range e.DependeDe {
			dep = append(dep, fmt.Sprint(d))
		}
		if e.DependeDe == nil {
			dep = []string{}
		}
		b.WriteString(secaoLista("Depende de", dep))
	} else if len(e.Arquivos) > 0 {
		fmt.Fprintf(&b, "Arquivos: %s\n\n", strings.Join(e.Arquivos, ", "))
	}
	b.WriteString("## Itens\n\n")
	for _, it := range e.Itens {
		fmt.Fprintf(&b, "- [ ] %s\n", strings.ReplaceAll(it, "\n", " "))
	}
	fmt.Fprintf(&b, "\n## Pronto quando\n\n%s\n\n", e.ProntoQuando)
	if e.Risco != "" {
		fmt.Fprintf(&b, "## Risco\n\n%s\n\n", e.Risco)
	}
	if e.Modelo != "" || e.Effort != "" {
		fmt.Fprintf(&b, "## Execução\n\nModelo: %s · Esforço: %s\n\n", orTraco(e.Modelo), orTraco(e.Effort))
	}
	b.WriteString("## Resultado\n\n(a executora preenche ao concluir: o que fez, como validou, o que ficou pendente)\n")
	return b.String()
}

func orTraco(s string) string {
	if s == "" {
		return "padrão"
	}
	return s
}

// GravarPlano grava o plano como o próximo NN-plano.md de dir e devolve o caminho; novo=false quando um plano idêntico já existia
// (retry, timeout, chamada simultânea). O arquivo é escrito num temporário e publicado com link: o número só aparece com o
// conteúdo inteiro e os.Link falha se o número já foi tomado.
func GravarPlano(dir string, e EntradaPlano) (path string, novo bool, err error) {
	for tent := 0; tent < 20; tent++ {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return "", false, err
		}
		var nums []int
		for _, en := range ents {
			// qualquer NN-*.md ocupa o número (plano escrito à mão com outro nome também): senão o próximo colidiria com ele
			if n, ok := NumeroDoPlano(en.Name()); ok && !en.IsDir() {
				nums = append(nums, n)
				if reNomePlano.MatchString(en.Name()) {
					if b, err := os.ReadFile(filepath.Join(dir, en.Name())); err == nil && string(b) == e.Markdown(n) && (e.Numero == 0 || e.Numero == n) {
						return filepath.Join(dir, en.Name()), false, nil
					}
				}
			}
		}
		sort.Ints(nums)
		prox := 1
		if len(nums) > 0 {
			prox = nums[len(nums)-1] + 1
		}
		if e.Numero != 0 {
			if e.Numero < 0 || e.Numero > 999 {
				return "", false, fmt.Errorf("numero do plano fora de 1 a 999: %d", e.Numero)
			}
			for _, n := range nums {
				if n == e.Numero {
					return "", false, fmt.Errorf("o plano %02d já existe neste esforço: omita o número para o próximo livre", e.Numero)
				}
			}
			prox = e.Numero
		}
		path = filepath.Join(dir, fmt.Sprintf("%02d-plano.md", prox))
		tmp, err := os.CreateTemp(dir, ".plano-*.tmp")
		if err != nil {
			return "", false, err
		}
		_, werr := tmp.WriteString(e.Markdown(prox))
		if cerr := tmp.Close(); werr == nil {
			werr = cerr
		}
		if werr == nil {
			_ = os.Chmod(tmp.Name(), 0o644)
			werr = os.Link(tmp.Name(), path)
		}
		os.Remove(tmp.Name())
		if errors.Is(werr, os.ErrExist) {
			continue // outra chamada tomou o número: tenta o próximo (e reconhece o plano idêntico)
		}
		if werr != nil {
			return "", false, werr
		}
		return path, true, nil
	}
	return "", false, fmt.Errorf("não consegui reservar um número de plano em %s", dir)
}

// PromptDoPlano é a instrução padrão da executora (a mesma do criar_sessao plano=).
func PromptDoPlano(plano, extra string) string {
	p := "Você é executora autônoma do plano em " + plano + ". Leia o plano e siga-o à risca, sem pedir confirmação. " +
		"Ao terminar cada etapa chame reportar_status (etapa, e quando houver pr, commit, testes). Ao cumprir o \"Pronto quando\": " +
		"preencha o \"Resultado\" do plano, chame reportar_status com concluida=true e PARE."
	if strings.TrimSpace(extra) != "" {
		p += "\n\n" + strings.TrimSpace(extra)
	}
	return p
}

// PlanoDaProposta monta a EntradaPlano de um plano da proposta (contexto, risco e execução como o MCP sempre fez).
func PlanoDaProposta(ef api.Effort, pl api.EffortPlan) EntradaPlano {
	ctxTxt := fmt.Sprintf("Esforço %q (%s), plano %d de %d. Objetivo: %s\nOrçamento deste plano: %s (o daemon avisa em 80%% e manda registrar o estado e parar em 100%%).", ef.Slug, ef.Title, pl.N, len(ef.Proposal.Plans), pl.Objective, USD(pl.BudgetUSD))
	if len(pl.DependsOn) > 0 {
		ctxTxt += fmt.Sprintf("\nDepende dos planos %v (já concluídos).", pl.DependsOn)
	}
	risco := pl.Risk
	if pl.RiskNote != "" {
		risco += ": " + pl.RiskNote
	}
	return EntradaPlano{Arquivos: pl.Files, Esforco: ef.Slug, Titulo: pl.Title, Contexto: ctxTxt, Itens: append([]string{}, pl.Items...),
		ProntoQuando: pl.Done, Risco: risco, Modelo: pl.Model, Effort: pl.ModelEffort}
}

// USD formata dólares como o plano sempre mostrou.
func USD(v float64) string { return fmt.Sprintf("US$ %.2f", v) }
