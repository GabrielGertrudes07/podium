package ciclo

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Limites da proposta (a planejadora é um agente: o que ela entrega é validado, nunca confiado).
const (
	maxPlanos      = 30
	maxItens       = 50
	maxItem        = 500
	maxTitulo      = 120
	maxObjetivo    = 2000
	maxDone        = 2000
	maxNota        = 1000
	maxResumo      = 2000
	maxPerguntas   = 8
	maxPergunta    = 500
	maxOpcaoLabel  = 120
	maxOpcaoTrade  = 300
	maxOrcamento   = 100000
	maxModeloTexto = 80
)

// riscoDoTexto normaliza o risco que a planejadora escreveu ("Médio", "CRÍTICO") para o valor gravado.
func riscoDoTexto(s string) (string, bool) {
	switch semAcento.Replace(strings.ToLower(strings.TrimSpace(s))) {
	case "baixo":
		return api.RiscoPlanoBaixo, true
	case "medio":
		return api.RiscoPlanoMedio, true
	case "alto":
		return api.RiscoPlanoAlto, true
	case "critico":
		return api.RiscoPlanoCritico, true
	}
	return "", false
}

var rankRisco = map[string]int{api.RiscoPlanoBaixo: 1, api.RiscoPlanoMedio: 2, api.RiscoPlanoAlto: 3, api.RiscoPlanoCritico: 4}

// piso do risco: migration, auth, dinheiro e produção valem pelo menos Alto (regra do método).
var reRiscoAlto = regexp.MustCompile(`(?i)\b(migrations?|migra[çc][ãa]o|migra[çc][õo]es|autentica[çc][ãa]o|auth|dinheiro|pagamento|cobran[çc]a|financeiro|produ[çc][ãa]o|production)\b`)

func limpo(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }

func arredonda(v float64) float64 { return math.Round(v*100) / 100 }

