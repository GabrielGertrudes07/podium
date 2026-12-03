package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/conectores"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

const (
	nomeLoja   = "claude.ai LOJA MCP"
	nomeBanco  = "banco"
	nomeGithub = "github"
)

// dumpBanco devolve TODO texto de TODAS as tabelas do mesa.db: o que um backup do banco levaria.
func dumpBanco(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var tabelas []string
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		tabelas = append(tabelas, n)
	}
	rows.Close()
	var sb strings.Builder
	for _, tb := range tabelas {
		r, err := db.Query("SELECT * FROM " + tb)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := r.Columns()
		for r.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := r.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			for _, v := range vals {
				fmt.Fprintf(&sb, "%s|%v\n", tb, v)
			}
		}
		r.Close()
	}
	return sb.String()
}

func nomesLigados(t *testing.T, m *Manager, id string) []string {
	t.Helper()
	ls, err := m.st.ConectoresLigados(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, c := range ls {
		out = append(out, c.Nome)
	}
	sort.Strings(out)
	return out
}

// Defeito nomeado (revisão do #163, item 1): o comando do stdio (`npx banco --token SEGREDO-ARG`) e a URL do remoto (`?key=SEGREDO-URL`)
// iam para session_connector.alvo e para os backups. Agora o banco guarda só o hash do remoto e nada do stdio; a URL volta pela
// descoberta na hora de abrir a sessão. Nada disso aparece no banco inteiro, na lista da API, na sessão nem nos eventos.
func TestConectorNaoGravaComandoNemUrlNoBancoNemNaAPI(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, sid := novaChat(t)
	for _, nome := range []string{nomeLoja, nomeBanco, nomeGithub} {
		if _, err := m.SetConector(ctx, sid, idDe(t, m, sid, nome), true); err != nil {
			t.Fatalf("ligar %s: %v", nome, err)
		}
	}
	segredos := []string{"SEGREDO-URL", "SEGREDO-ARG", "mcp.loja.example", "api.github.example", "npx"}

	dump := dumpBanco(t, m.st.DB())
	for _, s := range segredos {
		if strings.Contains(dump, s) {
			t.Errorf("%q chegou ao banco", s)
		}
	}
	ls, _, _ := m.Conectores(ctx, sid)
	sess, _ := m.Get(ctx, sid)
	evs, _ := m.st.Events(ctx, sid)
	api1, _ := json.Marshal(map[string]any{"lista": ls, "sessao": sess, "eventos": evs})
	for _, s := range segredos {
		if strings.Contains(string(api1), s) {
			t.Errorf("%q chegou à API/eventos: %s", s, api1)
		}
	}

	hex16 := regexp.MustCompile(`^[0-9a-f]{16}$`)
	gravados, _ := m.st.ConectoresLigados(ctx, sid)
	for _, c := range gravados {
		switch c.Tipo {
		case conectores.TipoStdio:
			if c.Ref != "" {
				t.Errorf("stdio %s guardou %q: não pode guardar nem resumo do comando", c.Nome, c.Ref)
			}
		default:
			if !hex16.MatchString(c.Ref) {
				t.Errorf("remoto %s guardou %q, quer 16 hex de hash", c.Nome, c.Ref)
			}
		}
	}
	// o banco recusa uma URL ou comando na coluna (defesa em profundidade, não só o código do daemon)
	for _, ruim := range []string{"https://x/mcp?key=SEGREDO", "npx banco --token SEGREDO", "ABCDEF0123456789", "0123"} {
		if _, err := m.st.DB().Exec(`UPDATE session_connector SET alvo=? WHERE session_id=?`, ruim, sid); err == nil {
			t.Errorf("o banco aceitou alvo %q", ruim)
		}
	}

	// o launcher recebe a URL do remoto resolvida agora, e do stdio só o nome
	regras, err := m.RegrasConectores(sid)
	if err != nil {
		t.Fatal(err)
	}
	por := map[string]conectores.Regra{}
	for _, r := range regras {
		por[r.Nome] = r
	}
	if len(regras) != 3 || por[nomeLoja].Alvo != "https://mcp.loja.example/mcp?key=SEGREDO-URL" || por[nomeGithub].Alvo != "https://api.github.example/mcp" || por[nomeBanco].Alvo != "" {
		t.Errorf("regras = %+v", regras)
	}
}

// Falha fechada: remoto cujo endereço mudou desde que o dono o ligou, ou que sumiu da conta, NÃO entra na lista de permitidos e o motivo
// fica na linha do tempo. Stdio não depende da descoberta.
func TestRegrasConectoresRemotoMudadoOuSumidoNaoEntra(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var lista atomic.Value
	lista.Store(listaFalsa)
	m, dir := newChatMgr(t, func(o *Options) {
		comConectores(o)
		o.Conectores.Descobridor = &conectores.Descobridor{Rodar: func(context.Context, string, string) ([]byte, error) { return []byte(lista.Load().(string)), nil }}
	})
	r := chatReq(dir)
	r.Model = "claude-opus-5-5"
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, nome := range []string{nomeLoja, nomeBanco} {
		if _, err := m.SetConector(ctx, s.ID, idDe(t, m, s.ID, nome), true); err != nil {
			t.Fatal(err)
		}
	}
	casos := []struct {
		nome   string
		lista  string
		quer   []string
		motivo string
	}{
		{"igual: entram os dois", listaFalsa, []string{nomeBanco, nomeLoja}, ""},
		{"endereço do remoto mudou", strings.Replace(listaFalsa, "key=SEGREDO-URL", "key=OUTRA", 1), []string{nomeBanco}, "endereço"},
		{"remoto sumiu da conta", "banco: npx banco --token SEGREDO-ARG - ✔ Connected\n", []string{nomeBanco}, "não aparece mais"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			lista.Store(c.lista)
			m.opt.Conectores.Descobridor.InvalidarTudo()
			antes, _ := m.st.Events(ctx, s.ID)
			regras, err := m.RegrasConectores(s.ID)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, r := range regras {
				got = append(got, r.Nome)
			}
			sort.Strings(got)
			if strings.Join(got, ",") != strings.Join(c.quer, ",") {
				t.Errorf("regras = %v, quer %v", got, c.quer)
			}
			depois, _ := m.st.Events(ctx, s.ID)
			achou := false
			for _, e := range depois[len(antes):] {
				if e.Type == "connector_skipped" && c.motivo != "" && strings.Contains(e.Data, c.motivo) {
					achou = true
				}
				if strings.Contains(e.Data, "SEGREDO") || strings.Contains(e.Data, "OUTRA") {
					t.Errorf("evento com segredo: %s", e.Data)
				}
			}
			if c.motivo != "" && !achou {
				t.Errorf("faltou o evento connector_skipped com %q: %+v", c.motivo, depois[len(antes):])
			}
		})
	}
}

