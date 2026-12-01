package ciclo

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func arq(path string, n int) ArquivoPR { return ArquivoPR{Path: path, Adicoes: n} }

// Critério de entrada: 12 casos escritos à mão (um por regra do plano 78, item 1).
func TestAvaliarViaRapidaTabela(t *testing.T) {
	bom := EntradaViaRapida{
		Arquivos:          []ArquivoPR{arq("app/src/components/Faixa.tsx", 40), arq("app/src/components/Faixa.test.tsx", 60)},
		TesteAfetadoVerde: true, RevisaoCompleta: true,
	}
	com := func(f func(e *EntradaViaRapida)) EntradaViaRapida {
		e := bom
		e.Arquivos = append([]ArquivoPR(nil), bom.Arquivos...)
		f(&e)
		return e
	}
	casos := []struct {
		nome   string
		in     EntradaViaRapida
		entra  bool
		trecho string
	}{
		{"dentro do critério", bom, true, ""},
		{"exatamente 300 linhas entra", com(func(e *EntradaViaRapida) {
			e.Arquivos[0].Adicoes = 200
			e.Arquivos[1].Adicoes = 0
			e.Arquivos[1].Remocoes = 100
		}), true, ""},
		{"301 linhas fica fora", com(func(e *EntradaViaRapida) {
			e.Arquivos[0].Adicoes = 200
			e.Arquivos[1].Adicoes = 0
			e.Arquivos[1].Remocoes = 101
		}), false, "301 linhas"},
		{"arquivo de daemon", com(func(e *EntradaViaRapida) { e.Arquivos = append(e.Arquivos, arq("daemon/internal/ciclo/lote.go", 3)) }), false, "fora de app/src"},
		{"docs/types.ts", com(func(e *EntradaViaRapida) { e.Arquivos = append(e.Arquivos, arq("docs/types.ts", 1)) }), false, "docs/types.ts"},
		{"app/electron", com(func(e *EntradaViaRapida) { e.Arquivos = append(e.Arquivos, arq("app/electron/main.cjs", 1)) }), false, "app/electron"},
		{"package.json do app", com(func(e *EntradaViaRapida) { e.Arquivos = append(e.Arquivos, arq("app/package.json", 1)) }), false, "app/package.json"},
		{"lockfile do pnpm", com(func(e *EntradaViaRapida) { e.Arquivos = append(e.Arquivos, arq("app/pnpm-lock.yaml", 1)) }), false, "pnpm-lock.yaml"},
		{"sem arquivo de teste", com(func(e *EntradaViaRapida) { e.Arquivos = e.Arquivos[:1] }), false, "teste"},
		{"revisão incompleta", com(func(e *EntradaViaRapida) { e.RevisaoCompleta = false }), false, "revisão completa"},
		{"revisão com grave", com(func(e *EntradaViaRapida) { e.Graves = 1 }), false, "grave"},
		{"teste-afetado não reportado", com(func(e *EntradaViaRapida) { e.TesteAfetadoVerde = false }), false, "teste-afetado"},
		{"sem arquivos", EntradaViaRapida{TesteAfetadoVerde: true, RevisaoCompleta: true}, false, "arquivos no diff"},
		{"caminho que escapa de app/src", com(func(e *EntradaViaRapida) { e.Arquivos = append(e.Arquivos, arq("app/src/../../daemon/x.go", 1)) }), false, "fora de app/src"},
	}
	for _, c := range casos {
		ok, motivo := AvaliarViaRapida(c.in)
		if ok != c.entra || (!c.entra && !strings.Contains(motivo, c.trecho)) {
			t.Errorf("%s: entra=%v motivo=%q; queria entra=%v com %q", c.nome, ok, motivo, c.entra, c.trecho)
		}
	}
}

