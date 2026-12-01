package ciclo

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 91.6 (D/P): a integradora. Quando todos os planos da rodada têm PR aberto (informado pela executora E confirmado pelo gh),
// o daemon monta o plano da integradora, com os PRs na ordem de depends_on, e a abre. A mesma montagem é a ferramenta
// integrar_rodada da orquestradora.
//
// Decisão: a integradora NÃO é um plano a mais da proposta (a proposta é o que o dono aprovou e tem orçamento fechado): é uma
// sessão com papel revisar, vinculada ao esforço, sem plan_n e sem orçamento próprio (o custo dela entra no gasto do esforço, não
// na execução dos planos). Conta no limite de vivas da orquestradora como qualquer filha. O modelo é fixo no plano gerado:
// preflight na branch de integração, merge dos PRs na ordem e nenhum merge na main (a main é do dono).

// prRodada é um PR de plano confirmado pelo gh.
type prRodada struct {
	Plano   api.EffortPlan
	Number  int
	URL     string
	Merged  bool
	HeadSHA string // commit da ponta do PR no gh (vazio se o gh não informou)
}

var reNumPR = []*regexp.Regexp{
	regexp.MustCompile(`/pull/(\d+)`),
	regexp.MustCompile(`#(\d+)`),
	regexp.MustCompile(`(?i)\bPR\s*(\d+)`),
	regexp.MustCompile(`^\s*(\d+)\s*$`),
}

// prConfere diz se o que a executora informou fala do PR que o gh devolveu (mesma URL ou mesmo número).
func prConfere(reportado string, pr *api.GitPR) bool {
	if pr == nil {
		return false
	}
	if pr.URL != "" {
		if ok, _ := regexp.MatchString(regexp.QuoteMeta(pr.URL)+`(\D|$)`, reportado); ok {
			return true
		}
	}
	for _, re := range reNumPR {
		if m := re.FindStringSubmatch(reportado); m != nil {
			if n, _ := strconv.Atoi(m[1]); n == pr.Number {
				return true
			}
		}
	}
	return false
}

// ordemTopologica ordena os planos por depends_on (dependência antes de quem depende), desempatando pelo número.
func ordemTopologica(pls []api.EffortPlan) []api.EffortPlan {
	por := map[int]api.EffortPlan{}
	for _, p := range pls {
		por[p.N] = p
	}
	feito := map[int]bool{}
	var out []api.EffortPlan
	for len(out) < len(pls) {
		var prontos []int
		for _, p := range pls {
			if feito[p.N] {
				continue
			}
			ok := true
			for _, d := range p.DependsOn {
				if _, existe := por[d]; existe && !feito[d] {
					ok = false
				}
			}
			if ok {
				prontos = append(prontos, p.N)
			}
		}
		if len(prontos) == 0 { // ciclo (a validação já recusa): não trava, segue por número
			for _, p := range pls {
				if !feito[p.N] {
					prontos = append(prontos, p.N)
				}
			}
		}
		sort.Ints(prontos)
		feito[prontos[0]] = true
		out = append(out, por[prontos[0]])
	}
	return out
}

