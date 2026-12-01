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
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 78: via rápida para PR pequeno só de app. PR que só mexe em app/src (com teste, ≤ 300 linhas, revisão completa sem grave e
// teste-afetado verde) não espera a integradora nem o preflight completo: uma fila no daemon, sem LLM, uma por vez, rebaseia o PR num
// worktree temporário da main, roda tsc, vitest --changed e build; verde → merge pelo gh (segundo a preferência mergear_lote) e instala
// só o cliente (scripts/instalar-app-mac.sh --so-cliente, sem tocar no daemon). Falha ou conflito → o PR volta ao lote normal com o motivo.
// O próximo lote normal parte da origin/main, que já traz esses commits, e roda o preflight completo com eles.

// LimiteLinhasViaRapida é o máximo de linhas (adições + remoções) de um PR na via rápida.
const LimiteLinhasViaRapida = 300

// maxArquivosGh: `gh pr view --json files` devolve no máximo 100 arquivos; com 100 ou mais a lista pode estar truncada.
const maxArquivosGh = 100

// PrazoCartaoViaRapida é quanto o PR espera a resposta do cartão "mergear PR pela via rápida" antes de voltar ao lote normal.
const PrazoCartaoViaRapida = 30 * time.Minute

// Eventos da linha fixa do COORDENACAO da via rápida.
const (
	EvViaRapidaMergeada = "via_rapida_mergeada"
	EvViaRapidaVoltou   = "via_rapida_voltou"
)

const prefixoAlvoViaRapida = "via-rapida:"

// ArquivoPR é um arquivo do diff do PR, como o gh o conta.
type ArquivoPR struct {
	Path     string
	Adicoes  int
	Remocoes int
}

// EntradaViaRapida é o que o critério de entrada olha.
type EntradaViaRapida struct {
	Arquivos          []ArquivoPR
	TesteAfetadoVerde bool // a executora reportou scripts/teste-afetado.sh verde
	RevisaoCompleta   bool // revisão de 100% dos arquivos do commit atual (plano 58)
	Graves            int  // achados graves abertos
}

// AvaliarViaRapida é o critério de entrada (função pura): devolve se o PR entra na via rápida e, se não, por quê.
func AvaliarViaRapida(in EntradaViaRapida) (bool, string) {
	if len(in.Arquivos) == 0 {
		return false, "o PR não tem arquivos no diff"
	}
	if len(in.Arquivos) >= maxArquivosGh {
		return false, fmt.Sprintf("o PR tem %d arquivos ou mais (o gh pode ter truncado a lista)", maxArquivosGh)
	}
	linhas, teste := 0, false
	for _, a := range in.Arquivos {
		p := filepath.ToSlash(filepath.Clean(a.Path))
		base := filepath.Base(p)
		switch {
		case !strings.HasPrefix(p, "app/src/"):
			return false, fmt.Sprintf("%s fica fora de app/src", a.Path)
		case base == "package.json" || strings.HasSuffix(base, ".lock") || strings.HasSuffix(base, "-lock.yaml") || strings.HasSuffix(base, "-lock.json") || base == "yarn.lock":
			return false, fmt.Sprintf("%s é dependência/lockfile", a.Path)
		}
		if ehArquivoDeTeste(p) {
			teste = true
		}
		linhas += a.Adicoes + a.Remocoes
	}
	if linhas > LimiteLinhasViaRapida {
		return false, fmt.Sprintf("%d linhas mudadas (limite %d)", linhas, LimiteLinhasViaRapida)
	}
	if !teste {
		return false, "nenhum arquivo de teste novo ou alterado"
	}
	if !in.RevisaoCompleta {
		return false, "a revisão completa (100% dos arquivos) ainda não existe para este commit"
	}
	if in.Graves > 0 {
		return false, fmt.Sprintf("a revisão tem %d achado(s) grave(s) aberto(s)", in.Graves)
	}
	if !in.TesteAfetadoVerde {
		return false, "a executora não reportou scripts/teste-afetado.sh verde"
	}
	return true, ""
}

func ehArquivoDeTeste(p string) bool {
	return strings.Contains(p, ".test.") || strings.Contains(p, ".spec.") || strings.Contains(p, "/__tests__/")
}

// testeAfetadoVerde diz se o que a executora reportou em `testes` cita scripts/teste-afetado.sh como verde (sem palavra de falha).
func testeAfetadoVerde(testes string) bool {
	t := strings.ToLower(testes)
	if !strings.Contains(t, "teste-afetado") {
		return false
	}
	for _, ruim := range []string{"falhou", "falhando", "vermelho", "fail", "erro", "pulado", "parcial"} {
		if strings.Contains(t, ruim) {
			return false
		}
	}
	for _, bom := range []string{"verde", "passou", "passaram", "ok", "sucesso", "pass"} {
		if strings.Contains(t, bom) {
			return true
		}
	}
	return false
}

// ExecutarCmd roda um comando em dir (env extra sobre o do processo) e devolve a saída combinada. Em teste, gh, git e pnpm são falsos.
type ExecutarCmd func(ctx context.Context, dir string, env []string, nome string, args ...string) (string, error)

// TimeoutCmdViaRapida é o teto de cada comando da fila (pnpm install e build são os mais lentos).
const TimeoutCmdViaRapida = 15 * time.Minute

// ExecReal executa de verdade (exec.CommandContext) com teto de tempo por comando.
func ExecReal(ctx context.Context, dir string, env []string, nome string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, TimeoutCmdViaRapida)
	defer cancel()
	cmd := exec.CommandContext(cctx, nome, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

type viaAguardando struct {
	SHA string
	Ate time.Time
}

// viaEstado é o estado em memória da via rápida. Perder no reinício é seguro: o PR é reavaliado (e o cartão é idempotente pelo alvo).
type viaEstado struct {
	exec      sync.Mutex // uma execução por vez (verificação ou merge)
	mu        sync.Mutex
	emCurso   map[int]bool          // PR → está na fila ou rodando
	visto     map[string]bool       // "pr:sha" já avaliado e fora do critério
	aguardaCa map[int]viaAguardando // PR → cartão perguntado, esperando o dono
}

func (v *viaEstado) init() {
	if v.emCurso == nil {
		v.emCurso = map[int]bool{}
		v.visto = map[string]bool{}
		v.aguardaCa = map[int]viaAguardando{}
	}
}

func chaveFalhaVia(pr int) string { return "via_rapida_falhou:" + strconv.Itoa(pr) }

// viaSegura diz se o PR (nesse sha) está sob a via rápida agora (na fila, rodando ou esperando o cartão) e portanto fora do lote normal.
// Cartão sem resposta passado o prazo solta o PR para o lote normal.
func (s *Service) viaSegura(pr int, sha string) bool {
	v := &s.via
	v.mu.Lock()
	defer v.mu.Unlock()
	v.init()
	if v.emCurso[pr] {
		return true
	}
	if a, ok := v.aguardaCa[pr]; ok {
		if s.opt.Now().Before(a.Ate) && (sha == "" || sha == a.SHA) {
			return true
		}
		delete(v.aguardaCa, pr)
		v.visto[fmt.Sprintf("%d:%s", pr, a.SHA)] = true // o prazo venceu: só um commit novo volta à via rápida
		log.Printf("podiumd: via rápida: PR #%d sem resposta ao cartão em %s: segue pelo lote normal", pr, PrazoCartaoViaRapida)
	}
	return false
}

// tirarDaViaRapida tira da lista os PRs sob a via rápida e os que dependem deles (não podem entrar no lote antes da dependência).
func (s *Service) tirarDaViaRapida(prs []prRodada) []prRodada {
	via := map[int]bool{} // número do plano
	for _, p := range prs {
		if s.viaSegura(p.Number, p.HeadSHA) {
			via[p.Plano.N] = true
		}
	}
	if len(via) == 0 {
		return prs
	}
	for mudou := true; mudou; {
		mudou = false
		for _, p := range prs {
			if via[p.Plano.N] {
				continue
			}
			for _, d := range p.Plano.DependsOn {
				if via[d] {
					via[p.Plano.N] = true
					mudou = true
					break
				}
			}
		}
	}
	var out []prRodada
	for _, p := range prs {
		if !via[p.Plano.N] {
			out = append(out, p)
		}
	}
	return out
}

// desviarViaRapida é o gancho do avaliarIntegradoraAuto (filaMu preso): para cada PR pronto que cabe no critério, põe na fila da via
// rápida. Desligada (preferência via_rapida = nunca), sem Exec ou com mergear_lote = nunca, nada entra.
func (s *Service) desviarViaRapida(ctx context.Context, e store.Effort, ef api.Effort) {
	if s.opt.Exec == nil || s.opt.Auto == nil || ef.Proposal == nil {
		return
	}
	if p, err := s.opt.Auto.Pref(ctx, api.AutoViaRapida); err != nil || p == api.AutoNunca {
		return
	}
	if p, err := s.opt.Auto.Pref(ctx, api.AutoMergearLote); err != nil || p == api.AutoNunca {
		return
	}
	mae, err := s.st.GetSession(ctx, e.OrchestratorID)
	if err != nil || mae.EndedAt != nil {
		return
	}
	prs, err := s.prsProntos(ctx, ef)
	if err != nil || len(prs) == 0 {
		return
	}
	noLote := map[int]bool{}
	if l, ok, err := s.st.LoteAberto(ctx, e.ID); err == nil && ok {
		for _, p := range prsDoLote(l) {
			noLote[p.N] = true
		}
	}
	var conf map[int]prRodada // só se algum candidato tiver dependência
	for _, p := range prs {
		if noLote[p.Number] {
			continue
		}
		chave := fmt.Sprintf("%d:%s", p.Number, p.HeadSHA)
		if s.viaSegura(p.Number, p.HeadSHA) || s.viaVisto(chave) {
			continue
		}
		if v, err := s.st.GetMeta(ctx, chaveFalhaVia(p.Number)); err == nil && v == p.HeadSHA {
			continue // já voltou ao lote normal neste commit; só volta à via rápida com commit novo
		}
		if p.HeadSHA == "" {
			continue // sem sha o merge não trava o head
		}
		if len(p.Plano.DependsOn) > 0 {
			if conf == nil {
				if conf, err = s.confirmarPRs(ctx, ef); err != nil {
					return
				}
			}
			espera := false
			for _, d := range p.Plano.DependsOn {
				if c, ok := conf[d]; ok && !c.Merged {
					espera = true
				}
			}
			if espera {
				continue // a dependência ainda não está na main: vai pelo lote, na ordem
			}
		}
		arquivos, err := s.arquivosDoPR(ctx, mae.Folder, p.Number)
		if err != nil {
			log.Printf("podiumd: via rápida de %s: não li os arquivos do PR #%d: %v", e.Slug, p.Number, err)
			continue
		}
		r, _ := s.st.RevisaoDoPR(ctx, p.Number)
		ok, motivo := AvaliarViaRapida(EntradaViaRapida{
			Arquivos:          arquivos,
			TesteAfetadoVerde: s.testeAfetadoVerdeDoPlano(ctx, ef, p.Plano.N),
			RevisaoCompleta:   r.Completa && r.SHA == p.HeadSHA,
			Graves:            r.Graves,
		})
		if !ok {
			s.viaMarcaVisto(chave)
			log.Printf("podiumd: via rápida de %s: PR #%d fora do critério: %s", e.Slug, p.Number, motivo)
			continue
		}
		s.viaIniciar(p.Number)
		s.wg.Add(1)
		go func(p prRodada) {
			defer s.wg.Done()
			s.executarViaRapida(context.Background(), e.ID, p, mae.Folder)
		}(p)
	}
}

func (s *Service) viaVisto(chave string) bool {
	s.via.mu.Lock()
	defer s.via.mu.Unlock()
	s.via.init()
	return s.via.visto[chave]
}

func (s *Service) viaMarcaVisto(chave string) {
	s.via.mu.Lock()
	defer s.via.mu.Unlock()
	s.via.init()
	s.via.visto[chave] = true
}

func (s *Service) viaIniciar(pr int) {
	s.via.mu.Lock()
	defer s.via.mu.Unlock()
	s.via.init()
	s.via.emCurso[pr] = true
}

func (s *Service) viaTerminar(pr int, aguarda *viaAguardando) {
	s.via.mu.Lock()
	defer s.via.mu.Unlock()
	s.via.init()
	delete(s.via.emCurso, pr)
	if aguarda != nil {
		s.via.aguardaCa[pr] = *aguarda
	} else {
		delete(s.via.aguardaCa, pr)
	}
}

// testeAfetadoVerdeDoPlano olha o último relato de cada executora do plano.
func (s *Service) testeAfetadoVerdeDoPlano(ctx context.Context, ef api.Effort, planN int) bool {
	for _, x := range ef.Sessions {
		if x.Papel != api.PapelExecutar || x.PlanN != planN {
			continue
		}
		d, err := s.st.LastReportData(ctx, x.SessionID)
		if err != nil || d == "" {
			continue
		}
		var ev struct {
			Report *api.ChildReport `json:"report"`
		}
		if json.Unmarshal([]byte(d), &ev) == nil && ev.Report != nil && testeAfetadoVerde(ev.Report.Testes) {
			return true
		}
	}
	return false
}

// arquivosDoPR lê os arquivos do PR no gh (`gh pr view N --json files`), rodando na pasta do repositório.
func (s *Service) arquivosDoPR(ctx context.Context, repo string, pr int) ([]ArquivoPR, error) {
	out, err := s.opt.Exec(ctx, repo, nil, "gh", "pr", "view", strconv.Itoa(pr), "--json", "files")
	if err != nil {
		return nil, fmt.Errorf("gh pr view: %w: %s", err, cauda(out))
	}
	var j struct {
		Files []struct {
			Path      string `json:"path"`
			Additions int    `json:"additions"`
			Deletions int    `json:"deletions"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		return nil, fmt.Errorf("resposta do gh ilegível: %w", err)
	}
	var arq []ArquivoPR
	for _, f := range j.Files {
		arq = append(arq, ArquivoPR{Path: f.Path, Adicoes: f.Additions, Remocoes: f.Deletions})
	}
	return arq, nil
}

// cauda deixa só o fim da saída de um comando (onde ficam os erros), em uma linha.
func cauda(out string) string {
	out = strings.Join(strings.Fields(out), " ")
	if len(out) > 300 {
		out = "…" + out[len(out)-300:]
	}
	return out
}

// executarViaRapida roda a verificação (uma por vez na fila) e, verde, segue a preferência mergear_lote.
func (s *Service) executarViaRapida(ctx context.Context, effortID string, p prRodada, repo string) {
	e, err := s.st.GetEffort(ctx, effortID)
	if err != nil {
		s.viaTerminar(p.Number, nil)
		return
	}
	s.via.exec.Lock()
	ok, motivo := s.verificarViaRapida(ctx, repo, p)
	s.via.exec.Unlock()
	if !ok {
		s.viaVoltou(ctx, e, p, motivo)
		return
	}
	ef, err := s.montar(ctx, e)
	if err != nil {
		s.viaVoltou(ctx, e, p, "não consegui reler o esforço depois da verificação: "+err.Error())
		return
	}
	pref, err := s.opt.Auto.Pref(ctx, api.AutoMergearLote)
	if err != nil || pref == api.AutoNunca {
		s.viaVoltou(ctx, e, p, "a preferência de mergear está em nunca")
		return
	}
	// Regra do dono (D3b): o merge segue mergear_lote. Em perguntar, ou com plano de risco alto/funcionalidade/credencial/reinício
	// (Tipo: funcionalidade sempre pergunta), vira o cartão "mergear PR #N pela via rápida"; só sempre sem exigência mergeia direto.
	exige, motivoExige := loteExigeDono(ef, []prLoteJSON{{N: p.Number, Plano: p.Plano.N, SHA: p.HeadSHA}})
	if pref == api.AutoSempre && !exige {
		if err := s.mergearViaRapida(ctx, e, p.Number, p.HeadSHA, "preferência sempre"); err != nil {
			log.Printf("podiumd: via rápida de %s: PR #%d: %v", e.Slug, p.Number, err)
		}
		s.viaTerminar(p.Number, nil)
		return
	}
	al, ok := s.opt.Auto.(AutomatizadorLote)
	if !ok {
		s.viaVoltou(ctx, e, p, "o motor de automações não sabe perguntar")
		return
	}
	porque := fmt.Sprintf("mergear PR #%d pela via rápida (plano %d, %q): só app/src, verificação sem LLM verde (rebase na main, tsc, vitest --changed, build) em %s", p.Number, p.Plano.N, p.Plano.Title, abrevSHA(p.HeadSHA))
	preview := "Aprovar faz o merge do PR agora e instala só o cliente (o daemon não é tocado; o app mostra “Atualizar agora”). Recusar deixa o PR seguir pelo lote normal."
	if exige {
		preview += " Pergunta sempre neste PR: " + motivoExige + "."
	}
	alvo := fmt.Sprintf("%s%s:%d:%s", prefixoAlvoViaRapida, e.ID, p.Number, p.HeadSHA)
	if err := al.Perguntar(ctx, api.AutoMergearLote, e.OrchestratorID, alvo, e.Slug, porque, preview); err != nil {
		s.viaVoltou(ctx, e, p, "não consegui criar o cartão: "+err.Error())
		return
	}
	s.viaTerminar(p.Number, &viaAguardando{SHA: p.HeadSHA, Ate: s.opt.Now().Add(PrazoCartaoViaRapida)})
	// Sem resposta no prazo, o PR volta ao lote normal (reavaliação preguiçosa também cobre isso: viaSegura expira sozinho).
	time.AfterFunc(PrazoCartaoViaRapida+time.Second, func() { s.avaliarIntegradoraAuto(context.Background(), e.ID, true) })
}

// verificarViaRapida: worktree temporário da main (removido no fim), rebase do PR, tsc, vitest --changed e build.
func (s *Service) verificarViaRapida(ctx context.Context, repo string, p prRodada) (ok bool, motivo string) {
	tmp, err := os.MkdirTemp("", "podium-via-rapida-")
	if err != nil {
		return false, "não criei a pasta temporária: " + err.Error()
	}
	wt := filepath.Join(tmp, "wt")
	criado := false
	defer func() {
		if criado {
			if out, err := s.opt.Exec(context.Background(), repo, nil, "git", "worktree", "remove", "--force", wt); err != nil {
				log.Printf("podiumd: via rápida: não removi o worktree temporário %s: %v: %s", wt, err, cauda(out))
			}
		}
		_ = os.RemoveAll(tmp)
	}()
	passo := func(dir, rotulo, nome string, args ...string) (string, bool) {
		out, err := s.opt.Exec(ctx, dir, nil, nome, args...)
		if err != nil {
			motivo = fmt.Sprintf("%s falhou: %s", rotulo, cauda(out))
			return out, false
		}
		return out, true
	}
	if _, ok := passo(repo, "git fetch origin main", "git", "fetch", "origin", "main"); !ok {
		return false, motivo
	}
	if _, ok := passo(repo, "git worktree add", "git", "worktree", "add", "--detach", wt, "origin/main"); !ok {
		return false, motivo
	}
	criado = true
	if _, ok := passo(wt, "git fetch do PR", "git", "fetch", "origin", fmt.Sprintf("pull/%d/head", p.Number)); !ok {
		return false, motivo
	}
	out, ok := passo(wt, "git rev-parse FETCH_HEAD", "git", "rev-parse", "FETCH_HEAD")
	if !ok {
		return false, motivo
	}
	if got := strings.TrimSpace(out); got != p.HeadSHA {
		return false, fmt.Sprintf("o PR mudou durante a fila (esperava %s, o gh tem %s)", abrevSHA(p.HeadSHA), abrevSHA(got))
	}
	if _, ok := passo(wt, "git checkout do PR", "git", "checkout", "--detach", "FETCH_HEAD"); !ok {
		return false, motivo
	}
	if out, err := s.opt.Exec(ctx, wt, nil, "git", "rebase", "origin/main"); err != nil {
		_, _ = s.opt.Exec(context.Background(), wt, nil, "git", "rebase", "--abort")
		return false, "conflito no rebase do PR sobre a main: " + cauda(out)
	}
	// I6: o gh só traz o caminho novo de um arquivo renomeado (app/electron/x → app/src/x passaria); confere sem detectar renomeação.
	if out, err := s.opt.Exec(ctx, wt, nil, "git", "diff", "--name-only", "--no-renames", "origin/main...HEAD"); err == nil {
		for _, f := range strings.Fields(out) {
			if !strings.HasPrefix(filepath.ToSlash(filepath.Clean(f)), "app/src/") {
				return false, fmt.Sprintf("%s fica fora de app/src (visto sem detecção de renomeação)", f)
			}
		}
	}
	app := filepath.Join(wt, "app")
	for _, c := range [][]string{
		{"pnpm", "install", "--frozen-lockfile"},
		{"pnpm", "exec", "tsc", "--noEmit"},
		{"pnpm", "vitest", "run", "--changed", "origin/main"},
		{"pnpm", "build"},
	} {
		if _, ok := passo(app, strings.Join(c, " "), c[0], c[1:]...); !ok {
			return false, motivo
		}
	}
	return true, ""
}

// mergearViaRapida confere o PR de novo, mergeia pelo gh (travando o head) e instala só o cliente. Chamar sem filaMu.
func (s *Service) mergearViaRapida(ctx context.Context, e store.Effort, pr int, sha, origem string) error {
	ef, err := s.montar(ctx, e)
	if err != nil {
		return err
	}
	conf, err := s.confirmarPRs(ctx, ef)
	if err != nil {
		return err
	}
	var p prRodada
	achou := false
	for _, c := range conf {
		if c.Number == pr {
			p, achou = c, true
		}
	}
	mae, err := s.st.GetSession(ctx, e.OrchestratorID)
	if err != nil {
		return err
	}
	voltar := func(motivo string) error {
		if !achou {
			p = prRodada{Number: pr, HeadSHA: sha}
		}
		s.viaVoltou(ctx, e, p, motivo)
		return conflict("%s", motivo)
	}
	switch {
	case !achou:
		return voltar("o gh não confirma mais o PR")
	case p.Merged:
		return nil // alguém (ou o lote normal) já mergeou: nada a fazer
	case p.HeadSHA != sha:
		return voltar(fmt.Sprintf("o PR mudou (verificado %s, agora %s)", abrevSHA(sha), abrevSHA(p.HeadSHA)))
	}
	if l, ok, err := s.st.LoteAberto(ctx, e.ID); err == nil && ok {
		for _, x := range prsDoLote(l) {
			if x.N == pr {
				return conflict("o PR #%d já está no lote %d: o merge sai por ele", pr, l.N)
			}
		}
	}
	if pend := s.pendenciasDoLote(ctx, ef, []prLoteJSON{{N: pr, Plano: p.Plano.N, SHA: sha}}); len(pend) > 0 {
		return voltar("pendência agora: " + strings.Join(pend, "; "))
	}
	s.via.exec.Lock()
	defer s.via.exec.Unlock()
	if out, err := s.opt.Exec(ctx, mae.Folder, nil, "gh", "pr", "merge", strconv.Itoa(pr), "--merge", "--match-head-commit", sha); err != nil {
		// Duas aprovações simultâneas: a perdedora vê o gh recusar porque a outra já mergeou; isso não é "volta ao lote".
		if c2, err2 := s.confirmarPRs(ctx, ef); err2 == nil {
			for _, c := range c2 {
				if c.Number == pr && c.Merged {
					s.viaTerminar(pr, nil)
					return nil
				}
			}
		}
		return voltar("o gh recusou o merge: " + cauda(out))
	}
	s.viaTerminar(pr, nil)
	detalhe := fmt.Sprintf("PR #%d mergeado pela via rápida (%s) em %s; o preflight completo do próximo lote já roda com este commit", pr, origem, abrevSHA(sha))
	if err := s.instalarClienteViaRapida(ctx, mae.Folder, pr); err != nil {
		detalhe += "; MAS não instalei o cliente: " + err.Error() + ". Rode scripts/instalar-app-mac.sh --so-cliente"
		log.Printf("podiumd: via rápida de %s: PR #%d mergeado, instalação do cliente falhou: %v", e.Slug, pr, err)
	}
	s.coordenarEvento(ctx, e.ID, EvViaRapidaMergeada, p.Plano.N, detalhe)
	if s.opt.Auto != nil {
		_ = s.opt.Auto.Registrar(ctx, e.OrchestratorID, e.Slug, api.AutoViaRapida, detalhe)
	}
	return nil
}

// pastaRealDoPodium é a pasta de dados do daemon do launchd.
func pastaRealDoPodium() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, "Library", "Application Support", "Podium")
}

// instalarClienteViaRapida: worktree temporário no commit do merge do PR (o que o gh registrou, não a origin/main de agora, que pode
// ter commits não verificados) e `scripts/instalar-app-mac.sh --so-cliente`. Só o daemon da pasta real instala no app real: daemon de
// teste (PODIUM_DATA_DIR que não é a pasta real) exige PODIUM_APP explícito, senão recusa. Não reinicia nada.
func (s *Service) instalarClienteViaRapida(ctx context.Context, repo string, pr int) error {
	appExplicito := os.Getenv("PODIUM_APP")
	if appExplicito == "" && s.opt.DataDir != pastaRealDoPodium() {
		return fmt.Errorf("recuso instalar no app real: este daemon usa a pasta de dados %q (não é a real) e PODIUM_APP não está definido", s.opt.DataDir)
	}
	out, err := s.opt.Exec(ctx, repo, nil, "gh", "pr", "view", strconv.Itoa(pr), "--json", "mergeCommit")
	if err != nil {
		return fmt.Errorf("gh pr view mergeCommit: %s", cauda(out))
	}
	var mc struct {
		MergeCommit struct {
			Oid string `json:"oid"`
		} `json:"mergeCommit"`
	}
	if json.Unmarshal([]byte(out), &mc) != nil || mc.MergeCommit.Oid == "" {
		return fmt.Errorf("o gh não informou o commit do merge do PR #%d: não instalo outro commit no lugar", pr)
	}
	oid := mc.MergeCommit.Oid
	tmp, err := os.MkdirTemp("", "podium-via-rapida-")
	if err != nil {
		return err
	}
	wt := filepath.Join(tmp, "wt")
	criado := false
	defer func() {
		if criado {
			_, _ = s.opt.Exec(context.Background(), repo, nil, "git", "worktree", "remove", "--force", wt)
		}
		_ = os.RemoveAll(tmp)
	}()
	if out, err := s.opt.Exec(ctx, repo, nil, "git", "fetch", "origin", "main"); err != nil {
		return fmt.Errorf("git fetch origin main: %s", cauda(out))
	}
	if out, err := s.opt.Exec(ctx, repo, nil, "git", "worktree", "add", "--detach", wt, oid); err != nil {
		return fmt.Errorf("git worktree add %s: %s", abrevSHA(oid), cauda(out))
	}
	criado = true
	var env []string
	if s.opt.DataDir != "" {
		env = []string{"PODIUM_DADOS=" + s.opt.DataDir}
	}
	if appExplicito != "" {
		env = append(env, "PODIUM_APP="+appExplicito)
	}
	if out, err := s.opt.Exec(ctx, wt, env, "bash", "scripts/instalar-app-mac.sh", "--so-cliente"); err != nil {
		return fmt.Errorf("instalar-app-mac.sh --so-cliente: %s", cauda(out))
	}
	return nil
}

// viaVoltou: o PR volta ao lote normal. Grava o sha que falhou (só um commit novo volta à via rápida), registra o motivo no
// COORDENACAO e no registro das automações e reavalia para o lote normal pegar o PR.
func (s *Service) viaVoltou(ctx context.Context, e store.Effort, p prRodada, motivo string) {
	s.viaTerminar(p.Number, nil)
	_ = s.st.SetMeta(ctx, chaveFalhaVia(p.Number), p.HeadSHA)
	detalhe := fmt.Sprintf("PR #%d volta ao lote normal: %s", p.Number, motivo)
	s.coordenarEvento(ctx, e.ID, EvViaRapidaVoltou, p.Plano.N, detalhe)
	if s.opt.Auto != nil {
		_ = s.opt.Auto.Registrar(ctx, e.OrchestratorID, e.Slug, api.AutoViaRapida, detalhe)
	}
	if s.opt.Auto != nil && s.opt.Abrir != nil {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.avaliarIntegradoraAuto(context.Background(), e.ID, false)
		}()
	}
}

// mergearViaRapidaAprovado é o que roda quando o dono aprova o cartão "mergear PR #N pela via rápida"
// (alvo = "via-rapida:<id do esforço>:<pr>:<sha>").
func (s *Service) mergearViaRapidaAprovado(ctx context.Context, alvo string) error {
	partes := strings.Split(strings.TrimPrefix(alvo, prefixoAlvoViaRapida), ":")
	if len(partes) < 3 {
		return fmt.Errorf("alvo da via rápida inválido: %q", alvo)
	}
	sha := partes[len(partes)-1]
	pr, err := strconv.Atoi(partes[len(partes)-2])
	if err != nil || sha == "" {
		return fmt.Errorf("alvo da via rápida inválido: %q", alvo)
	}
	e, err := s.st.GetEffort(ctx, strings.Join(partes[:len(partes)-2], ":"))
	if err != nil {
		return err
	}
	if s.opt.Exec == nil {
		return conflict("a via rápida não está ligada neste daemon")
	}
	return s.mergearViaRapida(ctx, e, pr, sha, "aprovado pelo dono")
}
