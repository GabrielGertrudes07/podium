package ajuste

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

var ctx = context.Background()

func TestResolucaoProjetoInstalacaoPredefinicaoPadrao(t *testing.T) {
	s, _, _ := novo(t, func(o *Options) {
		o.Predefinicao = func(context.Context) (string, map[string]any) {
			return "cautelosa", map[string]any{"sessoes.teto_contexto": 300000, "sessoes.teto_executora": 250000}
		}
	})
	raiz := t.TempDir()
	v, _ := s.Config(ctx, "")
	if g := v.Valores["sessoes.teto_contexto"]; g.Origem != api.ConfigOrigemPredefinic || g.Valor != int64(300000) {
		t.Fatalf("predefinição deveria valer: %+v", g)
	}
	if g := v.Valores["sessoes.tolerancia_orcamento"]; g.Origem != api.ConfigOrigemPadrao || g.Valor != 1.0 {
		t.Fatalf("sem nada gravado vale o padrão: %+v", g)
	}
	if _, err := s.Alterar(ctx, patch(v.Versao, map[string]any{"sessoes.teto_contexto": 200000}), true); err != nil {
		t.Fatal(err)
	}
	pv, _ := s.Config(ctx, "")
	if g := pv.Valores["sessoes.teto_contexto"]; g.Origem != api.ConfigOrigemInstalacao || g.Valor != int64(200000) {
		t.Fatalf("instalação vence a predefinição: %+v", g)
	}
	// por projeto: comando de teste existe só no escopo projeto; some na instalação
	if _, ok := pv.Valores["projeto.comando_teste_afetado"]; ok {
		t.Fatal("ajuste só de projeto não deve aparecer na instalação")
	}
	req := patch(pv.Versao, map[string]any{"projeto.comando_teste_afetado": "go test ./..."})
	req.Projeto = raiz
	if _, err := s.Alterar(ctx, req, true); err != nil {
		t.Fatal(err)
	}
	pj, _ := s.Config(ctx, raiz)
	if g := pj.Valores["projeto.comando_teste_afetado"]; g.Origem != api.ConfigOrigemProjeto || g.Valor != "go test ./..." {
		t.Fatalf("valor do projeto: %+v", g)
	}
	if g := pj.Valores["sessoes.teto_contexto"]; g.Origem != api.ConfigOrigemInstalacao {
		t.Fatalf("o projeto herda a instalação: %+v", g)
	}
}

func TestAmbienteTravaAChave(t *testing.T) {
	itens := append([]Item{}, Catalogo()...)
	for i := range itens {
		if itens[i].Chave == "sessoes.teto_contexto" {
			itens[i].Ambiente = "PODIUM_TETO_TESTE"
		}
	}
	s, _, _ := novo(t, func(o *Options) {
		o.Itens = itens
		o.Env = func(k string) string {
			if k == "PODIUM_TETO_TESTE" {
				return "400000"
			}
			return ""
		}
	})
	v, _ := s.Config(ctx, "")
	g := v.Valores["sessoes.teto_contexto"]
	if g.Origem != api.ConfigOrigemAmbiente || g.Valor != int64(400000) || len(v.Ambiente) != 1 || v.Ambiente[0] != "sessoes.teto_contexto" {
		t.Fatalf("valor do ambiente deveria vencer e listar a chave: %+v %v", g, v.Ambiente)
	}
	_, err := s.Alterar(ctx, patch(v.Versao, map[string]any{"sessoes.teto_contexto": 200000, "sessoes.retomada_auto": false}), true)
	var trv *ErroTravado
	if !errors.As(err, &trv) || !strings.Contains(trv.Msg, "PODIUM_TETO_TESTE") {
		t.Fatalf("esperava ErroTravado citando a variável, veio %v", err)
	}
	if r, _ := s.Config(ctx, ""); r.Valores["sessoes.retomada_auto"].Origem != api.ConfigOrigemPadrao {
		t.Fatal("a chave livre do mesmo pedido não pode ser gravada quando outra está travada")
	}
}

