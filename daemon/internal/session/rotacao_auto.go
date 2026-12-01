package session

import (
	"context"
	"log"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 22: o que a troca automática precisa saber do dono. O texto que ele digitou e ainda não enviou mora só no app (localStorage);
// o app avisa o daemon se há texto (nunca o conteúdo) por PUT /v1/sessions/{id}/draft e repete o aviso enquanto o texto existir. O
// aviso vale por ValidadeRascunho: app fechado ou celular sem rede não segura a troca para sempre.

// ValidadeRascunho é quanto tempo o "tem texto no campo" vale sem ser repetido (o app repete a cada 30 s).
const ValidadeRascunho = 2 * time.Minute

// SetRascunho registra que o dono tem (ou deixou de ter) texto não enviado no campo da sessão. Sem texto, a troca que estava adiada
// roda na hora (se a sessão está parada e o ESTADO pronto).
func (m *Manager) SetRascunho(ctx context.Context, id string, tem bool) error {
	row, err := m.st.GetSession(ctx, id)
	if err != nil {
		return err
	}
	if row.EndedAt != nil {
		return ErrEnded
	}
	m.rascMu.Lock()
	if m.rascunhos == nil {
		m.rascunhos = map[string]time.Time{}
		m.rascTimers = map[string]*time.Timer{}
	}
	if tem {
		m.rascunhos[id] = time.Now()
		// o aviso expira sozinho (app sumiu: a troca adiada roda quando a validade passa). Um timer por sessão, reiniciado a cada aviso.
		if t := m.rascTimers[id]; t != nil {
			t.Reset(ValidadeRascunho + time.Second)
		} else {
			var t *time.Timer
			t = time.AfterFunc(ValidadeRascunho+time.Second, func() {
				m.rascMu.Lock()
				if m.rascTimers[id] == t {
					delete(m.rascTimers, id)
				}
				m.rascMu.Unlock()
				m.avaliarAoPararSeViva(id)
			})
			m.rascTimers[id] = t
		}
		m.rascMu.Unlock()
		return nil
	}
	delete(m.rascunhos, id)
	if t := m.rascTimers[id]; t != nil {
		t.Stop()
		delete(m.rascTimers, id)
	}
	m.rascMu.Unlock()
	go m.avaliarAoPararSeViva(id)
	return nil
}

// limparRascunho esquece o aviso de texto no campo (e o timer) de uma sessão que não precisa mais dele.
func (m *Manager) limparRascunho(id string) {
	m.rascMu.Lock()
	delete(m.rascunhos, id)
	if t := m.rascTimers[id]; t != nil {
		t.Stop()
		delete(m.rascTimers, id)
	}
	m.rascMu.Unlock()
}

func (m *Manager) avaliarAoPararSeViva(id string) {
	if !m.fechando() {
		m.avaliarAoParar(id)
	}
}

// temRascunho: o dono avisou, há menos de ValidadeRascunho, que tem texto no campo desta sessão.
func (m *Manager) temRascunho(id string) bool {
	m.rascMu.Lock()
	defer m.rascMu.Unlock()
	at, ok := m.rascunhos[id]
	if !ok {
		return false
	}
	if time.Since(at) >= ValidadeRascunho {
		delete(m.rascunhos, id)
		return false
	}
	return true
}

// ScanRotacoes é a rede de segurança da troca automática: reavalia as sessões vivas e paradas que já passaram do teto (daemon reiniciado
// no meio, prazo do ESTADO vencido, rascunho expirado). Idempotente: a chave rot:<id> impede a segunda sessão nova.
func (m *Manager) ScanRotacoes(ctx context.Context) int {
	if m.fechando() {
		return 0
	}
	vivas, err := m.st.ListAlive(ctx)
	if err != nil {
		log.Printf("podiumd: varredura de rotações: %v", err)
		return 0
	}
	n := 0
	for _, x := range vivas {
		if x.Status != api.StatusParada || x.Concluded { // concluída: a conclusão manda (plano 53)
			continue
		}
		flags, err := m.st.Flags(ctx, x.ID)
		if err != nil || flags[flagRotEvt] == "" {
			continue
		}
		n++
		m.rotacaoAoParar(ctx, x.ID)
	}
	return n
}

// rotacionarAntesDeEnviar (ChatSend): o dono manda uma mensagem a uma sessão que já devia ter trocado (parada, ESTADO pronto, troca
// adiada pelo texto no campo). A troca roda primeiro e a mensagem vai para a nova, que a recebe depois do prompt de retomada.
// Devolve o id da nova; "" = não havia troca pendente (a mensagem segue para a própria sessão).
func (m *Manager) rotacionarAntesDeEnviar(ctx context.Context, id string) string {
	if m.fechando() || m.opt.Automacao == nil {
		return ""
	}
	x, err := m.st.GetSession(ctx, id)
	if err == nil && x.EndedAt != nil { // retry do app ou tela velha: a sessão já trocou, a mensagem vai para a sucessora
		if nova, ok := m.sucessora(ctx, id); ok {
			return nova.ID
		}
		return ""
	}
	if err != nil || x.Status != api.StatusParada {
		return ""
	}
	rot, err := m.Rotation(ctx, id)
	if err != nil || rot.State != api.RotationPronta {
		return ""
	}
	if x.Orchestrator && len(secoesFaltando(rot.HandoverPath)) > 0 {
		return "" // handover incompleto: segue o caminho normal (lembrete e prazo)
	}
	m.limparRascunho(id) // o dono acabou de enviar: o campo está vazio
	res, err := m.Rotacionar(ctx, id)
	if err != nil {
		return "" // 409 (executoras vivas etc.): a mensagem segue para a sessão atual
	}
	return res.NewID
}
