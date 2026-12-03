package funcionario

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 139: passos da execução (trace). A saída gravada de exemplo (testdata/stream_leitor_web_negada.ndjson) é um `claude -p
// --output-format stream-json --verbose` real do Haiku (WebFetch concedido + Read negado), sem os campos de ruído.

var t0 = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

// linhasDoArquivo lê o NDJSON gravado e carimbaria cada linha com o instante dado por quando(i).
func linhasDoArquivo(t *testing.T, nome string, quando func(i int) time.Time) []linhaStream {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", nome))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []linhaStream
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for i := 0; sc.Scan(); i++ {
		out = append(out, linhaStream{t: quando(i), b: append([]byte(nil), sc.Bytes()...)})
	}
	return out
}

func linhaJSON(t *testing.T, instante time.Time, v map[string]any) linhaStream {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return linhaStream{t: instante, b: b}
}

func usoTurno(in, out int) map[string]any {
	return map[string]any{"input_tokens": in, "output_tokens": out, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0}
}

func usoToolUse(id, msg, nome string, entrada map[string]any, uso map[string]any) map[string]any {
	return map[string]any{"type": "assistant", "message": map[string]any{"id": msg, "role": "assistant", "usage": uso,
		"content": []any{map[string]any{"type": "tool_use", "id": id, "name": nome, "input": entrada}}}}
}

func resultadoDe(id, texto string, erro bool) map[string]any {
	c := map[string]any{"type": "tool_result", "tool_use_id": id, "content": texto}
	if erro {
		c["is_error"] = true
	}
	return map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{c}}}
}

const (
	precoInTeste  = 1.0 // US$ por milhão de tokens
	precoOutTeste = 5.0
)

// Saída gravada real: um passo por chamada de ferramenta, na ordem em que o modelo pediu, com a duração entre o pedido e o retorno.
func TestAnalisarStreamGravadoUmPassoPorFerramentaComDuracaoEOrdem(t *testing.T) {
	// linhas: 0 init, 1 WebFetch, 2 Read, 3 permission_denied, 4 tool_result do Read, 5 tool_result do WebFetch, 6 texto final, 7 result
	tempos := []int{0, 100, 110, 120, 160, 1600, 1700, 1800}
	linhas := linhasDoArquivo(t, "stream_leitor_web_negada.ndjson", func(i int) time.Time { return t0.Add(time.Duration(tempos[i]) * time.Millisecond) })
	if len(linhas) != 8 {
		t.Fatalf("a saída gravada tem %d linhas, quer 8", len(linhas))
	}
	an := analisarStream(linhas, t0.Add(2*time.Second), precoInTeste, precoOutTeste, 0.25)
	if !an.temResultado || an.sc.TotalCostUSD <= 0 || an.aviso != "" {
		t.Fatalf("resultado=%v custo=%v aviso=%q: quer o result do stream lido sem aviso", an.temResultado, an.sc.TotalCostUSD, an.aviso)
	}
	if len(an.passos) != 2 {
		t.Fatalf("passos = %d, quer 2 (WebFetch e Read)", len(an.passos))
	}
	p1, p2 := an.passos[0], an.passos[1]
	if p1.Ordem != 1 || p1.Tipo != PassoFerramenta || p1.Nome != "WebFetch" || p1.DuracaoMS != 1500 || p1.Erro != "" {
		t.Errorf("passo 1 = %+v, quer WebFetch, ordem 1, 1500 ms, sem erro", p1)
	}
	if !strings.Contains(p1.Resumo, "https://example.com") {
		t.Errorf("resumo do passo 1 = %q, quer a URL", p1.Resumo)
	}
	if p2.Ordem != 2 || p2.Nome != "Read" || p2.DuracaoMS != 50 || !strings.Contains(p2.Resumo, "/etc/hosts") {
		t.Errorf("passo 2 = %+v, quer Read de /etc/hosts em 50 ms", p2)
	}
	if !strings.HasPrefix(p2.Erro, "negada") {
		t.Errorf("erro do passo 2 = %q, quer negada por permissão", p2.Erro)
	}
	if !p1.IniciouEm.Equal(t0.Add(100 * time.Millisecond)) {
		t.Errorf("iniciou_em = %v", p1.IniciouEm)
	}
	var soma float64
	for _, p := range an.passos {
		soma += p.CustoUSD
	}
	if soma <= 0 || soma > an.sc.TotalCostUSD {
		t.Errorf("soma dos passos = %v, quer 0 < soma ≤ custo da execução (%v)", soma, an.sc.TotalCostUSD)
	}
}