func TestPatchInvalidoNaoGravaNada(t *testing.T) {
	s, db, ev := novo(t, nil)
	_, err := s.Alterar(ctx, patch(0, map[string]any{
		"sessoes.teto_contexto":       200000,   // bom
		"sessoes.teto_executora":      5,        // abaixo do mínimo
		"automacao.rotacionar":        "talvez", // fora das opções
		"nao.existe":                  1,        // desconhecida
		"projeto.comando_verificacao": "x",      // só de projeto, sem projeto informado
	}), true)
	var inv *ErroInvalido
	if !errors.As(err, &inv) || len(inv.Erros) != 4 {
		t.Fatalf("esperava 4 erros, veio %v", err)
	}
	for _, k := range []string{"sessoes.teto_executora", "automacao.rotacionar", "nao.existe", "projeto.comando_verificacao"} {
		if inv.Erros[k] == "" {
			t.Errorf("faltou erro para %s", k)
		}
	}
	// a migration já copiou o teto global (15) da meta: 1 linha e 1 evento de base
	if n := contaLinhas(t, db, `SELECT COUNT(*) FROM ajuste`) + contaLinhas(t, db, `SELECT COUNT(*) FROM ajuste_evento`); n != 2 {
		t.Fatalf("PATCH inválido gravou linhas (total %d, base 2)", n)
	}
	if _, ok := meta(t, db, "consumo_teto_contexto"); ok || ev.n() != 0 {
		t.Fatal("PATCH inválido tocou a meta ou publicou evento")
	}
}

func TestVersaoDesatualizadaRetorna409ComValoresAtuais(t *testing.T) {
	s, _, ev := novo(t, nil)
	a, _ := s.Config(ctx, "") // dois dispositivos leram a mesma versão
	if _, err := s.Alterar(ctx, patch(a.Versao, map[string]any{"sessoes.retomada_auto": false}), true); err != nil {
		t.Fatal(err)
	}
	_, err := s.Alterar(ctx, patch(a.Versao, map[string]any{"sessoes.teto_contexto": 200000}), true)
	var ver *ErroVersao
	if !errors.As(err, &ver) {
		t.Fatalf("esperava ErroVersao, veio %v", err)
	}
	if ver.Atual != a.Versao+1 || ver.Valores.Valores["sessoes.retomada_auto"].Valor != false {
		t.Fatalf("o 409 deve trazer a versão e os valores atuais: %+v", ver)
	}
	if v, _ := s.Config(ctx, ""); v.Valores["sessoes.teto_contexto"].Origem != api.ConfigOrigemPadrao {
		t.Fatal("o PATCH recusado gravou mesmo assim")
	}
	if ev.n() != 1 {
		t.Fatalf("esperava 1 evento config_mudou (só do PATCH aceito), vieram %d", ev.n())
	}
}

func TestGravacaoDuplaEscreveFormatoAntigoNaMeta(t *testing.T) {
	s, db, _ := novo(t, nil)
	v, _ := s.Config(ctx, "")
	_, err := s.Alterar(ctx, patch(v.Versao, map[string]any{
		"sessoes.retomada_auto": false, "sessoes.teto_contexto": 200000, "sessoes.tolerancia_orcamento": 1.25,
		"automacao.rotacionar": "sempre", "sessoes.busca_ferramentas_papeis": []string{},
	}), true)
	if err != nil {
		t.Fatal(err)
	}
	quer := map[string]string{"retomada_auto": "0", "consumo_teto_contexto": "200000", "consumo_tolerancia": "1.25", "automacao:rotacionar": "sempre", "tool_search_papeis": "nenhum"}
	for k, q := range quer {
		if g, ok := meta(t, db, k); !ok || g != q {
			t.Errorf("meta[%s] = %q (existe=%v), esperava %q", k, g, ok, q)
		}
	}
	// reset (null) apaga a linha do ajuste E a chave da meta
	v, _ = s.Config(ctx, "")
	if _, err := s.Alterar(ctx, patch(v.Versao, map[string]any{"sessoes.teto_contexto": nil}), true); err != nil {
		t.Fatal(err)
	}
	if _, ok := meta(t, db, "consumo_teto_contexto"); ok {
		t.Error("reset deixou a chave antiga na meta")
	}
	if n := contaLinhas(t, db, `SELECT COUNT(*) FROM ajuste WHERE chave='sessoes.teto_contexto'`); n != 0 {
		t.Error("reset deixou a linha do ajuste")
	}
}

