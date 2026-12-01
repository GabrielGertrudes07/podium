package orchestrator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func injetor(t *testing.T, modo string) *Injector {
	t.Helper()
	i := &Injector{Dir: t.TempDir(), Exe: "/bin/podiumd", APIURL: "http://127.0.0.1:1", Scopes: NewScopes(0)}
	if modo != "-" {
		i.Auto = func() string { return modo }
	}
	return i
}

func temArg(args []string, a string) bool {
	for _, x := range args {
		if x == a {
			return true
		}
	}
	return false
}

func valorDe(args []string, flag string) string {
	for i, x := range args {
		if x == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// Plano 58: quem recebe o MCP e a instrução em cada tipo de sessão e em cada modo do ajuste.
func TestPrepareTriagemPorTipoDeSessaoEModo(t *testing.T) {
	mae := "mae"
	casos := []struct {
		nome      string
		modo      string
		sp        store.Session
		quer      bool   // recebe MCP
		instr     string // trecho esperado da instrução ("" = não confere)
		naoInstr  string // trecho que NÃO pode aparecer
		roleAuto  bool
		roleFilha bool
	}{
		{"comum ligada", api.OrchAutoLigada, store.Session{ID: "a", Agent: api.AgentClaude}, true, "Podium: se o pedido", "Método:", true, false},
		{"comum perguntar", api.OrchAutoPerguntar, store.Session{ID: "a", Agent: api.AgentClaude}, true, "tornar_orquestradora", "", true, false},
		{"comum desligada", api.OrchAutoDesligada, store.Session{ID: "a", Agent: api.AgentClaude}, false, "", "", false, false},
		{"sem ajuste (nil)", "-", store.Session{ID: "a", Agent: api.AgentClaude}, false, "", "", false, false},
		{"comum modo inválido", "talvez", store.Session{ID: "a", Agent: api.AgentClaude}, false, "", "", false, false},
		{"executora ligada", api.OrchAutoLigada, store.Session{ID: "f", Agent: api.AgentClaude, ParentID: &mae}, true, "Executora do Podium", "Podium: se o pedido", false, true},
		{"orquestradora marcada desligada", api.OrchAutoDesligada, store.Session{ID: "o", Agent: api.AgentClaude, Orchestrator: true}, true, "Método:", "Podium: se o pedido", false, false},
		{"orquestradora marcada ligada", api.OrchAutoLigada, store.Session{ID: "o", Agent: api.AgentClaude, Orchestrator: true}, true, "Método:", "Podium: se o pedido", false, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			i := injetor(t, c.modo)
			args, env, err := i.Prepare(session.Spec{Session: c.sp})
			if err != nil {
				t.Fatal(err)
			}
			if len(env) != 0 {
				t.Errorf("env inesperado: %v", env)
			}
			if !c.quer {
				if args != nil {
					t.Fatalf("não devia receber MCP: %v", args)
				}
				return
			}
			if !temArg(args, "--mcp-config") || !temArg(args, "--allowedTools") {
				t.Fatalf("faltam flags do MCP: %v", args)
			}
			instr := valorDe(args, "--append-system-prompt")
			if c.instr != "" && !strings.Contains(instr, c.instr) {
				t.Errorf("instrução sem %q: %q", c.instr, instr)
			}
			if c.naoInstr != "" && strings.Contains(instr, c.naoInstr) {
				t.Errorf("instrução não devia ter %q", c.naoInstr)
			}
			if args[len(args)-2] != "--append-system-prompt" {
				t.Errorf("o último par precisa ser opção de valor único (senão engole o prompt): %v", args)
			}
			cfg, err := LoadConfig(filepath.Join(i.dir(), c.sp.ID+".json"))
			if err != nil {
				t.Fatal(err)
			}
			if (cfg.Role == RoleAuto) != c.roleAuto || (cfg.Role == "filha") != c.roleFilha {
				t.Errorf("role = %q", cfg.Role)
			}
			if cfg.DataDir != i.Dir {
				t.Errorf("DataDir = %q, quer %q", cfg.DataDir, i.Dir)
			}
		})
	}
}

func TestPrepareCodexTriagemUsaDeveloperInstructions(t *testing.T) {
	mae := "mae"
	for nome, c := range map[string]struct {
		sp   store.Session
		quer bool
	}{
		"comum":     {store.Session{ID: "a", Agent: api.AgentCodex}, true},
		"executora": {store.Session{ID: "f", Agent: api.AgentCodex, ParentID: &mae}, false},
	} {
		args, _, err := injetor(t, api.OrchAutoLigada).Prepare(session.Spec{Session: c.sp})
		if err != nil || args == nil {
			t.Fatalf("%s: %v %v", nome, args, err)
		}
		var achou string
		for _, a := range args {
			if strings.HasPrefix(a, "developer_instructions=") {
				achou = a
			}
		}
		if (achou != "") != c.quer {
			t.Errorf("%s: developer_instructions = %q, quer presença %v", nome, achou, c.quer)
		}
		if c.quer {
			var s string
			if err := json.Unmarshal([]byte(strings.TrimPrefix(achou, "developer_instructions=")), &s); err != nil || !strings.Contains(s, "Podium: se o pedido") {
				t.Errorf("instrução do codex ilegível: %q %v", achou, err)
			}
		}
	}
}

// Defeito nomeado: a instrução de triagem é relida em TODO turno de TODA sessão. Plano 91.10 (auditoria 96 §4.5 D): texto único dos
// modos ligada e perguntar, ~314 B (≈ 80 tokens); passou de 450 B voltou o custo para quem nunca orquestra.
func TestInstrucaoDeTriagemCabeNoOrcamentoDeTokens(t *testing.T) {
	if n := len(InstrucoesTriagem); n > 450 {
		t.Errorf("triagem tem %d bytes (limite 450 ≈ 110 tokens)", n)
	}
	for _, modo := range []string{api.OrchAutoLigada, api.OrchAutoPerguntar} {
		if InstrucoesDaTriagem(modo) != InstrucoesTriagem {
			t.Errorf("modo %q devia usar o texto único da triagem", modo)
		}
	}
	if InstrucoesDaTriagem(api.OrchAutoDesligada) != "" {
		t.Error("orquestração automática desligada não injeta triagem")
	}
	// os exemplos SIM/NÃO saem do prompt de toda sessão: ficam só no resultado de tornar_orquestradora
	if strings.Contains(InstrucoesTriagem, "renomeia") || !strings.Contains(ExemplosTriagem, "renomeia") {
		t.Error("exemplos da triagem fora do lugar")
	}
	// nada do ambiente do dono entra no produto
	for _, proibido := range []string{"~/", "/Users/", "Fleet", "abre-sessao", "CLAUDE.md", "Bling", "Vessel", ".claude"} {
		for _, txt := range []string{InstrucoesTriagem, ExemplosTriagem, MetodoOrquestracao} {
			if strings.Contains(txt, proibido) {
				t.Errorf("texto do produto cita %q", proibido)
			}
		}
	}
}

// daemon falso para o MCP de triagem e dos planos.
type daemonAuto struct {
	srv           *httptest.Server
	orquestradora atomic.Bool
	pasta         string
	orchestrates  []api.BecomeOrchestratorRequest
	recusa        string // mensagem de erro (409) de /orchestrate
	decisao       string // decisão do dono ao pedido de virar orquestradora: aprovado (padrão), negado, vencido, pendente
	criadas       []map[string]any
	pedidos       int
}

func novoDaemonAuto(t *testing.T) *daemonAuto {
	t.Helper()
	d := &daemonAuto{pasta: t.TempDir()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"id": r.PathValue("id"), "orchestrator": d.orquestradora.Load(), "folder": d.pasta,
			"agent": "claude", "model": "m", "effort": "e"})
	})
	mux.HandleFunc("POST /v1/sessions/{id}/orchestrate", func(w http.ResponseWriter, r *http.Request) {
		var in api.BecomeOrchestratorRequest
		_ = json.NewDecoder(r.Body).Decode(&in)
		if d.recusa != "" {
			api.WriteError(w, 409, api.CodeConflict, d.recusa)
			return
		}
		d.orchestrates = append(d.orchestrates, in)
		if d.orquestradora.Load() { // já é orquestradora: 200 com a sessão
			api.WriteJSON(w, 200, map[string]any{"id": r.PathValue("id"), "orchestrator": true})
			return
		}
		// plano 71: o pedido ao dono (202 + item da fila); a marca vem quando ele aprova
		api.WriteJSON(w, 202, map[string]any{"id": "v1", "kind": api.QueueVirarOrquestradora, "status": "pendente"})
	})
	mux.HandleFunc("GET /v1/queue/{id}", func(w http.ResponseWriter, r *http.Request) {
		it := map[string]any{"id": r.PathValue("id"), "kind": api.QueueVirarOrquestradora, "status": "pendente"}
		switch d.decisao {
		case "", "aprovado":
			it["status"], it["reason"] = "aprovado", "dono"
			d.orquestradora.Store(true)
		case "negado":
			it["status"], it["reason"] = "negado", "dono"
		case "vencido":
			it["status"], it["reason"] = "negado", "expirou"
		}
		api.WriteJSON(w, 200, it)
	})
	mux.HandleFunc("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		d.criadas = append(d.criadas, in)
		api.WriteJSON(w, 201, map[string]any{"id": "f1", "title": in["title"], "status": "ativa"})
	})
	mux.HandleFunc("POST /v1/queue/requests", func(w http.ResponseWriter, r *http.Request) {
		d.pedidos++
		api.WriteJSON(w, 200, map[string]any{"id": "q1", "status": "aprovado"})
	})
	d.srv = httptest.NewServer(mux)
	t.Cleanup(d.srv.Close)
	return d
}