// Defeito nomeado (revisão do #163, item 2): a executora nascia SEM nenhum conector; um plano que dependesse de Loja falhava na filha
// sem aviso e o dono teria de ligar filha por filha. Decisão: herda os ligados da mãe no instante da criação; `conectores` soma outros.
func TestCriarFilhaHerdaConectoresDaMaeEAceitaExplicitos(t *testing.T) {
	t.Parallel()
	casos := []struct {
		nome      string
		daMae     []string
		explicito []string
		agente    string
		semHerdar bool
		quer      []string
		erro      string
	}{
		{nome: "mãe sem conectores, filha sem conectores"},
		{nome: "herda os ligados da mãe", daMae: []string{nomeLoja, nomeGithub}, quer: []string{nomeLoja, nomeGithub}},
		{nome: "explícito soma ao herdado", daMae: []string{nomeGithub}, explicito: []string{nomeBanco}, quer: []string{nomeBanco, nomeGithub}},
		{nome: "explícito igual ao herdado não duplica", daMae: []string{nomeGithub}, explicito: []string{nomeGithub}, quer: []string{nomeGithub}},
		{nome: "explícito sem herança", explicito: []string{nomeLoja}, quer: []string{nomeLoja}},
		{nome: "o podium no explícito é ignorado (sempre vem)", explicito: []string{"podium", nomeBanco}, quer: []string{nomeBanco}},
		{nome: "nome desconhecido recusa a criação", explicito: []string{"nao-existe"}, erro: "nao-existe"},
		{nome: "um desconhecido no meio recusa tudo", daMae: []string{nomeGithub}, explicito: []string{nomeBanco, "nao-existe"}, erro: "nao-existe"},
		{nome: "Codex não tem conectores por sessão", agente: api.AgentCodex, explicito: []string{nomeBanco}, erro: "Codex"},
		{nome: "sessão automática (revisora) não herda", daMae: []string{nomeLoja}, semHerdar: true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ctx := context.Background()
			m, dir := newChatMgr(t, comConectores)
			rm := chatReq(dir)
			rm.Model, rm.Orchestrator = "claude-opus-5-5", true
			mae, _, err := m.Create(ctx, rm, "", "")
			if err != nil {
				t.Fatal(err)
			}
			for _, nome := range c.daMae {
				if _, err := m.SetConector(ctx, mae.ID, idDe(t, m, mae.ID, nome), true); err != nil {
					t.Fatal(err)
				}
			}
			antes, _ := m.st.ListSessions(ctx)
			rf := chatReq(dir)
			rf.Model, rf.ParentID, rf.Conectores, rf.SemHerdarConectores = "claude-opus-5-5", &mae.ID, c.explicito, c.semHerdar
			if c.agente != "" {
				rf.Agent, rf.Mode = c.agente, ""
			}
			filha, _, err := m.Create(ctx, rf, "", "")
			if c.erro != "" {
				var inv *InvalidError
				if !errors.As(err, &inv) || !strings.Contains(err.Error(), c.erro) {
					t.Fatalf("erro = %v, quer InvalidError com %q", err, c.erro)
				}
				if depois, _ := m.st.ListSessions(ctx); len(depois) != len(antes) {
					t.Errorf("a criação recusada deixou sessão para trás: %d → %d", len(antes), len(depois))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := nomesLigados(t, m, filha.ID); strings.Join(got, ",") != strings.Join(append([]string{}, c.quer...), ",") {
				t.Errorf("filha nasceu com %v, quer %v", got, c.quer)
			}
			// o que vale é o instante da criação: ligar na mãe depois não muda a filha
			if len(c.daMae) < 3 {
				if _, err := m.SetConector(ctx, mae.ID, idDe(t, m, mae.ID, nomeBanco), true); err != nil && !strings.Contains(err.Error(), "já") {
					t.Fatal(err)
				}
				if got := nomesLigados(t, m, filha.ID); len(got) != len(c.quer) {
					t.Errorf("ligar na mãe depois mudou a filha: %v", got)
				}
			}
			// o launcher abre a filha com as mesmas regras (a URL do remoto vem da descoberta)
			regras, err := m.RegrasConectores(filha.ID)
			if err != nil || len(regras) != len(c.quer) {
				t.Errorf("regras da filha = %+v (%v), quer %d", regras, err, len(c.quer))
			}
		})
	}
}

// Renovar/rotacionar/fork criam sessão nova: herdam da sessão de origem (senão a rotação por teto de contexto apagaria os conectores
// no meio do trabalho), mesmo com mãe diferente ou sem mãe.
func TestSessaoQueRenasceHerdaConectoresDaOrigem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, sid := novaChat(t)
	for _, nome := range []string{nomeLoja, nomeBanco} {
		if _, err := m.SetConector(ctx, sid, idDe(t, m, sid, nome), true); err != nil {
			t.Fatal(err)
		}
	}
	x := mustGet(t, m, sid)
	rr := chatReq(x.Folder)
	rr.Model = "claude-opus-5-5"
	for nome, par := range map[string][2]*string{"renovada": {&sid, nil}, "fork": {nil, &sid}} {
		nova, _, err := m.create(ctx, rr, "", "", par[0], par[1])
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		if got := nomesLigados(t, m, nova.ID); strings.Join(got, ",") != nomeBanco+","+nomeLoja {
			t.Errorf("%s nasceu com %v, quer os dois da origem", nome, got)
		}
	}
	// sem origem, nasce sem conectores (comportamento do plano 25 para sessão nova do dono)
	solta, _, err := m.Create(ctx, rr, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := nomesLigados(t, m, solta.ID); len(got) != 0 {
		t.Errorf("sessão nova do dono nasceu com %v", got)
	}
}

// Nit 3 da revisão do #163: sessão parada por StopBackground (esperando tarefa de fundo) é trabalho; ligar um conector NÃO pode reabrir
// o processo na hora (mataria a tarefa). Vale na próxima parada de verdade.
func TestSetConectorComEsperaDeFundoNaoReabreNaHora(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, dir, jsonl := mgrComTranscript(t, comConectores)
	o := novaOrq(t, m, dir)
	f := filhaTrabalhando(t, m, dir, o.ID)
	anexar(t, jsonl, jUseBash, jResBash, jTexto)
	m.Apply(ctx, f.ID, status.Event{Kind: status.Stop})
	if x := mustGet(t, m, f.ID); x.StoppedReason != StopBackground {
		t.Fatalf("preparo: motivo = %q, quer background", x.StoppedReason)
	}
	vivoAntes := m.liveOf(f.ID)
	out, err := m.SetConector(ctx, f.ID, idDe(t, m, f.ID, nomeGithub), true)
	if err != nil || out.AplicaEm != api.AplicaProximoTurno {
		t.Fatalf("ligar com tarefa de fundo: %+v %v, quer proximo_turno", out, err)
	}
	if m.liveOf(f.ID) != vivoAntes || mustGet(t, m, f.ID).EndedAt != nil {
		t.Error("o processo foi reaberto/encerrado e a tarefa de fundo morreu")
	}
	if got := nomesLigados(t, m, f.ID); len(got) != 1 {
		t.Errorf("a escolha tem que ficar gravada já: %v", got)
	}
}

// Nit 6: comando ou skill do projeto (ou do usuário) com o nome de um interativo embutido não pode ser engolido pelo chat.
func TestChatComandoDoProjetoVenceOInterativoEmbutido(t *testing.T) {
	t.Parallel()
	proj, cfg := t.TempDir(), t.TempDir()
	escrever := func(base, rel string) {
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	escrever(proj, ".claude/commands/status.md")
	escrever(proj, ".claude/skills/memory/SKILL.md")
	escrever(cfg, "commands/plugin.md")
	if err := os.MkdirAll(filepath.Join(proj, ".claude", "commands", "theme.md"), 0o755); err != nil { // diretório não é comando
		t.Fatal(err)
	}
	casos := []struct {
		texto string
		quer  bool
	}{
		{"/status", true}, {"/STATUS", true}, {" /memory ", true}, {"/plugin", true},
		{"/mcp", false}, {"/theme", false}, {"/login", false},
	}
	for _, c := range casos {
		if got := temComandoProprio(c.texto, proj, cfg); got != c.quer {
			t.Errorf("temComandoProprio(%q) = %v, quer %v", c.texto, got, c.quer)
		}
	}
}
