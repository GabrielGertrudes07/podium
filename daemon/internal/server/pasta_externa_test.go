package server

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/git"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 99: executora em outro repositório (aprovação do dono na 1ª vez por repositório) e worktree automático por concorrência.
// A fiação é a do main: Guard de escopo, fila com OnDecided, rotas de pastas aprovadas, Git e Worktrees.

type ambientePasta struct {
	*orq
	mae   string // orquestradora (token de escopo), na pasta repo
	repo  string // pasta da mãe (repositório git real)
	outro string // outro repositório git, fora da pasta da mãe
	fila  *queue.Service
	c     *mcpClient
}

func novoRepo(t *testing.T, base, nome string) string {
	t.Helper()
	repo := filepath.Join(base, nome)
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-m", "inicial")
	return repo
}

func setupPasta(t *testing.T) *ambientePasta {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	ws, err := git.OpenStore(filepath.Join(dir, "mesa.db"))
	if err != nil {
		t.Fatal(err)
	}
	base, _ := filepath.EvalSymlinks(t.TempDir())
	repo, outro := novoRepo(t, base, "repo"), novoRepo(t, base, "outro")
	sc := orchestrator.NewScopes(0)
	var fila *queue.Service
	m := session.New(st, session.Options{Launcher: shLauncher{"cat"}, PendingAfter: 200 * time.Millisecond,
		EnterDelay: 10 * time.Millisecond, StopGrace: time.Second, OnRevoke: sc.Revoke,
		CheckAccount: func(string, string) error { return nil },
		Git:          git.New(git.Options{Run: semPR{}}), Worktrees: ws,
		PedirPastaExterna: func(ctx context.Context, id, root string) (api.QueueItem, bool, error) {
			return fila.PedirPastaExterna(ctx, id, root)
		}})
	fila = queue.New(st.DB(), queue.Options{Publish: m.Publish, OnAdded: m.PedidoDeFilha, OnDecided: m.PastaExternaDecidida})
	h := New(m, Options{Token: tok,
		MountExtra: func(mux *http.ServeMux) { session.RegisterPastaExternaRoutes(mux, m) },
		MountQueue: func(mux *http.ServeMux) {
			queue.RegisterRoutes(mux, fila)
			queue.RegisterRequestRoutes(mux, fila, orchestrator.ScopeFrom)
		},
		Auth: func(next http.Handler) http.Handler { return orchestrator.Guard(tok, sc, m, next) }}).Handler()
	ts := httptest.NewServer(h)
	logs := &syncBuf{}
	old := log.Writer()
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(old); ts.Close(); m.Shutdown(); ws.Close(); st.Close() })
	o := &orq{t: t, ts: ts, m: m, sc: sc, dir: dir, logs: logs}
	code, b := o.do(tok, "POST", "/v1/sessions", o.body("pessoal", repo, true, ""))
	if code != 201 {
		t.Fatalf("mãe = %d %s", code, b)
	}
	var mae api.Session
	_ = json.Unmarshal(b, &mae)
	return &ambientePasta{orq: o, mae: mae.ID, repo: repo, outro: outro, fila: fila, c: o.mcp(mae.ID, 0)}
}

func (a *ambientePasta) filhas() []api.Session {
	_, b := a.do(tok, "GET", "/v1/sessions?parent_id="+a.mae, "")
	var l api.SessionList
	_ = json.Unmarshal(b, &l)
	return l.Items
}

func (a *ambientePasta) pedidos() []api.QueueItem {
	_, b := a.do(tok, "GET", "/v1/queue?status=all", "")
	var q api.QueueList
	_ = json.Unmarshal(b, &q)
	var out []api.QueueItem
	for _, it := range q.Items {
		if it.Kind == api.QueuePastaExterna {
			out = append(out, it)
		}
	}
	return out
}

