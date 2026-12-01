package session

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// metaOrquestracaoAuto é a chave da tabela meta do ajuste "Orquestração automática" (plano 58): "ligada" (padrão; ausente ou
// valor desconhecido também), "perguntar" ou "desligada".
const metaOrquestracaoAuto = "orquestracao_auto"

// eventoDonoDesmarcou é o evento gravado quando o DONO desmarca a orquestradora: a partir dele a sessão não se marca sozinha de novo
// (a decisão do dono vale mais que a triagem do modelo); o dono ainda pode marcá-la à mão.
const eventoDonoDesmarcou = "orchestrator_off"

// Limites do texto que a sessão manda ao virar orquestradora.
const (
	maxMotivoOrquestradora = 300
	maxTituloSessao        = 200
)

// OrquestracaoAutomatica devolve o modo do ajuste global.
func (m *Manager) OrquestracaoAutomatica(ctx context.Context) string {
	v, err := m.st.GetMeta(ctx, metaOrquestracaoAuto)
	if errors.Is(err, store.ErrNotFound) {
		return api.OrchAutoLigada // nunca ajustado: o padrão é ligada
	}
	if err != nil {
		return api.OrchAutoDesligada // falha de leitura não liga o que o dono pode ter desligado
	}
	switch v {
	case api.OrchAutoPerguntar, api.OrchAutoDesligada:
		return v
	}
	return api.OrchAutoLigada
}

// SetOrquestracaoAutomatica grava o modo (valor inválido é InvalidError).
func (m *Manager) SetOrquestracaoAutomatica(ctx context.Context, modo string) error {
	switch modo {
	case api.OrchAutoLigada, api.OrchAutoPerguntar, api.OrchAutoDesligada:
	default:
		return &InvalidError{`modo deve ser "ligada", "perguntar" ou "desligada"`}
	}
	return m.st.SetMeta(ctx, metaOrquestracaoAuto, modo)
}

// TornarOrquestradora marca a sessão de primeiro nível como orquestradora DIRETO, sem pedir ao dono, depois de todas as conferências
// (executora, encerrada, dono desmarcou, chave desligada, em mudança de conta). Desde o plano 71 a rota /orchestrate NÃO a usa: o agente
// passa por PedirParaVirar e só vira com o "sim" do dono. Fica para os testes e como base de tornar.
func (m *Manager) TornarOrquestradora(ctx context.Context, id string, req api.BecomeOrchestratorRequest) (api.Session, error) {
	return m.tornar(ctx, id, req, false)
}

// validarTextoVirar confere motivo (1 a 300 caracteres) e título (até 200) de tornar_orquestradora e devolve os dois já aparados.
func validarTextoVirar(req api.BecomeOrchestratorRequest) (motivo, titulo string, err error) {
	motivo = strings.TrimSpace(req.Motivo)
	if n := len([]rune(motivo)); n < 1 || n > maxMotivoOrquestradora {
		return "", "", &InvalidError{"motivo é obrigatório e vai de 1 a 300 caracteres"}
	}
	titulo = strings.TrimSpace(req.Titulo)
	if n := len([]rune(titulo)); n > maxTituloSessao {
		return "", "", &InvalidError{"titulo vai até 200 caracteres"}
	}
	return motivo, titulo, nil
}

// conferirVirar faz as conferências comuns ao pedido e à marca. Já orquestradora devolve (sessão, true, nil). porDono = o dono aprovou
// o pedido: a decisão dele vale mais que a chave desligada e que um "voltar a normal" anterior, então essas duas não se aplicam.
// Chamar com lifeMu preso.
func (m *Manager) conferirVirar(ctx context.Context, id string, porDono bool) (store.Session, bool, error) {
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return s, false, err
	}
	if s.EndedAt != nil {
		return s, false, ErrEnded
	}
	if s.ParentID != nil {
		return s, false, &InvalidError{"executora não vira orquestradora: a árvore tem um nível só (quem tem mãe executa, não delega)"}
	}
	if s.Orchestrator {
		return s, true, nil
	}
	if !porDono {
		off, err := m.st.HasEvent(ctx, id, eventoDonoDesmarcou)
		if err != nil {
			return s, false, err // sem saber se o dono desmarcou, não marca
		}
		if off {
			return s, false, &ConflictError{"o dono desmarcou esta sessão como orquestradora: trabalhe nela sozinha (ele ainda pode marcá-la à mão)"}
		}
		if m.OrquestracaoAutomatica(ctx) == api.OrchAutoDesligada {
			return s, false, &ConflictError{"a orquestração automática está desligada nos Ajustes do Podium: faça o trabalho sozinha, nesta sessão"}
		}
	}
	m.mu.Lock()
	_, movendo := m.moving[id]
	m.mu.Unlock()
	if movendo {
		return s, false, &ConflictError{"a sessão está sendo movida de conta: espere terminar"}
	}
	return s, false, nil
}

// tornar é a marca em si: NÃO reinicia o processo (o MCP do Podium já está carregado desde a abertura; as ferramentas de orquestrar
// passam a valer na hora), guarda o motivo (o app o mostra) e pode renomear a sessão com o assunto. Idempotente.
func (m *Manager) tornar(ctx context.Context, id string, req api.BecomeOrchestratorRequest, porDono bool) (api.Session, error) {
	motivo, titulo, err := validarTextoVirar(req)
	if err != nil {
		return api.Session{}, err
	}
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	_, ja, err := m.conferirVirar(ctx, id, porDono)
	if err != nil {
		return api.Session{}, err
	}
	if ja {
		return m.get(ctx, id)
	}
	if err := m.st.SetOrchestratorAuto(ctx, id, motivo, store.Now()); err != nil {
		return api.Session{}, err
	}
	if titulo != "" {
		_ = m.st.Rename(ctx, id, titulo, store.Now())
	}
	m.setPending(id, false) // o MCP já está carregado: nada a reabrir
	m.esquecerRecusaVirar(id)
	data, _ := json.Marshal(map[string]string{"reason": motivo})
	_ = m.st.AddEvent(ctx, id, "orchestrator_auto", string(data), store.Now())
	out, err := m.get(ctx, id)
	if err == nil {
		m.emit(api.EventSessionUpdated, out)
		m.link(ctx, id)
	}
	return out, err
}