func (d *daemonAuto) mcp(role string) *MCP {
	return &MCP{Cfg: Config{API: d.srv.URL, Token: "pst_x", Parent: "sessao", Role: role, DataDir: filepath.Join(d.pasta, "dados")},
		HTTP: d.srv.Client(), Poll: 10 * time.Millisecond, Grace: time.Millisecond}
}

func chamarAuto(t *testing.T, m *MCP, nome, args string) (string, error) {
	t.Helper()
	return m.call(context.Background(), nome, json.RawMessage(args))
}

// Plano 87 (E) e 91.10: antes da marca a sessão comum lista só tornar_orquestradora e pedir_credencial; reportar_status sai dela, porque
// sem mãe o daemon só devolveria erro (o resto: mcp_enxuto_test.go).
func TestMCPAutoListaSoTornarOrquestradoraAntesDaMarca(t *testing.T) {
	nomes := map[string]bool{}
	for _, f := range listaDeFerramentas(t, RoleAuto) {
		nomes[f.Name] = true
	}
	if len(nomes) != 2 || !nomes["tornar_orquestradora"] || nomes["reportar_status"] || !nomes["pedir_credencial"] { // + pedir_credencial (segredos no Podium)
		t.Errorf("papel auto sem marca lista %v", nomes)
	}
	// a orquestradora marcada pelo dono não precisa da ferramenta de virar orquestradora
	for _, f := range listaDeFerramentas(t, "") {
		if f.Name == "tornar_orquestradora" {
			t.Error("orquestradora marcada não deve listar tornar_orquestradora")
		}
	}
}

