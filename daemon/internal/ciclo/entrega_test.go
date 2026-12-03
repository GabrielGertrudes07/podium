package ciclo

import "testing"

func TestResultadoPreenchido(t *testing.T) {
	t.Parallel()
	const modelo = "## Resultado\n\n(a executora preenche ao concluir: o que fez, como validou, o que ficou pendente)\n"
	casos := []struct {
		nome, md string
		quer     bool
	}{
		{"texto-modelo", "# Plano 1\n\n" + modelo, false},
		{"seção vazia", "# Plano 1\n\n## Resultado\n\n", false},
		{"sem seção", "# Plano 1\n\n## Itens\n\n- [x] a\n", false},
		{"preenchido", "# Plano 1\n\n## Resultado\n\nFiz X; validei com go test; nada pendente.\n", true},
		{"preenchido e seção seguinte", "## Resultado\n\nFeito.\n\n## Notas\n\nx\n", true},
		{"vazio e seção seguinte com texto", "## Resultado\n\n## Notas\n\ntexto\n", false},
		{"CRLF", "## Resultado\r\n\r\nFeito.\r\n", true},
	}
	for _, tc := range casos {
		if got := ResultadoPreenchido(tc.md); got != tc.quer {
			t.Errorf("%s: ResultadoPreenchido = %v, quer %v", tc.nome, got, tc.quer)
		}
	}
}
