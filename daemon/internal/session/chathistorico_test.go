package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 67f: o chat abre com a conversa anterior (jsonl do claude) depois de reinício, mover, retomar, troca de modo e fork.

// jsonlDeConversa é uma conversa de verdade em miniatura: pergunta do dono, resposta com ferramenta (sucesso e erro), uma linha
// de subagente (sidechain), uma meta, um comando de barra, a mensagem de interrupção, uma 2ª pergunta e uma ferramenta sem resultado.
const jsonlDeConversa = `{"type":"session-owner","x":1}
{"type":"queue-operation","operation":"enqueue"}
{"type":"user","message":{"role":"user","content":"liste os arquivos"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Vou listar."}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"tu1","name":"Bash","input":{"command":"ls"}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu1","content":"a.txt\nb.txt"}]}}
{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"SUBAGENTE-NAO-APARECE"}]}}
{"type":"user","isMeta":true,"message":{"role":"user","content":"META-NAO-APARECE"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"tu2","name":"Read","input":{"file_path":"/x"}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu2","is_error":true,"content":"não existe"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Dois arquivos, e um erro."}]}}
{"type":"user","message":{"role":"user","content":"<command-name>/compact</command-name>"}}
{"type":"user","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}
{"type":"user","message":{"role":"user","content":[{"type":"text","text":"e agora? senha=sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWX"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"tu3","name":"Bash","input":{"command":"sleep 99"}}]}}
`