func (a *ambientePasta) decidir(id, decisao string) {
	a.t.Helper()
	b, _ := json.Marshal(api.DecideRequest{Decision: decisao})
	if code, r := a.do(tok, "POST", "/v1/queue/"+id+"/decide", string(b)); code != 200 {
		a.t.Fatalf("decidir = %d %s", code, r)
	}
}

func (a *ambientePasta) aprovadas() []api.ApprovedFolder {
	_, b := a.do(tok, "GET", "/v1/approved-folders", "")
	var l api.ApprovedFolders
	_ = json.Unmarshal(b, &l)
	return l.Items
}

func (a *ambientePasta) criar(titulo string, extra map[string]any) (string, bool) {
	a.t.Helper()
	args := map[string]any{"titulo": titulo, "prompt": "faça X"}
	for k, v := range extra {
		args[k] = v
	}
	return a.c.call("criar_sessao", args)
}

// Item 4: pasta externa sem aprovação não abre. Cria o item pasta_externa, nada é aberto e repetir não duplica.
func TestPastaExternaSemAprovacaoNaoAbre(t *testing.T) {
	a := setupPasta(t)
	txt, isErr := a.criar("externa", map[string]any{"pasta": a.outro})
	if isErr || !strings.Contains(txt, "aguardando o dono") {
		t.Fatalf("criar_sessao = %q (erro=%v), quer a resposta de que aguarda o dono", txt, isErr)
	}
	if n := len(a.filhas()); n != 0 {
		t.Fatalf("executoras abertas = %d, quer 0 (pasta não aprovada)", n)
	}
	p := a.pedidos()
	if len(p) != 1 || p[0].Status != api.QueuePendente || p[0].Command != a.outro || p[0].SessionID != a.mae {
		t.Fatalf("pedidos = %+v, quer 1 pendente da mãe com a raiz %s", p, a.outro)
	}
	// repetir (e pedir uma subpasta do mesmo repositório) reaproveita o mesmo item
	a.criar("externa", map[string]any{"pasta": a.outro})
	sub := filepath.Join(a.outro, "sub")
	_ = os.Mkdir(sub, 0o755)
	a.criar("externa 2", map[string]any{"pasta": sub})
	if p := a.pedidos(); len(p) != 1 {
		t.Fatalf("pedidos depois de repetir = %d, quer 1 (mesma raiz git)", len(p))
	}
	if len(a.aprovadas()) != 0 {
		t.Fatal("nada devia estar aprovado")
	}
}

// Item 4: aprovada abre, e a 2ª vez não pergunta (nem para subpasta do repositório).
func TestPastaExternaAprovadaAbreEA2aVezNaoPergunta(t *testing.T) {
	a := setupPasta(t)
	a.criar("externa", map[string]any{"pasta": a.outro})
	a.decidir(a.pedidos()[0].ID, api.DecisaoAprovar)
	a.eventually("raiz aprovada gravada", func() bool { return len(a.aprovadas()) == 1 })
	if ap := a.aprovadas()[0]; ap.Root != a.outro || ap.ApprovedBy != "dono" || ap.SessionID != a.mae {
		t.Fatalf("aprovada = %+v", ap)
	}
	txt, isErr := a.criar("externa", map[string]any{"pasta": a.outro})
	if isErr || !strings.Contains(txt, "executora criada") {
		t.Fatalf("depois de aprovar: %q (erro=%v), quer a executora criada", txt, isErr)
	}
	f := a.session(idDaExecutora(t, txt))
	if f.Folder != a.outro {
		t.Errorf("pasta da executora = %q, quer %q", f.Folder, a.outro)
	}
	sub := filepath.Join(a.outro, "sub")
	_ = os.MkdirAll(sub, 0o755)
	if txt, isErr := a.criar("sub", map[string]any{"pasta": sub}); isErr || !strings.Contains(txt, "executora criada") {
		t.Fatalf("subpasta do repositório aprovado: %q (erro=%v)", txt, isErr)
	}
	if p := a.pedidos(); len(p) != 1 {
		t.Fatalf("pedidos = %d, quer 1: a 2ª vez não pergunta de novo", len(p))
	}
	// pasta de OUTRO repositório não herda a aprovação
	terceiro := novoRepo(t, filepath.Dir(a.outro), "terceiro")
	if txt, _ := a.criar("terceiro", map[string]any{"pasta": terceiro}); !strings.Contains(txt, "aguardando o dono") {
		t.Fatalf("outro repositório = %q, quer aguardar o dono", txt)
	}
}

