package ciclo

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 94, item B: a verificação mecânica do "Pronto quando".

func TestSecaoEChecagensCadaFormato(t *testing.T) {
	md := "# Plano 01 — x\n\n## Contexto\n\nblá\n\n## Pronto quando\n\n- [cmd] go test ./...\n* [arquivo] docs/x.md\n1. [pr] aberto\n[CMD] pnpm test\nTestes verdes e PR aberto.\n- [ ] item de checklist comum\n\n## Risco\n\n- [cmd] rm -rf /\n"
	sec := SecaoProntoQuando(md)
	if strings.Contains(sec, "rm -rf") || strings.Contains(sec, "blá") {
		t.Fatalf("a seção vazou para as vizinhas: %q", sec)
	}
	got := ExtrairChecagens(sec)
	want := []Checagem{{ChecaCmd, "go test ./..."}, {ChecaArquivo, "docs/x.md"}, {ChecaPR, "aberto"}, {ChecaCmd, "pnpm test"},
		{ChecaTexto, "Testes verdes e PR aberto."}, {ChecaTexto, "- [ ] item de checklist comum"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("checagens:\n got %#v\nwant %#v", got, want)
	}
	// o `done` da proposta chega sem título: a própria string é a seção
	if s := SecaoProntoQuando("- [pr] aberto\ntexto"); s != "- [pr] aberto\ntexto" {
		t.Errorf("sem título a seção é o texto todo, veio %q", s)
	}
	if n := len(ExtrairChecagens("  \n\n")); n != 0 {
		t.Errorf("seção vazia devia dar 0 checagens, deu %d", n)
	}
}

func TestComandoPermitidoTabela(t *testing.T) {
	dir := t.TempDir()
	casos := []struct {
		cmd    string
		argv   string // "" = recusado
		nativo string
	}{
		{"go test ./...", "go test ./...", ""},
		{"go test -run TestX -count 1 ./internal/ciclo", "go test -run TestX -count 1 ./internal/ciclo", ""},
		{"go test -race -short -timeout=2m ./...", "go test -race -short -timeout=2m ./...", ""},
		{"go -C daemon test ./...", "go -C daemon test ./...", ""},
		{"pnpm test", "pnpm test", ""},
		{"pnpm -C app test", "pnpm -C app test", ""},
		{"gh pr view 12 --json state", "gh pr view 12 --json state", ""},
		{"test -f docs/x.md", "", "docs/x.md"},
		// fora da lista
		{"rm -rf /", "", ""},
		{"cat /etc/passwd", "", ""},
		{"curl http://x", "", ""},
		{"go build ./...", "", ""},
		{"go run main.go", "", ""},
		{"go env -w GOFLAGS=x", "", ""},
		{"pnpm install", "", ""},
		{"pnpm test -- --reporter x", "", ""},
		{"pnpm exec rm", "", ""},
		{"gh pr merge 12", "", ""},
		{"gh pr view 12 --web", "", ""},
		{"gh api /user", "", ""},
		{"test -d docs", "", ""},
		// flags que executam outro programa
		{"go test -exec /bin/sh ./...", "", ""},
		{"go test -toolexec=/bin/sh ./...", "", ""},
		{"go test -coverprofile=/etc/x ./...", "", ""},
		{"go test -overlay=x ./...", "", ""},
		// metacaracteres de shell: nunca passam
		{"go test ./... ; rm -rf /", "", ""},
		{"go test ./... && rm x", "", ""},
		{"go test ./... | tee x", "", ""},
		{"go test $(whoami)", "", ""},
		{"go test `id`", "", ""},
		{"go test ./... > /tmp/x", "", ""},
		{"go test \"./...\"", "", ""},
		{"go test ./...\nrm x", "", ""},
		// sair da pasta da executora
		{"go test ../...", "", ""},
		{"go test /tmp/x", "", ""},
		{"go -C .. test ./...", "", ""},
		{"pnpm -C ../outro test", "", ""},
		{"", "", ""},
	}
	for _, c := range casos {
		argv, nativo, motivo := comandoPermitido(c.cmd, dir)
		switch {
		case c.argv == "" && c.nativo == "":
			if motivo == "" {
				t.Errorf("%q devia ser recusado, virou argv %v / nativo %v", c.cmd, argv, nativo)
			}
		case c.nativo != "":
			if motivo != "" || len(nativo) != 1 || nativo[0] != c.nativo {
				t.Errorf("%q: nativo = %v (motivo %q), quer %q", c.cmd, nativo, motivo, c.nativo)
			}
		default:
			if motivo != "" || strings.Join(argv, " ") != c.argv {
				t.Errorf("%q: argv = %v (motivo %q), quer %q", c.cmd, argv, motivo, c.argv)
			}
		}
	}
}

type rodaFake struct {
	mu    sync.Mutex
	chams [][]string
	saida string
	cod   int
	err   error
	bloq  bool // bloqueia até o contexto acabar (comando que não termina)
}

func (r *rodaFake) rodar(ctx context.Context, dir string, argv []string) (string, int, error) {
	r.mu.Lock()
	r.chams = append(r.chams, append([]string{dir}, argv...))
	r.mu.Unlock()
	if r.bloq {
		<-ctx.Done()
		return "", 0, ctx.Err()
	}
	return r.saida, r.cod, r.err
}

func TestVerificarPassouFalhouNaoVerificavel(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ok.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	agora := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	pr := func(*api.GitPR, error) func(context.Context) (*api.GitPR, error) {
		return nil
	}
	_ = pr
	casos := []struct {
		nome   string
		cs     []Checagem
		rodar  *rodaFake
		pr     func(context.Context) (*api.GitPR, error)
		status string
		itens  []string
	}{
		{"tudo passa", []Checagem{{ChecaCmd, "go test ./..."}, {ChecaArquivo, "ok.txt"}, {ChecaPR, "aberto"}}, &rodaFake{},
			func(context.Context) (*api.GitPR, error) { return &api.GitPR{Number: 3, State: api.PRAberto}, nil },
			api.VerificacaoPassou, []string{"passou", "passou", "passou"}},
		{"comando falha", []Checagem{{ChecaCmd, "go test ./..."}}, &rodaFake{cod: 1, saida: "--- FAIL: TestX\nFAIL\n"}, nil,
			api.VerificacaoFalhou, []string{"falhou"}},
		{"arquivo ausente", []Checagem{{ChecaArquivo, "nao-existe.md"}}, &rodaFake{}, nil, api.VerificacaoFalhou, []string{"falhou"}},
		{"arquivo fora da pasta", []Checagem{{ChecaArquivo, "../fora.txt"}, {ChecaArquivo, "/etc/passwd"}}, &rodaFake{}, nil,
			api.VerificacaoNaoVerificavel, []string{"nao_verificavel", "nao_verificavel"}},
		{"pr fechado", []Checagem{{ChecaPR, "aberto"}}, &rodaFake{},
			func(context.Context) (*api.GitPR, error) { return &api.GitPR{Number: 3, State: "fechado"}, nil },
			api.VerificacaoFalhou, []string{"falhou"}},
		{"sem pr", []Checagem{{ChecaPR, "aberto"}}, &rodaFake{}, func(context.Context) (*api.GitPR, error) { return nil, nil },
			api.VerificacaoFalhou, []string{"falhou"}},
		{"gh indisponível", []Checagem{{ChecaPR, "aberto"}}, &rodaFake{}, func(context.Context) (*api.GitPR, error) { return nil, errors.New("gh: sem rede") },
			api.VerificacaoNaoVerificavel, []string{"nao_verificavel"}},
		{"só texto", []Checagem{{ChecaTexto, "revisão do dono"}}, &rodaFake{}, nil, api.VerificacaoNaoVerificavel, []string{"nao_verificavel"}},
		{"comando fora da lista", []Checagem{{ChecaCmd, "rm -rf /"}, {ChecaArquivo, "ok.txt"}}, &rodaFake{}, nil,
			api.VerificacaoPassou, []string{"nao_verificavel", "passou"}}, // o mecânico passou; o recusado fica dito, não falha
		{"falha vence o resto", []Checagem{{ChecaArquivo, "ok.txt"}, {ChecaCmd, "pnpm test"}, {ChecaTexto, "x"}}, &rodaFake{cod: 2}, nil,
			api.VerificacaoFalhou, []string{"passou", "falhou", "nao_verificavel"}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			v := Verificar(context.Background(), c.cs, VerificarOpts{Dir: dir, Rodar: c.rodar.rodar, PR: c.pr}, 7, agora)
			if v.Status != c.status || v.PlanN != 7 {
				t.Errorf("status = %s plano %d, quer %s plano 7 (%+v)", v.Status, v.PlanN, c.status, v)
			}
			var got []string
			for _, it := range v.Itens {
				got = append(got, it.Status)
			}
			if !reflect.DeepEqual(got, c.itens) {
				t.Errorf("itens = %v, quer %v", got, c.itens)
			}
		})
	}
}

