package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/GabrielGertrudes07/podium/daemon/internal/accounts"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

// runCost trata "podiumd cost collect" (mais subcomandos do build com a tag `privado`) e devolve o código de saída. O banco é <data-dir>/mesa.db (PODIUM_DATA_DIR muda a pasta;
// testes e conferências usam diretório temporário).
func runCost(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "uso: podiumd cost "+custoUso)
		return 2
	}
	dir := dataDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "podiumd cost:", err)
		return 1
	}
	st, err := cost.Open(filepath.Join(dir, "mesa.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "podiumd cost:", err)
		return 1
	}
	defer st.Close()
	if err := st.Migrate(); err != nil {
		fmt.Fprintln(os.Stderr, "podiumd cost: migrations:", err)
		return 1
	}
	prices, err := cost.LoadPrices(os.Getenv("PODIUM_PRICES"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "podiumd cost: preços:", err)
		return 1
	}
	rest := args[1:]
	switch args[0] {
	case "collect":
		home, _ := os.UserHomeDir()
		var cl, cx []string
		if reg, err := accounts.OpenRegistry(accounts.DefaultPath(dataDir())); err == nil {
			cl, cx = (&accounts.Service{Reg: reg}).Roots()
		}
		cl, cx = cost.Roots(home, cl, cx)
		res, err := (&cost.Collector{Store: st, Prices: prices, ClaudeRoots: cl, CodexRoots: cx}).Run()
		if err != nil {
			fmt.Fprintln(os.Stderr, "podiumd cost:", err)
			return 1
		}
		fmt.Printf("arquivos lidos: %d | mensagens novas: %d | linhas puladas: %d | sem preço: %v\n", res.Files, res.Added, res.Skipped, res.Unpriced)
		return 0
	default:
		if code, ok := runCostPrivado(args[0], rest, st, prices); ok {
			return code
		}
		fmt.Fprintf(os.Stderr, "podiumd cost: subcomando desconhecido %q\n", args[0])
		return 2
	}
}