func TestMCPAutoBloqueiaFerramentasDeOrquestrarAteTornar(t *testing.T) {
	d := novoDaemonAuto(t)
	m := d.mcp(RoleAuto)
	for nome, args := range map[string]string{
		"criar_sessao": `{"titulo":"t","prompt":"p"}`, "criar_plano": `{}`, "registrar": `{}`, "enviar": `{"id":"x","texto":"y"}`,
		"ler": `{"id":"x"}`, "esperar": `{"id":"x"}`, "esperar_filhas": `{}`, "encerrar": `{"id":"x"}`, "decidir_pedido": `{}`,
	} {
		_, err := chamarAuto(t, m, nome, args)
		if err == nil || !strings.Contains(err.Error(), "tornar_orquestradora") {
			t.Errorf("%s antes de orquestrar: err = %v (quer a orientação de chamar tornar_orquestradora)", nome, err)
		}
	}
	if len(d.criadas) != 0 {
		t.Fatal("criou sessão sem ser orquestradora")
	}
	// perguntar ao dono não depende da marca (modo "perguntar antes")
	if txt, err := chamarAuto(t, m, "pedir_ao_dono", `{"texto":"posso orquestrar?","timeout_s":1}`); err != nil || !strings.Contains(txt, "APROVOU") {
		t.Errorf("pedir_ao_dono bloqueado: %q %v", txt, err)
	}
	txt, err := chamarAuto(t, m, "tornar_orquestradora", `{"motivo":"duas frentes independentes","titulo":"Relatório e login"}`)
	if err != nil || !strings.Contains(txt, "Método:") || !strings.Contains(txt, "criar_plano") {
		t.Fatalf("tornar_orquestradora = %q %v", txt, err)
	}
	if len(d.orchestrates) != 1 || d.orchestrates[0].Motivo != "duas frentes independentes" || d.orchestrates[0].Titulo != "Relatório e login" {
		t.Errorf("corpo enviado: %+v", d.orchestrates)
	}
	if _, err := chamarAuto(t, m, "criar_sessao", `{"titulo":"t","prompt":"p"}`); err != nil {
		t.Fatalf("depois de tornar: %v", err)
	}
	// o dono desmarcou: volta a bloquear sem reiniciar o MCP
	d.orquestradora.Store(false)
	if _, err := chamarAuto(t, m, "criar_sessao", `{"titulo":"t2","prompt":"p2"}`); err == nil {
		t.Error("depois de o dono desmarcar, criar_sessao devia bloquear de novo")
	}
}