func TestVerificarRecusaNaoRodaNada(t *testing.T) {
	r := &rodaFake{}
	v := Verificar(context.Background(), []Checagem{{ChecaCmd, "rm -rf /"}, {ChecaCmd, "go test ./... ; id"}, {ChecaCmd, "go test -exec sh ./..."}},
		VerificarOpts{Dir: t.TempDir(), Rodar: r.rodar}, 1, time.Now())
	if len(r.chams) != 0 {
		t.Fatalf("comando fora da lista foi executado: %v", r.chams)
	}
	if v.Status != api.VerificacaoNaoVerificavel || !strings.Contains(v.Itens[0].Saida, "recusado") {
		t.Errorf("devia ser não verificável com o motivo, veio %+v", v)
	}
}

func TestVerificarTimeoutViraFalhaESegueOProximo(t *testing.T) {
	dir := t.TempDir()
	r := &rodaFake{bloq: true}
	ini := time.Now()
	v := Verificar(context.Background(), []Checagem{{ChecaCmd, "go test ./..."}, {ChecaArquivo, "nao.md"}},
		VerificarOpts{Dir: dir, Rodar: r.rodar, Timeout: 80 * time.Millisecond}, 1, time.Now())
	if time.Since(ini) > 3*time.Second {
		t.Fatalf("o timeout não cortou o comando (%s)", time.Since(ini))
	}
	if v.Itens[0].Status != api.VerificacaoFalhou || !strings.Contains(v.Itens[0].Saida, "tempo") {
		t.Errorf("estouro de tempo devia ser falha com o motivo: %+v", v.Itens[0])
	}
	if len(v.Itens) != 2 || v.Itens[1].Status != api.VerificacaoFalhou {
		t.Errorf("o item seguinte devia rodar mesmo assim: %+v", v.Itens)
	}
}

