package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
)

// runMCP é `podiumd mcp --config <arquivo>`: o servidor MCP (stdio) que uma sessão orquestradora
// carrega. Fala só com o daemon, com o token de escopo do arquivo; nunca imprime o token.
func runMCP(args []string, in io.Reader, out io.Writer, errOut io.Writer) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(errOut)
	cfgPath := fs.String("config", "", "arquivo de config da orquestradora (gerado pelo daemon)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *cfgPath == "" {
		fmt.Fprintln(errOut, "podiumd mcp: informe --config")
		return 2
	}
	cfg, err := orchestrator.LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintf(errOut, "podiumd mcp: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv := &orchestrator.MCP{Cfg: cfg}
	if err := srv.Serve(ctx, in, out); err != nil {
		fmt.Fprintf(errOut, "podiumd mcp: %v\n", err)
		return 1
	}
	return 0
}

// runFilhas é `podiumd filhas --config <arquivo> [--desde N]` (plano 29): lê os avisos das executoras sem as
// ferramentas MCP. Usa o token de escopo do arquivo (que o daemon regrava ao relançar a orquestradora).
func runFilhas(args []string, out io.Writer, errOut io.Writer) int {
	fs := flag.NewFlagSet("filhas", flag.ContinueOnError)
	fs.SetOutput(errOut)
	cfgPath := fs.String("config", "", "arquivo de config da orquestradora (o aviso do daemon traz o caminho)")
	desde := fs.Int64("desde", -1, "reler a partir deste cursor, sem consumir (padrão: só o que é novo)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *cfgPath == "" {
		fmt.Fprintln(errOut, "podiumd filhas: informe --config")
		return 2
	}
	cfg, err := orchestrator.LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintf(errOut, "podiumd filhas: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv := &orchestrator.MCP{Cfg: cfg, HTTP: &http.Client{Timeout: 30 * time.Second}}
	var d *int64
	if *desde >= 0 {
		d = desde
	}
	txt, err := srv.FilhasAgora(ctx, d)
	if err != nil {
		fmt.Fprintf(errOut, "podiumd filhas: %v\n", err)
		return 1
	}
	fmt.Fprintln(out, txt)
	return 0
}

// maxChildren lê PODIUM_MAX_CHILDREN (padrão 8; valor inválido é ignorado com aviso no log).
func maxChildren() int {
	v := os.Getenv("PODIUM_MAX_CHILDREN")
	if v == "" {
		return 0
	}
	var n int
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n < 1 || n > 64 {
		fmt.Fprintln(os.Stderr, "podiumd: PODIUM_MAX_CHILDREN inválido (use 1 a 64); usando 8")
		return 0
	}
	return n
}

// stallAfter lê PODIUM_STALL_MIN (minutos, 1 a 1440): quanto tempo uma executora pode ficar parada sem
// reportar concluida antes de a mãe receber o aviso (plano 21). Vazio ou inválido: 0 (o Manager usa 10).
func stallAfter() time.Duration { return minutosDoAmbiente("PODIUM_STALL_MIN", 10) }

// bgStallAfter (plano 62) é o teto da espera por tarefa de segundo plano (PODIUM_BG_STALL_MIN, 1 a 1440; padrão 45).
func bgStallAfter() time.Duration { return minutosDoAmbiente("PODIUM_BG_STALL_MIN", 45) }

func minutosDoAmbiente(nome string, padrao int) time.Duration {
	v := os.Getenv(nome)
	if v == "" {
		return 0
	}
	var n int
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n < 1 || n > 1440 {
		fmt.Fprintf(os.Stderr, "podiumd: %s inválido (use 1 a 1440); usando %d\n", nome, padrao)
		return 0
	}
	return time.Duration(n) * time.Minute
}
