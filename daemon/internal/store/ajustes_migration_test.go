package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"testing"
)

func snapshotMeta(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`SELECT key || '=' || value FROM meta ORDER BY key`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var l []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		l = append(l, s)
	}
	return strings.Join(l, "\n")
}

func ajustesDe(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT escopo || '/' || chave, valor FROM ajuste`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		m[k] = v
	}
	return m
}

// Migration 9980 sobre um banco "de verdade" (arquivo em pasta temporária, nunca a pasta do Podium) com a meta que o app antigo deixou:
// formatos bons, valores fora do limite e lixo. Confere a cópia, que a meta não muda, e o down/up.
func TestMigration9980AjustesCopiaDaMetaEVoltaSemTocarNela(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Down(ctx, 1); err != nil { // volta ao estado anterior (o banco do dono antes da 9980)
		t.Fatalf("down 9980: %v", err)
	}
	if _, err := s.DB().Exec(`SELECT 1 FROM ajuste`); err == nil {
		t.Fatal("depois do down a tabela ajuste não deveria existir")
	}
	seed := map[string]string{
		"automacao:trocar_conta":          "sempre",
		"automacao:rotacionar":            "talvez", // lixo: não copia
		"automacao:reiniciar_ocioso":      "dreno",
		"orquestracao_auto":               "perguntar",
		"retomada_auto":                   "0",
		"consumo_tolerancia":              "1.25",
		"consumo_teto_contexto":           "200000",
		"consumo_teto_executora":          "50", // abaixo do mínimo: não copia
		"tool_search_papeis":              "revisora,integradora",
		"aviso_janela_s":                  "abc", // lixo
		"aviso_urgente_s":                 "5",
		"funcionario:teto_global_mes_usd": "20.5",
		"chave_de_outro_assunto":          "fica",
	}
	for k, v := range seed {
		if _, err := s.DB().Exec(`INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			t.Fatal(err)
		}
	}
	antes := snapshotMeta(t, s.DB())
	s.Close()

	// reabre como o daemon faz e sobe a 9980
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up 9980: %v", err)
	}
	quer := map[string]string{
		"instalacao/automacao.trocar_conta":                 `"sempre"`,
		"instalacao/automacao.reiniciar_ocioso":             `"dreno"`,
		"instalacao/sessoes.orquestracao_auto":              `"perguntar"`,
		"instalacao/sessoes.retomada_auto":                  `false`,
		"instalacao/sessoes.tolerancia_orcamento":           `1.25`,
		"instalacao/sessoes.teto_contexto":                  `200000`,
		"instalacao/sessoes.busca_ferramentas_papeis":       `["revisora","integradora"]`,
		"instalacao/notificacoes.aviso_urgente_s":           `5`,
		"instalacao/custo.funcionarios_teto_global_mes_usd": `20.5`,
	}
	got := ajustesDe(t, s.DB())
	if fmt.Sprint(sortedKV(got)) != fmt.Sprint(sortedKV(quer)) {
		t.Fatalf("cópia da meta diferente do esperado\n got: %v\nquer: %v", sortedKV(got), sortedKV(quer))
	}
	var eventos int
	_ = s.DB().QueryRow(`SELECT COUNT(*) FROM ajuste_evento WHERE origem='migracao' AND lote='migracao-9980' AND antes IS NULL`).Scan(&eventos)
	if eventos != len(quer) {
		t.Fatalf("esperava %d eventos de migração, vieram %d", len(quer), eventos)
	}
	if depois := snapshotMeta(t, s.DB()); depois != antes {
		t.Fatalf("a migration alterou a meta:\nantes:\n%s\ndepois:\n%s", antes, depois)
	}

	// down: só as tabelas novas somem; a meta fica idêntica
	if err := s.Down(ctx, 1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := s.DB().Exec(`SELECT 1 FROM ajuste_evento`); err == nil {
		t.Fatal("down deixou a tabela ajuste_evento")
	}
	if depois := snapshotMeta(t, s.DB()); depois != antes {
		t.Fatalf("o down alterou a meta:\nantes:\n%s\ndepois:\n%s", antes, depois)
	}
	// up de novo: mesma cópia
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("up de novo: %v", err)
	}
	if got2 := ajustesDe(t, s.DB()); fmt.Sprint(sortedKV(got2)) != fmt.Sprint(sortedKV(quer)) {
		t.Fatalf("segunda subida copiou diferente: %v", sortedKV(got2))
	}
}

// Banco sem nada na meta (instalação nova): a cópia é vazia, sem erro, e as tabelas existem.
func TestMigration9980SemMetaNaoCopiaNada(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Down(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`DELETE FROM meta WHERE key LIKE 'automacao:%' OR key LIKE 'consumo_%' OR key LIKE 'funcionario:%'`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(ajustesDe(t, s.DB())); n != 0 {
		t.Fatalf("meta vazia não deveria gerar ajustes, gerou %d", n)
	}
}

func sortedKV(m map[string]string) []string {
	l := make([]string, 0, len(m))
	for k, v := range m {
		l = append(l, k+"="+v)
	}
	sort.Strings(l)
	return l
}