// Item 4: recusado devolve erro claro e não pergunta de novo no mesmo turno; o próximo prompt do dono libera novo pedido.
func TestPastaExternaRecusadaDevolveErroENaoPerguntaDeNovo(t *testing.T) {
	a := setupPasta(t)
	a.criar("externa", map[string]any{"pasta": a.outro})
	a.decidir(a.pedidos()[0].ID, api.DecisaoNegar)
	var txt string
	var isErr bool
	a.eventually("recusa lembrada", func() bool {
		txt, isErr = a.criar("externa", map[string]any{"pasta": a.outro})
		return isErr
	})
	if !strings.Contains(txt, "recusou") || !strings.Contains(txt, a.outro) {
		t.Fatalf("erro = %q, quer a recusa do dono citando o repositório", txt)
	}
	if n := len(a.filhas()); n != 0 {
		t.Fatalf("executoras abertas = %d, quer 0", n)
	}
	if p := a.pedidos(); len(p) != 1 {
		t.Fatalf("pedidos = %d, quer 1: não pergunta de novo no mesmo turno", len(p))
	}
	if len(a.aprovadas()) != 0 {
		t.Fatal("recusar não pode gravar aprovação")
	}
	// novo prompt do dono = tarefa nova: pode pedir de novo
	a.m.Apply(context.Background(), a.mae, status.Event{Kind: status.UserPrompt})
	a.eventually("novo pedido depois do prompt do dono", func() bool {
		txt, _ := a.criar("externa", map[string]any{"pasta": a.outro})
		return strings.Contains(txt, "aguardando o dono")
	})
}

// Item 4: symlink para fora não burla. Vale o caminho resolvido: o atalho dentro da pasta da mãe não herda o "dentro", nem a aprovação de outro repositório.
func TestPastaExternaSymlinkParaForaNaoBurla(t *testing.T) {
	a := setupPasta(t)
	atalho := filepath.Join(a.repo, "atalho")
	if err := os.Symlink(a.outro, atalho); err != nil {
		t.Fatal(err)
	}
	txt, isErr := a.criar("via link", map[string]any{"pasta": atalho})
	if isErr || !strings.Contains(txt, "aguardando o dono") {
		t.Fatalf("pasta via atalho = %q (erro=%v), quer aguardar o dono", txt, isErr)
	}
	if n := len(a.filhas()); n != 0 {
		t.Fatalf("executoras abertas = %d, quer 0", n)
	}
	// o item mostra o caminho REAL, não o atalho
	if p := a.pedidos(); len(p) != 1 || p[0].Command != a.outro {
		t.Fatalf("pedidos = %+v, quer a raiz real %s", p, a.outro)
	}
	// aprovar o repositório real libera o atalho, mas a executora abre no caminho canônico
	a.decidir(a.pedidos()[0].ID, api.DecisaoAprovar)
	a.eventually("aprovada", func() bool { return len(a.aprovadas()) == 1 })
	txt, isErr = a.criar("via link", map[string]any{"pasta": atalho})
	if isErr || !strings.Contains(txt, "executora criada") {
		t.Fatalf("depois de aprovar: %q (erro=%v)", txt, isErr)
	}
	if f := a.session(idDaExecutora(t, txt)); f.Folder != a.outro {
		t.Errorf("pasta da executora = %q, quer o caminho canônico %q", f.Folder, a.outro)
	}
	// atalho DENTRO do repositório aprovado apontando para um repositório NÃO aprovado também não burla
	proibido := novoRepo(t, filepath.Dir(a.outro), "proibido")
	if err := os.Symlink(proibido, filepath.Join(a.outro, "ponte")); err != nil {
		t.Fatal(err)
	}
	txt, _ = a.criar("ponte", map[string]any{"pasta": filepath.Join(a.outro, "ponte")})
	if !strings.Contains(txt, "aguardando o dono") {
		t.Fatalf("ponte para repositório não aprovado = %q, quer aguardar o dono", txt)
	}
	if p := a.pedidos(); len(p) != 2 || p[1].Command != proibido {
		t.Fatalf("pedidos = %+v, quer o 2º pedido pela raiz real %s", p, proibido)
	}
}

