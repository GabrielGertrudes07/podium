package accounts

import (
	"context"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// folgaMax é o uso (%) a partir do qual uma conta não serve para gastar com um resumo.
const folgaMax = 90

// Freest devolve a conta Anthropic com mais folga: a de menor uso entre as duas janelas, só entre as com cota
// lida e boa e abaixo de 90% nas duas. Nenhuma assim → ok=false (o Renovar cai no resumo mecânico).
// Plano 07: serve ao resumo por agente; não escolhe a conta da sessão nova (isso é do dono).
func (s *Service) Freest(ctx context.Context) (id string, ok bool) {
	best := 101.0
	for _, a := range s.List(ctx) {
		if a.Provider != api.ProviderAnthropic || a.Quota != api.QuotaOK {
			continue
		}
		use := max(a.Window5h.UsedPct, a.Window7d.UsedPct)
		if use >= folgaMax || use >= best {
			continue
		}
		best, id, ok = use, a.ID, true
	}
	return id, ok
}

// SetNoAutomation liga/desliga a marca "não usar em automação" da conta (plano 108).
func (s *Service) SetNoAutomation(ctx context.Context, id string, v bool) (api.Account, error) {
	var out Entry
	err := s.Reg.Mutate(func(m map[string]Entry) error {
		e, ok := m[id]
		if !ok {
			return ErrNotFound
		}
		e.NoAutomation = v
		m[id], out = e, e
		return nil
	})
	if err != nil {
		return api.Account{}, err
	}
	return s.one(ctx, id, out, s.live(ctx)[id], false), nil
}

// Livre (plano 108) escolhe a conta que pode receber sozinha uma sessão sem cota: mesmo provedor, diferente de exclude, com
// cota lida e boa, abaixo de 90% nas janelas de 5 h e 7 d e NÃO marcada "não usar em automação". Vence a de menor uso.
// Nenhuma assim → ok=false (a sessão espera na mesma conta).
func (s *Service) Livre(ctx context.Context, provider, exclude string) (id, nome string, ok bool) {
	best := 101.0
	for _, a := range s.List(ctx) {
		if a.Provider != provider || a.ID == exclude || a.NoAutomation || a.Quota != api.QuotaOK {
			continue
		}
		use := max(a.Window5h.UsedPct, a.Window7d.UsedPct)
		if use >= folgaMax || use >= best {
			continue
		}
		best, id, nome, ok = use, a.ID, a.Name, true
	}
	return id, nome, ok
}

// Name devolve o nome de exibição da conta ("" se não existe).
func (s *Service) Name(id string) string {
	if e, ok := s.Reg.Get(id); ok {
		return label(id, e)
	}
	return ""
}