func TestTornarOrquestradoraRecusadoOrientaFazerSozinha(t *testing.T) {
	d := novoDaemonAuto(t)
	d.recusa = "a orquestração automática está desligada"
	m := d.mcp(RoleAuto)
	_, err := chamarAuto(t, m, "tornar_orquestradora", `{"motivo":"x"}`)
	if err == nil || !strings.Contains(err.Error(), "você mesma") || !strings.Contains(err.Error(), "desligada") {
		t.Errorf("recusa = %v", err)
	}
	for nome, args := range map[string]string{"sem motivo": `{}`, "campo extra": `{"motivo":"x","forcar":true}`} {
		if _, err := chamarAuto(t, m, "tornar_orquestradora", args); err == nil {
			t.Errorf("%s: devia dar erro", nome)
		}
	}
}

// Plano 71: virar orquestradora é pedido ao dono. Só aprovado vira; recusa, vencimento e silêncio mandam fazer sozinha.
func TestTornarOrquestradoraSoViraComOSimDoDono(t *testing.T) {
	casos := []struct {
		decisao, args string
		vira          bool
		quer, naoQuer string
	}{
		{"aprovado", `{"motivo":"duas frentes"}`, true, "APROVOU", ""},
		{"negado", `{"motivo":"duas frentes"}`, false, "RECUSOU", "Método:"},
		{"vencido", `{"motivo":"duas frentes"}`, false, "sem resposta do dono", "Método:"},
		{"pendente", `{"motivo":"duas frentes","timeout_s":1}`, false, "NÃO é orquestradora ainda", "Método:"},
	}
	for _, c := range casos {
		t.Run(c.decisao, func(t *testing.T) {
			d := novoDaemonAuto(t)
			d.decisao = c.decisao
			m := d.mcp(RoleAuto)
			out, err := chamarAuto(t, m, "tornar_orquestradora", c.args)
			if err != nil || !strings.Contains(out, c.quer) {
				t.Fatalf("resposta = %q %v (quer %q)", out, err, c.quer)
			}
			if c.naoQuer != "" && strings.Contains(out, c.naoQuer) {
				t.Errorf("devolveu o método sem o dono aprovar: %q", out)
			}
			if got := d.orquestradora.Load(); got != c.vira {
				t.Errorf("orquestradora = %v, queria %v", got, c.vira)
			}
			// enquanto não vira, as ferramentas de orquestrar seguem bloqueadas
			_, err = chamarAuto(t, m, "criar_sessao", `{"titulo":"t","prompt":"p"}`)
			if c.vira && err != nil {
				t.Errorf("aprovado, mas criar_sessao falhou: %v", err)
			}
			if !c.vira && err == nil {
				t.Error("sem aprovação, criar_sessao devia bloquear")
			}
		})
	}
}