func TestTesteAfetadoVerdeDoRelato(t *testing.T) {
	for relato, quer := range map[string]bool{
		"scripts/teste-afetado.sh verde (vitest 12 ok)": true,
		"teste-afetado.sh: passou":                      true,
		"pnpm test e pnpm build verdes":                 false, // não cita o teste-afetado
		"teste-afetado.sh falhou em 2 testes":           false,
		"teste-afetado.sh vermelho":                     false,
		"teste-afetado.sh parcial (pulado)":             false,
		"":                                              false,
	} {
		if got := testeAfetadoVerde(relato); got != quer {
			t.Errorf("%q: veio %v, queria %v", relato, got, quer)
		}
	}
}

// execFalso é o gh, o git e o pnpm de mentira: guarda cada chamada, falha onde mandarem e mede quantas rodam ao mesmo tempo.
type execFalso struct {
	mu        sync.Mutex
	chamadas  []string
	envs      map[string][]string
	falha     map[string]string // trecho do comando → saída de erro
	arquivos  map[int][]ArquivoPR
	pausa     time.Duration
	rodando   int
	maxJuntas int
	ultimoPR  string
	nomesDiff string // saída de `git diff --name-only --no-renames` (vazia = sem o que conferir)
}

func novoExecFalso() *execFalso {
	return &execFalso{falha: map[string]string{}, arquivos: map[int][]ArquivoPR{}, envs: map[string][]string{}}
}

var reNumFetch = regexp.MustCompile(`pull/(\d+)/head`)

func (x *execFalso) run(_ context.Context, dir string, env []string, nome string, args ...string) (string, error) {
	cmd := nome + " " + strings.Join(args, " ")
	x.mu.Lock()
	x.chamadas = append(x.chamadas, cmd)
	x.envs[cmd] = env
	x.rodando++
	if x.rodando > x.maxJuntas {
		x.maxJuntas = x.rodando
	}
	pausa := x.pausa
	var saida string
	var erro error
	for trecho, out := range x.falha {
		if strings.Contains(cmd, trecho) {
			saida, erro = out, fmt.Errorf("exit 1")
		}
	}
	if m := reNumFetch.FindStringSubmatch(cmd); m != nil {
		x.ultimoPR = m[1]
	}
	x.mu.Unlock()
	if pausa > 0 && strings.HasPrefix(cmd, "pnpm build") {
		time.Sleep(pausa)
	}
	x.mu.Lock()
	x.rodando--
	x.mu.Unlock()
	if erro != nil {
		return saida, erro
	}
	switch {
	case strings.HasPrefix(cmd, "gh pr view ") && strings.HasSuffix(cmd, "--json mergeCommit"):
		return `{"mergeCommit":{"oid":"merge` + strings.Fields(cmd)[3] + `"}}`, nil
	case strings.HasPrefix(cmd, "gh pr view "):
		var n int
		fmt.Sscanf(strings.Fields(cmd)[3], "%d", &n)
		var j struct {
			Files []map[string]any `json:"files"`
		}
		for _, a := range x.arquivos[n] {
			j.Files = append(j.Files, map[string]any{"path": a.Path, "additions": a.Adicoes, "deletions": a.Remocoes})
		}
		b, _ := json.Marshal(j)
		return string(b), nil
	case strings.HasPrefix(cmd, "git diff --name-only --no-renames"):
		return x.nomesDiff, nil
	case strings.HasPrefix(cmd, "git rev-parse FETCH_HEAD"):
		x.mu.Lock()
		defer x.mu.Unlock()
		return "sha" + x.ultimoPR + "\n", nil
	}
	return "", nil
}

func (x *execFalso) chamou(trecho string) bool { return x.indice(trecho) >= 0 }

func (x *execFalso) indice(trecho string) int {
	x.mu.Lock()
	defer x.mu.Unlock()
	for i, c := range x.chamadas {
		if strings.Contains(c, trecho) {
			return i
		}
	}
	return -1
}

func (x *execFalso) total(trecho string) int {
	x.mu.Lock()
	defer x.mu.Unlock()
	n := 0
	for _, c := range x.chamadas {
		if strings.Contains(c, trecho) {
			n++
		}
	}
	return n
}