// ValidarProposta confere e normaliza a entrega da planejadora ou da cortadora. Devolve a proposta pronta para gravar (campos do
// daemon zerados, risco normalizado e elevado pelo piso, total somado) ou o primeiro erro, em português, que o agente lê e corrige.
func ValidarProposta(kind string, req api.EffortDeliverRequest) (api.EffortProposal, error) {
	p := api.EffortProposal{Kind: kind}
	var err error
	if len(req.Summary) > maxResumo {
		return p, fmt.Errorf("summary passa de %d bytes", maxResumo)
	}
	p.Summary = limpo(req.Summary)
	if len(req.Plans) == 0 || len(req.Plans) > maxPlanos {
		return p, fmt.Errorf("plans: de 1 a %d planos", maxPlanos)
	}
	ns := map[int]bool{}
	for _, pl := range req.Plans {
		if pl.N < 1 || pl.N > 999 {
			return p, fmt.Errorf("plano com n=%d: use números de 1 a 999", pl.N)
		}
		if ns[pl.N] {
			return p, fmt.Errorf("n=%d repetido: cada plano tem um número", pl.N)
		}
		ns[pl.N] = true
	}
	for _, pl := range req.Plans {
		q := api.EffortPlan{N: pl.N}
		rot := fmt.Sprintf("plano %d", pl.N)
		if q.Title = limpo(pl.Title); q.Title == "" || len([]rune(q.Title)) > maxTitulo {
			return p, fmt.Errorf("%s: title é obrigatório (até %d caracteres)", rot, maxTitulo)
		}
		if q.Objective = limpo(pl.Objective); q.Objective == "" || len(q.Objective) > maxObjetivo {
			return p, fmt.Errorf("%s: objective é obrigatório (até %d bytes)", rot, maxObjetivo)
		}
		if q.Done = limpo(pl.Done); q.Done == "" || len(q.Done) > maxDone {
			return p, fmt.Errorf("%s: done (\"Pronto quando\" verificável) é obrigatório (até %d bytes)", rot, maxDone)
		}
		if len(pl.Items) == 0 || len(pl.Items) > maxItens {
			return p, fmt.Errorf("%s: items de 1 a %d", rot, maxItens)
		}
		for _, it := range pl.Items {
			if it = limpo(it); it == "" || len(it) > maxItem {
				return p, fmt.Errorf("%s: cada item é obrigatório e tem até %d bytes", rot, maxItem)
			}
			q.Items = append(q.Items, it)
		}
		risco, ok := riscoDoTexto(pl.Risk)
		if !ok {
			return p, fmt.Errorf("%s: risk deve ser baixo, medio, alto ou critico", rot)
		}
		q.Risk = risco
		if len(pl.RiskNote) > maxNota {
			return p, fmt.Errorf("%s: risk_note passa de %d bytes", rot, maxNota)
		}
		q.RiskNote = limpo(pl.RiskNote)
		if rankRisco[q.Risk] < rankRisco[api.RiscoPlanoAlto] {
			if m := reRiscoAlto.FindString(q.Title + " " + q.Objective + " " + strings.Join(q.Items, " ") + " " + q.Done); m != "" {
				q.Risk = api.RiscoPlanoAlto // regra do método: migration/auth/dinheiro/produção valem pelo menos Alto
				q.RiskNote = strings.TrimSpace(q.RiskNote + fmt.Sprintf(" [elevado a Alto pelo daemon: o plano menciona %q]", strings.ToLower(m)))
			}
		}
		if len(pl.Model) > maxModeloTexto || len(pl.ModelEffort) > 20 {
			return p, fmt.Errorf("%s: model/effort grandes demais", rot)
		}
		q.Model = strings.TrimSpace(pl.Model)
		if pl.ModelEffort != "" && !api.EffortValido(pl.ModelEffort) {
			return p, fmt.Errorf("%s: effort deve ser low, medium, high, xhigh ou max", rot)
		}
		q.ModelEffort = pl.ModelEffort
		if !(pl.BudgetUSD > 0) || pl.BudgetUSD > maxOrcamento || math.IsNaN(pl.BudgetUSD) {
			return p, fmt.Errorf("%s: budget_usd deve ser maior que 0 e no máximo %d", rot, maxOrcamento)
		}
		q.BudgetUSD = arredonda(pl.BudgetUSD)
		if q.DependsOn, err = refs(pl.DependsOn, ns, pl.N, rot, "depends_on"); err != nil {
			return p, err
		}
		if q.NoParallelWith, err = refs(pl.NoParallelWith, ns, pl.N, rot, "no_parallel_with"); err != nil {
			return p, err
		}
		if len(pl.Files) > 100 {
			return p, fmt.Errorf("%s: files até 100 caminhos", rot)
		}
		for _, f := range pl.Files { // plano 91.8: opcional; só caminhos relativos curtos (o mapa ignora o que sai do repositório)
			if f = limpo(f); f == "" || len(f) > 300 || strings.ContainsAny(f, "\n,") {
				return p, fmt.Errorf("%s: cada arquivo de files é um caminho de até 300 bytes, sem vírgula", rot)
			}
			q.Files = append(q.Files, f)
		}
		if kind == "corte" {
			if len(pl.Change) > maxNota {
				return p, fmt.Errorf("%s: change passa de %d bytes", rot, maxNota)
			}
			q.Change = limpo(pl.Change)
			q.ScopeChange = pl.ScopeChange
			// absorbs referencia números de planos que SAÍRAM desta versão (conferido contra a anterior pelo serviço)
			q.Absorbs = append([]int(nil), pl.Absorbs...)
			sort.Ints(q.Absorbs)
		}
		p.Plans = append(p.Plans, q)
		p.TotalUSD += q.BudgetUSD
	}
	sort.Slice(p.Plans, func(i, j int) bool { return p.Plans[i].N < p.Plans[j].N })
	p.TotalUSD = arredonda(p.TotalUSD)
	if err := semCiclo(p.Plans); err != nil {
		return p, err
	}
	if len(req.Questions) > maxPerguntas {
		return p, fmt.Errorf("questions: no máximo %d perguntas (só as difíceis de reverter)", maxPerguntas)
	}
	for i, q := range req.Questions {
		qq := api.EffortQuestion{Text: limpo(q.Text)}
		if qq.Text == "" || len(qq.Text) > maxPergunta {
			return p, fmt.Errorf("pergunta %d: text é obrigatório (até %d bytes)", i+1, maxPergunta)
		}
		if len(q.Options) < 2 || len(q.Options) > 3 {
			return p, fmt.Errorf("pergunta %d: de 2 a 3 alternativas", i+1)
		}
		rec := 0
		seen := map[string]bool{}
		for _, o := range q.Options {
			oo := api.EffortOption{Label: limpo(o.Label), TradeOff: limpo(o.TradeOff), Recommended: o.Recommended}
			if oo.Label == "" || len(oo.Label) > maxOpcaoLabel || len(oo.TradeOff) > maxOpcaoTrade {
				return p, fmt.Errorf("pergunta %d: label é obrigatório (até %d bytes) e trade_off tem até %d", i+1, maxOpcaoLabel, maxOpcaoTrade)
			}
			if seen[oo.Label] {
				return p, fmt.Errorf("pergunta %d: alternativas repetidas", i+1)
			}
			seen[oo.Label] = true
			if oo.Recommended {
				rec++
			}
			qq.Options = append(qq.Options, oo)
		}
		if rec > 1 {
			return p, fmt.Errorf("pergunta %d: no máximo uma alternativa recomendada", i+1)
		}
		p.Questions = append(p.Questions, qq)
	}
	return p, nil
}