// Caminho relativo, inexistente ou arquivo é recusado (403) e nunca vira pedido ao dono; só o token da orquestradora dona pede.
func TestPastaExternaCaminhoInvalidoEIsolamento(t *testing.T) {
	a := setupPasta(t)
	tk := a.sc.Issue(a.mae)
	arquivo := filepath.Join(a.outro, "a.txt")
	for nome, pasta := range map[string]string{
		"relativa":      "outro/repo",
		"relativa ..":   "../outro",
		"inexistente":   filepath.Join(a.outro, "nao-existe"),
		"arquivo":       arquivo,
		"raiz do disco": "/",
	} {
		if code, resp := a.do(tk, "POST", "/v1/sessions", a.body("pessoal", pasta, false, a.mae)); code != 403 || errCode(resp) != "forbidden" {
			t.Errorf("%s = %d %s, quer 403 forbidden", nome, code, resp)
		}
	}
	if p := a.pedidos(); len(p) != 0 {
		t.Fatalf("pedidos = %+v, quer nenhum para caminho inválido", p)
	}
	// o token mestre (o dono) abre onde quiser; o item não nasce
	if code, resp := a.do(tok, "POST", "/v1/sessions", a.body("pessoal", a.outro, false, "")); code != 201 {
		t.Fatalf("dono = %d %s", code, resp)
	}
	// o pedido é da mãe: outra orquestradora não o lê (404 igual para alheio)
	a.c = a.mcp(a.mae, 0) // Issue revoga o token anterior da mesma sessão: o cliente MCP precisa de um novo
	txt, isErr := a.criar("x", map[string]any{"pasta": a.outro})
	if isErr || !strings.Contains(txt, "aguardando o dono") || len(a.pedidos()) != 1 {
		t.Fatalf("criar = %q (erro=%v) pedidos=%+v, quer 1 pedido pendente", txt, isErr, a.pedidos())
	}
	outra := a.mk("pessoal", true, "")
	tkMae := a.sc.Issue(a.mae)
	if code, resp := a.do(a.sc.Issue(outra), "GET", "/v1/queue/"+a.pedidos()[0].ID, ""); code != 404 {
		t.Errorf("orquestradora alheia lendo o pedido = %d %s, quer 404", code, resp)
	}
	if code, resp := a.do(tkMae, "GET", "/v1/queue/"+a.pedidos()[0].ID, ""); code != 200 {
		t.Errorf("a mãe lendo o próprio pedido = %d %s, quer 200", code, resp)
	}
	// a orquestradora não decide, não lista nem revoga
	id := a.pedidos()[0].ID
	b, _ := json.Marshal(api.DecideRequest{Decision: api.DecisaoAprovar})
	if code, _ := a.do(tkMae, "POST", "/v1/queue/"+id+"/decide", string(b)); code != 403 {
		t.Errorf("escopo decidindo = %d, quer 403", code)
	}
	for _, rt := range [][2]string{{"GET", "/v1/approved-folders"}, {"DELETE", "/v1/approved-folders?path=" + a.outro}} {
		if code, _ := a.do(tkMae, rt[0], rt[1], ""); code != 403 {
			t.Errorf("escopo em %s %s = %d, quer 403", rt[0], rt[1], code)
		}
	}
	if len(a.aprovadas()) != 0 {
		t.Fatal("nada devia estar aprovado")
	}
}