// Tabela: saída sem passos, ferramenta negada, execução cancelada (sem result), fallback e lixo.
func TestAnalisarStreamTabela(t *testing.T) {
	resultOK := map[string]any{"type": "result", "subtype": "success", "result": "Relatório.", "total_cost_usd": 0.01, "usage": usoTurno(10, 20)}
	cenarios := []struct {
		nome         string
		linhas       func(t *testing.T) []linhaStream
		fim          time.Time
		quer         int // passos
		temResultado bool
		avisoContem  string
		confere      func(t *testing.T, an analiseStream)
	}{
		{
			nome: "sem passos: só o result (script puro, analista ou leitor que não usou ferramenta)",
			linhas: func(t *testing.T) []linhaStream {
				return []linhaStream{linhaJSON(t, t0, resultOK)}
			},
			fim: t0.Add(time.Second), quer: 0, temResultado: true,
		},
		{
			nome: "ferramenta negada por permission_denials do result, mesmo sem a linha permission_denied",
			linhas: func(t *testing.T) []linhaStream {
				res := map[string]any{"type": "result", "subtype": "success", "result": "ok", "total_cost_usd": 0.01, "usage": usoTurno(10, 20),
					"permission_denials": []any{map[string]any{"tool_name": "Read", "tool_use_id": "t1", "tool_input": map[string]any{"file_path": "/Users/x/.ssh/id_rsa"}}}}
				return []linhaStream{
					linhaJSON(t, t0, usoToolUse("t1", "m1", "Read", map[string]any{"file_path": "/Users/x/.ssh/id_rsa"}, usoTurno(100, 10))),
					linhaJSON(t, t0.Add(40*time.Millisecond), resultadoDe("t1", "Claude requested permissions to read from x, but you haven't granted it yet.", true)),
					linhaJSON(t, t0.Add(time.Second), res),
				}
			},
			fim: t0.Add(2 * time.Second), quer: 1, temResultado: true,
			confere: func(t *testing.T, an analiseStream) {
				if p := an.passos[0]; !strings.HasPrefix(p.Erro, "negada") || p.DuracaoMS != 40 {
					t.Errorf("passo = %+v, quer erro negada e 40 ms", p)
				}
			},
		},
		{
			nome: "ferramenta com erro de execução (não é permissão)",
			linhas: func(t *testing.T) []linhaStream {
				return []linhaStream{
					linhaJSON(t, t0, usoToolUse("t1", "m1", "WebFetch", map[string]any{"url": "https://fora.example/x"}, usoTurno(100, 10))),
					linhaJSON(t, t0.Add(300*time.Millisecond), resultadoDe("t1", "getaddrinfo ENOTFOUND fora.example", true)),
					linhaJSON(t, t0.Add(time.Second), resultOK),
				}
			},
			fim: t0.Add(2 * time.Second), quer: 1, temResultado: true,
			confere: func(t *testing.T, an analiseStream) {
				if p := an.passos[0]; p.Erro == "" || strings.HasPrefix(p.Erro, "negada") || !strings.Contains(p.Erro, "ENOTFOUND") {
					t.Errorf("erro = %q, quer a falha da ferramenta (não negada)", p.Erro)
				}
			},
		},
		{
			nome: "execução cancelada: a ferramenta pediu e o processo morreu antes do retorno e do result",
			linhas: func(t *testing.T) []linhaStream {
				return []linhaStream{
					linhaJSON(t, t0, usoToolUse("t1", "m1", "WebSearch", map[string]any{"query": "cotação do dólar"}, usoTurno(100, 10))),
				}
			},
			fim: t0.Add(4 * time.Second), quer: 1, temResultado: false,
			confere: func(t *testing.T, an analiseStream) {
				p := an.passos[0]
				if p.DuracaoMS != 4000 || !strings.Contains(p.Erro, "encerrada") {
					t.Errorf("passo = %+v, quer 4000 ms (até o fim) e erro de execução encerrada antes do retorno", p)
				}
				if p.CustoUSD > 0.25 {
					t.Errorf("custo do passo %v passou do teto da execução (0.25) sem result", p.CustoUSD)
				}
			},
		},
		{
			nome: "fallback: um JSON único (formato antigo --output-format json) vira resultado, com o motivo registrado",
			linhas: func(t *testing.T) []linhaStream {
				b, _ := json.MarshalIndent(resultOK, "", "  ")
				var out []linhaStream
				for i, l := range strings.Split(string(b), "\n") {
					out = append(out, linhaStream{t: t0.Add(time.Duration(i) * time.Millisecond), b: []byte(l)})
				}
				return out
			},
			fim: t0.Add(time.Second), quer: 1, temResultado: true, avisoContem: "JSON único", // o único "passo" é o aviso do fallback
			confere: func(t *testing.T, an analiseStream) {
				if an.passos[0].Tipo != PassoAviso || !strings.Contains(an.passos[0].Erro, "JSON único") {
					t.Errorf("passo = %+v, quer o aviso com o motivo", an.passos[0])
				}
			},
		},
		{
			nome: "lixo: nada parseável devolve sem resultado e sem pânico",
			linhas: func(t *testing.T) []linhaStream {
				return []linhaStream{{t: t0, b: []byte("Segmentation fault")}, {t: t0, b: []byte("{quebrado")}}
			},
			fim: t0.Add(time.Second), quer: 0, temResultado: false,
		},
	}
	for _, c := range cenarios {
		t.Run(c.nome, func(t *testing.T) {
			an := analisarStream(c.linhas(t), c.fim, precoInTeste, precoOutTeste, 0.25)
			if len(an.passos) != c.quer {
				t.Fatalf("passos = %d (%+v), quer %d", len(an.passos), an.passos, c.quer)
			}
			if an.temResultado != c.temResultado {
				t.Errorf("temResultado = %v, quer %v", an.temResultado, c.temResultado)
			}
			if !strings.Contains(an.aviso, c.avisoContem) || (c.avisoContem == "" && an.aviso != "") {
				t.Errorf("aviso = %q, quer conter %q", an.aviso, c.avisoContem)
			}
			if c.confere != nil {
				c.confere(t, an)
			}
		})
	}
}