func TestSincronizarTrazEscritaDiretaNaMeta(t *testing.T) {
	s, db, ev := novo(t, nil)
	setMeta(t, db, "automacao:trocar_conta", "nunca")
	setMeta(t, db, "consumo_teto_executora", "180000")
	setMeta(t, db, "consumo_teto_contexto", "lixo") // ilegível: o daemon o trata como padrão; não entra
	if err := s.Sincronizar(ctx); err != nil {
		t.Fatal(err)
	}
	v, _ := s.Config(ctx, "")
	if g := v.Valores["automacao.trocar_conta"]; g.Valor != "nunca" || g.Origem != api.ConfigOrigemInstalacao {
		t.Fatalf("automação escrita na meta não chegou: %+v", g)
	}
	if g := v.Valores["sessoes.teto_executora"]; g.Valor != int64(180000) {
		t.Fatalf("teto não chegou: %+v", g)
	}
	if v.Valores["sessoes.teto_contexto"].Origem != api.ConfigOrigemPadrao {
		t.Fatal("valor ilegível na meta virou ajuste")
	}
	if v.Versao != 1 || ev.n() != 1 || len(ev.lst[0].Chaves) != 2 {
		t.Fatalf("esperava versão 1 e 1 evento com 2 chaves: v=%d eventos=%v", v.Versao, ev.lst)
	}
	if n := contaLinhas(t, db, `SELECT COUNT(*) FROM ajuste_evento WHERE origem='tela'`); n != 2 {
		t.Fatalf("esperava 2 eventos de histórico, vieram %d", n)
	}
	// idempotente: sem mudança na meta, nada novo
	if err := s.Sincronizar(ctx); err != nil {
		t.Fatal(err)
	}
	if v2, _ := s.Config(ctx, ""); v2.Versao != 1 || ev.n() != 1 {
		t.Fatalf("Sincronizar repetido não pode subir a versão: %d, eventos %d", v2.Versao, ev.n())
	}
}

func TestEscritaNaMetaInvalidaOPatchComVersaoAntiga(t *testing.T) {
	s, db, _ := novo(t, nil)
	v, _ := s.Config(ctx, "")
	setMeta(t, db, "retomada_auto", "0") // rota antiga gravou depois que o app leu
	_, err := s.Alterar(ctx, patch(v.Versao, map[string]any{"sessoes.teto_contexto": 200000}), true)
	var ver *ErroVersao
	if !errors.As(err, &ver) {
		t.Fatalf("o app com versão velha deveria receber 409, veio %v", err)
	}
}

