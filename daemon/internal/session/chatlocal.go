package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 25: no modo chat o `claude` roda em stream-json e responde "/x isn't available in this environment" a todo comando
// interativo (`/mcp` hoje devolve só uma contagem). Digitado no chat, esse comando não vai ao agente: o daemon responde na hora,
// em português, dizendo onde fazer a coisa no Podium. Não abre turno, não gasta token e não conta como entrada (InputSent).

var (
	errClientID  = errors.New("client_id é obrigatório (até 100 bytes)")
	errChatMorto = errors.New("o processo do chat já terminou")
)

const (
	textoMCP = "O /mcp é um menu do terminal e não funciona no chat. Para ligar, desligar ou entrar num conector (MCP), use o menu **+ › Conectores** aqui do chat. " +
		"Se um conector pedir login, o botão de entrar fica nele; se não abrir por ali, abra a sessão como terminal e rode /mcp."
	textoMenuTerminal = "O /%s é um menu do terminal e não funciona no chat. Para usá-lo, abra esta sessão como terminal (troca de modo) e digite o comando lá."
)

// comandosLocais é o que o chat responde sozinho. Chave = nome sem a barra; valor "" = o texto genérico do menu de terminal.
var comandosLocais = map[string]string{
	"mcp":    textoMCP,
	"login":  "O login da conta é feito pelo Podium, em **Contas**, e não por um comando do chat. Se a conta desta sessão pediu login, entre por lá.",
	"logout": "Sair da conta é feito pelo Podium, em **Contas**, e não por um comando do chat.",
	"resume": "O /resume não existe no chat. As conversas anteriores estão em **Histórico**, no Podium; para continuar uma, abra-a por lá.",
	"status": "O /status não existe no chat. O estado da sessão (modelo, conta, custo e pasta) aparece no cabeçalho e no painel da sessão.",
	"memory": "", "permissions": "", "hooks": "", "plugin": "", "plugins": "", "ide": "", "theme": "", "vim": "", "terminal-setup": "",
}

// ComandoLocal diz se o texto é só um comando interativo que o chat responde sozinho e devolve a resposta. Texto com argumentos
// ("/mcp list") ou com outro conteúdo não conta: vai ao agente como qualquer mensagem.
func ComandoLocal(texto string) (string, bool) {
	t := strings.TrimSpace(texto)
	if !strings.HasPrefix(t, "/") || strings.ContainsAny(t, " \t\r\n") {
		return "", false
	}
	nome := strings.ToLower(t[1:])
	resp, ok := comandosLocais[nome]
	if !ok {
		return "", false
	}
	if resp == "" {
		resp = strings.Replace(textoMenuTerminal, "%s", nome, 1)
	}
	return resp, true
}

// temComandoProprio diz se o usuário (configDir da conta; "" = ~/.claude) ou o projeto (folder) tem um comando ou skill com o nome do
// texto ("/status" → .claude/commands/status.md ou .claude/skills/status/SKILL.md). Aí o texto vai ao agente, não à resposta do daemon:
// o comando do projeto vence o interativo embutido. texto precisa ter passado por ComandoLocal (nome de uma chave conhecida).
func temComandoProprio(texto, folder, configDir string) bool {
	nome := strings.ToLower(strings.TrimSpace(texto)[1:])
	if configDir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			configDir = filepath.Join(h, ".claude")
		}
	}
	for _, base := range []string{filepath.Join(folder, ".claude"), configDir} {
		if base == "" || base == ".claude" {
			continue
		}
		for _, p := range []string{filepath.Join(base, "commands", nome+".md"), filepath.Join(base, "skills", nome, "SKILL.md")} {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return true
			}
		}
	}
	return false
}

// ResponderLocal registra a mensagem do dono e a resposta do daemon no chat sem abrir turno nem falar com o agente. Repetir o
// client_id não duplica (Duplicate). Devolve erro se o processo do chat já terminou.
func (r *ChatRunner) ResponderLocal(req api.ChatMessageRequest, resposta string) (api.ChatMessageResponse, error) {
	res := api.ChatMessageResponse{ClientID: req.ClientID}
	if req.ClientID == "" || len(req.ClientID) > 100 {
		return res, errClientID
	}
	r.mu.Lock()
	if r.dead {
		r.mu.Unlock()
		return res, errChatMorto
	}
	if _, dup := r.idem[req.ClientID]; dup {
		r.mu.Unlock()
		res.Duplicate = true
		return res, nil
	}
	r.idem[req.ClientID] = struct{}{}
	r.idemOrder = append(r.idemOrder, req.ClientID)
	if len(r.idemOrder) > 2000 {
		delete(r.idem, r.idemOrder[0])
		r.idemOrder = r.idemOrder[1:]
	}
	r.emitLocked(api.ChatEvent{Kind: api.ChatMessage, Role: "user", Blocks: []api.ChatBlock{{Type: api.BlockText, Text: strings.TrimSpace(req.Text)}}})
	r.emitLocked(api.ChatEvent{Kind: api.ChatMessage, Role: "assistant", Blocks: []api.ChatBlock{{Type: api.BlockText, Text: resposta}}})
	r.mu.Unlock()
	return res, nil
}