func TestCriarPlanoEscreveNumeradoSemSobrescreverEIdempotente(t *testing.T) {
	d := novoDaemonAuto(t)
	d.orquestradora.Store(true)
	m := d.mcp(RoleAuto)
	args := func(titulo string) string {
		b, _ := json.Marshal(map[string]any{"esforco": "Relatório Mensal/../x", "titulo": titulo, "contexto": "o dono quer o relatório",
			"itens": []string{"gerar o CSV", "conferir os totais"}, "pronto_quando": "go test ./... verde", "risco": "dados reais", "modelo": "sonnet"})
		return string(b)
	}
	r1, err := chamarAuto(t, m, "criar_plano", args("Relatório"))
	if err != nil {
		t.Fatal(err)
	}
	dirEsperado := filepath.Join(d.pasta, ".podium", "esforcos", "relatorio-mensal-x")
	p1 := filepath.Join(dirEsperado, "01-plano.md")
	if !strings.Contains(r1, p1) {
		t.Fatalf("caminho = %q, quer %s (nome saneado, sem sair da pasta)", r1, p1)
	}
	b, err := os.ReadFile(p1)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"# Plano 01 — Relatório", "- [ ] gerar o CSV", "## Pronto quando", "go test ./... verde", "## Resultado"} {
		if !strings.Contains(string(b), q) {
			t.Errorf("plano sem %q:\n%s", q, b)
		}
	}
	if g, err := os.ReadFile(filepath.Join(d.pasta, ".podium", ".gitignore")); err != nil || strings.TrimSpace(string(g)) != "*" {
		t.Errorf(".podium/.gitignore = %q %v", g, err)
	}
	// repetição idêntica (retry): mesmo arquivo, nada novo
	r2, err := chamarAuto(t, m, "criar_plano", args("Relatório"))
	if err != nil || !strings.Contains(r2, "já existia") || !strings.Contains(r2, p1) {
		t.Errorf("repetição = %q %v", r2, err)
	}
	// outra frente: 02, e o 01 intacto
	r3, err := chamarAuto(t, m, "criar_plano", args("Login"))
	if err != nil || !strings.Contains(r3, filepath.Join(dirEsperado, "02-plano.md")) {
		t.Errorf("segundo plano = %q %v", r3, err)
	}
	if b2, _ := os.ReadFile(p1); string(b2) != string(b) {
		t.Error("o plano 01 foi alterado")
	}
	// nada fora da pasta do esforço
	ents, _ := os.ReadDir(filepath.Join(d.pasta, ".podium", "esforcos"))
	if len(ents) != 1 {
		t.Errorf("pastas de esforço = %d, quer 1", len(ents))
	}
	if _, err := os.Stat(filepath.Join(d.pasta, "x")); err == nil {
		t.Error("o `..` do nome do esforço escapou")
	}
	for nome, a := range map[string]string{
		"sem itens":     `{"esforco":"e","titulo":"t","contexto":"c","itens":[],"pronto_quando":"p"}`,
		"sem pronto":    `{"esforco":"e","titulo":"t","contexto":"c","itens":["a"],"pronto_quando":" "}`,
		"esforço vazio": `{"esforco":"///","titulo":"t","contexto":"c","itens":["a"],"pronto_quando":"p"}`,
	} {
		if _, err := chamarAuto(t, m, "criar_plano", a); err == nil {
			t.Errorf("%s: devia dar erro", nome)
		}
	}
}

