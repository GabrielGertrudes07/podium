package conectores

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Saída real do `claude mcp list` (2.1.332), com um segredo na URL e no erro para provar que não sai.
const saidaLista = `Checking MCP server health…

claude.ai LOJA MCP: https://mcp.loja.example/mcp?key=SEGREDO-URL - ! Needs authentication
github: https://api.githubcopilot.com/mcp/ (HTTP) - ✔ Connected
banco: npx -y @acme/banco-mcp --token SEGREDO-ARG - ✘ Failed to connect — HTTP 502 body=SEGREDO-CORPO
plugin:docs:docs: node /opt/docs/server.js - ✔ Connected
podium: /usr/local/bin/podium-mcp - ✔ Connected
local-sse: https://sse.example/events (SSE) - ⏸ Pending approval
`

func TestParseListaClassificaOrigemEEstado(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(`{"mcpServers":{"banco":{"command":"npx","env":{"TOKEN":"SEGREDO-ENV"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ParseLista(saidaLista, dir)
	type v struct{ nome, origem, estado, tipo string }
	var vistos []v
	for _, it := range got {
		vistos = append(vistos, v{it.Nome, it.Origem, it.Estado, it.Tipo})
		if !IDValido(it.ID) {
			t.Errorf("%s: id inválido %q", it.Nome, it.ID)
		}
	}
	want := []v{
		{"claude.ai LOJA MCP", api.ConectorOrigemClaudeAI, api.ConectorPrecisaLogin, TipoRemoto},
		{"github", api.ConectorOrigemUsuario, api.ConectorOK, TipoRemoto},
		{"banco", api.ConectorOrigemProjeto, api.ConectorErro, TipoStdio},
		{"plugin:docs:docs", api.ConectorOrigemPlugin, api.ConectorOK, TipoStdio},
		{"local-sse", api.ConectorOrigemUsuario, api.ConectorOK, TipoRemoto},
	}
	if !reflect.DeepEqual(vistos, want) { // "podium" fica de fora
		t.Fatalf("itens = %+v\nquer   %+v", vistos, want)
	}
	for _, it := range got {
		for _, segredo := range []string{"SEGREDO-CORPO", "SEGREDO-ARG", "SEGREDO-ENV", "SEGREDO-URL"} {
			if strings.Contains(it.Aviso, segredo) || strings.Contains(it.ID, segredo) || strings.Contains(it.Nome, segredo) {
				t.Errorf("%s: %q vazou para aviso/id/nome", it.Nome, segredo)
			}
		}
	}
	if b := got[2]; !strings.Contains(b.Aviso, "502") || strings.Contains(b.Aviso, "body") {
		t.Errorf("aviso do erro = %q", b.Aviso)
	}
	if got[0].Alvo != "https://mcp.loja.example/mcp?key=SEGREDO-URL" {
		t.Errorf("o daemon precisa guardar o alvo para a allowlist: %q", got[0].Alvo)
	}
}

// Revisão do #163, item 1: o comando do stdio (pode ter --api-key) nem fica em memória; Ref só existe para remoto e não revela a URL.
func TestStdioNaoGuardaComandoERefSoDoRemoto(t *testing.T) {
	for _, it := range ParseLista(saidaLista, t.TempDir()) {
		if it.Tipo == TipoStdio && it.Alvo != "" {
			t.Errorf("%s (stdio) guardou o comando %q", it.Nome, it.Alvo)
		}
		if it.Tipo == TipoRemoto && it.Alvo == "" {
			t.Errorf("%s (remoto) perdeu a URL, que a lista de permitidos precisa", it.Nome)
		}
	}
	casos := []struct{ nome, tipo, alvo, quer string }{
		{"stdio nunca tem ref", TipoStdio, "npx x --api-key=SEGREDO", ""},
		{"remoto sem alvo não tem ref", TipoRemoto, "", ""},
	}
	for _, c := range casos {
		if got := Ref(c.tipo, c.alvo); got != c.quer {
			t.Errorf("%s: Ref = %q", c.nome, got)
		}
	}
	a, b := Ref(TipoRemoto, "https://a/mcp?key=SEGREDO"), Ref(TipoRemoto, "https://a/mcp?key=OUTRO")
	if len(a) != 16 || a == b || a != Ref(TipoRemoto, "https://a/mcp?key=SEGREDO") || strings.Contains(a, "SEGREDO") {
		t.Errorf("ref instável ou revela o alvo: %q %q", a, b)
	}
}

func TestIDEstavelEDistinto(t *testing.T) {
	a, b := ID("usuario", "github"), ID("projeto", "github")
	if a == b || a != ID("usuario", "github") || !strings.HasPrefix(a, "usuario-github-") {
		t.Errorf("ids: %q %q", a, b)
	}
	for _, ruim := range []string{"", "../x", "A b", "x/y", strings.Repeat("a", 121)} {
		if IDValido(ruim) {
			t.Errorf("%q devia ser inválido", ruim)
		}
	}
}

func TestPermitidos(t *testing.T) {
	casos := []struct {
		nome   string
		regras []Regra
		chrome bool
		want   []map[string]string
		mcp    []string
	}{
		{"nenhum liga só o podium", nil, false, []map[string]string{{"serverName": "podium"}}, nil},
		{"chrome", nil, true, []map[string]string{{"serverName": "podium"}, {"serverName": "claude-in-chrome"}}, nil},
		{"remoto por URL e stdio por nome", []Regra{
			{Nome: "claude.ai LOJA MCP", Origem: api.ConectorOrigemClaudeAI, Tipo: TipoRemoto, Alvo: "https://b/mcp"},
			{Nome: "banco", Origem: api.ConectorOrigemProjeto, Tipo: TipoStdio, Alvo: "npx x"},
			{Nome: "gh", Origem: api.ConectorOrigemUsuario, Tipo: TipoStdio, Alvo: "gh-mcp"},
		}, false, []map[string]string{{"serverName": "podium"}, {"serverUrl": "https://b/mcp"}, {"serverName": "banco"}, {"serverName": "gh"}}, []string{"banco"}},
		{"repetido não duplica", []Regra{
			{Nome: "a", Tipo: TipoRemoto, Alvo: "https://x"}, {Nome: "b", Tipo: TipoRemoto, Alvo: "https://x"},
		}, false, []map[string]string{{"serverName": "podium"}, {"serverUrl": "https://x"}}, nil},
	}
	for _, c := range casos {
		got, mcp := Permitidos(c.regras, c.chrome)
		if !reflect.DeepEqual(got, c.want) || !reflect.DeepEqual(mcp, c.mcp) {
			t.Errorf("%s: %v %v, quer %v %v", c.nome, got, mcp, c.want, c.mcp)
		}
	}
}

// Cache: a 2ª leitura dentro do TTL não roda o claude; depois do TTL devolve a lista velha na hora e renova ao fundo;
// Invalidar força carga nova; falha sem lista nenhuma devolve o erro e a próxima tenta de novo.
func TestDescobridorCacheStaleEInvalidacao(t *testing.T) {
	var chamadas atomic.Int32
	agora := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	var falha atomic.Bool
	d := &Descobridor{TTL: time.Minute, Agora: func() time.Time { return agora }, Rodar: func(ctx context.Context, account, dir string) ([]byte, error) {
		n := chamadas.Add(1)
		if falha.Load() {
			return nil, errors.New("claude caiu")
		}
		if n == 1 {
			return []byte("a: x - ✔ Connected\n"), nil
		}
		return []byte("a: x - ✔ Connected\nb: y - ✔ Connected\n"), nil
	}}
	ctx := context.Background()
	l1, err := d.Listar(ctx, "c", "/p")
	if err != nil || len(l1) != 1 {
		t.Fatalf("1ª: %v %v", l1, err)
	}
	if l, _ := d.Listar(ctx, "c", "/p"); len(l) != 1 || chamadas.Load() != 1 {
		t.Fatalf("dentro do TTL rodou de novo: %d chamadas", chamadas.Load())
	}
	l1[0].Nome = "mexeu" // a cópia devolvida não pode alterar o cache
	if l, _ := d.Listar(ctx, "c", "/p"); l[0].Nome != "a" {
		t.Error("o cache foi alterado por quem recebeu a lista")
	}
	if l, _ := d.Listar(ctx, "outra", "/p"); len(l) != 2 || chamadas.Load() != 2 { // chave por conta
		t.Fatalf("outra conta: %v (%d chamadas)", l, chamadas.Load())
	}
	agora = agora.Add(2 * time.Minute)
	if l, _ := d.Listar(ctx, "c", "/p"); len(l) != 1 { // velha: devolve na hora
		t.Fatalf("stale devia devolver a lista velha: %v", l)
	}
	deadline := time.Now().Add(3 * time.Second)
	for chamadas.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	for { // espera a renovação ao fundo terminar
		if l, _ := d.Listar(ctx, "c", "/p"); len(l) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a renovação ao fundo não chegou")
		}
		time.Sleep(5 * time.Millisecond)
	}
	d.Invalidar("c", "/p")
	n := chamadas.Load()
	if l, _ := d.Listar(ctx, "c", "/p"); len(l) != 2 || chamadas.Load() != n+1 {
		t.Fatalf("depois de Invalidar: %v (%d → %d)", l, n, chamadas.Load())
	}
	// falha sem lista
	falha.Store(true)
	if _, err := d.Listar(ctx, "nova", "/p"); err == nil {
		t.Fatal("falha sem lista devia devolver erro")
	}
	falha.Store(false)
	if l, err := d.Listar(ctx, "nova", "/p"); err != nil || len(l) != 2 {
		t.Fatalf("depois da falha: %v %v", l, err)
	}
}

func TestDescobridorUmaCargaParaVariosPedidos(t *testing.T) {
	var chamadas atomic.Int32
	solta := make(chan struct{})
	d := &Descobridor{Rodar: func(ctx context.Context, account, dir string) ([]byte, error) {
		chamadas.Add(1)
		<-solta
		return []byte("a: x - ✔ Connected\n"), nil
	}}
	res := make(chan int, 5)
	for i := 0; i < 5; i++ {
		go func() {
			l, _ := d.Listar(context.Background(), "c", "/p")
			res <- len(l)
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(solta)
	for i := 0; i < 5; i++ {
		if n := <-res; n != 1 {
			t.Fatalf("pedido %d recebeu %d itens", i, n)
		}
	}
	if chamadas.Load() != 1 {
		t.Errorf("%d cargas para 5 pedidos simultâneos, quer 1", chamadas.Load())
	}
}
