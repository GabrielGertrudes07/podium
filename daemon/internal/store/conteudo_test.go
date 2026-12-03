package store

import (
	"context"
	"strings"
	"testing"
)

// Defeito nomeado: reindexar a mesma sessão (cursor perdido, arquivo trocado) duplicava as mensagens no índice.
func TestConteudoResetNaoDuplicaEPutIncrementalAcumula(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	if _, _, err := s.InsertSession(ctx, newSession("a1"), "", ""); err != nil {
		t.Fatal(err)
	}
	m1 := []ConteudoMsg{{Ord: 1, Role: "dono", UUID: "u1", Texto: "migrar o banco para Postgres"}}
	if err := s.PutConteudo(ctx, "a1", ConteudoCursor{Path: "/x.jsonl", Offset: 100, Ord: 1}, m1, false); err != nil {
		t.Fatal(err)
	}
	m2 := []ConteudoMsg{{Ord: 2, Role: "agente", UUID: "u2", Texto: "pronto, a migração terminou"}}
	if err := s.PutConteudo(ctx, "a1", ConteudoCursor{Path: "/x.jsonl", Offset: 220, Ord: 2}, m2, false); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := s.ConteudoTamanho(ctx); n != 2 {
		t.Fatalf("incremental: %d mensagens, quer 2", n)
	}
	c, ok, err := s.GetConteudoCursor(ctx, "a1")
	if err != nil || !ok || c.Offset != 220 || c.Ord != 2 {
		t.Fatalf("cursor = %+v ok=%v err=%v", c, ok, err)
	}
	if err := s.PutConteudo(ctx, "a1", ConteudoCursor{Path: "/y.jsonl", Offset: 100, Ord: 1}, m1, true); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := s.ConteudoTamanho(ctx); n != 1 {
		t.Fatalf("depois do reset: %d mensagens, quer 1", n)
	}
}

func TestConteudoBuscaPorFraseDevolveSessaoTrechoEMensagem(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	for _, id := range []string{"a1", "a2"} {
		if _, _, err := s.InsertSession(ctx, newSession(id), "", ""); err != nil {
			t.Fatal(err)
		}
	}
	put := func(id string, msgs ...ConteudoMsg) {
		if err := s.PutConteudo(ctx, id, ConteudoCursor{Path: "/" + id, Offset: 1, Ord: len(msgs)}, msgs, false); err != nil {
			t.Fatal(err)
		}
	}
	put("a1", ConteudoMsg{1, "dono", "u1", "preciso trocar o certificado do servidor"}, ConteudoMsg{2, "agente", "u2", "Troquei o certificado e reiniciei o nginx"})
	put("a2", ConteudoMsg{1, "dono", "u3", "ajustar a cor do botão"})
	fts, err := FTSQuery("certificado nginx")
	if err != nil {
		t.Fatal(err)
	}
	hits, err := s.SearchConteudo(ctx, fts, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Session.ID != "a1" || hits[0].Ord != 2 || hits[0].UUID != "u2" || hits[0].Role != "agente" {
		t.Fatalf("hits = %+v", hits)
	}
	if !strings.Contains(hits[0].Snippet, "«") {
		t.Errorf("trecho sem marca do achado: %q", hits[0].Snippet)
	}
	// acento e caixa não atrapalham (mesma regra da busca global)
	fts, _ = FTSQuery("BOTAO")
	if hits, _ = s.SearchConteudo(ctx, fts, 10, ""); len(hits) != 1 || hits[0].Session.ID != "a2" {
		t.Errorf("busca sem acento: %+v", hits)
	}
}

// Defeito nomeado: apagar a sessão deixava o texto dela no índice (e o cursor órfão).
func TestConteudoApagarSessaoLimpaIndiceECursor(t *testing.T) {
	ctx := context.Background()
	s := openMigrated(t)
	if _, _, err := s.InsertSession(ctx, newSession("a1"), "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.PutConteudo(ctx, "a1", ConteudoCursor{Path: "/x", Offset: 1, Ord: 1}, []ConteudoMsg{{1, "dono", "u", "texto qualquer"}}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `DELETE FROM session WHERE id = 'a1'`); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := s.ConteudoTamanho(ctx); n != 0 {
		t.Errorf("sobrou %d mensagem no índice", n)
	}
	if _, ok, _ := s.GetConteudoCursor(ctx, "a1"); ok {
		t.Error("sobrou cursor de sessão apagada")
	}
}