func escreveJSONL(t *testing.T, conteudo string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "conv.jsonl")
	if err := os.WriteFile(p, []byte(conteudo), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func txtDe(e api.ChatEvent) string {
	var s []string
	for _, b := range e.Blocks {
		s = append(s, b.Text)
	}
	return strings.Join(s, " ")
}

func TestSemearDoJSONLMontaAConversaEFechaOQueFicouAberto(t *testing.T) {
	t.Parallel()
	r := &ChatRunner{opt: ChatOptions{Now: time.Now}, ring: newChatRing(0, 0), tools: map[string]*chatTool{}}
	r.semear(escreveJSONL(t, jsonlDeConversa))
	var kinds []string
	var tudo strings.Builder
	var tools []api.ChatToolEvent
	for i, e := range r.History() {
		if e.Seq != int64(i+1) {
			t.Fatalf("seq não contíguo: %d no lugar %d", e.Seq, i+1)
		}
		kinds = append(kinds, e.Kind+":"+e.Role)
		tudo.WriteString(txtDe(e) + "|")
		if e.Tool != nil {
			tools = append(tools, *e.Tool)
		}
	}
	got := strings.Join(kinds, " ")
	// 2 turnos (um por mensagem do dono), cada um fechado com turn_end
	if strings.Count(got, "turn_start") != 2 || strings.Count(got, "turn_end") != 2 || !strings.HasSuffix(got, "turn_end:") {
		t.Fatalf("turnos errados: %s", got)
	}
	for _, quer := range []string{"liste os arquivos", "Vou listar.", "Dois arquivos, e um erro.", "e agora?"} {
		if !strings.Contains(tudo.String(), quer) {
			t.Errorf("faltou %q na conversa semeada: %s", quer, tudo.String())
		}
	}
	for _, nao := range []string{"SUBAGENTE-NAO-APARECE", "META-NAO-APARECE", "command-name", "Request interrupted", "sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWX"} {
		if strings.Contains(tudo.String(), nao) {
			t.Errorf("%q não pode aparecer no chat", nao)
		}
	}
	final := map[string]string{}
	for _, tl := range tools {
		final[tl.ID] = tl.Status
	}
	if final["tu1"] != api.ToolOK || final["tu2"] != api.ToolError || final["tu3"] != api.ToolError {
		t.Errorf("estado final das ferramentas = %v (a sem resultado tem que virar erro, não ficar rodando)", final)
	}
	if r.active {
		t.Error("o turno da semeadura tem que sair fechado")
	}
	// o seq do processo novo continua depois do histórico
	r.mu.Lock()
	r.beginTurnLocked()
	ev := r.emitLocked(api.ChatEvent{Kind: api.ChatMessage, Role: "assistant"})
	r.mu.Unlock()
	if quer := int64(len(r.History())); ev.Seq != quer {
		t.Errorf("seq novo = %d, quer %d (o último do histórico mais um)", ev.Seq, quer)
	}
}

func TestSemearIgnoraArquivoAusenteOuVazio(t *testing.T) {
	t.Parallel()
	r := &ChatRunner{opt: ChatOptions{Now: time.Now}, ring: newChatRing(0, 0), tools: map[string]*chatTool{}}
	r.semear("")
	r.semear("/nao/existe.jsonl")
	r.semear(escreveJSONL(t, "lixo\n{quebrado\n"))
	if n := len(r.History()); n != 0 {
		t.Fatalf("eventos = %d, quer 0", n)
	}
}

// Mover/reinício/retomar: o runner novo abre com a conversa que já existia, e o que o dono manda depois entra depois dela.
func TestChatHistoricoSobreviveAoReinicioEAoMover(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	arq := escreveJSONL(t, jsonlDeConversa)
	m, dir := newChatMgr(t, func(o *Options) {
		o.Transcript = func(x store.Session) string { return arq }
		o.MoverEspera = 2 * time.Second
		o.MoverPoll = 10 * time.Millisecond
	})
	s, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	tem := func(id, sub string) bool {
		return chatHistoricoTem(t, m, id, func(e api.ChatEvent) bool { return strings.Contains(txtDe(e), sub) })
	}
	if !tem(s.ID, "liste os arquivos") {
		t.Fatal("o chat devia abrir com a conversa do jsonl")
	}
	if _, err := m.Mover(ctx, s.ID, api.MoveRequest{Account: "secundaria"}); err != nil {
		t.Fatal(err)
	}
	esperaMover(t, m, s.ID)
	if !tem(s.ID, "Dois arquivos, e um erro.") {
		t.Fatal("depois de mover de conta o chat não pode abrir em branco")
	}
	// o que chega depois do histórico tem seq maior
	h, _ := m.ChatHistory(ctx, s.ID)
	for i := 1; i < len(h); i++ {
		if h[i].Seq <= h[i-1].Seq {
			t.Fatalf("seq fora de ordem: %d depois de %d", h[i].Seq, h[i-1].Seq)
		}
	}
	// reinício do daemon
	m.Shutdown()
	m2 := New(m.st, Options{Launcher: &chatLauncher{}, ChatEnabled: true, ChatAsker: newFakeAsker(), PendingAfter: time.Minute, StopGrace: time.Second,
		Transcript: func(x store.Session) string { return arq }})
	t.Cleanup(m2.Shutdown)
	if n, errs := m2.RestoreOnStart(ctx); n != 1 || len(errs) != 0 {
		t.Fatalf("restaurou %d, %v", n, errs)
	}
	if !chatHistoricoTem(t, m2, s.ID, func(e api.ChatEvent) bool { return strings.Contains(txtDe(e), "liste os arquivos") }) {
		t.Fatal("depois do reinício do daemon o chat não pode abrir em branco")
	}
}

// Fork que ainda não gravou nada abre o chat com a conversa da origem.
func TestChatForkAindaSemConversaPropriaMostraAOrigem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	orig := escreveJSONL(t, jsonlDeConversa)
	var origID string
	m, dir := newChatMgr(t, func(o *Options) {
		o.Transcript = func(x store.Session) string {
			if x.ID == origID {
				return orig
			}
			return "" // o fork ainda não gravou
		}
	})
	o, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	origID = o.ID
	f, err := m.Fork(ctx, o.ID, api.ForkRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if !chatHistoricoTem(t, m, f.ID, func(e api.ChatEvent) bool { return strings.Contains(txtDe(e), "liste os arquivos") }) {
		t.Fatal("o fork devia abrir mostrando a conversa da origem")
	}
}

// Cliente que vem de outro runner (reinício, mover, troca de modo) reconecta com o `since` do runner antigo: não vale no novo,
// e sem aviso ele descartaria os eventos novos (since maior) ou repetiria a conversa (since dentro do semeado).
func TestSubscribeDeOutroRunnerViraGap(t *testing.T) {
	t.Parallel()
	r := &ChatRunner{opt: ChatOptions{Now: time.Now}, ring: newChatRing(0, 0), tools: map[string]*chatTool{}, subs: map[*ChatSub]struct{}{}}
	r.semear(escreveJSONL(t, jsonlDeConversa))
	m := r.seq
	if m < 5 || r.semeados != m {
		t.Fatalf("semeados = %d, seq = %d", r.semeados, m)
	}
	casos := []struct {
		nome  string
		since int64
		gap   bool
	}{
		{"cliente novo", 0, false},
		{"antigo maior que o último daqui (turno com streaming)", m + 500, true},
		{"antigo menor que o semeado (repetiria a conversa)", 3, true},
		{"em dia com o semeado", m, false},
	}
	for _, c := range casos {
		_, gap, sub := r.Subscribe(c.since)
		sub.Close()
		if (gap != nil) != c.gap {
			t.Errorf("%s: since=%d gap=%v, quer %v", c.nome, c.since, gap != nil, c.gap)
		}
	}
}