// PedirParaVirar é a ferramenta tornar_orquestradora (plano 71): a sessão de primeiro nível NÃO vira sozinha; cria um pedido ao dono
// (item virar_orquestradora da fila, com o motivo em linguagem simples) e a marca só acontece se ele aprovar (PedidoVirarDecidido).
// Já orquestradora: devolve a sessão e nenhum pedido. Pedido pendente: devolve o mesmo (idempotente). Recusado pelo dono: 409 até o
// dono mandar outro prompt (a tarefa mudou), para a sessão não pedir de novo na mesma tarefa. Mesmas conferências de antes
// (executora, encerrada, dono desmarcou, chave desligada, em mudança de conta).
func (m *Manager) PedirParaVirar(ctx context.Context, id string, req api.BecomeOrchestratorRequest) (api.Session, *api.QueueItem, error) {
	motivo, _, err := validarTextoVirar(req) // o título não entra no pedido: o dono decide só virar ou não
	if err != nil {
		return api.Session{}, nil, err
	}
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	_, ja, err := m.conferirVirar(ctx, id, false)
	if err != nil {
		return api.Session{}, nil, err
	}
	if ja {
		out, err := m.get(ctx, id)
		return out, nil, err
	}
	m.mu.Lock()
	recusou := m.recusouVirar[id]
	m.mu.Unlock()
	if recusou {
		return api.Session{}, nil, &ConflictError{"o dono preferiu que você faça o trabalho nesta sessão (recusou virar orquestradora): faça você mesma e não peça de novo nesta tarefa"}
	}
	if m.opt.PedirVirar == nil {
		return api.Session{}, nil, &ConflictError{"o pedido ao dono não está disponível neste daemon: faça o trabalho você mesma"}
	}
	it, criado, err := m.opt.PedirVirar(ctx, id, motivo)
	if err != nil {
		return api.Session{}, nil, err
	}
	if criado {
		data, _ := json.Marshal(map[string]string{"reason": motivo, "request": it.ID})
		_ = m.st.AddEvent(ctx, id, "orchestrator_ask", string(data), store.Now())
	}
	out, err := m.get(ctx, id)
	return out, &it, err
}

// PedidoVirarDecidido é o gancho da fila (queue.Options.OnDecided) para o item virar_orquestradora, chamado com a fila presa: o trabalho
// roda em goroutine. Aprovado pelo dono: marca a sessão (sem as travas que o dono já superou). Negado pelo dono: guarda a recusa até o
// próximo prompt dele. Expirado, cancelado ou sessão encerrada não chegam aqui como decisão do dono e nada marcam.
func (m *Manager) PedidoVirarDecidido(it api.QueueItem) {
	if it.Kind != api.QueueVirarOrquestradora || it.DecidedBy != "dono" {
		return
	}
	go func() {
		ctx := context.Background()
		switch it.Status {
		case api.QueueAprovado:
			if _, err := m.tornar(ctx, it.SessionID, api.BecomeOrchestratorRequest{Motivo: it.Command}, true); err != nil {
				data, _ := json.Marshal(map[string]string{"error": err.Error(), "request": it.ID})
				_ = m.st.AddEvent(ctx, it.SessionID, "orchestrator_ask_failed", string(data), store.Now())
				log.Printf("podiumd: o dono aprovou virar orquestradora mas a marca da sessão %s falhou: %v", it.SessionID, err)
			}
		case api.QueueNegado:
			m.mu.Lock()
			if m.recusouVirar == nil {
				m.recusouVirar = map[string]bool{}
			}
			m.recusouVirar[it.SessionID] = true
			m.mu.Unlock()
			data, _ := json.Marshal(map[string]string{"request": it.ID})
			_ = m.st.AddEvent(ctx, it.SessionID, "orchestrator_declined", string(data), store.Now())
		}
	}()
}

// esquecerRecusaVirar libera um novo pedido (chamado em cada prompt do dono e quando a sessão vira orquestradora).
func (m *Manager) esquecerRecusaVirar(id string) {
	m.mu.Lock()
	delete(m.recusouVirar, id)
	m.mu.Unlock()
}

// RegisterAutoOrchestrationRoutes monta GET e PUT /v1/auto-orchestration (plano 58; o token vem do mux de quem chama).
func RegisterAutoOrchestrationRoutes(mux *http.ServeMux, m *Manager) {
	mux.HandleFunc("GET /v1/auto-orchestration", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, api.OrchestrationAuto{Modo: m.OrquestracaoAutomatica(r.Context())})
	})
	mux.HandleFunc("PUT /v1/auto-orchestration", func(w http.ResponseWriter, r *http.Request) {
		var req api.OrchestrationAutoRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, `corpo inválido: esperado {"modo": "ligada"|"perguntar"|"desligada"}`)
			return
		}
		if err := m.SetOrquestracaoAutomatica(r.Context(), req.Modo); err != nil {
			var inv *InvalidError
			if errors.As(err, &inv) {
				api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, inv.Msg)
				return
			}
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui salvar o ajuste")
			return
		}
		api.WriteJSON(w, http.StatusOK, api.OrchestrationAuto{Modo: req.Modo})
	})
}