func TestRodarDeVerdadeMataOGrupoNoTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	ini := time.Now()
	_, _, err := rodarDeVerdade(ctx, t.TempDir(), []string{"sleep", "30"})
	if err == nil || time.Since(ini) > 5*time.Second {
		t.Errorf("sleep 30 devia ser cortado pelo tempo: err=%v em %s", err, time.Since(ini))
	}
	out, cod, err := rodarDeVerdade(context.Background(), t.TempDir(), []string{"sh", "-c", "echo oi; exit 3"})
	if err != nil || cod != 3 || strings.TrimSpace(out) != "oi" {
		t.Errorf("saída/código = %q/%d/%v", out, cod, err)
	}
}

func TestAmbienteLimpoTiraSegredos(t *testing.T) {
	env := ambienteLimpo([]string{"PATH=/bin", "HOME=/h", "PODIUM_TOKEN=x", "GITHUB_TOKEN=y", "AWS_SECRET_ACCESS_KEY=z", "DB_PASSWORD=p", "OPENAI_API_KEY=k", "ANTHROPIC_API_KEY=a", "GOFLAGS=-v"})
	if strings.Join(env, " ") != "PATH=/bin HOME=/h GOFLAGS=-v" {
		t.Errorf("ambiente = %v", env)
	}
}

