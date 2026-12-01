package main

import (
	"io"

	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

// runPrecos imprime o prices.json embutido e sai 0. Não abre banco, socket, porta nem trava de instância:
// é a fonte única da tabela para ferramentas de fora (ex.: um script seu de custo).
func runPrecos(out io.Writer) int {
	if _, err := out.Write(cost.EmbeddedPricesJSON()); err != nil {
		return 1
	}
	return 0
}