// reportaVerde grava o relato da executora com o PR e o teste-afetado verde (o que a via rápida exige).
func (e *env) reportaVerde(id, pr, testes string) {
	e.t.Helper()
	ev := api.ChildEvent{Kind: store.ChildReport, ChildID: id, Report: &api.ChildReport{Etapa: "PR aberto", PR: pr, Testes: testes}}
	b, _ := json.Marshal(ev)
	if _, _, err := e.st.AddChildEvent(context.Background(), e.mae, id, store.ChildReport, "report:"+id+":"+pr+":"+testes, store.Now(), string(b)); err != nil {
		e.t.Fatal(err)
	}
}

func arquivosBons(pr int) []ArquivoPR {
	return []ArquivoPR{arq(fmt.Sprintf("app/src/c%d.tsx", pr), 30), arq(fmt.Sprintf("app/src/c%d.test.tsx", pr), 50)}
}

// viaEnv deixa os PRs 11, 12… (um por plano) prontos para a via rápida: gh devolve só app/src com teste, revisão completa, teste-afetado verde.
func viaEnv(t *testing.T, pref map[string]string, planos ...api.EffortPlan) (*env, *autoFake, *execFalso, api.Effort, map[int]string) {
	t.Helper()
	t.Setenv("PODIUM_APP", filepath.Join(t.TempDir(), "Podium.app")) // daemon de teste só instala em .app explícito (plano 78b)
	e := novoEnv(t)
	ef := e.executando(planos...)
	if pref == nil {
		pref = map[string]string{}
	}
	if pref[api.AutoIntegradora] == "" {
		pref[api.AutoIntegradora] = api.AutoSempre
	}
	af, prs := e.ligaAuto(pref, 8)
	x := novoExecFalso()
	e.svc.opt.Exec = x.run
	var ns []int
	for _, p := range planos {
		ns = append(ns, p.N)
	}
	ses := e.rodadaCom(ef.ID, ns...)
	for _, n := range ns {
		pr := 10 + n
		x.arquivos[pr] = arquivosBons(pr)
		e.reportaVerde(ses[n], "#"+itoa(pr), "scripts/teste-afetado.sh verde")
		prs[ses[n]] = prAberto(pr)
		e.revisado(pr)
	}
	return e, af, x, ef, ses
}

func (e *env) avaliaVia(efID string) {
	e.t.Helper()
	e.svc.avaliarIntegradoraAuto(context.Background(), efID, false)
	e.svc.Esperar()
}

func coordenacaoDe(t *testing.T, e *env) string {
	t.Helper()
	dir, err := PastaDoEsforco(e.pasta, e.svc.opt.DataDir, "demo")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, NomeCoordenacao))
	return string(b)
}

// Verde + mergear_lote sempre: rebase, tsc, vitest, build, merge pelo gh, instala só o cliente. Nenhum lote nem integradora abre.
func TestViaRapidaVerdeMergeiaEInstalaSoOCliente(t *testing.T) {
	e, af, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2))
	e.avaliaVia(ef.ID)
	ordem := []string{"git fetch origin main", "git worktree add --detach", "git fetch origin pull/11/head", "git rebase origin/main", "pnpm install --frozen-lockfile",
		"pnpm exec tsc --noEmit", "pnpm vitest run --changed origin/main", "pnpm build", "gh pr merge 11 --merge --match-head-commit sha11", "bash scripts/instalar-app-mac.sh --so-cliente"}
	ant := -1
	for _, c := range ordem {
		i := x.indice(c)
		if i < 0 || i < ant {
			t.Fatalf("%q fora de ordem ou ausente (índice %d, anterior %d): %v", c, i, ant, x.chamadas)
		}
		ant = i
	}
	if x.total("git worktree remove --force") != 2 {
		t.Errorf("os dois worktrees temporários (verificação e instalação) deviam ser removidos: %v", x.chamadas)
	}
	if env := x.envs["bash scripts/instalar-app-mac.sh --so-cliente"]; len(env) != 2 || env[0] != "PODIUM_DADOS="+e.svc.opt.DataDir || env[1] != "PODIUM_APP="+os.Getenv("PODIUM_APP") {
		t.Errorf("a instalação devia apontar PODIUM_DADOS e PODIUM_APP explícitos, veio %v", env)
	}
	if x.chamou("--reiniciar-daemon") || x.chamou("launchctl") {
		t.Fatalf("a via rápida nunca reinicia o daemon: %v", x.chamadas)
	}
	if len(e.lotes()) != 0 || e.integradoraViva() != "" {
		t.Fatalf("PR da via rápida não abre lote nem integradora: %+v", e.lotes())
	}
	if r := af.registrosDe(api.AutoViaRapida); len(r) != 1 || !strings.Contains(r[0], "mergeado pela via rápida") {
		t.Errorf("faltou o registro do merge: %v", r)
	}
	if c := coordenacaoDe(t, e); !strings.Contains(c, "| via_rapida_mergeada | plano 01 |") || !strings.Contains(c, "preflight completo do próximo lote") {
		t.Errorf("COORDENACAO sem a linha da via rápida:\n%s", c)
	}
}

