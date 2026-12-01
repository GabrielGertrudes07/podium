// Comando gerar-contrato gera docs/types.ts (a partir dos tipos de daemon/internal/api) e a tabela de rotas do
// docs/API.md (a partir de api.Rotas). Sem dependência fora da biblioteca padrão. Uso: `go generate ./internal/api`.
//
//	gerar-contrato [-api internal/api] [-docs ../docs] [-saida pasta]
//
// Sem -saida reescreve docs/ no lugar; com -saida grava os dois arquivos lá (o preflight compara com o commit).
package main

import (
	_ "embed"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

//go:embed dicas.txt
var dicasTxt string

func main() {
	pkg := flag.String("api", ".", "pasta do pacote api (Go)")
	docs := flag.String("docs", "../../../docs", "pasta docs/")
	saida := flag.String("saida", "", "pasta de saída (padrão: a própria docs/)")
	flag.Parse()
	if err := gerar(*pkg, *docs, *saida); err != nil {
		fmt.Fprintln(os.Stderr, "gerar-contrato:", err)
		os.Exit(1)
	}
}

func gerar(pkg, docs, saida string) error {
	if saida == "" {
		saida = docs
	}
	p, err := lerPacote(pkg)
	if err != nil {
		return err
	}
	d, err := parseDicas(dicasTxt)
	if err != nil {
		return err
	}
	manual, err := os.ReadFile(filepath.Join(docs, "types.manual.ts"))
	if err != nil {
		return err
	}
	ts, err := gerarTS(p, d, string(manual))
	if err != nil {
		return err
	}
	apiMd, err := os.ReadFile(filepath.Join(docs, "API.md"))
	if err != nil {
		return err
	}
	md, err := gerarRotas(string(apiMd), api.Rotas)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(saida, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(saida, "types.ts"), []byte(ts), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(saida, "API.md"), []byte(md), 0o644)
}
