package session

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Update troca o modelo e/ou o esforço da sessão (PATCH /v1/sessions/{id}, plano 88). O valor novo vale a partir da PRÓXIMA mensagem:
//   - sessão encerrada: só grava, o próximo Resume sobe com ele;
//   - sessão viva em modo chat e parada: encerra o runner e sobe de novo com --resume e o valor novo (o histórico não se perde: o
//     jsonl do claude é a fonte e o 67F o semeia). O esforço só entra por argv (o stream-json não tem pedido de controle para ele) e a
//     troca de modelo no meio do processo (set_model) não atualiza o esforço, então os dois seguem o mesmo caminho, o que prova um só;
//   - sessão trabalhando (turno rodando, pedido pendente), plano 103: o MODELO troca na hora por control_request set_model (sem reiniciar
//     o processo; vale na próxima chamada à API, provado com o claude 2.1.332); o ESFORÇO só entra por argv, então fica agendado e é
//     aplicado uma vez na próxima parada (Session.pending_change mostra o que espera);
//   - sessão viva em terminal: 400, o terminal troca por /model dentro do agente.
//
// Repetir o valor atual é idempotente (não reinicia nada).
func (m *Manager) Update(ctx context.Context, id string, req api.UpdateSessionRequest) (api.Session, error) {
	if req.Model == nil && req.Effort == nil {
		return api.Session{}, &InvalidError{"informe model e/ou effort"}
	}
	if err := m.recusaSeMovendo(id); err != nil {
		return api.Session{}, err
	}
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.Session{}, err
	}
	model, effort := x.Model, x.Effort
	if req.Model != nil {
		model = strings.TrimSpace(*req.Model)
		if model == "" {
			return api.Session{}, &InvalidError{"model não pode ser vazio"}
		}
		if m.opt.ModeloValido != nil && !m.opt.ModeloValido(model, x.Agent) {
			msg := "model fora do catálogo: escolha um modelo da lista (GET /v1/models)"
			if m.opt.ModelosDoAgente != nil {
				if ids := m.opt.ModelosDoAgente(x.Agent); len(ids) > 0 {
					msg = "model fora do catálogo; modelos válidos: " + strings.Join(ids, ", ")
				}
			}
			return api.Session{}, &InvalidError{msg}
		}
	}
	if req.Effort != nil {
		effort = *req.Effort
		if !api.EffortValido(effort) {
			return api.Session{}, &InvalidError{"effort inválido: use low, medium, high, xhigh ou max"}
		}
	}
	if err := m.checkEsforcoModelo(model, x.Agent, effort); err != nil {
		return api.Session{}, err
	}
	if model == x.Model && effort == x.Effort {
		m.limparAjuste(id)
		return m.get(ctx, id)
	}
	l := m.liveOf(id)
	if x.EndedAt != nil || l == nil {
		m.limparAjuste(id)
		if err := m.st.SetModelEffort(ctx, id, model, effort, store.Now()); err != nil {
			return api.Session{}, err
		}
		return m.depoisDaTroca(ctx, id, x, model, effort)
	}
	if x.Mode != api.ModeChat || x.Agent != api.AgentClaude {
		return api.Session{}, &InvalidError{"só dá para trocar modelo e esforço pela interface nas sessões em chat: no terminal use /model dentro do agente"}
	}
	if st, _ := m.statusVivo(id, l); st != api.StatusParada {
		return m.trocaEmTurno(ctx, id, x, l, model, effort)
	}
	m.limparAjuste(id)       // a troca direta vale e substitui qualquer uma agendada
	resume := m.canResume(x) // sem conversa ainda, o claude --resume sairia com erro: sobe como nova com o mesmo id
	if err := m.endAsSemGuarda(ctx, id, endReasonDono, ""); err != nil {
		return api.Session{}, err
	}
	if err := m.st.SetModelEffort(ctx, id, model, effort, store.Now()); err != nil {
		return api.Session{}, err
	}
	out, err := m.reabrir(ctx, id, "", "", resume)
	if err != nil {
		// a sessão ficou encerrada: volta a dizer o modelo de antes, para o Histórico retomá-la como era
		if m.encerradaAgora(ctx, id) {
			_ = m.st.SetModelEffort(ctx, id, x.Model, x.Effort, store.Now())
		}
		return api.Session{}, err
	}
	m.registrarTroca(ctx, id, x, model, effort)
	return out, nil
}

func (m *Manager) depoisDaTroca(ctx context.Context, id string, antes store.Session, model, effort string) (api.Session, error) {
	out, err := m.get(ctx, id)
	if err == nil {
		m.emit(api.EventSessionUpdated, out)
	}
	m.registrarTroca(ctx, id, antes, model, effort)
	return out, err
}

func (m *Manager) registrarTroca(ctx context.Context, id string, antes store.Session, model, effort string) {
	data, _ := json.Marshal(map[string]any{"from_model": antes.Model, "to_model": model, "from_effort": antes.Effort, "to_effort": effort})
	_ = m.st.AddEvent(ctx, id, "model", string(data), store.Now())
}

// trocaEmTurno (plano 103) trata a troca com a sessão trabalhando: o modelo vale já (set_model); o esforço agenda para o fim do turno.
func (m *Manager) trocaEmTurno(ctx context.Context, id string, x store.Session, l *live, model, effort string) (api.Session, error) {
	if model != x.Model {
		c := l.chat()
		if c == nil {
			return api.Session{}, &ConflictError{"a sessão está trabalhando e o processo não aceita troca na hora: espere o turno terminar"}
		}
		if err := c.SetModel(model); err != nil {
			return api.Session{}, &InvalidError{err.Error()}
		}
		if err := m.st.SetModelEffort(ctx, id, model, x.Effort, store.Now()); err != nil {
			return api.Session{}, err
		}
		m.registrarTroca(ctx, id, x, model, x.Effort)
	}
	if effort != x.Effort {
		m.mu.Lock()
		if m.ajustes == nil {
			m.ajustes = map[string]api.UpdateSessionRequest{}
		}
		novo := m.ajustes[id].Effort == nil || *m.ajustes[id].Effort != effort
		m.ajustes[id] = api.UpdateSessionRequest{Effort: &effort}
		m.mu.Unlock()
		if novo {
			data, _ := json.Marshal(map[string]any{"effort": effort})
			_ = m.st.AddEvent(ctx, id, "model_scheduled", string(data), store.Now())
		}
	} else {
		m.limparAjuste(id)
	}
	out, err := m.get(ctx, id)
	if err == nil {
		m.emit(api.EventSessionUpdated, out)
	}
	return out, err
}

func (m *Manager) limparAjuste(id string) {
	m.mu.Lock()
	delete(m.ajustes, id)
	m.mu.Unlock()
}

func (m *Manager) ajusteDe(id string) *api.UpdateSessionRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.ajustes[id]; ok {
		return &a
	}
	return nil
}

// aplicarAjuste roda quando a sessão para: aplica o esforço agendado, uma vez (o pedido sai do mapa antes de aplicar).
func (m *Manager) aplicarAjuste(id string) {
	m.mu.Lock()
	a, ok := m.ajustes[id]
	delete(m.ajustes, id)
	m.mu.Unlock()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if x, err := m.st.GetSession(ctx, id); err != nil || x.EndedAt != nil {
		return
	}
	if _, err := m.Update(ctx, id, a); err != nil {
		log.Printf("podiumd: troca agendada de %s não aplicou: %v", id, err)
		data, _ := json.Marshal(map[string]any{"error": err.Error()})
		_ = m.st.AddEvent(ctx, id, "model_schedule_failed", string(data), store.Now())
	}
}