// Vermelho (vitest falha): nada é mergeado; o PR volta ao lote normal com o motivo; o worktree temporário é removido.
func TestViaRapidaVermelhoVoltaAoLoteNormal(t *testing.T) {
	e, af, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2))
	x.falha["vitest run"] = "FAIL src/c11.test.tsx > faz X\nexpected 1 to be 2"
	e.avaliaVia(ef.ID)
	if x.chamou("gh pr merge") || x.chamou("pnpm build") || x.chamou("instalar-app-mac.sh") {
		t.Fatalf("vermelho não mergeia, não builda, não instala: %v", x.chamadas)
	}
	if ls := e.lotes(); len(ls) != 1 || !igual(nsLote(ls[0]), []int{11}) {
		t.Fatalf("o PR devia voltar ao lote normal: %+v", ls)
	}
	if x.total("git worktree remove --force") != 1 {
		t.Errorf("o worktree temporário devia ser removido: %v", x.chamadas)
	}
	if r := af.registrosDe(api.AutoViaRapida); len(r) != 1 || !strings.Contains(r[0], "volta ao lote normal") || !strings.Contains(r[0], "expected 1 to be 2") {
		t.Errorf("o registro devia trazer o motivo: %v", r)
	}
	if c := coordenacaoDe(t, e); !strings.Contains(c, "via_rapida_voltou") {
		t.Errorf("COORDENACAO sem a linha de volta:\n%s", c)
	}
	// o mesmo commit não tenta a via rápida de novo
	antes := x.total("pnpm vitest")
	e.avaliaVia(ef.ID)
	if x.total("pnpm vitest") != antes {
		t.Error("o PR que falhou não pode voltar à via rápida com o mesmo commit")
	}
}

func TestViaRapidaConflitoNoRebaseVoltaAoLote(t *testing.T) {
	e, af, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2))
	x.falha["git rebase origin/main"] = "CONFLICT (content): Merge conflict in app/src/c11.tsx"
	e.avaliaVia(ef.ID)
	if !x.chamou("git rebase --abort") {
		t.Errorf("rebase com conflito precisa ser abortado: %v", x.chamadas)
	}
	if x.chamou("pnpm") || x.chamou("gh pr merge") {
		t.Fatalf("com conflito nada roda: %v", x.chamadas)
	}
	if ls := e.lotes(); len(ls) != 1 || !igual(nsLote(ls[0]), []int{11}) {
		t.Fatalf("o PR devia voltar ao lote normal: %+v", ls)
	}
	if r := af.registrosDe(api.AutoViaRapida); len(r) != 1 || !strings.Contains(r[0], "conflito no rebase") {
		t.Errorf("registro sem o motivo: %v", r)
	}
}