func refs(v []int, ns map[int]bool, self int, rot, campo string) ([]int, error) {
	var out []int
	seen := map[int]bool{}
	for _, n := range v {
		if n == self {
			return nil, fmt.Errorf("%s: %s não pode apontar para o próprio plano", rot, campo)
		}
		if !ns[n] {
			return nil, fmt.Errorf("%s: %s aponta para o plano %d, que não existe nesta proposta", rot, campo, n)
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out, nil
}

// semCiclo recusa dependências circulares (ninguém começaria nunca).
func semCiclo(plans []api.EffortPlan) error {
	deps := map[int][]int{}
	for _, p := range plans {
		deps[p.N] = p.DependsOn
	}
	estado := map[int]int{} // 1 visitando, 2 pronto
	var visita func(n int) bool
	visita = func(n int) bool {
		switch estado[n] {
		case 1:
			return false
		case 2:
			return true
		}
		estado[n] = 1
		for _, d := range deps[n] {
			if !visita(d) {
				return false
			}
		}
		estado[n] = 2
		return true
	}
	for _, p := range plans {
		if !visita(p.N) {
			return fmt.Errorf("depends_on forma um ciclo passando pelo plano %d: ninguém começaria", p.N)
		}
	}
	return nil
}

// MudancasDeEscopo compara o corte com a versão anterior e devolve, em português, tudo que muda o ESCOPO (o que o dono aprovou):
// plano removido sem ser absorvido, plano novo, "Pronto quando" mudado, itens tirados, risco que subiu, orçamento total maior, ou
// a cortadora declarando a mudança.
// Corte que não devolve nada aqui só mexe em modelo, effort, orçamento ou ordem e o daemon aplica sozinho. Também devolve
// absorções inválidas como erro (a cortadora citou um plano que não existia).
func MudancasDeEscopo(antes, depois api.EffortProposal) (motivos []string, err error) {
	prev := map[int]api.EffortPlan{}
	for _, p := range antes.Plans {
		prev[p.N] = p
	}
	novo := map[int]api.EffortPlan{}
	for _, p := range depois.Plans {
		novo[p.N] = p
	}
	absorvido := map[int]int{} // plano absorvido → quem absorveu
	for _, p := range depois.Plans {
		for _, a := range p.Absorbs {
			if _, ok := prev[a]; !ok {
				return nil, fmt.Errorf("plano %d: absorbs cita o plano %d, que não existia na proposta aprovada", p.N, a)
			}
			if _, ainda := novo[a]; ainda {
				return nil, fmt.Errorf("plano %d: absorbs cita o plano %d, mas ele continua na proposta (tire-o ou não o absorva)", p.N, a)
			}
			absorvido[a] = p.N
		}
	}
	for _, p := range antes.Plans {
		q, ficou := novo[p.N]
		if !ficou {
			dest, ok := absorvido[p.N]
			if !ok {
				motivos = append(motivos, fmt.Sprintf("o plano %d foi removido", p.N))
				continue
			}
			// absorvido: os itens e o "Pronto quando" dele precisam estar no plano que o absorveu
			destPlan := novo[dest]
			tem := map[string]bool{}
			for _, it := range destPlan.Items {
				tem[it] = true
			}
			for _, it := range p.Items {
				if !tem[it] {
					motivos = append(motivos, fmt.Sprintf("o plano %d foi juntado ao %d sem manter todos os itens dele", p.N, dest))
					break
				}
			}
			if !strings.Contains(norm(destPlan.Done), norm(p.Done)) {
				motivos = append(motivos, fmt.Sprintf("o plano %d foi juntado ao %d sem manter o \"Pronto quando\" dele", p.N, dest))
			}
			continue
		}
		// quem absorve outro plano amplia o "Pronto quando" (o dele mais o do absorvido); sem absorver, ele não pode mudar
		if doneMudou := norm(q.Done) != norm(p.Done); doneMudou && (len(q.Absorbs) == 0 || !strings.Contains(norm(q.Done), norm(p.Done))) {
			motivos = append(motivos, fmt.Sprintf("o \"Pronto quando\" do plano %d mudou", p.N))
		}
		tem := map[string]bool{}
		for _, it := range q.Items {
			tem[it] = true
		}
		for _, it := range p.Items {
			if !tem[it] {
				motivos = append(motivos, fmt.Sprintf("o plano %d perdeu itens", p.N))
				break
			}
		}
		if q.ScopeChange {
			motivos = append(motivos, fmt.Sprintf("a cortadora declarou mudança de escopo no plano %d", p.N))
		}
		if rankRisco[q.Risk] > rankRisco[p.Risk] { // risco subir não é corte: o dono confirma (principalmente para Crítico)
			motivos = append(motivos, fmt.Sprintf("o risco do plano %d subiu de %s para %s", p.N, p.Risk, q.Risk))
		}
	}
	for _, p := range depois.Plans {
		if _, ok := prev[p.N]; !ok {
			motivos = append(motivos, fmt.Sprintf("o plano %d é novo", p.N))
		}
	}
	if depois.TotalUSD > antes.TotalUSD+0.004 {
		motivos = append(motivos, fmt.Sprintf("o orçamento total subiu (US$ %.2f → US$ %.2f)", antes.TotalUSD, depois.TotalUSD))
	}
	return motivos, nil
}

func norm(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }
