package ciclo

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 73: integradora contínua. Com ≥ 1 PR pronto e nenhuma integradora viva no esforço, o daemon abre a integradora com todos os
// PRs prontos naquele momento (lote numerado). O merge na main só acontece depois do preflight completo no sha final e da liberação
// (cartão "mergear lote N" ou preferência sempre).

// LotesLimposParaSempre é quantos lotes limpos seguidos mudam mergear_lote para sempre.
const LotesLimposParaSempre = 3

// PreflightLote é o que a integradora gravou em .podium/preflight.json e o HEAD da branch dela, lidos pelo daemon.
type PreflightLote struct {
	Resultado string // completo | parcial | falhou
	SHA       string // sha em que o preflight rodou
	Head      string // git rev-parse HEAD da pasta da integradora agora
	Duracao   string // texto curto, ex. "12m" (opcional)
}

// AutomatizadorLote é o que o ciclo usa do motor além de Automatizador: pergunta avulsa (aprovar não vira preferência) e gravar a
// preferência (o daemon muda mergear_lote para sempre depois de 3 lotes limpos). Opcional: sem ele o merge do lote não é liberado.
type AutomatizadorLote interface {
	Perguntar(ctx context.Context, tipo, sessao, alvo, esforco, porque, preview string) error
	DefinirPref(ctx context.Context, tipo, valor string) error
}

type prLoteJSON struct {
	N     int    `json:"n"`
	Plano int    `json:"plano"`
	SHA   string `json:"sha,omitempty"`
}

func prsJSON(prs []prRodada) string {
	var l []prLoteJSON
	for _, p := range prs {
		if !p.Merged {
			l = append(l, prLoteJSON{N: p.Number, Plano: p.Plano.N, SHA: p.HeadSHA})
		}
	}
	b, _ := json.Marshal(l)
	return string(b)
}

func prsDoLote(l store.Lote) []prLoteJSON {
	var out []prLoteJSON
	_ = json.Unmarshal([]byte(l.PRs), &out)
	return out
}

// confirmarPRs devolve, por plano, o PR que a executora informou quando o gh o confirma e não está fechado sem merge.
// Plano sem executora, sem PR informado ou sem confirmação fica de fora (sem erro: lote dinâmico não espera o esforço inteiro).
func (s *Service) confirmarPRs(ctx context.Context, ef api.Effort) (map[int]prRodada, error) {
	out := map[int]prRodada{}
	if ef.Proposal == nil || s.opt.PR == nil {
		return out, nil
	}
	for _, pl := range ef.Proposal.Plans {
		var ids []string
		reportado := ""
		for i := len(ef.Sessions) - 1; i >= 0; i-- {
			x := ef.Sessions[i]
			if x.Papel != api.PapelExecutar || x.PlanN != pl.N {
				continue
			}
			ids = append(ids, x.SessionID)
			if reportado == "" {
				r, err := s.st.LastReportedPR(ctx, x.SessionID)
				if err != nil {
					return nil, err
				}
				reportado = r
			}
		}
		if reportado == "" {
			continue
		}
		for _, id := range ids {
			pr, err := s.opt.PR(ctx, id)
			if err != nil {
				return nil, err
			}
			if pr != nil && prConfere(reportado, pr) {
				if pr.State != api.PRFechado {
					out[pl.N] = prRodada{Plano: pl, Number: pr.Number, URL: pr.URL, Merged: pr.State == api.PRMergeado, HeadSHA: pr.HeadSHA}
				}
				break
			}
		}
	}
	return out, nil
}

// prsProntos devolve os PRs prontos para o próximo lote, na ordem de depends_on. Pronto = plano concluído + PR confirmado no gh e
// aberto + revisão completa sem achado grave (plano 58) + não segurado pelo dono. PR cuja dependência não está na main nem no lote
// espera; PR de um lote que falhou só volta com commit novo.
func (s *Service) prsProntos(ctx context.Context, ef api.Effort) ([]prRodada, error) {
	conf, err := s.confirmarPRs(ctx, ef)
	if err != nil {
		return nil, err
	}
	falhos := map[int]string{} // PR → sha do lote que falhou
	if ls, err := s.st.ListarLotes(ctx, ef.ID); err == nil {
		for _, l := range ls {
			if l.Resultado == "falhou" { // cancelado (integradora nem abriu) não queima o PR
				for _, p := range prsDoLote(l) {
					if _, ok := falhos[p.N]; !ok {
						falhos[p.N] = p.SHA
					}
				}
			}
		}
	}
	cand := map[int]prRodada{}
	for _, pl := range ef.Proposal.Plans {
		p, ok := conf[pl.N]
		if !ok || p.Merged || pl.State != "concluido" || s.st.PRSegurado(ctx, p.Number) {
			continue
		}
		if sha, f := falhos[p.Number]; f && (sha == "" || sha == p.HeadSHA) {
			continue
		}
		if len(s.pendenciasDeRevisao(ctx, []prRodada{p})) > 0 {
			continue
		}
		cand[pl.N] = p
	}
	existe := map[int]bool{}
	for _, pl := range ef.Proposal.Plans {
		existe[pl.N] = true
	}
	for mudou := true; mudou; { // tira quem depende de plano que não está na main nem no lote
		mudou = false
		for n, p := range cand {
			for _, d := range p.Plano.DependsOn {
				if !existe[d] {
					continue
				}
				if _, no := cand[d]; no {
					continue
				}
				if c, ok := conf[d]; ok && c.Merged {
					continue
				}
				delete(cand, n)
				mudou = true
				break
			}
		}
	}
	var pls []api.EffortPlan
	for _, p := range cand {
		pls = append(pls, p.Plano)
	}
	var out []prRodada
	if len(pls) > 0 {
		for _, pl := range ordemTopologica(pls) {
			out = append(out, cand[pl.N])
		}
	}
	return out, nil
}

// fecharLoteEncerrado fecha o lote aberto cuja integradora já acabou (ou nunca nasceu) e devolve se ainda há lote vivo.
// Resultado: mergeado se todos os PRs do lote estão mergeados no gh; falhou se a integradora acabou sem isso; cancelado se ela nem abriu.
func (s *Service) fecharLoteEncerrado(ctx context.Context, e store.Effort, ef api.Effort) (vivo bool) {
	l, ok, err := s.st.LoteAberto(ctx, e.ID)
	if err != nil || !ok {
		return false
	}
	if l.SessaoID != "" {
		// Plano 73d: integradora rotacionada não é integradora encerrada: segue a cadeia de sucessão e leva o vínculo à viva.
		atual := l.SessaoID
		for i := 0; i < 20; i++ {
			x, err := s.st.GetSession(ctx, atual)
			if err == nil && x.EndedAt == nil {
				if atual != l.SessaoID {
					if err := s.st.TransferirLote(ctx, l.SessaoID, atual); err != nil {
						log.Printf("podiumd: lote %d de %s: não consegui passar o vínculo à sucessora: %v", l.N, e.Slug, err)
					}
				}
				return true
			}
			suc, ok, err := s.st.SucessoraDe(ctx, atual)
			if err != nil || !ok {
				break
			}
			atual = suc
		}
	}
	resultado := "cancelado"
	if l.SessaoID != "" {
		resultado = "falhou"
		conf, err := s.confirmarPRs(ctx, ef)
		if err != nil {
			return true // sem saber o estado dos PRs, não fecha nem abre outro
		}
		tudo := true
		for _, p := range prsDoLote(l) {
			merged := false
			for _, c := range conf {
				if c.Number == p.N && c.Merged {
					merged = true
				}
			}
			if !merged {
				tudo = false
			}
		}
		if tudo {
			resultado = "mergeado"
		}
	}
	if err := s.st.FecharLote(ctx, e.ID, l.N, resultado, store.Now()); err != nil {
		log.Printf("podiumd: lote %d de %s: não consegui fechar: %v", l.N, e.Slug, err)
		return true
	}
	if resultado == "mergeado" {
		s.talvezVirarSempre(ctx, e, ef)
	}
	return false
}

func chaveBaseLotes(effortID string) string { return "lote_base_limpos:" + effortID }

// lotesLimposSeguidos conta, do mais novo para o mais antigo, os lotes mergeados até o primeiro que falhou/cancelou (ou até a base
// gravada quando a preferência já virou sempre uma vez).
func (s *Service) lotesLimposSeguidos(ctx context.Context, effortID string) int {
	base := 0
	if v, err := s.st.GetMeta(ctx, chaveBaseLotes(effortID)); err == nil {
		base, _ = strconv.Atoi(v)
	}
	ls, err := s.st.ListarLotes(ctx, effortID)
	if err != nil {
		return 0
	}
	n := 0
	for _, l := range ls {
		if l.FechadoEm == "" {
			continue
		}
		if l.N <= base || l.Resultado != "mergeado" {
			break
		}
		n++
	}
	return n
}

// talvezVirarSempre: 3 lotes limpos seguidos mudam mergear_lote para sempre e avisam o dono (o aviso vai ao registro/evento; o push
// sai pelo mesmo caminho dos avisos do motor).
func (s *Service) talvezVirarSempre(ctx context.Context, e store.Effort, ef api.Effort) {
	al, ok := s.opt.Auto.(AutomatizadorLote)
	if !ok || s.lotesLimposSeguidos(ctx, e.ID) < LotesLimposParaSempre {
		return
	}
	if pref, err := s.opt.Auto.Pref(ctx, api.AutoMergearLote); err != nil || pref != api.AutoPerguntar {
		return
	}
	if err := al.DefinirPref(ctx, api.AutoMergearLote, api.AutoSempre); err != nil {
		log.Printf("podiumd: não consegui mudar mergear_lote para sempre: %v", err)
		return
	}
	if ls, err := s.st.ListarLotes(ctx, e.ID); err == nil && len(ls) > 0 {
		_ = s.st.SetMeta(ctx, chaveBaseLotes(e.ID), strconv.Itoa(ls[0].N))
	}
	porque := fmt.Sprintf("%d lotes limpos seguidos no esforço %q: o merge do lote passa a seguir sem perguntar (lote com plano de risco alto, funcionalidade nova, credencial ou reinício continua perguntando). Para voltar a perguntar: Ajustes → Preferências → mergear lote", LotesLimposParaSempre, e.Title)
	_ = s.opt.Auto.Registrar(ctx, e.OrchestratorID, e.Slug, api.AutoMergearLote, porque)
}

// pendenciasDoLote refaz, para os PRs do lote, a checagem de PR segurado e de revisão completa sem grave (mesma da abertura do lote).
func (s *Service) pendenciasDoLote(ctx context.Context, ef api.Effort, prs []prLoteJSON) []string {
	conf, err := s.confirmarPRs(ctx, ef)
	if err != nil {
		return []string{"não consegui confirmar os PRs no gh: " + err.Error()}
	}
	var out []string
	var rod []prRodada
	for _, lp := range prs {
		if s.st.PRSegurado(ctx, lp.N) {
			out = append(out, fmt.Sprintf("PR #%d segurado pelo dono", lp.N))
			continue
		}
		achou := false
		for _, c := range conf {
			if c.Number == lp.N {
				rod = append(rod, c)
				achou = true
			}
		}
		if !achou {
			out = append(out, fmt.Sprintf("PR #%d não confirmado no gh", lp.N))
		}
	}
	return append(out, s.pendenciasDeRevisao(ctx, rod)...)
}

// loteExigeDono: plano de risco alto/crítico, funcionalidade nova, credencial ou reinício no lote → pergunta sempre, mesmo com sempre.
func loteExigeDono(ef api.Effort, prs []prLoteJSON) (bool, string) {
	if ef.Proposal == nil {
		return false, ""
	}
	no := map[int]bool{}
	for _, p := range prs {
		no[p.Plano] = true
	}
	for _, pl := range ef.Proposal.Plans {
		if !no[pl.N] {
			continue
		}
		if pl.Risk == api.RiscoPlanoAlto || pl.Risk == api.RiscoPlanoCritico {
			return true, fmt.Sprintf("o plano %d tem risco %s", pl.N, pl.Risk)
		}
		txt := strings.ToLower(pl.Title + " " + pl.Objective + " " + pl.RiskNote + " " + pl.Change + " " + strings.Join(pl.Items, " "))
		for _, k := range []string{"funcionalidade", "credencial", "credenciais", "reinício", "reinicio", "reiniciar"} {
			if strings.Contains(txt, k) {
				return true, fmt.Sprintf("o plano %d menciona %q", pl.N, k)
			}
		}
	}
	return false, ""
}

// avaliarMergeLote roda quando a integradora de um lote chama reportar_status: com preflight completo no sha final, o daemon
// pergunta ao dono (ou segue, com sempre) antes de mandar a integradora fazer o merge.
func (s *Service) avaliarMergeLote(ctx context.Context, sessionID string) {
	s.filaMu.Lock()
	defer s.filaMu.Unlock()
	l, ok, err := s.st.LoteDaSessao(ctx, sessionID)
	if err != nil || !ok || l.FechadoEm != "" || l.MergePedidoEm != "" || s.opt.Preflight == nil {
		return
	}
	e, err := s.st.GetEffort(ctx, l.EffortID)
	if err != nil || e.State != api.EffortExecutando {
		return
	}
	pf, err := s.opt.Preflight(ctx, sessionID)
	if err != nil || pf.Resultado != "completo" || pf.SHA == "" || pf.SHA != pf.Head {
		return // parcial, falhou, sem arquivo ou commit depois do preflight: não pergunta merge
	}
	_ = s.st.GravarShaLote(ctx, e.ID, l.N, pf.SHA)
	ef, err := s.montar(ctx, e)
	if err != nil || s.opt.Auto == nil {
		return
	}
	prs := prsDoLote(l)
	exige, motivo := loteExigeDono(ef, prs)
	if !exige {
		// Plano 73b: a preferência sempre não dispensa refazer a checagem de revisão e de PR segurado (o lote pode ter aberto com forcar=true
		// ou o dono segurou um PR depois).
		if p := s.pendenciasDoLote(ctx, ef, prs); len(p) > 0 {
			exige, motivo = true, "PR do lote com pendência agora: "+strings.Join(p, "; ")
		}
	}
	pref, err := s.opt.Auto.Pref(ctx, api.AutoMergearLote)
	if err != nil || pref == api.AutoNunca {
		return
	}
	if pref == api.AutoSempre && !exige {
		if err := s.liberarMerge(ctx, e, l.N, pf.SHA, "preferência sempre"); err != nil {
			log.Printf("podiumd: lote %d de %s: merge não liberado: %v", l.N, e.Slug, err)
		}
		return
	}
	al, ok := s.opt.Auto.(AutomatizadorLote)
	if !ok {
		return
	}
	var lista []string
	for _, p := range prs {
		r, _ := s.st.RevisaoDoPR(ctx, p.N)
		lista = append(lista, fmt.Sprintf("#%d (plano %d, revisão %d/%d arquivos, %d grave(s))", p.N, p.Plano, r.Lidos, r.Total, r.Graves))
	}
	porque := fmt.Sprintf("lote %d do esforço %q: %s. Preflight completo em %s", l.N, e.Title, strings.Join(lista, "; "), abrevSHA(pf.SHA))
	if pf.Duracao != "" {
		porque += " (" + pf.Duracao + ")"
	}
	preview := "Aprovar manda a integradora fazer o merge dos PRs na ordem. Recusar não faz nada."
	if exige {
		preview += " Pergunta sempre neste lote: " + motivo + "."
	}
	if err := al.Perguntar(ctx, api.AutoMergearLote, e.OrchestratorID, fmt.Sprintf("%s:%d:%s", e.ID, l.N, pf.SHA), e.Slug, porque, preview); err != nil {
		log.Printf("podiumd: mergear lote %d de %s: %v", l.N, e.Slug, err)
	}
}

// MergearAprovado é o que roda quando o dono aprova o cartão "mergear lote N" (alvo = "<id do esforço>:<n>").
func (s *Service) MergearAprovado(ctx context.Context, alvo string) error {
	if strings.HasPrefix(alvo, prefixoAlvoViaRapida) { // plano 78: cartão "mergear PR #N pela via rápida"
		return s.mergearViaRapidaAprovado(ctx, alvo)
	}
	// Plano 73f: alvo = "<id do esforço>:<n>:<sha>"; o cartão vale só para o sha que o dono viu.
	partes := strings.Split(alvo, ":")
	if len(partes) < 3 {
		return conflict("alvo de mergear_lote sem sha (cartão antigo): peça o merge do lote de novo para gerar um cartão novo")
	}
	shaCartao := partes[len(partes)-1]
	n, err := strconv.Atoi(partes[len(partes)-2])
	if err != nil || shaCartao == "" {
		return fmt.Errorf("alvo de mergear_lote inválido: %q", alvo)
	}
	idEsforco := strings.Join(partes[:len(partes)-2], ":")
	s.filaMu.Lock()
	defer s.filaMu.Unlock()
	e, err := s.st.GetEffort(ctx, idEsforco)
	if err != nil {
		return err
	}
	ls, err := s.st.ListarLotes(ctx, e.ID)
	if err != nil {
		return err
	}
	for _, l := range ls {
		if l.N == n && l.FechadoEm == "" {
			if l.SHAFinal == "" {
				return conflict("o lote %d ainda não tem preflight completo gravado", n)
			}
			// Plano 73b: o cartão pode ser antigo; relê o preflight de agora (completo, no HEAD atual, igual ao sha que o dono viu).
			if s.opt.Preflight == nil || l.SessaoID == "" {
				return conflict("o lote %d não tem como reler o preflight", n)
			}
			pf, err := s.opt.Preflight(ctx, l.SessaoID)
			if err != nil {
				return conflict("não consegui reler o preflight do lote %d: %v", n, err)
			}
			if shaCartao != l.SHAFinal {
				return conflict("este cartão é do sha %s, mas o lote %d agora está no sha %s: aprove o cartão novo", abrevSHA(shaCartao), n, abrevSHA(l.SHAFinal))
			}
			if pf.Resultado != "completo" || pf.SHA == "" || pf.SHA != pf.Head || pf.SHA != l.SHAFinal {
				return conflict("o preflight do lote %d venceu (resultado %q, sha %s, HEAD %s, aprovado em %s): rode o preflight de novo e peça o merge outra vez", n, pf.Resultado, abrevSHA(pf.SHA), abrevSHA(pf.Head), abrevSHA(l.SHAFinal))
			}
			// Plano 73f: PR segurado ou achado grave depois do cartão barra o merge.
			ef, err := s.montar(ctx, e)
			if err != nil {
				return err
			}
			if p := s.pendenciasDoLote(ctx, ef, prsDoLote(l)); len(p) > 0 {
				return conflict("o lote %d tem pendência agora: %s", n, strings.Join(p, "; "))
			}
			return s.liberarMerge(ctx, e, n, l.SHAFinal, "aprovado pelo dono")
		}
	}
	return conflict("o lote %d não está aberto", n)
}

// liberarMerge marca o lote como liberado (uma vez só) e manda a integradora fazer os merges na ordem. Chamar com filaMu preso.
// Devolve erro quando não liberou por falha (PR sem sha, aviso não enviado); lote já liberado ou sem sessão não é erro.
func (s *Service) liberarMerge(ctx context.Context, e store.Effort, n int, sha, origem string) error {
	ls, _ := s.st.ListarLotes(ctx, e.ID)
	var l store.Lote
	for _, x := range ls {
		if x.N == n {
			l = x
		}
	}
	if l.SessaoID == "" {
		return nil
	}
	// Plano 73c: nunca libera PR sem sha (o merge sairia sem --match-head-commit e não travaria o head).
	var ordem []string
	for _, p := range prsDoLote(l) {
		if p.SHA == "" {
			return conflict("o PR #%d do lote %d não tem sha gravado: não libero o merge sem travar o head", p.N, n)
		}
		ordem = append(ordem, "#"+strconv.Itoa(p.N)+" (--match-head-commit "+p.SHA+")")
	}
	primeira, err := s.st.PedirMergeLote(ctx, e.ID, n, sha, store.Now())
	if err != nil {
		return err
	}
	if !primeira {
		return nil
	}
	msg := fmt.Sprintf("[Podium] Lote %d liberado para merge (%s). Faça `gh pr merge <n> --match-head-commit <sha do PR>` de cada PR nesta ordem, um de cada vez (o sha de cada um vem entre parênteses; se o merge recusar por commit diferente, pare e relate), e confira que o anterior mergeou antes do próximo: %s. Se algum falhar, pare e relate. Depois chame reportar_status com concluida=true.", n, origem, strings.Join(ordem, ", "))
	if s.opt.Enviar != nil {
		if err := s.opt.Enviar(ctx, l.SessaoID, msg); err != nil {
			log.Printf("podiumd: lote %d de %s: não consegui avisar a integradora: %v", n, e.Slug, err)
			// Plano 73b: sem o aviso o pedido não vale; desfaz para a próxima avaliação repetir em vez de travar o lote.
			if err := s.st.DesfazerPedidoMerge(ctx, e.ID, n); err != nil {
				log.Printf("podiumd: lote %d de %s: não consegui desfazer o pedido de merge: %v", n, e.Slug, err)
			}
			// Plano 73c: a aprovação do dono recebe o erro (o cartão não fica resolvido); na preferência sempre o chamador só registra.
			return fmt.Errorf("não consegui avisar a integradora do lote %d: %w", n, err)
		}
	}
	if s.opt.Auto != nil {
		_ = s.opt.Auto.Registrar(ctx, e.OrchestratorID, e.Slug, api.AutoMergearLote, fmt.Sprintf("merge do lote %d liberado (%s): %s; sha %s", n, origem, strings.Join(ordem, ", "), abrevSHA(sha)))
	}
	return nil
}