func TestViaRapidaGhRecusaOMergeVoltaAoLote(t *testing.T) {
	e, af, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2))
	x.falha["gh pr merge"] = "Pull request is not mergeable"
	e.avaliaVia(ef.ID)
	if x.chamou("instalar-app-mac.sh") {
		t.Fatal("merge recusado não instala o cliente")
	}
	if ls := e.lotes(); len(ls) != 1 {
		t.Fatalf("o PR devia voltar ao lote normal: %+v", ls)
	}
	if r := af.registrosDe(api.AutoViaRapida); len(r) != 1 || !strings.Contains(r[0], "recusou o merge") {
		t.Errorf("registro sem o motivo: %v", r)
	}
}

// Dois PRs elegíveis: a fila roda um por vez (nunca dois pnpm build ao mesmo tempo) e os dois mergeiam.
func TestViaRapidaDoisPRsUmPorVez(t *testing.T) {
	e, _, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2), plano(2, "baixo", 2))
	x.pausa = 40 * time.Millisecond
	e.avaliaVia(ef.ID)
	if x.maxJuntas != 1 {
		t.Fatalf("a fila devia rodar um comando por vez, rodaram %d juntos", x.maxJuntas)
	}
	if !x.chamou("gh pr merge 11 ") || !x.chamou("gh pr merge 12 ") {
		t.Fatalf("os dois PRs deviam mergear: %v", x.chamadas)
	}
	if len(e.lotes()) != 0 {
		t.Fatalf("nenhum lote devia abrir: %+v", e.lotes())
	}
}

// Em perguntar: o cartão "mergear PR #N pela via rápida" nasce depois da verificação verde; o PR não vai para o lote enquanto espera;
// aprovar mergeia e instala só o cliente.
func TestViaRapidaPerguntarGeraCartaoEAprovarMergeia(t *testing.T) {
	e, af, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoPerguntar}, plano(1, "baixo", 2))
	e.avaliaVia(ef.ID)
	if x.chamou("gh pr merge") {
		t.Fatal("em perguntar o merge espera o dono")
	}
	alvo := "via-rapida:" + ef.ID + ":11:sha11"
	if len(af.perguntas) != 1 || af.perguntas[0] != "unica:"+api.AutoMergearLote+":"+alvo {
		t.Fatalf("devia haver 1 cartão da via rápida: %v", af.perguntas)
	}
	e.avaliaVia(ef.ID) // outra avaliação enquanto o cartão espera: nem lote nem segundo cartão
	if len(e.lotes()) != 0 || len(af.perguntas) != 1 || x.total("pnpm build") != 1 {
		t.Fatalf("o PR esperando o cartão fica fora do lote e não reverifica: lotes=%+v perguntas=%v", e.lotes(), af.perguntas)
	}
	if err := e.svc.MergearAprovado(context.Background(), alvo); err != nil {
		t.Fatal(err)
	}
	if !x.chamou("gh pr merge 11 --merge --match-head-commit sha11") || !x.chamou("instalar-app-mac.sh --so-cliente") {
		t.Fatalf("aprovar devia mergear e instalar o cliente: %v", x.chamadas)
	}
}

func TestViaRapidaCartaoSemRespostaVoltaAoLoteNormal(t *testing.T) {
	e, _, _, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoPerguntar}, plano(1, "baixo", 2))
	agora := time.Now()
	e.svc.opt.Now = func() time.Time { return agora }
	e.avaliaVia(ef.ID)
	if len(e.lotes()) != 0 {
		t.Fatal("enquanto o cartão espera, o PR fica fora do lote")
	}
	agora = agora.Add(PrazoCartaoViaRapida + time.Minute)
	e.avaliaVia(ef.ID)
	if ls := e.lotes(); len(ls) != 1 || !igual(nsLote(ls[0]), []int{11}) {
		t.Fatalf("passado o prazo o PR vai ao lote normal: %+v", ls)
	}
}

