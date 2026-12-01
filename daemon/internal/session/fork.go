package session

import (
	"context"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Fork (plano 41) abre uma sessão NOVA com a conversa da origem copiada (`claude --resume <arquivo> --fork-session`).
// A origem não é tocada: viva continua viva, encerrada continua encerrada. A nova herda pasta, área, modelo, esforço,
// modos do plano 37 e parent_id (fork de executora continua filha da mesma orquestradora); não herda orchestrator.
// Só Claude: o Codex não tem equivalente do --fork-session.
func (m *Manager) Fork(ctx context.Context, id string, req api.ForkRequest) (api.Session, error) {
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.Session{}, err
	}
	if x.Agent != api.AgentClaude {
		return api.Session{}, &InvalidError{"fork só existe para sessões do Claude: o Codex não tem como duplicar a conversa"}
	}
	if m.forkSource(ctx, id) == "" {
		return api.Session{}, &InvalidError{"a sessão ainda não tem conversa gravada para duplicar: envie ao menos uma mensagem nela antes"}
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = clipRunes(strings.TrimSpace(x.Title), 190) + " (fork)"
	}
	acc := x.Account
	if strings.TrimSpace(req.Account) != "" {
		acc = req.Account
	}
	skills := !x.NoSkills
	modo := api.ModeTerminal
	if x.Mode == api.ModeChat && m.opt.ChatEnabled { // plano 67a: o fork de uma conversa do chat continua no chat
		modo = api.ModeChat
	}
	creq := api.CreateSessionRequest{Title: title, Area: x.Area, Agent: x.Agent, Model: x.Model, Effort: x.Effort, Account: acc,
		Folder: x.Folder, ParentID: x.ParentID, Worktree: req.Worktree, Lean: x.Lean, Skills: &skills, Chrome: x.Chrome, Lab: m.st.IsLab(ctx, x.ID), Mode: modo}
	out, _, err := m.create(ctx, creq, "", "", nil, &id)
	return out, err
}

// forkSource devolve o arquivo de sessão da conversa de origem ("" se a sessão sumiu ou ainda não tem conversa gravada).
func (m *Manager) forkSource(ctx context.Context, originID string) string {
	if m.opt.Transcript == nil {
		return ""
	}
	o, err := m.st.GetSession(ctx, originID)
	if err != nil {
		return ""
	}
	return m.opt.Transcript(o)
}