// SegurarPR é a ação do dono: tira o PR dos lotes (ou devolve). O gancho reavalia quando solta.
func (s *Service) SegurarPR(ctx context.Context, effortID string, pr int, segurar bool) error {
	if err := s.st.SegurarPR(ctx, pr, segurar); err != nil {
		return err
	}
	if !segurar && s.opt.Auto != nil && s.opt.Abrir != nil {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.avaliarIntegradoraAuto(context.Background(), effortID, false)
		}()
	}
	return nil
}

// LerPreflightLote lê <dir>/.podium/preflight.json (formato do plano 56: sha, inicio, fim, resultado) e o HEAD git de dir.
func LerPreflightLote(ctx context.Context, dir string) (PreflightLote, error) {
	b, err := os.ReadFile(filepath.Join(dir, ".podium", "preflight.json"))
	if err != nil {
		return PreflightLote{}, err
	}
	var j struct {
		SHA       string `json:"sha"`
		Inicio    string `json:"inicio"`
		Fim       string `json:"fim"`
		Resultado string `json:"resultado"`
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return PreflightLote{}, err
	}
	pf := PreflightLote{Resultado: j.Resultado, SHA: j.SHA}
	if a, e1 := time.Parse(time.RFC3339, j.Inicio); e1 == nil {
		if z, e2 := time.Parse(time.RFC3339, j.Fim); e2 == nil && z.After(a) {
			pf.Duracao = z.Sub(a).Round(time.Second).String()
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return pf, err
	}
	pf.Head = strings.TrimSpace(string(out))
	return pf, nil
}

// numeroDoPR tira o número do PR do que a executora informou (URL, #N, "PR N" ou só o número); 0 = não achou.
func numeroDoPR(texto string) int {
	for _, re := range reNumPR {
		if m := re.FindStringSubmatch(texto); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
	}
	return 0
}

// Segurar é a rota do dono: tira (ou devolve) o PR do plano n dos lotes.
func (s *Service) Segurar(ctx context.Context, effortID string, planN int, segurar bool) (api.Effort, error) {
	e, err := s.st.GetEffort(ctx, effortID)
	if err != nil {
		return api.Effort{}, err
	}
	ef, err := s.montar(ctx, e)
	if err != nil {
		return api.Effort{}, err
	}
	if ef.Proposal != nil {
		for _, pl := range ef.Proposal.Plans {
			if pl.N != planN {
				continue
			}
			n := numeroDoPR(pl.PR)
			if n == 0 {
				return api.Effort{}, conflict("o plano %d ainda não informou o PR: não há o que segurar", planN)
			}
			if err := s.SegurarPR(ctx, e.ID, n, segurar); err != nil {
				return api.Effort{}, err
			}
			return s.montar(ctx, e)
		}
	}
	return api.Effort{}, conflict("o esforço não tem o plano %d", planN)
}

// lotesDoEsforco converte os lotes gravados para a API.
func (s *Service) lotesDoEsforco(ctx context.Context, effortID string) []api.EffortLote {
	ls, err := s.st.ListarLotes(ctx, effortID)
	if err != nil {
		return nil
	}
	var out []api.EffortLote
	for _, l := range ls {
		x := api.EffortLote{N: l.N, PRs: []int{}, SessionID: l.SessaoID, OpenedAt: l.AbertoEm, ClosedAt: l.FechadoEm, Result: l.Resultado, FinalSHA: l.SHAFinal, MergeRequested: l.MergePedidoEm != ""}
		for _, p := range prsDoLote(l) {
			x.PRs = append(x.PRs, p.N)
		}
		out = append(out, x)
	}
	return out
}
