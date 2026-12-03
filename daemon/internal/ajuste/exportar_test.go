package ajuste

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Defeito nomeado: o export vazar credencial. Põe token no banco por INSERT direto (como um binário velho ou edição à mão) e exige que
// nada disso saia, nem a pasta de credenciais, nem a raiz do projeto sem "caminhos".
func TestExportNuncaLevaSegredoNemCaminho(t *testing.T) {
	s, db, _ := novo(t, nil)
	raiz := filepath.Join(t.TempDir(), "meu-repo")
	for _, q := range [][]any{
		{"instalacao", "projeto.comando_verificacao", `"curl -H 'Authorization: Bearer sk-ant-api03-ABCDEFGHIJKLMNOP' x"`},
		{"projeto:" + raiz, "projeto.comando_teste_afetado", `"ghp_abcdefghijklmnopqrstuvwxyz0123 go test"`},
		{"projeto:" + raiz, "projeto.comando_verificacao", `"scripts/preflight.sh"`},
	} {
		if _, err := db.Exec(`INSERT INTO ajuste(escopo,chave,valor,atualizado_em) VALUES(?,?,?,'x')`, q...); err != nil {
			t.Fatal(err)
		}
	}
	arq, err := s.Exportar(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(arq)
	corpo := string(b)
	for _, proibido := range []string{"sk-ant", "ghp_", "Bearer", ".config/credenciais", raiz, "meu-repo/"} {
		if strings.Contains(corpo, proibido) {
			t.Errorf("o export contém %q:\n%s", proibido, corpo)
		}
	}
	if len(arq.Omitidos) != 1 && len(arq.Omitidos) != 2 {
		t.Fatalf("esperava os segredos em omitidos, veio %v", arq.Omitidos)
	}
	if _, ok := arq.Instalacao["projeto.comando_verificacao"]; ok {
		t.Fatal("ajuste só de projeto saiu na instalação")
	}
	proj, ok := arq.Projetos["meu-repo"]
	if !ok || string(proj["projeto.comando_verificacao"]) != `"scripts/preflight.sh"` {
		t.Fatalf("projeto deveria sair pelo nome da pasta com o comando limpo: %v", arq.Projetos)
	}
	if _, ok := proj["projeto.comando_teste_afetado"]; ok {
		t.Fatal("o comando com token saiu")
	}
	// com caminhos, a chave do projeto é a raiz
	comCam, _ := s.Exportar(ctx, true)
	if _, ok := comCam.Projetos[raiz]; !ok {
		t.Fatalf("com caminhos a chave é a raiz: %v", comCam.Projetos)
	}
	if arq.Formato != "podium-config" || arq.VersaoFormato != 1 || arq.Skills == nil || arq.PredefinicoesUsuario == nil {
		t.Fatalf("cabeçalho do arquivo: %+v", arq)
	}
}

func TestExportProjetosComMesmoNomeDePastaNaoColidem(t *testing.T) {
	s, db, _ := novo(t, nil)
	a, b := filepath.Join(t.TempDir(), "app"), filepath.Join(t.TempDir(), "app")
	for _, r := range []string{a, b} {
		if _, err := db.Exec(`INSERT INTO ajuste(escopo,chave,valor,atualizado_em) VALUES(?, 'projeto.comando_verificacao', '"x"', 'x')`, "projeto:"+r); err != nil {
			t.Fatal(err)
		}
	}
	arq, _ := s.Exportar(ctx, false)
	if _, ok := arq.Projetos["app"]; !ok {
		t.Fatalf("faltou app: %v", arq.Projetos)
	}
	if _, ok := arq.Projetos["app-2"]; !ok {
		t.Fatalf("faltou app-2: %v", arq.Projetos)
	}
}

func arquivo(t *testing.T, mod func(m map[string]any)) []byte {
	t.Helper()
	m := map[string]any{"formato": "podium-config", "versao_formato": 1, "podium": "x", "exportado_em": "x", "predefinicao_base": "completo",
		"instalacao": map[string]any{}, "projetos": map[string]any{}, "skills": map[string]any{}, "predefinicoes_usuario": []any{}}
	mod(m)
	b, _ := json.Marshal(m)
	return b
}

func TestImportSimularMostraDiferencaEIgnoradosSemGravar(t *testing.T) {
	s, db, _ := novo(t, nil)
	corpo := arquivo(t, func(m map[string]any) {
		m["instalacao"] = map[string]any{"sessoes.teto_contexto": 200000, "futuro.novo": true, "projeto.comando_verificacao": "x"}
		m["skills"] = map[string]any{"revisar": true}
		m["projetos"] = map[string]any{"outro-pc": map[string]any{"projeto.comando_verificacao": "x"}}
	})
	r, err := s.Importar(ctx, corpo, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Aplicado || len(r.Diferencas) != 1 || r.Diferencas[0].Chave != "sessoes.teto_contexto" || r.Diferencas[0].Depois != float64(200000) {
		t.Fatalf("simulação: %+v", r)
	}
	quer := map[string]bool{"futuro.novo": true, "projeto.comando_verificacao": true, "skills.revisar": true, "projetos.outro-pc": true}
	for _, ig := range r.Ignorados {
		delete(quer, ig.Chave)
	}
	if len(quer) != 0 {
		t.Fatalf("faltaram ignorados %v; veio %+v", quer, r.Ignorados)
	}
	if contaLinhas(t, db, `SELECT COUNT(*) FROM ajuste WHERE chave='sessoes.teto_contexto'`) != 0 {
		t.Fatal("simular gravou")
	}
}

func TestImportInvalidoBloqueiaTudo(t *testing.T) {
	s, db, _ := novo(t, nil)
	corpo := arquivo(t, func(m map[string]any) {
		m["instalacao"] = map[string]any{"sessoes.teto_contexto": 200000, "sessoes.teto_executora": 3}
	})
	r, err := s.Importar(ctx, corpo, false)
	if err != nil || r.Invalidos["sessoes.teto_executora"] == "" || len(r.Diferencas) != 0 {
		t.Fatalf("valor fora do limite deve bloquear: %v %+v", err, r)
	}
	v, _ := s.Config(ctx, "")
	var c map[string]any
	_ = json.Unmarshal(corpo, &c)
	c["versao"] = v.Versao
	corpo, _ = json.Marshal(c)
	r, err = s.Importar(ctx, corpo, true)
	if err != nil || r.Aplicado || len(r.Invalidos) != 1 {
		t.Fatalf("aplicar com inválido não pode aplicar: %v %+v", err, r)
	}
	if contaLinhas(t, db, `SELECT COUNT(*) FROM ajuste WHERE chave='sessoes.teto_contexto'`) != 0 {
		t.Fatal("o valor bom do arquivo foi gravado mesmo com outro inválido (deveria ser tudo-ou-nada)")
	}
}

func TestImportFormatoMaisNovoOuAlheioEhRecusado(t *testing.T) {
	s, _, _ := novo(t, nil)
	_, err := s.Importar(ctx, []byte(`{"formato":"podium-config","versao_formato":2,"campo_do_futuro":1}`), false)
	var inv *ErroInvalido
	if !errors.As(err, &inv) || !strings.Contains(inv.Msg, "mais nova do Podium. Atualize antes de importar.") {
		t.Fatalf("arquivo de versão futura deve dar a mensagem de atualizar (e não erro de campo): %v", err)
	}
	if _, err := s.Importar(ctx, []byte(`{"formato":"outra-coisa","versao_formato":1}`), false); err == nil {
		t.Fatal("formato alheio deveria ser recusado")
	}
	if _, err := s.Importar(ctx, []byte(`não é json`), false); err == nil {
		t.Fatal("lixo deveria ser recusado")
	}
	if _, err := s.Importar(ctx, arquivo(t, func(m map[string]any) { m["campo_estranho"] = 1 }), false); err == nil {
		t.Fatal("campo desconhecido na versão atual do formato deveria ser recusado (leitura estrita)")
	}
}

func TestImportAplicarGravaUmLoteComProjetoAssociado(t *testing.T) {
	s, db, ev := novo(t, nil)
	pasta := t.TempDir()
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		t.Fatal(err)
	}
	v, _ := s.Config(ctx, "")
	corpo := arquivo(t, func(m map[string]any) {
		m["versao"] = v.Versao
		m["instalacao"] = map[string]any{"sessoes.teto_contexto": 200000, "sessoes.retomada_auto": false}
		m["projetos"] = map[string]any{"meu-app": map[string]any{"projeto.comando_verificacao": "make check"}, "descartado": map[string]any{"projeto.comando_verificacao": "x"}}
		m["associacoes"] = map[string]any{"meu-app": pasta, "descartado": ""}
	})
	r, err := s.Importar(ctx, corpo, true)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Aplicado || r.Lote == "" || len(r.Diferencas) != 3 || r.Versao != v.Versao+1 {
		t.Fatalf("aplicar: %+v", r)
	}
	if n := contaLinhas(t, db, `SELECT COUNT(DISTINCT lote) FROM ajuste_evento WHERE origem='import'`); n != 1 {
		t.Fatalf("o import deve ser UM lote, são %d", n)
	}
	if g, _ := meta(t, db, "retomada_auto"); g != "0" {
		t.Fatalf("a gravação dupla vale para o import: meta retomada_auto=%q", g)
	}
	pj, _ := s.Config(ctx, pasta)
	if pj.Valores["projeto.comando_verificacao"].Valor != "make check" {
		t.Fatalf("projeto associado: %+v", pj.Valores["projeto.comando_verificacao"])
	}
	if ev.n() != 1 {
		t.Fatalf("esperava 1 config_mudou, vieram %d", ev.n())
	}
	var achouDescartado bool
	for _, ig := range r.Ignorados {
		achouDescartado = achouDescartado || ig.Chave == "projetos.descartado"
	}
	if !achouDescartado {
		t.Fatalf("o projeto descartado deveria constar como ignorado: %+v", r.Ignorados)
	}
	// desfazer o lote do import volta tudo
	if _, err := s.Desfazer(ctx, r.Lote); err != nil {
		t.Fatalf("desfazer import: %v", err)
	}
}

func TestImportAplicarComVersaoVelhaDa409(t *testing.T) {
	s, _, _ := novo(t, nil)
	v, _ := s.Config(ctx, "")
	if _, err := s.Alterar(ctx, patch(v.Versao, map[string]any{"sessoes.retomada_auto": false}), true); err != nil {
		t.Fatal(err)
	}
	corpo := arquivo(t, func(m map[string]any) {
		m["versao"] = v.Versao
		m["instalacao"] = map[string]any{"sessoes.teto_contexto": 200000}
	})
	_, err := s.Importar(ctx, corpo, true)
	var ver *ErroVersao
	if !errors.As(err, &ver) {
		t.Fatalf("esperava ErroVersao, veio %v", err)
	}
	if _, err := s.Importar(ctx, arquivo(t, func(m map[string]any) { m["instalacao"] = map[string]any{"sessoes.teto_contexto": 200000} }), true); err == nil {
		t.Fatal("aplicar sem versão deveria falhar")
	}
}

func TestExportDepoisImportEhIdentidade(t *testing.T) {
	a, _, _ := novo(t, nil)
	va, _ := a.Config(ctx, "")
	if _, err := a.Alterar(ctx, patch(va.Versao, map[string]any{"sessoes.teto_contexto": 220000, "automacao.trocar_conta": "sempre", "sessoes.busca_ferramentas_papeis": []string{"revisora"}}), true); err != nil {
		t.Fatal(err)
	}
	arq, _ := a.Exportar(ctx, false)
	b, _, _ := novo(t, nil)
	vb, _ := b.Config(ctx, "")
	arq.Versao = &vb.Versao
	corpo, _ := json.Marshal(arq)
	r, err := b.Importar(ctx, corpo, true)
	if err != nil || !r.Aplicado {
		t.Fatalf("import do próprio export: %v %+v", err, r)
	}
	ca, _ := a.Config(ctx, "")
	cb, _ := b.Config(ctx, "")
	for k, va := range ca.Valores {
		if canon(cb.Valores[k].Valor) != canon(va.Valor) {
			t.Errorf("%s: %v ≠ %v", k, va.Valor, cb.Valores[k].Valor)
		}
	}
	_ = api.ConfigArquivo{}
}