// Tipo: funcionalidade (e risco alto) pergunta mesmo com mergear_lote = sempre.
func TestViaRapidaFuncionalidadePerguntaMesmoComSempre(t *testing.T) {
	p := plano(1, "baixo", 2)
	p.Objective = "Tipo: funcionalidade — via rápida de app"
	e, af, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, p)
	e.avaliaVia(ef.ID)
	if x.chamou("gh pr merge") {
		t.Fatal("funcionalidade nunca mergeia sozinha")
	}
	if len(af.perguntas) != 1 || !strings.HasPrefix(af.perguntas[0], "unica:"+api.AutoMergearLote+":via-rapida:") {
		t.Fatalf("devia gerar o cartão: %v", af.perguntas)
	}
	// risco alto também
	e2, af2, x2, ef2, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "alto", 2))
	e2.avaliaVia(ef2.ID)
	if x2.chamou("gh pr merge") || len(af2.perguntas) != 1 {
		t.Fatalf("risco alto pergunta mesmo com sempre: %v %v", x2.chamadas, af2.perguntas)
	}
}

// Desligada (via_rapida = nunca) ou mergear_lote = nunca: nada entra e o gh nem é consultado.
func TestViaRapidaDesligadaNaoFazNada(t *testing.T) {
	for nome, pref := range map[string]map[string]string{
		"via_rapida nunca":   {api.AutoViaRapida: api.AutoNunca, api.AutoMergearLote: api.AutoSempre},
		"mergear_lote nunca": {api.AutoMergearLote: api.AutoNunca},
	} {
		t.Run(nome, func(t *testing.T) {
			e, _, x, ef, _ := viaEnv(t, pref, plano(1, "baixo", 2))
			e.avaliaVia(ef.ID)
			if len(x.chamadas) != 0 {
				t.Fatalf("desligada não roda nada: %v", x.chamadas)
			}
			if nome == "via_rapida nunca" {
				if ls := e.lotes(); len(ls) != 1 || !igual(nsLote(ls[0]), []int{11}) {
					t.Fatalf("com a via desligada o PR segue pelo lote normal: %+v", ls)
				}
			}
		})
	}
}

// Fora do critério (arquivo de daemon): lote normal, sem worktree; o mesmo commit não consulta o gh de novo.
func TestViaRapidaForaDoCriterioSegueOLoteNormal(t *testing.T) {
	e, _, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2))
	x.arquivos[11] = append(x.arquivos[11], arq("daemon/internal/ciclo/lote.go", 2))
	e.avaliaVia(ef.ID)
	if x.chamou("git ") || x.chamou("pnpm") || x.chamou("gh pr merge") {
		t.Fatalf("fora do critério não monta worktree nem mergeia: %v", x.chamadas)
	}
	if ls := e.lotes(); len(ls) != 1 {
		t.Fatalf("o PR devia ir ao lote normal: %+v", ls)
	}
	e.avaliaVia(ef.ID)
	if x.total("gh pr view") != 1 {
		t.Errorf("o gh devia ser consultado uma vez por commit, foi %d", x.total("gh pr view"))
	}
}

func TestViaRapidaSemTesteAfetadoVerdeNaoEntra(t *testing.T) {
	e, _, x, ef, ses := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2))
	e.reportaVerde(ses[1], "#11", "pnpm test verde") // relato mais novo, sem o teste-afetado
	e.avaliaVia(ef.ID)
	if x.chamou("pnpm") || x.chamou("gh pr merge") {
		t.Fatalf("sem teste-afetado verde reportado não entra: %v", x.chamadas)
	}
	if len(e.lotes()) != 1 {
		t.Fatalf("o PR devia ir ao lote normal: %+v", e.lotes())
	}
}

// PR que depende de outro plano ainda não mergeado vai pelo lote (a ordem importa), nunca pela via rápida.
func TestViaRapidaPRComDependenciaPendenteVaiPeloLote(t *testing.T) {
	e, _, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2), plano(2, "baixo", 2, 1))
	x.arquivos[11] = append(x.arquivos[11], arq("daemon/x.go", 1)) // o 1 não cabe na via rápida
	e.avaliaVia(ef.ID)
	if x.chamou("gh pr merge 12") {
		t.Fatalf("o PR 12 depende do 11 (ainda não mergeado): não pode furar a fila: %v", x.chamadas)
	}
	if ls := e.lotes(); len(ls) != 1 || !igual(nsLote(ls[0]), []int{11, 12}) {
		t.Fatalf("os dois vão no lote, na ordem: %+v", ls)
	}
}

