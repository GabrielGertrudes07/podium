package funcionario

import (
	"testing"
	"time"
)

func TestParseCronEProxima(t *testing.T) {
	sp, _ := carregarFuso("America/Sao_Paulo")
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("sem banco de fusos")
	}
	casos := []struct {
		nome, expr string
		loc        *time.Location
		depois     string
		quer       string // UTC, escrito à mão
	}{
		// 2026-12-04 é sexta; dia útil às 8h de São Paulo (UTC-3) = 11h UTC
		{"dia útil 8h, sexta à tarde → segunda", "0 8 * * 1-5", sp, "2026-12-04T15:00:00Z", "2026-12-07T11:00:00Z"},
		{"dia útil 8h, segunda antes das 8h", "0 8 * * 1-5", sp, "2026-12-07T10:59:00Z", "2026-12-07T11:00:00Z"},
		{"estritamente depois: no horário exato vai para o próximo", "0 8 * * 1-5", sp, "2026-12-07T11:00:00Z", "2026-12-08T11:00:00Z"},
		{"a cada 15 min", "*/15 * * * *", sp, "2026-12-07T11:07:30Z", "2026-12-07T11:15:00Z"},
		{"lista de horas", "30 9,17 * * *", sp, "2026-12-07T13:00:00Z", "2026-12-07T20:30:00Z"},
		{"dia do mês e dia da semana restritos casam por OU", "0 0 13 * 5", sp, "2026-12-01T00:00:00Z", "2026-12-04T03:00:00Z"},
		{"7 é domingo", "0 12 * * 7", sp, "2026-12-07T00:00:00Z", "2026-12-13T15:00:00Z"},
		{"dia 29 de fevereiro só em ano bissexto", "0 0 29 2 *", sp, "2026-12-01T00:00:00Z", "2028-02-29T03:00:00Z"},
		{"troca de fuso: mesma agenda em Nova York (UTC-5 em dezembro)", "0 8 * * 1-5", ny, "2026-12-04T15:00:00Z", "2026-12-07T13:00:00Z"},
		{"a/n: de 10 até 59 de 20 em 20", "10/20 * * * *", sp, "2026-12-07T11:00:00Z", "2026-12-07T11:10:00Z"},
	}
	for _, c := range casos {
		ag, err := ParseCron(c.expr)
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		dep, _ := time.Parse(time.RFC3339, c.depois)
		got := ag.Proxima(dep, c.loc).UTC().Format(time.RFC3339)
		if got != c.quer {
			t.Errorf("%s: Proxima = %s, quer %s", c.nome, got, c.quer)
		}
	}
}

func TestParseCronRecusaInvalidos(t *testing.T) {
	for _, e := range []string{"", "* * * *", "* * * * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "* * * * 8", "a * * * *", "*/0 * * * *", "5-1 * * * *", "1,,2 * * * *"} {
		if _, err := ParseCron(e); err == nil {
			t.Errorf("ParseCron(%q) deveria recusar", e)
		}
	}
}

func TestHorarioInexistenteNaTrocaDeFusoEDescartado(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("sem banco de fusos")
	}
	// 2026-03-08 02:30 não existe em Nova York (o relógio pula de 02:00 para 03:00): a agenda das 2h30 vai para o dia seguinte.
	ag, _ := ParseCron("30 2 * * *")
	dep, _ := time.Parse(time.RFC3339, "2026-03-08T00:00:00Z")
	got := ag.Proxima(dep, ny)
	if got.In(ny).Day() != 9 || got.In(ny).Hour() != 2 || got.In(ny).Minute() != 30 {
		t.Errorf("Proxima = %s, quer 09/03 02:30 de Nova York", got.In(ny))
	}
}
