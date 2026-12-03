package search

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func linhaUser(uuid, texto string) string {
	return `{"type":"user","uuid":"` + uuid + `","message":{"role":"user","content":"` + texto + `"}}` + "\n"
}
func linhaAgente(uuid, texto string) string {
	return `{"type":"assistant","uuid":"` + uuid + `","message":{"role":"assistant","content":[{"type":"text","text":"` + texto + `"}]}}` + "\n"
}
func linhaFerramenta(uuid string) string {
	return `{"type":"assistant","uuid":"` + uuid + `","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}` + "\n"
}
func linhaResultado(uuid, saida string) string {
	return `{"type":"user","uuid":"` + uuid + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"` + saida + `"}]}}` + "\n"
}

func mascara(s string) string { return strings.ReplaceAll(s, "sk-SEGREDOSEGREDO1234", "[segredo]") }

// Defeito nomeado: o índice guardava a saída de ferramenta (ruído e vazamento) e o texto intermediário do agente.
func TestExtrairSoTextoDoDonoERespostaFinalSemFerramenta(t *testing.T) {
	jsonl := linhaUser("u1", "quero trocar o certificado do servidor") +
		linhaAgente("a1", "vou olhar a pasta primeiro") + // intermediário: some
		linhaFerramenta("a2") +
		linhaResultado("u2", "SAIDADEFERRAMENTA lixo gigante") + // saída de ferramenta: nunca entra
		linhaAgente("a3", "certificado trocado e nginx reiniciado") + // resposta final do turno
		linhaUser("u3", "obrigado, agora o backup") +
		linhaAgente("a4", "backup agendado")
	r := Extrair(strings.NewReader(jsonl), 0, true, mascara)
	var got []string
	for _, m := range r.Msgs {
		got = append(got, m.Role+":"+m.UUID+":"+m.Texto)
	}
	want := []string{
		"dono:u1:quero trocar o certificado do servidor",
		"agente:a3:certificado trocado e nginx reiniciado",
		"dono:u3:obrigado, agora o backup",
		"agente:a4:backup agendado",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("mensagens indexadas:\n got  %q\n want %q", got, want)
	}
	for i, m := range r.Msgs {
		if m.Ord != i+1 {
			t.Errorf("ord da mensagem %d = %d", i, m.Ord)
		}
	}
	if r.Consumido != int64(len(jsonl)) {
		t.Errorf("consumido = %d, quer %d (final=true consome tudo)", r.Consumido, len(jsonl))
	}
}

func TestExtrairNaoIndexaComandoDeBarraMetaSidechainNemSegredo(t *testing.T) {
	jsonl := linhaUser("u1", "<command-name>/clear</command-name>") +
		`{"type":"user","isMeta":true,"uuid":"m","message":{"content":"texto meta"}}` + "\n" +
		`{"type":"assistant","isSidechain":true,"uuid":"s","message":{"content":[{"type":"text","text":"fala do subagente"}]}}` + "\n" +
		linhaUser("u2", "a chave é sk-SEGREDOSEGREDO1234 guarde") +
		linhaAgente("a1", "guardei sem repetir a chave")
	r := Extrair(strings.NewReader(jsonl), 0, true, mascara)
	if len(r.Msgs) != 2 {
		t.Fatalf("esperava 2 mensagens (dono e agente), vieram %+v", r.Msgs)
	}
	if strings.Contains(r.Msgs[0].Texto, "SEGREDOSEGREDO") || !strings.Contains(r.Msgs[0].Texto, "[segredo]") {
		t.Errorf("segredo foi para o índice: %q", r.Msgs[0].Texto)
	}
}

// Defeito nomeado: com o turno ainda aberto, o texto do meio do turno entrava no índice como se fosse a resposta final.
func TestExtrairTurnoAbertoSegurAUltimaRespostaAteSaberQueEFinal(t *testing.T) {
	p1 := linhaUser("u1", "faça a migração") + linhaAgente("a1", "começando a migração")
	r := Extrair(strings.NewReader(p1), 0, false, mascara)
	if len(r.Msgs) != 1 || r.Msgs[0].Role != "dono" {
		t.Fatalf("turno aberto: só o dono entra, veio %+v", r.Msgs)
	}
	if want := int64(len(linhaUser("u1", "faça a migração"))); r.Consumido != want {
		t.Fatalf("consumido = %d, quer %d (volta ao começo da resposta pendente)", r.Consumido, want)
	}
	// o agente continua: a "resposta" anterior era intermediária e nunca entra
	rest := p1[r.Consumido:] + linhaFerramenta("a2") + linhaResultado("u2", "ok") + linhaAgente("a3", "migração concluída")
	r2 := Extrair(strings.NewReader(rest), r.Msgs[len(r.Msgs)-1].Ord, true, mascara)
	if len(r2.Msgs) != 1 || r2.Msgs[0].UUID != "a3" || r2.Msgs[0].Ord != 2 {
		t.Fatalf("depois do fim do turno: %+v", r2.Msgs)
	}
}

func TestExtrairLinhaIncompletaNaoEConsumida(t *testing.T) {
	inteira := linhaUser("u1", "primeira")
	r := Extrair(strings.NewReader(inteira+`{"type":"user","uuid":"u2","message":{"content":"meio da gravaç`), 0, true, mascara)
	if len(r.Msgs) != 1 || r.Consumido != int64(len(inteira)) {
		t.Fatalf("msgs=%+v consumido=%d, quer 1 e %d", r.Msgs, r.Consumido, len(inteira))
	}
}

func novoStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.TempDir()) // nunca a pasta real do daemon
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func sessaoClaude(t *testing.T, s *store.Store, id string) store.Session {
	t.Helper()
	x := store.Session{ID: id, Title: "t " + id, Area: "pessoal", Agent: api.AgentClaude, Model: "m", Effort: "low", Account: "a", Folder: "/tmp", Status: api.StatusParada}
	if _, _, err := s.InsertSession(context.Background(), x, "", ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSession(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Defeito nomeado: reler o jsonl inteiro a cada passada (custo O(n²)) e duplicar mensagens ao reler.
func TestIndexadorIncrementalLeSoOQueCresceEBuscaPorFrase(t *testing.T) {
	ctx := context.Background()
	s := novoStore(t)
	x := sessaoClaude(t, s, "s1")
	arq := filepath.Join(t.TempDir(), "conv.jsonl")
	write := func(txt string, append_ bool) {
		flag := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if append_ {
			flag = os.O_WRONLY | os.O_APPEND
		}
		f, err := os.OpenFile(arq, flag, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(txt)
		f.Close()
	}
	write(linhaUser("u1", "preciso renovar o certificado wildcard")+linhaAgente("a1", "renovado até 2027"), false)
	ix := &Indexador{Store: s, Mask: mascara, Transcript: func(store.Session) string { return arq }}
	if err := ix.Indexar(ctx, x, true); err != nil {
		t.Fatal(err)
	}
	if err := ix.Indexar(ctx, x, true); err != nil { // sem crescimento: nada muda
		t.Fatal(err)
	}
	if n, _, _ := s.ConteudoTamanho(ctx); n != 2 {
		t.Fatalf("depois de duas passadas: %d mensagens, quer 2", n)
	}
	write(linhaUser("u2", "agora o domínio novo")+linhaAgente("a2", "domínio apontado"), true)
	if err := ix.Indexar(ctx, x, true); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := s.ConteudoTamanho(ctx); n != 4 {
		t.Fatalf("depois de crescer: %d mensagens, quer 4", n)
	}
	fts, _ := store.FTSQuery("certificado wildcard")
	hits, err := s.SearchConteudo(ctx, fts, 5, "")
	if err != nil || len(hits) != 1 || hits[0].Session.ID != "s1" || hits[0].Ord != 1 || hits[0].UUID != "u1" {
		t.Fatalf("busca por frase: hits=%+v err=%v", hits, err)
	}
	// arquivo substituído por outro menor: reindexa do zero em vez de ler no meio
	write(linhaUser("n1", "conversa nova"), false)
	if err := ix.Indexar(ctx, x, true); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := s.ConteudoTamanho(ctx); n != 1 {
		t.Fatalf("depois do arquivo trocado: %d mensagens, quer 1", n)
	}
}
