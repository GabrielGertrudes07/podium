package hook

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type entry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

type matcher struct {
	Hooks []entry `json:"hooks"`
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// SettingsJSON gera o conteúdo de `--settings`: um hook por evento chamando `<exe> hook <Evento>`.
// Hooks SÍNCRONOS de propósito: assíncronos podem chegar fora de ordem (um PostToolUse depois do
// Stop deixaria a sessão parada como ativa). O custo é um processo curto por evento.
func SettingsJSON(exe string) ([]byte, error) { return settingsJSON(exe, false) }

// SettingsJSONChat é o SettingsJSON do modo chat (plano 67a): sem o hook PermissionRequest. No chat quem pede a decisão é o
// `can_use_tool` do stream-json (permission-prompt-tool stdio); com os dois ativos o mesmo pedido apareceria duas vezes na fila.
func SettingsJSONChat(exe string) ([]byte, error) { return settingsJSON(exe, true) }

func settingsJSON(exe string, chat bool) ([]byte, error) {
	hooks := map[string][]matcher{}
	for _, ev := range Events {
		if chat && ev == "PermissionRequest" {
			continue
		}
		timeout := 5
		if ev == "PermissionRequest" {
			timeout = PermissionTimeoutSeconds // espera o dono; quem expira é o daemon (nega)
		}
		hooks[ev] = []matcher{{Hooks: []entry{{Type: "command", Command: shellQuote(exe) + " hook " + ev, Timeout: timeout}}}}
	}
	return json.MarshalIndent(map[string]any{"hooks": hooks}, "", "  ")
}

// WriteSettings grava o arquivo em <dir>/claude-hooks.json (0600) e devolve o caminho.
// É reescrito a cada início do daemon, então segue o caminho do binário atual.
func WriteSettings(dir, exe string) (string, error) {
	return writeSettings(dir, exe, "claude-hooks.json", SettingsJSON)
}

// WriteSettingsChat grava <dir>/claude-hooks-chat.json (0600), os hooks do modo chat.
func WriteSettingsChat(dir, exe string) (string, error) {
	return writeSettings(dir, exe, "claude-hooks-chat.json", SettingsJSONChat)
}

func writeSettings(dir, exe, name string, gen func(string) ([]byte, error)) (string, error) {
	b, err := gen(exe)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(dir, name)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return "", fmt.Errorf("settings dos hooks: %w", err)
	}
	return p, os.Rename(tmp, p)
}
