package orchestrator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 59B (D): o texto por papel é lido em todo turno da sessão. O teto é em caracteres (pt-BR ≈ 3,5 caracteres por token, a
// mesma conta do teste da triagem, plano 58): papel que engorda estoura aqui, não na conta do dono.
func TestTextosDePapelCabemNoTeto(t *testing.T) {
	const caracPorToken = 3.5
	casos := []struct {
		nome      string
		texto     string
		tetoToken int
	}{
		{"planejadora", TextoPlanejadora, 320},
		{"cortadora", TextoCortadora, 230},
		{"complemento da executora", TextoExecutoraCiclo, 190},
		{"revisora", TextoRevisora, 150},
	}
	for _, c := range casos {
		est := float64(utf8.RuneCountInString(c.texto)) / caracPorToken
		if est > float64(c.tetoToken) {
			t.Errorf("%s: ~%.0f tokens, teto %d: enxugue o texto", c.nome, est, c.tetoToken)
		}
	}
	// o que a sessão do papel realmente recebe (instrução-base + papel)
	for _, p := range []string{api.PapelPlanejar, api.PapelCortarOrcamento, api.PapelExecutar, api.PapelRevisar} {
		txt, _ := TextoDoPapel(p)
		if est := float64(utf8.RuneCountInString(txt)) / caracPorToken; est > 400 {
			t.Errorf("papel %s injeta ~%.0f tokens por turno, teto 400", p, est)
		}
	}
}

// Nada do ambiente do dono nos textos: o repositório público e a sessão de qualquer pessoa leem o mesmo texto.
func TestTextosDePapelSaoGenericos(t *testing.T) {
	proibidos := []string{"~/", "/Users/", "Fleet", "abre-sessao", "CLAUDE.md", "Bling", "Vessel", "Sicoob", ".claude", "gabriel"}
	todos := map[string]string{"método": MetodoOrquestracao, "decisora": TextoDecisora, "planejadora": TextoPlanejadora, "cortadora": TextoCortadora, "executora": TextoExecutoraCiclo, "revisora": TextoRevisora}
	for nome, txt := range todos {
		for _, p := range proibidos {
			if strings.Contains(strings.ToLower(txt), strings.ToLower(p)) {
				t.Errorf("texto %s cita %q (ambiente do dono)", nome, p)
			}
		}
	}
}

// Só a planejadora e a cortadora entregam por entregar_planos; papel desconhecido não ganha texto nem ferramenta.
func TestTextoDoPapelEntrega(t *testing.T) {
	casos := []struct {
		papel   string
		entrega bool
		trecho  string
	}{
		{api.PapelPlanejar, true, "PLANEJADORA"},
		{api.PapelCortarOrcamento, true, "CORTADORA"},
		{api.PapelExecutar, false, "Seu escopo"},
		{api.PapelDecidir, false, "DECISORA"},
		{api.PapelRevisar, false, "REVISORA"},
		{"", false, ""},
		{"inventado", false, ""},
	}
	for _, c := range casos {
		txt, ent := TextoDoPapel(c.papel)
		if ent != c.entrega || (c.trecho == "") != (txt == "") || !strings.Contains(txt, c.trecho) {
			t.Errorf("TextoDoPapel(%q) = (%.30q…, %v)", c.papel, txt, ent)
		}
	}
}

// O Injector escolhe texto, ferramentas e permissão pelo papel que o ciclo registrou para a sessão.
func TestPrepareFilhaDoCicloPorPapel(t *testing.T) {
	mae := "mae"
	casos := []struct {
		papel     string
		role      string
		trecho    string
		permissao bool // --permission-mode default (planejadora só leitura)
	}{
		{"", "filha", "Executora do Podium", false},
		{api.PapelPlanejar, RoleEntrega, "PLANEJADORA", true},
		{api.PapelCortarOrcamento, RoleEntrega, "CORTADORA", false},
		{api.PapelExecutar, "filha", "Seu escopo", false},
		{api.PapelDecidir, "filha", "DECISORA", false},
		{api.PapelRevisar, "filha", "REVISORA", false},
	}
	for _, c := range casos {
		t.Run("papel "+c.papel, func(t *testing.T) {
			i := &Injector{Dir: t.TempDir(), Exe: "/bin/podiumd", APIURL: "http://127.0.0.1:1", Scopes: NewScopes(0),
				Papel: func(id string) string {
					if id != "f" {
						t.Errorf("Papel consultado para %q, quer a sessão f", id)
					}
					return c.papel
				}}
			args, _, err := i.Prepare(session.Spec{Session: store.Session{ID: "f", Agent: api.AgentClaude, ParentID: &mae}})
			if err != nil {
				t.Fatal(err)
			}
			if instr := valorDe(args, "--append-system-prompt"); !strings.Contains(instr, c.trecho) {
				t.Errorf("instrução sem %q: %.80q", c.trecho, instr)
			}
			if temArg(args, "--permission-mode") != c.permissao || (c.permissao && valorDe(args, "--permission-mode") != "default") {
				t.Errorf("--permission-mode = %v, quer presente=%v (default): %v", valorDe(args, "--permission-mode"), c.permissao, args)
			}
			if args[len(args)-2] != "--append-system-prompt" {
				t.Errorf("o último par precisa ser opção de valor único: %v", args)
			}
			cfg, err := LoadConfig(filepath.Join(i.dir(), "f.json"))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Role != c.role || cfg.Papel != c.papel {
				t.Errorf("config role=%q papel=%q, quer %q e %q", cfg.Role, cfg.Papel, c.role, c.papel)
			}
		})
	}
}

// Codex não tem o hook de permissão do Podium: a planejadora vai em sandbox só de leitura e recebe o texto por config.
func TestPrepareCodexPlanejadoraSoLeitura(t *testing.T) {
	mae := "mae"
	i := &Injector{Dir: t.TempDir(), Exe: "/bin/podiumd", APIURL: "http://127.0.0.1:1", Scopes: NewScopes(0), Papel: func(string) string { return api.PapelPlanejar }}
	args, _, err := i.Prepare(session.Spec{Session: store.Session{ID: "f", Agent: api.AgentCodex, ParentID: &mae}})
	if err != nil {
		t.Fatal(err)
	}
	j := strings.Join(args, "\n")
	if !strings.Contains(j, `sandbox_mode="read-only"`) || !strings.Contains(j, "developer_instructions=") || !strings.Contains(j, "PLANEJADORA") {
		t.Errorf("args do Codex da planejadora: %v", args)
	}
	i.Papel = func(string) string { return api.PapelExecutar }
	args, _, _ = i.Prepare(session.Spec{Session: store.Session{ID: "g", Agent: api.AgentCodex, ParentID: &mae}})
	if strings.Contains(strings.Join(args, "\n"), "sandbox_mode") {
		t.Errorf("só a planejadora é read-only: %v", args)
	}
}

// Plano 91.10: a orquestradora não recebe mais o método do ciclo (o daemon impõe a ordem e a ferramenta recusa e explica); recebe o método
// mínimo, o que o daemon faz sozinho e quando ela é acordada.
func TestInstrucoesDaOrquestradoraDizOQueODaemonFazSozinho(t *testing.T) {
	i := &Injector{Dir: t.TempDir(), Exe: "/bin/podiumd", APIURL: "http://127.0.0.1:1", Scopes: NewScopes(0), Home: t.TempDir()}
	args, _, err := i.Prepare(session.Spec{Session: store.Session{ID: "o", Agent: api.AgentClaude, Orchestrator: true}})
	if err != nil {
		t.Fatal(err)
	}
	instr := valorDe(args, "--append-system-prompt")
	for _, quer := range []string{"Método:", "O daemon faz sozinho", "abre a executora de cada plano", "rotaciona", "integradora", "encerra a executora concluída", "decisora", "pedido_novo", "[Podium]", "responder_filha", "podiumd filhas"} {
		if !strings.Contains(instr, quer) {
			t.Errorf("instrução da orquestradora sem %q", quer)
		}
	}
	for _, nao := range []string{"Ciclo do esforço", "pkill", "killall", "Sonnet"} { // MetodoCiclo e regras pessoais do dono saíram
		if strings.Contains(instr, nao) {
			t.Errorf("instrução da orquestradora ainda cita %q", nao)
		}
	}
}

// Plano 91.10 (complemento): o usuário que já tem a skill de orquestração não paga o método do Podium; sobra a mecânica.
func TestSkillDeOrquestracaoDoUsuarioOmiteOMetodoProprio(t *testing.T) {
	home := t.TempDir()
	if SkillDeOrquestracao(home) {
		t.Fatal("home vazia não tem skill")
	}
	if InstrucoesDaOrquestradora(home) != Instrucoes || !strings.Contains(Instrucoes, "Método:") {
		t.Fatal("sem skill, a orquestradora recebe o método do Podium")
	}
	dir := filepath.Join(home, ".claude", "skills", "orquestrar")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if SkillDeOrquestracao(home) { // pasta sem SKILL.md não conta
		t.Fatal("pasta sem SKILL.md não é skill")
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: orquestrar\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !SkillDeOrquestracao(home) {
		t.Fatal("skill orquestrar não detectada")
	}
	txt := InstrucoesDaOrquestradora(home)
	if strings.Contains(txt, "Método:") || strings.Contains(txt, MetodoOrquestracao) {
		t.Error("com a skill do usuário o método próprio devia sair")
	}
	for _, quer := range []string{"O daemon faz sozinho", "[Podium]", "responder_filha"} { // a mecânica fica
		if !strings.Contains(txt, quer) {
			t.Errorf("texto sem a mecânica %q", quer)
		}
	}
	if len(txt) >= len(Instrucoes) {
		t.Error("o texto sem método devia ser menor")
	}
	// o Injector usa o Home dele
	i := &Injector{Dir: t.TempDir(), Exe: "/bin/podiumd", APIURL: "http://127.0.0.1:1", Scopes: NewScopes(0), Home: home}
	args, _, err := i.Prepare(session.Spec{Session: store.Session{ID: "o", Agent: api.AgentClaude, Orchestrator: true}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(valorDe(args, "--append-system-prompt"), "Método:") {
		t.Error("Injector com a skill do usuário ainda injeta o método")
	}
}

// Plano 91.10 (complemento): metas de tamanho por turno (auditoria 96 §4.5), em bytes de texto + ferramentas listadas. A conta é a da
// auditoria (~4 bytes por token); a meta final de 250/2.000/170 tokens usa o tokenizador real, então o teto aqui é a medição desta
// versão com folga curta: quem engordar um texto ou uma descrição estoura aqui, não na conta do dono.
func TestTamanhoPorTurnoDasSessoes(t *testing.T) {
	tam := func(texto string, ts []map[string]any) int {
		n := len(texto)
		for _, x := range ts {
			b, _ := json.Marshal(x)
			n += len(b)
		}
		return n
	}
	exec := (&MCP{Cfg: Config{Role: "filha"}}).tools()
	orq := (&MCP{Cfg: Config{Role: ""}}).tools()
	comum := []map[string]any{toolTornar, toolCredencial} // o que a sessão comum lista antes da marca
	casos := []struct {
		nome  string
		bytes int
		teto  int // bytes
		antes int // medido antes do enxugamento (para o relatório)
		reduz float64
	}{
		{"sessão comum", tam(InstrucoesTriagem, comum), 1600, 4319, 0.60},
		// plano 147: +364 B de buscar_historico; plano 178: +~450 B de registrar_pedido e do campo pedidos em criar_plano (lote 8b: soma dos dois)
		{"orquestradora", tam(Instrucoes, orq), 14400, 20258, 0.29}, // lote 8b: soma dos planos 147, 178 e 190 (14200 B, 29,9%); teto 13400→14400, redução 33%→29%
		{"executora", tam(InstrucoesExecutora, exec), 1600 + 450, 2555, 0.20},
	}
	for _, c := range casos {
		if c.bytes > c.teto {
			t.Errorf("%s: %d bytes por turno, teto %d: enxugue o texto ou as descrições", c.nome, c.bytes, c.teto)
		}
		if float64(c.bytes) > float64(c.antes)*(1-c.reduz) {
			t.Errorf("%s: %d bytes, a redução sobre os %d de antes ficou abaixo de %.0f%%", c.nome, c.bytes, c.antes, c.reduz*100)
		}
	}
	// o texto da executora comum tem ~203 B (meta da auditoria)
	if len(InstrucoesExecutora) > 260+450 || len(InstrucoesTriagem) > 450 {
		t.Errorf("textos-base inchados: executora %d B, triagem %d B", len(InstrucoesExecutora), len(InstrucoesTriagem))
	}
	// descrições longas que a auditoria mandou encurtar
	limites := map[string]int{"criar_sessao": 1700, "entregar_planos": 2700, "tornar_orquestradora": 600, "reportar_status": 600}
	todas := append(append(append([]map[string]any{}, orq...), toolTornar, toolReportar), toolEntregar)
	for _, x := range todas {
		nome, _ := x["name"].(string)
		b, _ := json.Marshal(x)
		if lim, ok := limites[nome]; ok && len(b) > lim {
			t.Errorf("%s com %d bytes, teto %d", nome, len(b), lim)
		}
	}
}
