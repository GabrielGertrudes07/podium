//go:build !privado

package main

import "github.com/GabrielGertrudes07/podium/daemon/internal/cost"

const custoUso = "collect"

// runCostPrivado: no build público não há subcomando extra.
func runCostPrivado(string, []string, *cost.Store, *cost.Prices) (int, bool) { return 0, false }