func TestHistoricoEDesfazer(t *testing.T) {
	s, db, _ := novo(t, nil)
	v, _ := s.Config(ctx, "")
	r1, _ := s.Alterar(ctx, patch(v.Versao, map[string]any{"sessoes.teto_contexto": 200000}), true)
	r2, err := s.Alterar(ctx, patch(r1.Versao, map[string]any{"sessoes.teto_contexto": 250000}), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Desfazer(ctx, r1.Lote); err == nil {
		t.Fatal("desfazer o lote 1 depois do lote 2 deveria dar conflito")
	} else if _, ok := err.(*ErroConflito); !ok {
		t.Fatalf("esperava ErroConflito, veio %v", err)
	}
	d, err := s.Desfazer(ctx, r2.Lote)
	if err != nil {
		t.Fatal(err)
	}
	if d.Valores["sessoes.teto_contexto"].Valor != int64(200000) {
		t.Fatalf("desfazer deve voltar ao valor anterior: %+v", d.Valores["sessoes.teto_contexto"])
	}
	if g, _ := meta(t, db, "consumo_teto_contexto"); g != "200000" {
		t.Fatalf("a meta deve acompanhar o desfazer, veio %q", g)
	}
	h, _ := s.Historico(ctx, 10)
	if len(h) != 4 || h[0].Origem != api.ConfigLoteDesfazer || !h[0].Desfazivel {
		t.Fatalf("histórico: %+v", h)
	}
	if _, err := s.Desfazer(ctx, "lote-que-nao-existe"); err == nil {
		t.Fatal("lote inexistente deveria falhar")
	} else if _, ok := err.(*ErroNaoEncontrado); !ok {
		t.Fatalf("esperava ErroNaoEncontrado, veio %v", err)
	}
	// o lote da cópia inicial (migração) não se desfaz
	if _, err := db.Exec(`INSERT INTO ajuste(escopo,chave,valor,atualizado_em) VALUES('instalacao','sessoes.retomada_auto','false','x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ajuste_evento(em,escopo,chave,antes,depois,origem,lote) VALUES('x','instalacao','sessoes.retomada_auto',NULL,'false','migracao','mig1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Desfazer(ctx, "mig1"); err == nil {
		t.Fatal("a cópia da migração não pode ser desfeita")
	}
}

func TestChaveDesconhecidaNoBancoEhIgnoradaEPreservada(t *testing.T) {
	s, db, _ := novo(t, nil)
	if _, err := db.Exec(`INSERT INTO ajuste(escopo,chave,valor,atualizado_em) VALUES('instalacao','futuro.coisa','1','x'),('instalacao','sessoes.teto_contexto','"texto"','x')`); err != nil {
		t.Fatal(err)
	}
	v, err := s.Config(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Valores["futuro.coisa"]; ok {
		t.Fatal("chave fora do catálogo apareceu")
	}
	if v.Valores["sessoes.teto_contexto"].Origem != api.ConfigOrigemPadrao {
		t.Fatal("valor inválido no banco deveria cair no padrão")
	}
	r, _ := s.Alterar(ctx, patch(v.Versao, map[string]any{"sessoes.retomada_auto": false}), true)
	_ = r
	if n := contaLinhas(t, db, `SELECT COUNT(*) FROM ajuste WHERE chave='futuro.coisa'`); n != 1 {
		t.Fatal("a chave desconhecida foi apagada: um binário mais novo precisa dela")
	}
}

func TestTextoComSegredoEhRecusado(t *testing.T) {
	s, db, _ := novo(t, nil)
	req := patch(0, map[string]any{"projeto.comando_verificacao": "curl -H 'Authorization: Bearer abcdefghijklmnop1234567890' x"})
	req.Projeto = t.TempDir()
	_, err := s.Alterar(ctx, req, true)
	var inv *ErroInvalido
	if !errors.As(err, &inv) || inv.Erros["projeto.comando_verificacao"] == "" {
		t.Fatalf("texto com credencial deveria ser recusado: %v", err)
	}
	if n := contaLinhas(t, db, `SELECT COUNT(*) FROM ajuste WHERE chave LIKE 'projeto.%'`); n != 0 {
		t.Fatal("gravou texto com segredo")
	}
	if !ContemSegredo("sk-ant-api03-abcdefghijkl") || ContemSegredo("go test ./...") {
		t.Fatal("ContemSegredo errou nos casos básicos")
	}
}

func TestSimularNaoGravaEMostraDiferenca(t *testing.T) {
	s, db, _ := novo(t, nil)
	v, _ := s.Config(ctx, "")
	r, err := s.Alterar(ctx, patch(v.Versao, map[string]any{"sessoes.teto_contexto": 200000}), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Diferencas) != 1 || r.Diferencas[0].Depois != float64(200000) || r.Diferencas[0].Antes != nil || r.Lote != "" {
		t.Fatalf("simulação: %+v", r)
	}
	if contaLinhas(t, db, `SELECT COUNT(*) FROM ajuste WHERE chave='sessoes.teto_contexto'`) != 0 {
		t.Fatal("simular gravou")
	}
	if r.Impacto.Sessoes == nil || r.Impacto.Funcionalidades == nil || r.Impacto.Avisos == nil {
		t.Fatal("impacto deve trazer listas, nunca null")
	}
	b, _ := json.Marshal(r.Impacto)
	if strings.Contains(string(b), "null") {
		t.Fatalf("impacto com null: %s", b)
	}
}