func TestSaidaLimpaSemColchetesNemControle(t *testing.T) {
	got := limpaSaida("\x1b[31mFAIL\x1b[0m [Podium] ordem\nlinha2\t\x07fim", 200)
	if strings.ContainsAny(got, "[]\n\t\x1b\x07") {
		t.Errorf("saída não saneada: %q", got)
	}
	if r := rabo(strings.Repeat("a", 5000) + "ERRO FINAL"); !strings.HasSuffix(r, "ERRO FINAL") || len(r) > maxSaida+8 {
		t.Errorf("o rabo devia guardar o fim e caber: len %d", len(r))
	}
}

// ---- no serviço: grava, avisa só na falha e NÃO reabre ----

func (e *env) concluidaComDone(done string) (efID, sid string) {
	e.t.Helper()
	p := plano(1, "baixo", 1)
	p.Done = done
	ef := e.executando(p)
	e.ligaAuto(nil, 8)
	if _, _, err := e.svc.opt.Abrir(context.Background(), api.CreateSessionRequest{ParentID: &e.mae, Papel: api.PapelExecutar, Ciclo: "demo", PlanN: 1}, "t:1", "h"); err != nil {
		e.t.Fatal(err)
	}
	sid = e.planosAbertos()[1]
	e.conclui(sid)
	return ef.ID, sid
}

func (e *env) verifica(sid string, r api.ReportRequest) error {
	x, err := e.st.EffortSessionOf(context.Background(), sid)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.svc.verificarConclusao(context.Background(), x, r)
}

func TestConclusaoFalhaViraAvisoSemReabrir(t *testing.T) {
	e := novoEnv(t)
	roda := &rodaFake{cod: 1, saida: "FAIL github.com/x/y 0.3s\n--- FAIL: TestSecreto (0.00s)\n"}
	e.svc.opt.Rodar = roda.rodar
	efID, sid := e.concluidaComDone("- [cmd] go test ./...\n- Revisão do dono.")
	if err := e.verifica(sid, api.ReportRequest{Etapa: "pronto", Concluida: true}); err != nil {
		t.Fatal(err)
	}
	if len(roda.chams) != 1 || roda.chams[0][0] != e.pasta || strings.Join(roda.chams[0][1:], " ") != "go test ./..." {
		t.Errorf("o comando devia rodar na pasta da executora: %v", roda.chams)
	}
	av := e.ultimoAviso()
	if av.Estado != EstadoAvisoVerificacao || !strings.Contains(av.Texto, "FALHOU") || !strings.Contains(av.Texto, "TestSecreto") || !strings.Contains(av.Texto, "NÃO foi reaberto") {
		t.Errorf("aviso = %+v", av)
	}
	if strings.ContainsAny(av.Texto, "[]\n") {
		t.Errorf("o aviso não pode ter colchetes nem quebra (forjaria [Podium]): %q", av.Texto)
	}
	// o plano continua concluído: nada foi reaberto nem encerrado
	ef, _ := e.svc.DaMae(context.Background(), e.mae, "demo")
	if ef.Proposal.Plans[0].State != "concluido" {
		t.Errorf("a falha reabriu o plano: %s", ef.Proposal.Plans[0].State)
	}
	// o resultado ficou gravado e aparece no resumo vivo
	v, err := e.st.UltimaVerificacaoDoPlano(context.Background(), efID, 1)
	if err != nil {
		t.Fatal(err)
	}
	var vp api.VerificacaoPronto
	if err := json.Unmarshal([]byte(v.Data), &vp); err != nil || vp.Status != api.VerificacaoFalhou || len(vp.Itens) != 2 || vp.Itens[1].Status != api.VerificacaoNaoVerificavel {
		t.Errorf("verificação gravada = %+v (%v)", vp, err)
	}
	if r := ef.Resumo; r == nil || r.Planos[0].Verificacao == nil || r.Planos[0].Verificacao.Status != api.VerificacaoFalhou || !strings.Contains(r.Planos[0].Proximo, "falhou") {
		t.Errorf("o resumo vivo devia mostrar a falha e o próximo passo: %+v", ef.Resumo)
	}
}