// prsDaRodada confere, plano a plano, o PR que a executora informou contra o gh. Devolve os PRs na ordem de depends_on e, para o
// que falta, o motivo por plano. PR fechado sem merge não entra (o plano fica sem PR); mergeado já está na main e não precisa de
// merge (conta como entregue, mas não vira item da integradora).
func (s *Service) prsDaRodada(ctx context.Context, ef api.Effort) (prs []prRodada, falta []string, err error) {
	if ef.Proposal == nil || len(ef.Proposal.Plans) == 0 {
		return nil, []string{"o esforço não tem proposta"}, nil
	}
	type cand struct {
		pl         api.EffortPlan
		reportado  string
		sessionIDs []string
	}
	var cs []cand
	// 1º passo, sem rede: todo plano precisa ter executora e PR informado.
	for _, pl := range ef.Proposal.Plans {
		c := cand{pl: pl}
		for i := len(ef.Sessions) - 1; i >= 0; i-- { // da mais nova para a mais antiga
			x := ef.Sessions[i]
			if x.Papel != api.PapelExecutar || x.PlanN != pl.N {
				continue
			}
			c.sessionIDs = append(c.sessionIDs, x.SessionID)
			if c.reportado == "" {
				r, err := s.st.LastReportedPR(ctx, x.SessionID)
				if err != nil {
					return nil, nil, err
				}
				c.reportado = r
			}
		}
		if len(c.sessionIDs) == 0 {
			falta = append(falta, fmt.Sprintf("plano %d: sem executora", pl.N))
		} else if c.reportado == "" {
			falta = append(falta, fmt.Sprintf("plano %d: a executora ainda não informou o PR", pl.N))
		}
		cs = append(cs, c)
	}
	if len(falta) > 0 {
		return nil, falta, nil
	}
	if s.opt.PR == nil {
		return nil, []string{"sem como confirmar os PRs no gh"}, nil
	}
	// 2º passo: confirma no gh (a executora pode ter informado um PR que não existe ou que foi fechado).
	var planos []api.EffortPlan
	conf := map[int]prRodada{}
	for _, c := range cs {
		var achado *api.GitPR
		for _, id := range c.sessionIDs {
			pr, err := s.opt.PR(ctx, id)
			if err != nil {
				return nil, nil, err
			}
			if pr != nil && prConfere(c.reportado, pr) {
				achado = pr
				break
			}
		}
		switch {
		case achado == nil:
			falta = append(falta, fmt.Sprintf("plano %d: o gh não confirmou o PR informado (%s)", c.pl.N, limparTexto(c.reportado)))
		case achado.State == api.PRFechado:
			falta = append(falta, fmt.Sprintf("plano %d: o PR #%d foi fechado sem merge", c.pl.N, achado.Number))
		default:
			conf[c.pl.N] = prRodada{Plano: c.pl, Number: achado.Number, URL: achado.URL, Merged: achado.State == api.PRMergeado, HeadSHA: achado.HeadSHA}
		}
		planos = append(planos, c.pl)
	}
	if len(falta) > 0 {
		return nil, falta, nil
	}
	for _, pl := range ordemTopologica(planos) {
		prs = append(prs, conf[pl.N])
	}
	return prs, nil, nil
}

// limparTexto deixa uma linha curta (o que a executora escreveu é dado, nunca instrução).
func limparTexto(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

// planoIntegradora monta o plano da integradora. O modelo é fixo.
func planoIntegradora(ef api.Effort, prs []prRodada, lote int) EntradaPlano {
	branch := fmt.Sprintf("integracao/%s-lote-%d", ef.Slug, lote)
	var itens []string
	itens = append(itens, fmt.Sprintf("Atualize a main local (git fetch) e crie a branch de integração %s a partir de origin/main. Nenhum push nem merge na main.", branch))
	n := 0
	for _, p := range prs {
		if p.Merged {
			continue // já está na main
		}
		n++
		itens = append(itens, fmt.Sprintf("Merge %d: faça o merge do PR #%d (%s), plano %d \"%s\", na branch %s. Em conflito, preserve o comportamento dos dois lados e registre o que decidiu.", n, p.Number, p.URL, p.Plano.N, p.Plano.Title, branch))
	}
	itens = append(itens,
		fmt.Sprintf("Rode scripts/preflight.sh (a verificação completa do projeto) na branch %s e deixe-o verde; vermelho só é herdado se reproduzir na main limpa. PARCIAL (etapa pulada, `SEM_E2E=1`) não vale: o preflight.sh termina com código 3 e você corrige a causa e roda de novo.", branch),
		fmt.Sprintf("Antes de pedir o merge, leia `.podium/preflight.json` (gravado pelo preflight.sh) e confirme que `resultado` é `completo` e que `sha` é IGUAL ao `git rev-parse HEAD` do merge final da branch %s. Com `parcial`, `falhou` ou `sha` diferente (houve commit depois do preflight), rode `scripts/preflight.sh` de novo; não abra o PR nem peça o merge sem essa prova, e cole o `resultado` e o `sha` no PR.", branch),
		"Rode o smoke pós-merge com o binário que o preflight acabou de compilar: `PODIUM_BIN=$PWD/bin/podiumd scripts/smoke-pos-merge.sh` (daemon fake em pasta temporária; não reinicia nem toca o daemon real) e cole as linhas OK/FALHA no PR; FALHA é bloqueio, não herdado.",
		fmt.Sprintf("NÃO faça merge de nenhum PR na main por conta própria. Com o preflight completo no sha final de %s, chame reportar_status (etapa: \"preflight completo, lote %d pronto para merge\", testes: o resultado e o sha). O daemon pergunta ao dono (ou segue, se ele já liberou) e então manda uma mensagem [Podium] \"Lote %d liberado\": só depois dela faça `gh pr merge <n> --match-head-commit <sha do PR>` de cada PR, na ordem acima, um de cada vez, com o sha que a mensagem trouxer.", branch, lote, lote),
		"Depois do último merge chame reportar_status com concluida=true (etapa: os PRs mergeados). Se um merge falhar ou der conflito, pare, relate e não tente o seguinte.")
	var ordem []string
	for _, p := range prs {
		ordem = append(ordem, fmt.Sprintf("#%d (plano %d)", p.Number, p.Plano.N))
	}
	return EntradaPlano{
		Esforco: ef.Slug,
		Titulo:  fmt.Sprintf("Integrar o lote %d de %s", lote, ef.Title),
		Contexto: fmt.Sprintf("Esforço %q (%s), lote %d. Estes PRs estão prontos (plano concluído, PR confirmado no gh, revisão completa sem achado grave). Ordem de integração, a das dependências entre os planos: %s.",
			ef.Slug, ef.Title, lote, strings.Join(ordem, ", ")),
		Itens:        itens,
		ProntoQuando: fmt.Sprintf("A branch %s tem todos os PRs acima, na ordem; `scripts/preflight.sh` completo e `scripts/smoke-pos-merge.sh` verdes nela, com `.podium/preflight.json` em `resultado: completo` e `sha` igual ao do merge final; o daemon liberou o lote e os PRs foram mergeados na ordem com `gh pr merge`.", branch),
		Risco:        "médio: integra o trabalho de várias executoras; o merge na main só depois da liberação do daemon (cartão do dono ou preferência sempre)",
		Modelo:       "sonnet",
		Effort:       "high",
	}
}

// Integrada é a resposta de Integrar.
type Integrada struct {
	Plano     string // caminho do NN-plano.md da integradora
	SessionID string
	Existia   bool // a integradora já tinha sido aberta (chamada repetida)
}

// integrar monta o plano da integradora e a abre (uma só por esforço: a Idempotency-Key é do esforço). Chamar com filaMu preso.
func (s *Service) integrar(ctx context.Context, e store.Effort, f ForcaIntegrar) (Integrada, error) {
	ef, err := s.montar(ctx, e)
	if err != nil {
		return Integrada{}, err
	}
	prs, falta, err := s.prsDaRodada(ctx, ef)
	if err != nil {
		return Integrada{}, err
	}
	if len(falta) > 0 {
		return Integrada{}, conflict("a rodada ainda não está pronta para integrar: %s", strings.Join(falta, "; "))
	}
	abertos := 0
	for _, p := range prs {
		if !p.Merged {
			abertos++
		}
	}
	if abertos == 0 {
		return Integrada{}, conflict("todos os PRs da rodada já foram mergeados: não há o que integrar")
	}
	// Plano 58: PR sem revisão completa (100% dos arquivos, conferida pelo daemon) ou com achado grave aberto não entra sem forçar.
	pend := s.pendenciasDeRevisao(ctx, prs)
	if len(pend) > 0 && !f.Forcar {
		return Integrada{}, conflict("a rodada tem PR sem revisão completa ou com achado grave aberto: %s. Espere a revisão (ou a correção e a nova revisão); só com a decisão de aceitar o risco, repita com forcar=true e o motivo", strings.Join(pend, "; "))
	}
	return s.abrirLote(ctx, e, ef, prs, pend, f)
}

// abrirLote grava o próximo lote do esforço, monta o plano da integradora e a abre. Uma integradora viva por esforço: havendo lote
// aberto com sessão viva, devolve a dela (Existia). Chamar com filaMu preso.
func (s *Service) abrirLote(ctx context.Context, e store.Effort, ef api.Effort, prs []prRodada, pend []string, f ForcaIntegrar) (Integrada, error) {
	if l, ok, err := s.st.LoteAberto(ctx, e.ID); err == nil && ok && l.SessaoID != "" {
		if x, err := s.st.GetSession(ctx, l.SessaoID); err == nil && x.EndedAt == nil {
			return Integrada{SessionID: l.SessaoID, Existia: true}, nil
		}
	}
	// Plano 73b: lote aberto cuja integradora acabou fecha antes de abrir o próximo (senão o N fica órfão aberto).
	if s.fecharLoteEncerrado(ctx, e, ef) {
		return Integrada{}, conflict("há um lote aberto cujo estado não consegui confirmar no gh; tente de novo em instantes")
	}
	mae, err := s.st.GetSession(ctx, e.OrchestratorID)
	if err != nil {
		return Integrada{}, err
	}
	dir, err := PastaDoEsforco(mae.Folder, s.opt.DataDir, e.Slug)
	if err != nil {
		return Integrada{}, err
	}
	n, err := s.st.AbrirLote(ctx, e.ID, prsJSON(prs), store.Now())
	if err != nil {
		return Integrada{}, err
	}
	path, _, err := GravarPlano(dir, planoIntegradora(ef, prs, n))
	if err != nil {
		_ = s.st.FecharLote(ctx, e.ID, n, "cancelado", store.Now())
		return Integrada{}, err
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if s.opt.Abrir == nil {
		_ = s.st.FecharLote(ctx, e.ID, n, "cancelado", store.Now())
		return Integrada{Plano: path}, nil
	}
	req := api.CreateSessionRequest{Title: fmt.Sprintf("Integrar lote %d – %s", n, e.Title), Prompt: PromptDoPlano(path, ""), Papel: api.PapelRevisar, Ciclo: e.Slug, Model: familiaSonnet, Effort: "high"}
	sess, existia, err := s.criarFilha(ctx, mae, req, fmt.Sprintf("integradora:%s:%d", e.ID, n))
	if err != nil {
		_ = s.st.FecharLote(ctx, e.ID, n, "cancelado", store.Now())
		return Integrada{Plano: path}, err
	}
	if err := s.st.VincularLote(ctx, e.ID, n, sess.ID); err != nil {
		log.Printf("podiumd: lote %d de %s: não consegui gravar o vínculo da integradora: %v", n, e.Slug, err)
	}
	if len(pend) > 0 && !existia && s.opt.Auto != nil { // forçada: o motivo vai ao COORDENACAO e ao evento (Registrar grava os dois)
		porque := fmt.Sprintf("integradora de %q aberta com forcar=true apesar de: %s", e.Slug, strings.Join(pend, "; "))
		if m := limparTexto(f.Motivo); m != "" {
			porque += ". Motivo: " + m
		}
		if err := s.opt.Auto.Registrar(ctx, mae.ID, e.Slug, api.AutoIntegradora, porque); err != nil {
			log.Printf("podiumd: integradora de %s: não registrei o forçar: %v", e.Slug, err)
		}
	}
	return Integrada{Plano: path, SessionID: sess.ID, Existia: existia}, nil
}

// ForcaIntegrar é o pedido de aceitar PR sem revisão completa (integrar_rodada com forcar=true).
type ForcaIntegrar struct {
	Forcar bool
	Motivo string // opcional: por que aceitar o risco
}

// pendenciasDeRevisao lista, por PR ainda não mergeado, o que impede a integração: sem revisão completa do commit atual do PR ou
// com achado grave aberto. Vazia = todos os PRs revisados por inteiro e sem grave.
func (s *Service) pendenciasDeRevisao(ctx context.Context, prs []prRodada) []string {
	var out []string
	for _, p := range prs {
		if p.Merged {
			continue // já está na main
		}
		r, ok := s.st.RevisaoDoPR(ctx, p.Number)
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("PR #%d sem revisão completa (nenhuma revisão terminou)", p.Number))
		case p.HeadSHA != "" && r.SHA != p.HeadSHA:
			out = append(out, fmt.Sprintf("PR #%d sem revisão completa do commit atual (revisado %s, o PR está em %s)", p.Number, abrevSHA(r.SHA), abrevSHA(p.HeadSHA)))
		case !r.Completa:
			out = append(out, fmt.Sprintf("PR #%d sem revisão completa (leu %d de %d arquivos ou não terminou)", p.Number, r.Lidos, r.Total))
		case r.Graves > 0:
			out = append(out, fmt.Sprintf("PR #%d com %d achado(s) grave(s) aberto(s)", p.Number, r.Graves))
		}
	}
	return out
}

