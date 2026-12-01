package main

import (
	"context"
	"os"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/hook"
)

// runHook trata `podiumd hook <Evento>` (chamado pelos hooks do Claude Code). Nunca atrapalha o
// agente: qualquer falha (daemon fora do ar, sessão desconhecida) termina em silêncio com código 0.
func runHook(args []string) int {
	if len(args) < 1 {
		return 0
	}
	limit := 4 * time.Second
	if args[0] == "PermissionRequest" {
		limit = (hook.PermissionTimeoutSeconds + 60) * time.Second // o daemon segura até o dono decidir
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	// stdout só recebe a decisão do PermissionRequest (JSON); qualquer outra coisa nunca é impressa.
	_ = hook.SendWait(ctx, os.Getenv("PODIUM_HOOK_SOCK"), os.Getenv("PODIUM_SESSION_ID"), args[0], os.Stdin, os.Stdout)
	return 0
}
