package server

import "github.com/GabrielGertrudes07/podium/daemon/internal/status"

func statusPrompt() status.Event { return status.Event{Kind: status.UserPrompt} }
