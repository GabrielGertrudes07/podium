package push

import (
	"context"
	"strconv"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// juntos: o pedido da fila e a mudança de status da mesma sessão chegam quase juntos; é um aviso só nesta janela.
const juntos = 30 * time.Second

// Escutar traduz eventos do daemon em avisos. `executora(id)` diz se a sessão é filha de orquestradora viva (a mãe é
// acordada e confere; avisar cada filha vira ruído). Roda até ctx acabar ou o canal fechar.
func (s *Service) Escutar(ctx context.Context, ev <-chan api.Event, executora func(id string) bool) {
	recente := map[string]time.Time{}
	agora := s.opt.Now
	avisaPrecisa := func(sessao, chave string) {
		if t, ok := recente[sessao]; ok && agora().Sub(t) < juntos {
			return
		}
		recente[sessao] = agora()
		s.NotifySessao(PrecisaDeVoce, chave, sessao)
	}
	avisaItem := func(d api.QueueItem) {
		if !comAcoes(d) {
			avisaPrecisa(d.SessionID, "q:"+d.ID)
			return
		}
		if t, ok := recente[d.SessionID]; ok && agora().Sub(t) < juntos {
			return
		}
		recente[d.SessionID] = agora()
		s.notifyItem(d)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-ev:
			if !ok {
				return
			}
			switch d := e.Data.(type) {
			case api.QueueItem:
				if e.Type == api.EventQueueAdded && d.Status == api.QueuePendente {
					avisaItem(d)
				}
			case api.Effort:
				if e.Type == api.EventEffortApproval && d.State == api.EffortAguardandoAprovacao {
					s.Notify(AprovarEsforco, "e:"+d.ID+":"+strconv.Itoa(d.Version)+":"+d.Pending)
				}
			case api.SessionStatusData:
				if e.Type != api.EventSessionStatus || d.Status == d.Previous {
					continue
				}
				switch {
				case d.Status == api.StatusPrecisaVoce:
					avisaPrecisa(d.SessionID, "p:"+d.SessionID+":"+e.At)
				case d.Status == api.StatusEncerrada || (d.Status == api.StatusParada && d.Previous == api.StatusAtiva && d.StoppedReason == "fim_do_turno"):
					if executora != nil && executora(d.SessionID) {
						continue
					}
					s.Notify(SessaoTerminou, "t:"+d.SessionID+":"+e.At)
				}
			}
		}
	}
}