// Dois pedidos no mesmo turno do modelo repetem o usage do turno nas duas linhas: o custo do turno entra uma vez só (rateado) e a soma
// dos passos nunca passa do custo total da execução.
func TestAnalisarStreamNaoDuplicaCustoDoTurnoENuncaPassaDoTotal(t *testing.T) {
	uso := usoTurno(1_000_000, 100_000) // estimativa por tokens: US$ 1,50
	res := map[string]any{"type": "result", "subtype": "success", "result": "ok", "total_cost_usd": 0.50, "usage": usoTurno(10, 20)}
	linhas := []linhaStream{
		linhaJSON(t, t0, usoToolUse("a", "m1", "WebSearch", map[string]any{"query": "x"}, uso)),
		linhaJSON(t, t0.Add(time.Millisecond), usoToolUse("b", "m1", "WebSearch", map[string]any{"query": "y"}, uso)),
		linhaJSON(t, t0.Add(time.Second), resultadoDe("a", "r", false)),
		linhaJSON(t, t0.Add(time.Second), resultadoDe("b", "r", false)),
		linhaJSON(t, t0.Add(2*time.Second), res),
	}
	an := analisarStream(linhas, t0.Add(3*time.Second), precoInTeste, precoOutTeste, 0.25)
	var soma float64
	for _, p := range an.passos {
		soma += p.CustoUSD
	}
	if len(an.passos) != 2 || soma <= 0 || soma > 0.50+1e-9 {
		t.Fatalf("passos=%d soma=%v: quer 2 passos e soma ≤ 0.50 (custo do result)", len(an.passos), soma)
	}
	if d := an.passos[0].CustoUSD - an.passos[1].CustoUSD; d > 1e-9 || d < -1e-9 {
		t.Errorf("custos %v e %v: o turno único deveria ser rateado por igual", an.passos[0].CustoUSD, an.passos[1].CustoUSD)
	}
}

// O resumo nunca carrega segredo: URL com token e pergunta com chave saem mascaradas ou omitidas.
func TestResumoDoPassoNaoCarregaSegredo(t *testing.T) {
	res := map[string]any{"type": "result", "subtype": "success", "result": "ok", "total_cost_usd": 0.01, "usage": usoTurno(1, 1)}
	linhas := []linhaStream{
		linhaJSON(t, t0, usoToolUse("a", "m1", "WebFetch", map[string]any{"url": "https://api.example/x?token=sk-abcdefghijklmnop1234"}, usoTurno(1, 1))),
		linhaJSON(t, t0, resultadoDe("a", "falhou com senha=hunter2 no corpo", true)),
		linhaJSON(t, t0, res),
	}
	an := analisarStream(linhas, t0.Add(time.Second), precoInTeste, precoOutTeste, 0.25)
	if len(an.passos) != 1 {
		t.Fatalf("passos = %d", len(an.passos))
	}
	p := an.passos[0]
	for _, campo := range []string{p.Resumo, p.Erro} {
		if strings.Contains(campo, "sk-abcdefghijklmnop1234") || strings.Contains(campo, "hunter2") {
			t.Errorf("segredo vazou para o passo: %q", campo)
		}
	}
}