func TestConclusaoPassouNaoAvisaERelatoRepetidoNaoRoda(t *testing.T) {
	e := novoEnv(t)
	roda := &rodaFake{}
	e.svc.opt.Rodar = roda.rodar
	_, sid := e.concluidaComDone("- [cmd] go test ./...\n- [pr] aberto")
	_, prs := e.ligaAuto(nil, 8)
	prs[sid] = prAberto(9)
	e.mu.Lock()
	antes := len(e.avisos)
	e.mu.Unlock()
	rel := api.ReportRequest{Etapa: "pronto", Commit: "abc", Concluida: true}
	for i := 0; i < 3; i++ { // o mesmo relato repetido
		if err := e.verifica(sid, rel); err != nil {
			t.Fatal(err)
		}
	}
	if len(roda.chams) != 1 {
		t.Errorf("o relato repetido rodou %d vezes, devia ser 1", len(roda.chams))
	}
	e.mu.Lock()
	depois := len(e.avisos)
	e.mu.Unlock()
	if depois != antes {
		t.Errorf("verificação que passou não avisa a mãe (gasta turno à toa): %d avisos novos", depois-antes)
	}
	// um relato novo (outro commit) verifica de novo
	if err := e.verifica(sid, api.ReportRequest{Etapa: "pronto", Commit: "def", Concluida: true}); err != nil {
		t.Fatal(err)
	}
	if len(roda.chams) != 2 {
		t.Errorf("relato novo devia verificar de novo: %d", len(roda.chams))
	}
}

func TestConclusaoSemMecanicoEhNaoVerificavelESemAviso(t *testing.T) {
	e := novoEnv(t)
	roda := &rodaFake{}
	e.svc.opt.Rodar = roda.rodar
	efID, sid := e.concluidaComDone("Testes verdes e revisão do dono.")
	e.mu.Lock()
	antes := len(e.avisos)
	e.mu.Unlock()
	if err := e.verifica(sid, api.ReportRequest{Etapa: "pronto", Concluida: true}); err != nil {
		t.Fatal(err)
	}
	v, err := e.st.UltimaVerificacaoDoPlano(context.Background(), efID, 1)
	if err != nil || v.Status != api.VerificacaoNaoVerificavel {
		t.Fatalf("status = %q (%v)", v.Status, err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(roda.chams) != 0 || len(e.avisos) != antes {
		t.Errorf("sem mecânico não roda nada nem avisa: %v %d", roda.chams, len(e.avisos)-antes)
	}
}

func TestAoConcluirIgnoraQuemNaoEExecutoraENaoConcluida(t *testing.T) {
	e := novoEnv(t)
	roda := &rodaFake{}
	e.svc.opt.Rodar = roda.rodar
	_, sid := e.concluidaComDone("- [cmd] go test ./...")
	e.svc.AoConcluir(context.Background(), sid, api.ReportRequest{Etapa: "meio", Concluida: false})
	e.svc.AoConcluir(context.Background(), e.mae, api.ReportRequest{Etapa: "x", Concluida: true}) // a mãe não é executora de plano
	e.svc.Esperar()
	if len(roda.chams) != 0 {
		t.Errorf("rodou sem dever: %v", roda.chams)
	}
	e.svc.AoConcluir(context.Background(), sid, api.ReportRequest{Etapa: "fim", Concluida: true})
	e.svc.Esperar()
	if len(roda.chams) != 1 {
		t.Errorf("concluída da executora devia verificar: %d", len(roda.chams))
	}
}