// Revogar: depois de aprovada a raiz é lembrada; o token mestre revoga e a próxima abertura volta a pedir.
func TestPastaExternaRevogarVoltaAPedir(t *testing.T) {
	a := setupPasta(t)
	a.criar("externa", map[string]any{"pasta": a.outro})
	a.decidir(a.pedidos()[0].ID, api.DecisaoAprovar)
	a.eventually("aprovada", func() bool { return len(a.aprovadas()) == 1 })
	if code, resp := a.do(tok, "DELETE", "/v1/approved-folders?path=relativo", ""); code != 400 {
		t.Errorf("revogar relativo = %d %s, quer 400", code, resp)
	}
	if code, _ := a.do(tok, "DELETE", "/v1/approved-folders?path="+a.repo, ""); code != 404 {
		t.Errorf("revogar pasta não aprovada = %d, quer 404", code)
	}
	if code, resp := a.do(tok, "DELETE", "/v1/approved-folders?path="+a.outro, ""); code != 204 {
		t.Fatalf("revogar = %d %s, quer 204", code, resp)
	}
	if len(a.aprovadas()) != 0 {
		t.Fatal("depois de revogar não devia sobrar aprovação")
	}
	// o item antigo já está decidido: a nova tentativa cria outro pedido pendente
	if txt, _ := a.criar("de novo", map[string]any{"pasta": a.outro}); !strings.Contains(txt, "aguardando o dono") {
		t.Fatalf("depois de revogar = %q, quer aguardar o dono de novo", txt)
	}
	if p := a.pedidos(); len(p) != 2 {
		t.Fatalf("pedidos = %d, quer 2 (o aprovado e o novo)", len(p))
	}
}

func ehWorktree(f api.Session, repo string) bool {
	return strings.HasPrefix(f.Folder, filepath.Join(repo, ".claude", "worktrees")+string(filepath.Separator))
}

// Item 4: duas executoras na mesma pasta → a 2ª ganha worktree; pasta livre → sem worktree; worktree:false explícito é respeitado.
func TestWorktreeAutomaticoPorConcorrencia(t *testing.T) {
	a := setupPasta(t)
	// a mãe vive na pasta mas não executa: a 1ª executora não tem concorrência
	t1, isErr := a.criar("primeira", nil)
	if isErr {
		t.Fatal(t1)
	}
	f1 := a.session(idDaExecutora(t, t1))
	if f1.Folder != a.repo || ehWorktree(f1, a.repo) {
		t.Fatalf("1ª executora = %q, quer a pasta livre %q sem worktree", f1.Folder, a.repo)
	}
	// a 2ª encontra a 1ª viva na mesma pasta: worktree automático, e o texto avisa
	t2, isErr := a.criar("segunda", nil)
	if isErr {
		t.Fatal(t2)
	}
	f2 := a.session(idDaExecutora(t, t2))
	if !ehWorktree(f2, a.repo) || f2.Git == nil || f2.Git.Worktree == nil {
		t.Fatalf("2ª executora = %q git=%+v, quer worktree automático em %s", f2.Folder, f2.Git, filepath.Join(a.repo, ".claude", "worktrees"))
	}
	if !strings.Contains(t2, "worktree criado automaticamente") {
		t.Errorf("a resposta devia avisar do worktree automático: %q", t2)
	}
	// a repetição da mesma chamada devolve a 2ª (nada de 3ª sessão, nem de segundo worktree)
	t2b, _ := a.criar("segunda", nil)
	if idDaExecutora(t, t2b) != f2.ID {
		t.Errorf("repetição = %q, quer a mesma executora %s", t2b, f2.ID)
	}
	// worktree:false explícito é respeitado, mesmo com concorrência
	t3, isErr := a.criar("terceira", map[string]any{"worktree": false})
	if isErr {
		t.Fatal(t3)
	}
	if f3 := a.session(idDaExecutora(t, t3)); f3.Folder != a.repo || ehWorktree(f3, a.repo) {
		t.Fatalf("worktree:false = %q, quer a pasta %q sem worktree", f3.Folder, a.repo)
	}
	// worktree:true continua funcionando
	t4, isErr := a.criar("quarta", map[string]any{"worktree": true})
	if isErr {
		t.Fatal(t4)
	}
	if f4 := a.session(idDaExecutora(t, t4)); !ehWorktree(f4, a.repo) {
		t.Fatalf("worktree:true = %q, quer worktree", f4.Folder)
	}
	// o dono abrindo pela interface (token mestre) não ganha worktree sozinho
	code, b := a.do(tok, "POST", "/v1/sessions", a.body("pessoal", a.repo, false, a.mae))
	var dono api.Session
	_ = json.Unmarshal(b, &dono)
	if code != 201 || dono.Folder != a.repo {
		t.Fatalf("dono = %d folder=%q, quer 201 na pasta %q (a regra é só de orquestradora)", code, dono.Folder, a.repo)
	}
}