// ---- integração: da saída do claude ao banco e à leitura ----

// claudeFalsoStream instala um `claude` que imprime as linhas (uma por vez, com pausa) e sai com o código dado.
func (a *ambiente) claudeFalsoStream(t *testing.T, linhas []map[string]any, pausa string, codigo int) {
	t.Helper()
	dir := t.TempDir()
	var sb strings.Builder
	sb.WriteString("#!/bin/sh\ncat >/dev/null\n")
	for i, l := range linhas {
		b, _ := json.Marshal(l)
		f := filepath.Join(dir, "l"+string(rune('a'+i))+".json")
		if err := os.WriteFile(f, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		sb.WriteString("cat '" + f + "'\nsleep " + pausa + "\n")
	}
	sb.WriteString("exit " + string(rune('0'+codigo)) + "\n")
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(sb.String()), 0o700); err != nil {
		t.Fatal(err)
	}
	a.s.o.ClaudeBin = func() (string, error) { return bin, nil }
}

func streamDeLeitor(final map[string]any) []map[string]any {
	return []map[string]any{
		{"type": "system", "subtype": "init", "session_id": "s"},
		usoToolUse("t1", "m1", "WebSearch", map[string]any{"query": "dólar hoje"}, usoTurno(500, 40)),
		resultadoDe("t1", "cotação 5,40", false),
		usoToolUse("t2", "m2", "WebFetch", map[string]any{"url": "https://exemplo.com.br/cotacao"}, usoTurno(700, 60)),
		resultadoDe("t2", "<html>…</html>", false),
		final,
	}
}