func abrevSHA(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

// Integrar é a ferramenta integrar_rodada: a orquestradora pede a integradora do esforço dela.
func (s *Service) Integrar(ctx context.Context, mae, nome string, f ForcaIntegrar) (Integrada, error) {
	e, err := s.doMae(ctx, mae, nome)
	if err != nil {
		return Integrada{}, err
	}
	if e.State != api.EffortExecutando {
		return Integrada{}, conflict("o esforço %q está em %s: a integradora só abre com o esforço em executando", e.Slug, e.State)
	}
	s.filaMu.Lock()
	defer s.filaMu.Unlock()
	return s.integrar(ctx, e, f)
}

// avaliarIntegradoraAuto é o gancho de PR reportado, plano concluído, revisão pronta, PR solto e integradora encerrada: fecha o lote
// cuja integradora acabou e, com ≥ 1 PR pronto e nenhuma integradora viva, pergunta ao motor e abre o próximo lote com todos os prontos.
func (s *Service) avaliarIntegradoraAuto(ctx context.Context, effortID string, semRegistro bool) {
	s.filaMu.Lock()
	defer s.filaMu.Unlock()
	e, err := s.st.GetEffort(ctx, effortID)
	if err != nil || e.State != api.EffortExecutando {
		return
	}
	ef, err := s.montar(ctx, e)
	if err != nil || ef.Proposal == nil {
		return
	}
	s.desviarViaRapida(ctx, e, ef) // plano 78: PR pequeno só de app sai pela via rápida, mesmo com lote vivo
	if s.fecharLoteEncerrado(ctx, e, ef) {
		return // há integradora viva: os que ficarem prontos esperam o próximo lote
	}
	// atalho sem rede: nenhum PR informado ainda? Então não é a hora (e o gh nem é consultado).
	algum := false
	for _, pl := range ef.Proposal.Plans {
		if pl.PR != "" {
			algum = true
		}
	}
	if !algum {
		return
	}
	mae, err := s.st.GetSession(ctx, e.OrchestratorID)
	if err != nil {
		return
	}
	prs, err := s.prsProntos(ctx, ef)
	if err != nil {
		log.Printf("podiumd: integradora de %s: %v", e.Slug, err)
		return
	}
	prs = s.tirarDaViaRapida(prs) // plano 78: o que está na via rápida (ou espera o cartão) não entra no lote
	if len(prs) == 0 {
		return
	}
	var ordem []string
	for _, p := range prs {
		ordem = append(ordem, "#"+strconv.Itoa(p.Number))
	}
	porque := fmt.Sprintf("PRs prontos do esforço %q (%s): abrir a integradora do próximo lote, que faz o merge na ordem das dependências depois do preflight completo e da liberação do dono", e.Title, strings.Join(ordem, ", "))
	if mae.EndedAt != nil {
		if pref, err := s.opt.Auto.Pref(ctx, api.AutoIntegradora); err == nil && pref == "sempre" {
			_ = s.opt.Auto.Registrar(ctx, mae.ID, e.Slug, api.AutoIntegradora, "não abri a integradora: a orquestradora do esforço está encerrada")
		}
		return
	}
	d, err := s.opt.Auto.Decidir(ctx, api.AutoIntegradora, mae.ID, e.ID, e.Slug, porque)
	if err != nil {
		log.Printf("podiumd: integradora de %s: %v", e.Slug, err)
		return
	}
	if d != AutoExecutar {
		return
	}
	out, err := s.abrirLote(ctx, e, ef, prs, nil, ForcaIntegrar{})
	if err != nil {
		var cf *ConflictError
		if !errors.As(err, &cf) {
			log.Printf("podiumd: integradora de %s: %v", e.Slug, err)
		}
		return
	}
	if !semRegistro && !out.Existia {
		// TODO(67): a linha do lote no COORDENACAO sai pela função do plano 67 quando ela estiver na main (hoje, o Registrar atual).
		_ = s.opt.Auto.Registrar(ctx, mae.ID, e.Slug, api.AutoIntegradora, porque+". Plano: "+out.Plano)
	}
}

// IntegrarAprovado é o que roda quando o dono aprova a primeira pergunta da integradora.
func (s *Service) IntegrarAprovado(ctx context.Context, effortID string) error {
	s.avaliarIntegradoraAuto(ctx, effortID, true)
	return nil
}