// I6: o gh só traz o caminho novo de um arquivo renomeado; mover app/electron/x.cjs para app/src/ não pode entrar na via rápida.
func TestViaRapidaRenomeacaoDeForaDeAppSrcVoltaAoLote(t *testing.T) {
	e, af, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2))
	x.nomesDiff = "app/src/c11.tsx\napp/src/c11.test.tsx\napp/electron/x.cjs\n"
	e.avaliaVia(ef.ID)
	if x.chamou("pnpm") || x.chamou("gh pr merge") {
		t.Fatalf("PR que toca app/electron (renomeado) não pode rodar nem mergear: %v", x.chamadas)
	}
	if r := af.registrosDe(api.AutoViaRapida); len(r) != 1 || !strings.Contains(r[0], "app/electron/x.cjs") {
		t.Errorf("registro sem o arquivo fora de app/src: %v", r)
	}
}

// 78b dívida 1: o cliente instalado é o commit do merge que o gh registrou, nunca a origin/main de agora.
func TestViaRapidaInstalaOCommitDoMergeNaoAOriginMain(t *testing.T) {
	e, _, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2))
	e.avaliaVia(ef.ID)
	if !x.chamou("git worktree add --detach") || x.total("git worktree add --detach") != 2 {
		t.Fatalf("esperava dois worktrees (verificação e instalação): %v", x.chamadas)
	}
	if !strings.Contains(strings.Join(x.chamadas, "\n"), " merge11") {
		t.Fatalf("a instalação devia partir do commit do merge (merge11): %v", x.chamadas)
	}
	n := 0
	for _, c := range x.chamadas {
		if strings.HasPrefix(c, "git worktree add") && strings.HasSuffix(c, "origin/main") {
			n++
		}
	}
	if n != 1 { // só a verificação usa origin/main
		t.Errorf("só a verificação parte da origin/main; a instalação não: %v", x.chamadas)
	}
}

// 78b dívida 1b: sem o commit do merge do gh, a instalação não cai para a origin/main.
func TestViaRapidaSemCommitDoMergeNaoInstala(t *testing.T) {
	e, _, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2))
	x.falha["--json mergeCommit"] = "boom"
	e.avaliaVia(ef.ID)
	if x.chamou("instalar-app-mac.sh") {
		t.Fatalf("sem o commit do merge não se instala: %v", x.chamadas)
	}
	if !x.chamou("gh pr merge 11") || !strings.Contains(coordenacaoDe(t, e), "não instalei o cliente") {
		t.Errorf("o merge devia sair e o aviso de não instalação constar: %v", x.chamadas)
	}
}

// 78b dívida 2: daemon de teste (pasta de dados que não é a real) sem PODIUM_APP explícito recusa instalar no app real.
func TestViaRapidaDaemonDeTesteSemPodiumAppRecusaInstalar(t *testing.T) {
	e, _, x, ef, _ := viaEnv(t, map[string]string{api.AutoMergearLote: api.AutoSempre}, plano(1, "baixo", 2))
	t.Setenv("PODIUM_APP", "") // depois do viaEnv: ambiente do daemon sem .app explícito
	e.avaliaVia(ef.ID)
	if x.chamou("instalar-app-mac.sh") || x.total("git worktree add --detach") != 1 {
		t.Fatalf("daemon de teste sem PODIUM_APP não instala: %v", x.chamadas)
	}
	if c := coordenacaoDe(t, e); !strings.Contains(c, "recuso instalar no app real") {
		t.Errorf("o motivo da recusa devia estar no COORDENACAO: %s", c)
	}
}
