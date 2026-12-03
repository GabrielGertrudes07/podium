package session

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 108: a sessão parou por limite_conta (cota da conta acabou). Se outra conta do mesmo provedor tem folga e não está marcada
// "não usar em automação", o daemon a move para lá pelo Mover de sempre (que já manda "continue" uma única vez, porque a parada
// foi por limite). Executora: pelo motor de automações (1ª vez pergunta ao dono). Orquestradora e sessão sem mãe: o pedido
// aparece como cartão (item de fila) na própria sessão. No máximo uma troca por sessão por janela de 5 h; sem conta livre
// nada muda (a sessão espera na mesma conta, como antes).

// EventoTrocaCota é o evento que conta a troca (e trava a segunda na mesma janela).
const EventoTrocaCota = "troca_cota"

// JanelaTrocaCota é a janela em que a sessão só troca de conta uma vez.
const JanelaTrocaCota = 5 * time.Hour

// ContaLivre escolhe a conta elegível para receber a sessão (provedor, conta a excluir). ok=false: nenhuma com folga.
type ContaLivre func(ctx context.Context, provider, exclude string) (id, nome string, ok bool)

// trocarPorCota roda depois da parada por limite_conta. Idempotente: dois StopFailure seguidos não movem duas vezes. Sem para onde
// ir (nenhuma conta livre, ou a troca desta janela já foi gasta), a sessão ganha a retomada agendada para a reabertura da janela
// de cota (plano 144, retomadacota.go).
func (m *Manager) trocarPorCota(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := m.st.GetSession(ctx, id)
	if err != nil || s.EndedAt != nil || s.Status != api.StatusParada || s.StoppedReason != StopLimiteConta {
		return
	}
	if m.recusaSeMovendo(id) != nil {
		return
	}
	if m.tentarTrocaDeConta(ctx, s) {
		m.agendarRetomadaCota(ctx, s)
	}
}

// tentarTrocaDeConta é o plano 108. Devolve true quando não há troca possível agora (sem conta livre, sem gancho, janela gasta):
// só então vale esperar a reabertura da janela na mesma conta.
func (m *Manager) tentarTrocaDeConta(ctx context.Context, s store.Session) (esperaNaMesma bool) {
	id := s.ID
	if m.opt.ContaLivre == nil || m.opt.Automacao == nil {
		return true
	}
	since := time.Now().UTC().Add(-JanelaTrocaCota).Format(time.RFC3339)
	if n, err := m.st.CountEventsSince(ctx, id, EventoTrocaCota, since); err != nil {
		return false
	} else if n > 0 {
		return true
	}
	// Plano 256: o gancho filtra pelo provedor da conta ("anthropic"/"openai"); passar o agente ("claude") não casava conta nenhuma.
	to, nomeTo, ok := m.opt.ContaLivre(ctx, provedorDoAgente(s.Agent), s.Account)
	if !ok {
		log.Printf("podiumd: sessão %s parada por cota na conta %s: nenhuma outra conta %s livre (cota lida e boa, abaixo de 90%%, sem a marca \"não usar em automação\"); espera na mesma", id, m.nomeConta(s.Account), provedorDoAgente(s.Agent))
		return true
	}
	de := m.nomeConta(s.Account)
	porque := fmt.Sprintf("a cota da conta %s acabou; continuar na conta %s? (a sessão %q é movida e recebe um \"continue\")", de, nomeTo, s.Title)
	dona := id // onde o cartão aparece: a mãe da executora; orquestradora e sessão sem mãe, ela mesma
	if s.ParentID != nil {
		dona = *s.ParentID
	}
	dec, err := m.opt.Automacao.Decidir(ctx, automacao.Pedido{Tipo: api.AutoTrocarConta, Sessao: dona, Alvo: id + "@" + to,
		Esforco: m.esforcoDe(ctx, id), Porque: porque})
	if err != nil {
		log.Printf("podiumd: automação trocar_conta da sessão %s: %v", id, err)
		return false
	}
	if dec != automacao.Executar {
		return false // perguntar: o dono decide (o Executor move); nunca: preferência do dono
	}
	if err := m.executarTrocaCota(ctx, id, to, porque); err != nil {
		log.Printf("podiumd: troca de conta por cota da sessão %s: %v", id, err)
	}
	return false
}

// executarTrocaCota grava o evento (trava a 2ª troca na janela), move e registra o porquê. Usada pelo caminho automático e pelo
// Executor do cartão aprovado.
func (m *Manager) executarTrocaCota(ctx context.Context, id, to, porque string) error {
	s, err := m.st.GetSession(ctx, id)
	if err != nil {
		return err
	}
	if s.EndedAt != nil || s.Status != api.StatusParada || s.StoppedReason != StopLimiteConta {
		return fmt.Errorf("a sessão já não está parada por limite da conta: nada a trocar")
	}
	since := time.Now().UTC().Add(-JanelaTrocaCota).Format(time.RFC3339)
	if n, err := m.st.CountEventsSince(ctx, id, EventoTrocaCota, since); err != nil || n > 0 {
		return fmt.Errorf("a sessão já trocou de conta nesta janela de 5 h (ou não consegui conferir)")
	}
	d, _ := json.Marshal(map[string]any{"from": s.Account, "to": to})
	// Grava ANTES de mover (é o contador do limite): sem gravar, não move.
	if err := m.st.AddEvent(ctx, id, EventoTrocaCota, string(d), store.Now()); err != nil {
		return err
	}
	if _, err := m.Mover(ctx, id, api.MoveRequest{Account: to}); err != nil {
		return err
	}
	if m.opt.Automacao != nil {
		dona := id
		if s.ParentID != nil {
			dona = *s.ParentID
		}
		if err := m.opt.Automacao.Registrar(ctx, dona, m.esforcoDe(ctx, id), api.AutoTrocarConta, porque); err != nil {
			log.Printf("podiumd: troquei a conta da sessão %s mas o registro do porquê falhou: %v", id, err)
		}
	}
	return nil
}

// TrocarContaPorAutomacao é o Executor do tipo trocar_conta: o dono aprovou o cartão (alvo = "<sessão>@<conta>").
func (m *Manager) TrocarContaPorAutomacao(ctx context.Context, alvo string) error {
	if id, ok := strings.CutPrefix(alvo, AlvoRetomadaCota); ok { // plano 144: o cartão da retomada na reabertura da janela
		return m.executarRetomadaCota(ctx, id, "o dono aprovou retomar a sessão na reabertura da janela de cota")
	}
	id, to, ok := strings.Cut(alvo, "@")
	if !ok || id == "" || to == "" {
		return fmt.Errorf("alvo de troca de conta inválido: %q", alvo)
	}
	return m.executarTrocaCota(ctx, id, to, "o dono aprovou a troca para a conta "+m.nomeConta(to)+" após a cota acabar")
}

// provedorDoAgente traduz o agente da sessão para o provedor das contas (o mesmo mapeamento do accounts.Check): codex usa conta
// OpenAI; claude, e o agente vazio das sessões antigas, conta Anthropic.
func provedorDoAgente(agente string) string {
	if agente == api.AgentCodex {
		return api.ProviderOpenAI
	}
	return api.ProviderAnthropic
}

func (m *Manager) nomeConta(id string) string {
	if m.opt.ContaNome != nil {
		if n := m.opt.ContaNome(id); n != "" {
			return n
		}
	}
	return id
}