func TestLeitorWebGravaUmPassoPorChamadaEAEntregaContinuaIgual(t *testing.T) {
	a := novoAmbiente(t)
	final := okJSON("Dólar a R$ 5,40."+blocoOK, 0.02)
	a.claudeFalsoStream(t, streamDeLeitor(final), "0.12", 0)
	f := a.novoLeitor(t, "Cotador", nil)
	e := a.rodar(t, f.ID, "k")
	if e.Estado != ExecEntregue {
		t.Fatalf("execução = %s (%s), quer entregue", e.Estado, e.Motivo)
	}
	ps, err := a.s.Passos(context.Background(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].Nome != "WebSearch" || ps[1].Nome != "WebFetch" || ps[0].Ordem != 1 || ps[1].Ordem != 2 {
		t.Fatalf("passos = %+v, quer WebSearch e WebFetch em ordem", ps)
	}
	var soma float64
	for _, p := range ps {
		if p.DuracaoMS < 100 {
			t.Errorf("duração do passo %d = %d ms, quer ≥ 100 (o retorno veio 120 ms depois do pedido)", p.Ordem, p.DuracaoMS)
		}
		soma += p.CustoUSD
	}
	if soma <= 0 || soma > e.CustoUSD+1e-9 {
		t.Errorf("soma dos passos %v vs custo da execução %v: quer 0 < soma ≤ custo", soma, e.CustoUSD)
	}
	if e.CustoUSD != 0.02 {
		t.Errorf("custo da execução = %v, quer 0.02 (o do result do stream)", e.CustoUSD)
	}
}

func TestLeitorPassaStreamJSONComVerboseEAnalistaContinuaComJSON(t *testing.T) {
	a := novoAmbiente(t)
	_, args := a.claudeFalso(t, okJSON("ok"+blocoOK, 0.01), 0)
	f := a.novoLeitor(t, "L", nil)
	a.rodar(t, f.ID, "k")
	l := argsDoFalso(t, args)
	if valorDe(l, "--output-format") != "stream-json" {
		t.Errorf("leitor: --output-format = %q, quer stream-json", valorDe(l, "--output-format"))
	}
	if !strings.Contains(strings.Join(l, " "), "--verbose") {
		t.Errorf("stream-json no -p exige --verbose: args %v", l)
	}
	b := novoAmbiente(t)
	_, args2 := b.claudeFalso(t, okJSON("ok"+blocoOK, 0.01), 0)
	g := b.novoAnalista(t, "A", nil)
	b.rodar(t, g.ID, "k")
	if v := valorDe(argsDoFalso(t, args2), "--output-format"); v != "json" {
		t.Errorf("analista: --output-format = %q, quer json (sem ferramentas não há passos)", v)
	}
}

func TestExecucaoSemPassosDevolveListaVazia(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeFalso(t, okJSON("ok"+blocoOK, 0.01), 0)
	f := a.novoAnalista(t, "Sem", nil)
	e := a.rodar(t, f.ID, "k")
	ps, err := a.s.Passos(context.Background(), e.ID)
	if err != nil || ps == nil || len(ps) != 0 {
		t.Errorf("passos = %v (%v), quer lista vazia não nula", ps, err)
	}
	s := a.ativar(t, a.novoScript(t, "Script", "echo oi", "").ID)
	es := a.rodar(t, s.ID, "k2")
	if ps, err := a.s.Passos(context.Background(), es.ID); err != nil || len(ps) != 0 {
		t.Errorf("script: passos = %v (%v), quer vazia", ps, err)
	}
	if _, err := a.s.Passos(context.Background(), "nao-existe"); err == nil {
		t.Error("execução inexistente deveria dar erro de não encontrada")
	}
}

// Fallback explícito: o formato mudou (um JSON único em vez do stream). A entrega NÃO cai; o motivo fica registrado como passo "aviso".
func TestLeitorComFormatoAntigoEntregaERegistraMotivoDoFallback(t *testing.T) {
	a := novoAmbiente(t)
	a.claudeFalso(t, okJSON("Relatório."+blocoOK, 0.03), 0) // um JSON compacto numa linha só já é stream válido (só o result)
	f := a.novoLeitor(t, "Compacto", nil)
	if e := a.rodar(t, f.ID, "k"); e.Estado != ExecEntregue {
		t.Fatalf("execução = %s (%s)", e.Estado, e.Motivo)
	}
	b := novoAmbiente(t)
	dir := t.TempDir()
	pretty, _ := json.MarshalIndent(okJSON("Relatório."+blocoOK, 0.03), "", "  ")
	arq := filepath.Join(dir, "saida.json")
	if err := os.WriteFile(arq, pretty, 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\ncat '"+arq+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	b.s.o.ClaudeBin = func() (string, error) { return bin, nil }
	g := b.novoLeitor(t, "Antigo", nil)
	e := b.rodar(t, g.ID, "k")
	if e.Estado != ExecEntregue || e.CustoUSD != 0.03 {
		t.Fatalf("execução = %s (%s) custo %v, quer entregue com o custo do JSON (fallback)", e.Estado, e.Motivo, e.CustoUSD)
	}
	ps, _ := b.s.Passos(context.Background(), e.ID)
	if len(ps) != 1 || ps[0].Tipo != PassoAviso || !strings.Contains(ps[0].Erro, "JSON único") {
		t.Errorf("passos = %+v, quer um passo aviso com o motivo do fallback", ps)
	}
}

// Execução cancelada com o claude no meio de uma ferramenta: o passo pendente fica gravado (com erro), a execução termina cancelada.
func TestExecucaoCanceladaGravaOPassoPendente(t *testing.T) {
	a := novoAmbiente(t)
	dir := t.TempDir()
	linha, _ := json.Marshal(usoToolUse("t1", "m1", "WebFetch", map[string]any{"url": "https://lento.example"}, usoTurno(100, 10)))
	arq := filepath.Join(dir, "l.json")
	if err := os.WriteFile(arq, append(linha, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	marca := filepath.Join(dir, "pedido")
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\ncat '"+arq+"'\ntouch '"+marca+"'\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	a.s.o.ClaudeBin = func() (string, error) { return bin, nil }
	f := a.novoLeitor(t, "Cancelado", func(n *Novo) { n.PrazoS = 60 })
	e, err := a.s.Executar(context.Background(), f.ID, false, "k")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(marca); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := a.s.Cancelar(context.Background(), e.ID); err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	got, _, _ := a.s.Execucao(context.Background(), e.ID)
	if got.Estado != ExecCancelada {
		t.Fatalf("execução = %s (%s), quer cancelada", got.Estado, got.Motivo)
	}
	ps, err := a.s.Passos(context.Background(), e.ID)
	if err != nil || len(ps) != 1 || ps[0].Nome != "WebFetch" || !strings.Contains(ps[0].Erro, "encerrada") {
		t.Fatalf("passos = %+v (%v), quer o WebFetch pendente com erro de execução encerrada", ps, err)
	}
	if ps[0].CustoUSD > got.CustoUSD+1e-9 {
		t.Errorf("custo do passo %v > custo da execução %v", ps[0].CustoUSD, got.CustoUSD)
	}
}

// Uma página lida enorme (retorno da ferramenta) não pode empurrar o result para fora do limite nem quebrar o io.Copy do exec; os
// pedaços chegam em escritas arbitrárias e cada linha leva o instante da chegada.
func TestCapturaStreamPaginaGrandeNaoPerdeOResultEWriteDevolveOTamanho(t *testing.T) {
	relogio := t0
	c := &capturaStream{agora: func() time.Time { relogio = relogio.Add(10 * time.Millisecond); return relogio }}
	pagina, _ := json.Marshal(resultadoDe("t1", strings.Repeat("página ", 400_000), false)) // ~2,8 MB numa linha
	pedido, _ := json.Marshal(usoToolUse("t1", "m1", "WebFetch", map[string]any{"url": "https://grande.example"}, usoTurno(10, 5)))
	final, _ := json.Marshal(okJSON("ok"+blocoOK, 0.01))
	tudo := append(append(append(append(pedido, '\n'), pagina...), '\n'), append(final, '\n')...)
	for len(tudo) > 0 {
		n := 7001
		if n > len(tudo) {
			n = len(tudo)
		}
		if w, err := c.Write(tudo[:n]); err != nil || w != n {
			t.Fatalf("Write devolveu (%d, %v), quer (%d, nil)", w, err, n)
		}
		tudo = tudo[n:]
	}
	an := analisarStream(c.linhas(), relogio.Add(time.Second), precoInTeste, precoOutTeste, 0.25)
	if !an.temResultado || len(an.passos) != 1 || an.passos[0].Erro != "" {
		t.Fatalf("resultado=%v passos=%+v: a página grande não pode apagar o result nem o retorno da ferramenta", an.temResultado, an.passos)
	}
	for _, l := range c.linhas() {
		if len(l.b) > 64<<10 {
			t.Errorf("linha de %d bytes retida: a página deveria ter sido encolhida", len(l.b))
		}
	}
}

// Rota: lista ordenada e com os campos do contrato; execução sem passos devolve `passos: []`; execução inexistente é 404.
func TestRotaPassosDaExecucao(t *testing.T) {
	c := novoCliente(t)
	c.amb.claudeFalsoStream(t, streamDeLeitor(okJSON("Dólar a R$ 5,40."+blocoOK, 0.02)), "0.12", 0)
	f := c.amb.novoLeitor(t, "Cotador", nil)
	e := c.amb.rodar(t, f.ID, "k")
	st, b := c.req("GET", "/v1/funcionarios/execucoes/"+e.ID+"/passos", nil)
	if st != 200 {
		t.Fatalf("GET passos = %d %s", st, b)
	}
	var got api.FuncionarioPassos
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Passos) != 2 || got.Passos[0].Nome != "WebSearch" || got.Passos[1].Nome != "WebFetch" || got.Passos[0].Ordem != 1 || got.Passos[0].Tipo != "ferramenta" ||
		got.Passos[0].Resumo != "dólar hoje" || got.Passos[0].DuracaoMS < 100 || got.Passos[0].IniciouEm == "" || got.Passos[0].CustoUSD <= 0 {
		t.Fatalf("passos = %+v", got.Passos)
	}
	// execução sem passos: `passos` é [] (não null)
	s := c.amb.ativar(t, c.amb.novoScript(t, "Script", "echo oi", "").ID)
	es := c.amb.rodar(t, s.ID, "k2")
	st, b = c.req("GET", "/v1/funcionarios/execucoes/"+es.ID+"/passos", nil)
	if st != 200 || !strings.Contains(string(b), `"passos":[]`) {
		t.Fatalf("sem passos: %d %s, quer 200 com \"passos\":[]", st, b)
	}
	if st, _ = c.req("GET", "/v1/funcionarios/execucoes/nao-existe/passos", nil); st != 404 {
		t.Errorf("execução inexistente = %d, quer 404", st)
	}
}