// Pasta externa aprovada e livre → sem worktree; com outra sessão viva ali → worktree. A sessão do dono na pasta também conta.
func TestWorktreeAutomaticoEmRepositorioExterno(t *testing.T) {
	a := setupPasta(t)
	a.criar("externa", map[string]any{"pasta": a.outro})
	a.decidir(a.pedidos()[0].ID, api.DecisaoAprovar)
	a.eventually("aprovada", func() bool { return len(a.aprovadas()) == 1 })
	txt, _ := a.criar("e1", map[string]any{"pasta": a.outro})
	if f := a.session(idDaExecutora(t, txt)); f.Folder != a.outro {
		t.Fatalf("pasta livre = %q, quer %q sem worktree", f.Folder, a.outro)
	}
	sub := filepath.Join(a.outro, "sub")
	_ = os.MkdirAll(sub, 0o755)
	// subpasta do mesmo toplevel git também é concorrência
	txt, _ = a.criar("e2", map[string]any{"pasta": sub})
	if f := a.session(idDaExecutora(t, txt)); !ehWorktree(f, a.outro) {
		t.Fatalf("subpasta do mesmo repositório = %q, quer worktree automático", f.Folder)
	}
}

// Duas executoras pedidas ao mesmo tempo na mesma pasta: exatamente uma fica sem worktree (a verificação e a inserção são um passo só).
func TestWorktreeAutomaticoSimultaneoNaoPassaJunto(t *testing.T) {
	a := setupPasta(t)
	tk := a.sc.Issue(a.mae)
	const n = 4
	var wg sync.WaitGroup
	res := make([]api.Session, n)
	codes := make([]int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req := api.CreateSessionRequest{Title: "p" + string(rune('a'+i)), Area: "pessoal", Agent: "claude", Model: "m", Effort: "low", Account: "principal", Folder: a.repo}
			b, _ := json.Marshal(req)
			code, resp := a.do(tk, "POST", "/v1/sessions", string(b), "Idempotency-Key", "k"+string(rune('a'+i)))
			codes[i] = code
			_ = json.Unmarshal(resp, &res[i])
		}(i)
	}
	wg.Wait()
	semWT := 0
	for i := range res {
		if codes[i] != 201 {
			t.Fatalf("criação %d = %d", i, codes[i])
		}
		if !ehWorktree(res[i], a.repo) {
			semWT++
		}
	}
	if semWT != 1 {
		t.Fatalf("executoras sem worktree = %d de %d, quer exatamente 1 (as outras viram concorrência)", semWT, n)
	}
}
