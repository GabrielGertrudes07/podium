package session

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/conectores"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// `claude mcp list` falso, com segredo na URL, no comando e no erro.
const listaFalsa = "claude.ai LOJA MCP: https://mcp.loja.example/mcp?key=SEGREDO-URL - ! Needs authentication\n" +
	"github: https://api.github.example/mcp (HTTP) - ✔ Connected\n" +
	"banco: npx banco --token SEGREDO-ARG - ✘ Failed to connect — HTTP 500 SEGREDO-CORPO\n" +
	"podium: /bin/podium-mcp - ✔ Connected\n"

func comConectores(o *Options) {
	o.ModeloValido = catalogoDeTeste
	o.Conectores = ConectoresOpt{Descobridor: &conectores.Descobridor{Rodar: func(context.Context, string, string) ([]byte, error) { return []byte(listaFalsa), nil }},
		ConfigDir: func(string) string { return filepath.Join(os.TempDir(), "podium-teste-sem-config") }} // não lê o ~/.claude real
}

func idDe(t *testing.T, m *Manager, sid, nome string) string {
	t.Helper()
	ls, _, err := m.Conectores(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ls {
		if c.Nome == nome {
			return c.ID
		}
	}
	t.Fatalf("conector %q não está na lista: %+v", nome, ls)
	return ""
}

func novaChat(t *testing.T) (*Manager, string) {
	t.Helper()
	m, dir := newChatMgr(t, comConectores)
	r := chatReq(dir)
	r.Model = "claude-opus-5-5"
	s, _, err := m.Create(context.Background(), r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return m, s.ID
}

func TestConectoresListaTudoDesligadoSemPodiumESemSegredo(t *testing.T) {
	t.Parallel()
	m, sid := novaChat(t)
	ls, aviso, err := m.Conectores(context.Background(), sid)
	if err != nil || aviso != "" {
		t.Fatalf("%v %q", err, aviso)
	}
	nomes := map[string]api.Conector{}
	for _, c := range ls {
		nomes[c.Nome] = c
		if c.Ligado {
			t.Errorf("%s nasceu ligado", c.Nome)
		}
	}
	if len(ls) != 3 || nomes["podium"].ID != "" {
		t.Fatalf("lista (sem o podium): %+v", ls)
	}
	if c := nomes["claude.ai LOJA MCP"]; c.Origem != api.ConectorOrigemClaudeAI || c.Estado != api.ConectorPrecisaLogin {
		t.Errorf("loja: %+v", c)
	}
	b, _ := json.Marshal(ls)
	for _, seg := range []string{"SEGREDO-URL", "SEGREDO-ARG", "SEGREDO-CORPO", "mcp.loja.example", "npx"} {
		if strings.Contains(string(b), seg) {
			t.Errorf("%q vazou na resposta da API: %s", seg, b)
		}
	}
}

func TestSetConectorComSessaoParadaReabreComResumeEEhIdempotente(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, sid := novaChat(t)
	id := idDe(t, m, sid, "claude.ai LOJA MCP")
	antes := len(chatSpecs(m))

	out, err := m.SetConector(ctx, sid, id, true)
	if err != nil || out.AplicaEm != api.AplicaAgora {
		t.Fatalf("ligar parada: %+v %v", out, err)
	}
	if n := len(chatSpecs(m)); n != antes+1 {
		t.Fatalf("lançamentos = %d, quer %d (reabriu uma vez)", n, antes+1)
	}
	regras, _ := m.RegrasConectores(sid)
	if len(regras) != 1 || regras[0].Nome != "claude.ai LOJA MCP" || regras[0].Tipo != conectores.TipoRemoto || regras[0].Alvo != "https://mcp.loja.example/mcp?key=SEGREDO-URL" {
		t.Fatalf("regras que o launcher recebe: %+v", regras)
	}
	if ls, _, _ := m.Conectores(ctx, sid); !ls[0].Ligado && !ls[1].Ligado && !ls[2].Ligado {
		t.Error("a lista não mostra o conector ligado")
	}
	if _, err := m.SetConector(ctx, sid, id, true); err != nil || len(chatSpecs(m)) != antes+1 {
		t.Fatalf("ligar de novo reabriu (%d lançamentos) ou falhou: %v", len(chatSpecs(m)), err)
	}
	if out, err := m.SetConector(ctx, sid, id, false); err != nil || out.AplicaEm != api.AplicaAgora || len(chatSpecs(m)) != antes+2 {
		t.Fatalf("desligar: %+v %v (%d lançamentos)", out, err, len(chatSpecs(m)))
	}
	if regras, _ := m.RegrasConectores(sid); len(regras) != 0 {
		t.Errorf("desligado: %+v", regras)
	}
	sp := chatSpecs(m)
	if !sp[len(sp)-1].Resume && m.canResume(mustGet(t, m, sid)) {
		t.Error("a reabertura devia usar --resume quando há conversa")
	}
}

func mustGet(t *testing.T, m *Manager, id string) (x store.Session) {
	t.Helper()
	x, err := m.st.GetSession(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// Sessão trabalhando: a troca fica guardada, o turno em andamento NÃO é cortado (nenhum relançamento) e entra uma vez, ao parar.
func TestSetConectorComSessaoAtivaAplicaNoFimDoTurno(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, sid := novaChat(t)
	id := idDe(t, m, sid, "github")
	if _, err := m.ChatSend(ctx, sid, api.ChatMessageRequest{ClientID: "c1", Text: "lento"}); err != nil {
		t.Fatal(err)
	}
	m.Apply(ctx, sid, status.Event{Kind: status.UserPrompt})
	antes := len(chatSpecs(m))
	out, err := m.SetConector(ctx, sid, id, true)
	if err != nil || out.AplicaEm != api.AplicaProximoTurno {
		t.Fatalf("durante o turno: %+v %v", out, err)
	}
	if regras, _ := m.RegrasConectores(sid); len(regras) != 1 {
		t.Fatalf("a escolha tem que ficar gravada já: %+v", regras)
	}
	time.Sleep(150 * time.Millisecond)
	if n := len(chatSpecs(m)); n != antes {
		t.Fatalf("o turno em andamento foi cortado (%d lançamentos, eram %d)", n, antes)
	}
	m.Apply(ctx, sid, status.Event{Kind: status.Stop})
	esperaAte(t, func() bool { return len(chatSpecs(m)) == antes+1 })
	m.Apply(ctx, sid, status.Event{Kind: status.Stop})
	time.Sleep(200 * time.Millisecond)
	if n := len(chatSpecs(m)); n != antes+1 {
		t.Errorf("a troca foi aplicada mais de uma vez (%d lançamentos)", n)
	}
}

func TestSetConectorErros(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, sid := novaChat(t)
	for _, ruim := range []string{"nao-existe-aaaaaa", "../x", "", "A B"} {
		if _, err := m.SetConector(ctx, sid, ruim, true); !errors.Is(err, ErrConectorNaoExiste) {
			t.Errorf("%q: %v, quer ErrConectorNaoExiste", ruim, err)
		}
	}
	if _, err := m.SetConector(ctx, "sessao-que-nao-existe", "usuario-x-000000", true); err == nil {
		t.Error("sessão inexistente devia dar erro")
	}
	// desligar o que nunca foi ligado não relança nada
	id := idDe(t, m, sid, "github")
	antes := len(chatSpecs(m))
	if _, err := m.SetConector(ctx, sid, id, false); err != nil || len(chatSpecs(m)) != antes {
		t.Errorf("desligar o desligado: %v (%d lançamentos)", err, len(chatSpecs(m)))
	}
}

func TestCodexSemConectoresVemVazioComAviso(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, _, _, dir := newMgr(t, "cat", comConectores)
	r := req(dir)
	r.Agent, r.Model = api.AgentCodex, "gpt-6.2-astra"
	s, _, err := m.Create(ctx, r, "", "")
	if err != nil {
		t.Fatal(err)
	}
	ls, aviso, err := m.Conectores(ctx, s.ID)
	if err != nil || len(ls) != 0 || ls == nil || aviso != AvisoCodexSemConectores {
		t.Fatalf("Codex: %v %q %v", ls, aviso, err)
	}
	var inv *InvalidError
	if _, err := m.SetConector(ctx, s.ID, "usuario-x-000000", true); !errors.As(err, &inv) {
		t.Errorf("ligar em Codex: %v", err)
	}
	if sk, err := m.Skills(ctx, s.ID); err != nil || len(sk) != 0 {
		t.Errorf("skills do Codex: %v %v", sk, err)
	}
}

// Conector ligado que sumiu da descoberta (ou a descoberta falhou) continua na lista para o dono poder desligar.
func TestConectorLigadoForaDaDescobertaContinuaNaLista(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	falha := false
	m, dir := newChatMgr(t, func(o *Options) {
		comConectores(o)
		o.Conectores.Descobridor = &conectores.Descobridor{TTL: time.Nanosecond, Rodar: func(context.Context, string, string) ([]byte, error) {
			if falha {
				return nil, errors.New("claude caiu")
			}
			return []byte(listaFalsa), nil
		}}
	})
	r := chatReq(dir)
	r.Model = "claude-opus-5-5"
	s, _, _ := m.Create(ctx, r, "", "")
	id := idDe(t, m, s.ID, "github")
	if _, err := m.SetConector(ctx, s.ID, id, true); err != nil {
		t.Fatal(err)
	}
	m.opt.Conectores.Descobridor.InvalidarTudo()
	falha = true
	ls, _, err := m.Conectores(ctx, s.ID)
	if err != nil || len(ls) != 1 || !ls[0].Ligado || ls[0].ID != id || ls[0].Estado != api.ConectorErro {
		t.Fatalf("lista com a descoberta fora: %+v %v", ls, err)
	}
}

// Plano 25 (complemento): comandos interativos no chat têm resposta do daemon, em pt-BR, sem turno e sem ir ao agente.
func TestComandoLocalCasos(t *testing.T) {
	t.Parallel()
	sim := []string{"/mcp", " /mcp ", "/MCP", "/login", "/logout", "/permissions", "/hooks", "/plugin", "/resume", "/status", "/memory", "/ide", "/theme", "/vim"}
	nao := []string{"/mcp list", "/model", "/compact", "oi /mcp", "mcp", "/", "", "/mcpx", "/depurar-bug"}
	for _, s := range sim {
		if r, ok := ComandoLocal(s); !ok || r == "" || strings.Contains(r, "isn't available") {
			t.Errorf("%q devia ter resposta local: %q %v", s, r, ok)
		}
	}
	for _, s := range nao {
		if _, ok := ComandoLocal(s); ok {
			t.Errorf("%q não devia ser interceptado", s)
		}
	}
	if r, _ := ComandoLocal("/mcp"); !strings.Contains(r, "Conectores") {
		t.Errorf("a resposta do /mcp tem que apontar o menu Conectores: %q", r)
	}
}

func TestChatSendMcpRespondeNaHoraSemTurnoNemAgente(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, sid := novaChat(t)
	back, _, sub, err := m.ChatSubscribe(ctx, sid, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	res, err := m.ChatSend(ctx, sid, api.ChatMessageRequest{ClientID: "m1", Text: "/mcp"})
	if err != nil || res.Duplicate || res.Queued {
		t.Fatalf("%+v %v", res, err)
	}
	e := esperaEvento(t, back, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatMessage && e.Role == "assistant" })
	if !strings.Contains(e.Blocks[0].Text, "Conectores") {
		t.Errorf("resposta: %q", e.Blocks[0].Text)
	}
	if st := statusOf(m, sid); st != api.StatusParada {
		t.Errorf("o comando local abriu turno: status %s", st)
	}
	if res, _ := m.ChatSend(ctx, sid, api.ChatMessageRequest{ClientID: "m1", Text: "/mcp"}); !res.Duplicate {
		t.Error("repetir o client_id devia voltar Duplicate")
	}
	h, _ := m.ChatHistory(ctx, sid)
	n := 0
	for _, e := range h {
		if e.Kind == api.ChatMessage && e.Role == "assistant" {
			n++
		}
		if e.Kind == api.ChatTurnStart {
			t.Error("abriu turno")
		}
	}
	if n != 1 {
		t.Errorf("%d respostas no histórico, quer 1", n)
	}
	// comando com argumento segue ao agente como mensagem comum (abre turno)
	if _, err := m.ChatSend(ctx, sid, api.ChatMessageRequest{ClientID: "m2", Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	esperaEvento(t, nil, sub, func(e api.ChatEvent) bool { return e.Kind == api.ChatTurnStart })
}

// Conector do claude.ai: devolve a URL de configuração que o `claude mcp login --no-browser` imprime (rodando em PTY, como no 2.1.332);
// se o claude não imprime URL, vira a instrução de abrir como terminal e rodar /mcp. Servidor local com OAuth usa o mesmo caminho.
func TestAutenticarConectorClaudeAIEFallbackParaTerminal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	script := func(corpo string) func() (string, error) {
		p := filepath.Join(t.TempDir(), "claude")
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+corpo+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return func() (string, error) { return p, nil }
	}
	m, dir := newChatMgr(t, func(o *Options) {
		comConectores(o)
		o.Conectores.Login = &conectores.Login{Claude: script(`printf 'Visit this URL to authorize:\n  https://claude.ai/api/organizations/o1/mcp/start-auth/mcpsrv_1?product_surface=sdk-cli\n\nOnce authorized on claude.ai, the connector will be available.\n'`)}
	})
	r := chatReq(dir)
	r.Model = "claude-opus-5-5"
	s, _, _ := m.Create(ctx, r, "", "")
	id := idDe(t, m, s.ID, "claude.ai LOJA MCP")
	out, err := m.AutenticarConector(ctx, s.ID, id)
	if err != nil || out.URL != "https://claude.ai/api/organizations/o1/mcp/start-auth/mcpsrv_1?product_surface=sdk-cli" || out.Instrucao == "" {
		t.Fatalf("claude.ai: %+v %v", out, err)
	}
	m.opt.Conectores.Login = &conectores.Login{Claude: script(`echo "this isn't an interactive terminal"; exit 1`)}
	out, err = m.AutenticarConector(ctx, s.ID, id)
	if err != nil || out.URL != "" || !strings.Contains(out.Instrucao, "/mcp") {
		t.Fatalf("sem URL: %+v %v", out, err)
	}
	if _, err := m.AutenticarConector(ctx, s.ID, "usuario-nao-existe-aaaaaa"); !errors.Is(err, ErrConectorNaoExiste) {
		t.Errorf("inexistente: %v", err)
	}
}

// Plano 43: o ícone sai do conector da descoberta. Stdio e daemon sem resolvedor não têm ícone (sem rede); id desconhecido é 404.
// O resolvedor recebe o alvo (com a chave da URL), mas a chave nunca sai: só os bytes do ícone voltam.
func TestIconeConector(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m, sid := novaChat(t)
	if _, err := m.IconeConector(ctx, sid, idDe(t, m, sid, "github")); !errors.Is(err, conectores.ErrSemIcone) {
		t.Errorf("sem resolvedor: %v", err)
	}
	m.opt.Conectores.Icones = &conectores.Icones{Dir: t.TempDir(), Client: &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		t.Errorf("pedido inesperado (stdio não tem de onde tirar ícone): %s", r.URL.Host)
		return nil, errors.New("x")
	})}}
	if _, err := m.IconeConector(ctx, sid, idDe(t, m, sid, "banco")); !errors.Is(err, conectores.ErrSemIcone) {
		t.Errorf("stdio: %v", err)
	}
	for _, id := range []string{"nao-existe-123", "../etc", ""} {
		if _, err := m.IconeConector(ctx, sid, id); !errors.Is(err, ErrConectorNaoExiste) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