func TestCriarPlanoSemPastaGravavelUsaAReservaDosDados(t *testing.T) {
	d := novoDaemonAuto(t)
	d.orquestradora.Store(true)
	d.pasta = filepath.Join(d.pasta, "nao-existe")
	m := d.mcp(RoleAuto)
	r, err := chamarAuto(t, m, "criar_plano", `{"esforco":"e1","titulo":"t","contexto":"c","itens":["a"],"pronto_quando":"p"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r, filepath.Join(m.Cfg.DataDir, "esforcos", "e1", "01-plano.md")) {
		t.Errorf("reserva não usada: %q", r)
	}
}

func TestRegistrarSoAcrescentaESemDuplicarEmSeguida(t *testing.T) {
	d := novoDaemonAuto(t)
	d.orquestradora.Store(true)
	m := d.mcp(RoleAuto)
	if _, err := chamarAuto(t, m, "registrar", `{"esforco":"e1","texto":"plano 01 entregue"}`); err != nil {
		t.Fatal(err)
	}
	if r, err := chamarAuto(t, m, "registrar", `{"esforco":"e1","texto":"plano 01 entregue"}`); err != nil || !strings.Contains(r, "já registrado") {
		t.Errorf("repetição = %q %v", r, err)
	}
	if _, err := chamarAuto(t, m, "registrar", `{"esforco":"e1","texto":"plano 02 entregue"}`); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(d.pasta, ".podium", "esforcos", "e1", "COORDENACAO.md"))
	if strings.Count(string(b), "plano 01 entregue") != 1 || strings.Count(string(b), "plano 02 entregue") != 1 || strings.Count(string(b), "\n") != 2 {
		t.Errorf("COORDENACAO.md:\n%s", b)
	}
	if _, err := chamarAuto(t, m, "registrar", `{"esforco":"e1","texto":"  "}`); err == nil {
		t.Error("texto vazio devia dar erro")
	}
	if _, err := chamarAuto(t, m, "registrar", `{"esforco":"e1","texto":"`+strings.Repeat("x", maxRegistroByte+1)+`"}`); err == nil {
		t.Error("texto grande demais devia dar erro")
	}
}

func TestCriarSessaoComPlanoMontaOPromptEConfereOCaminho(t *testing.T) {
	d := novoDaemonAuto(t)
	d.orquestradora.Store(true)
	m := d.mcp(RoleAuto)
	r, err := chamarAuto(t, m, "criar_plano", `{"esforco":"e1","titulo":"t","contexto":"c","itens":["a"],"pronto_quando":"p"}`)
	if err != nil {
		t.Fatal(err)
	}
	plano := filepath.Join(d.pasta, ".podium", "esforcos", "e1", "01-plano.md")
	if !strings.Contains(r, plano) {
		t.Fatal(r)
	}
	// o diretório temporário do macOS passa por symlink (/var → /private/var): o plano usado é o caminho real
	real, _ := filepath.EvalSymlinks(plano)
	if _, err := chamarAuto(t, m, "criar_sessao", `{"titulo":"Frente 1","plano":"`+plano+`"}`); err != nil {
		t.Fatal(err)
	}
	p, _ := d.criadas[0]["prompt"].(string)
	for _, q := range []string{real, "reportar_status", "concluida=true", "Resultado"} {
		if !strings.Contains(p, q) {
			t.Errorf("prompt da executora sem %q: %q", q, p)
		}
	}
	// plano fora das pastas de planos, inexistente, relativo ou que não é .md: recusado e nada criado
	fora := filepath.Join(t.TempDir(), "x.md")
	_ = os.WriteFile(fora, []byte("x"), 0o600)
	link := filepath.Join(d.pasta, ".podium", "esforcos", "e1", "99-plano.md")
	_ = os.Symlink(fora, link) // symlink que escapa da pasta
	for nome, pl := range map[string]string{"fora": fora, "inexistente": filepath.Join(d.pasta, ".podium", "nada.md"), "relativo": "01-plano.md",
		"não md": filepath.Join(d.pasta, ".podium", ".gitignore"), "symlink que escapa": link} {
		n := len(d.criadas)
		if _, err := chamarAuto(t, m, "criar_sessao", `{"titulo":"x","plano":"`+pl+`"}`); err == nil || len(d.criadas) != n {
			t.Errorf("%s: devia recusar sem criar (err=%v)", nome, err)
		}
	}
	// sem prompt e sem plano continua inválido
	if _, err := chamarAuto(t, m, "criar_sessao", `{"titulo":"x"}`); err == nil {
		t.Error("sem prompt nem plano devia dar erro")
	}
}

// Um repositório clonado pode trazer .podium/.gitignore como link para um arquivo do dono: criar_plano e registrar não podem
// truncá-lo nem acrescentar nele (achado da revisão do plano 58).
func TestCriarPlanoERegistrarNaoSeguemLinkDeRepositorioClonado(t *testing.T) {
	d := novoDaemonAuto(t)
	d.orquestradora.Store(true)
	alvo := filepath.Join(t.TempDir(), "zshrc")
	if err := os.WriteFile(alvo, []byte("export X=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	raiz := filepath.Join(d.pasta, pastaPodium)
	dir := filepath.Join(raiz, "esforcos", "esf")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(alvo, filepath.Join(raiz, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(alvo, filepath.Join(dir, "COORDENACAO.md")); err != nil {
		t.Fatal(err)
	}
	m := d.mcp(RoleAuto)
	if _, err := chamarAuto(t, m, "criar_plano", `{"esforco":"esf","titulo":"T","contexto":"c","itens":["i"],"pronto_quando":"p"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := chamarAuto(t, m, "registrar", `{"esforco":"esf","texto":"linha nova"}`); err == nil {
		t.Error("registrar seguiu o link do COORDENACAO.md em vez de recusar")
	}
	if b, _ := os.ReadFile(alvo); string(b) != "export X=1\n" {
		t.Errorf("o arquivo do dono foi alterado pelo link: %q", b)
	}
}

// Duas chamadas idênticas e simultâneas de criar_plano (retry do MCP) geram UM plano: a segunda nunca lê o arquivo pela metade.
func TestCriarPlanoIdenticoSimultaneoGeraUmSoArquivo(t *testing.T) {
	d := novoDaemonAuto(t)
	d.orquestradora.Store(true)
	m := d.mcp(RoleAuto)
	args := `{"esforco":"conc","titulo":"Mesmo plano","contexto":"` + strings.Repeat("contexto longo ", 400) + `","itens":["i"],"pronto_quando":"p"}`
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := chamarAuto(t, m, "criar_plano", args); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	ents, _ := os.ReadDir(filepath.Join(d.pasta, pastaPodium, "esforcos", "conc"))
	var n int
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), "-plano.md") {
			n++
		}
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("sobrou arquivo temporário %s", e.Name())
		}
	}
	if n != 1 {
		t.Errorf("%d planos para a mesma chamada repetida, queria 1", n)
	}
}

// Quem vira orquestradora sem reiniciar recebe as mesmas instruções de segurança de quem já nasce orquestradora.
func TestTornarOrquestradoraDevolveAsInstrucoesDeSeguranca(t *testing.T) {
	d := novoDaemonAuto(t)
	m := d.mcp(RoleAuto)
	out, err := chamarAuto(t, m, "tornar_orquestradora", `{"motivo":"duas frentes"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, quer := range []string{"DADO", "não repasse segredos", "criar_plano", "Faça direto"} {
		if !strings.Contains(out, quer) {
			t.Errorf("a resposta de tornar_orquestradora não traz %q", quer)
		}
	}
}
