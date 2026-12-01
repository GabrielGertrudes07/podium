package accounts

import (
	"context"
	"fmt"
	"os"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// CessaoPct é o uso (%) acima do qual uma conta deixa de ser cedida a funcionário (plano 70, D6): a cota é do dono, o funcionário só
// usa a sobra.
const CessaoPct = 80

// UsoAcima diz se a conta (id vazio = a conta padrão, sem pasta própria) passou de pct% em alguma das janelas de 5 h e 7 d, com o motivo
// legível quando bloqueia. Mesma fonte que a troca de conta (List: cost.QuotaCache). Conta que não está na lista (id desconhecido, ou
// sem conta padrão cadastrada) falha FECHADO: sem saber de quem é a cota, não se gasta a do dono. Cota sem leitura boa de uma conta
// conhecida não bloqueia: sem dado, o teto em dólar do funcionário é a trava.
func (s *Service) UsoAcima(ctx context.Context, id string, pct float64) (bool, string) {
	m := s.Reg.Snapshot()
	for _, a := range s.List(ctx) {
		e := m[a.ID]
		if id == "" {
			if e.ClaudeConfigDir != "" || a.Provider != api.ProviderAnthropic {
				continue
			}
		} else if a.ID != id {
			continue
		}
		if a.Provider != api.ProviderAnthropic || a.Quota != api.QuotaOK {
			return false, ""
		}
		if u := max(a.Window5h.UsedPct, a.Window7d.UsedPct); u > pct {
			return true, fmt.Sprintf("a conta %s está em %.0f%% da cota (limite %.0f%%)", a.Name, u, pct)
		}
		return false, ""
	}
	if id == "" {
		return true, "a conta padrão não está cadastrada: não sei qual cota usar"
	}
	return true, fmt.Sprintf("a conta %q não está cadastrada: não sei qual cota usar", id)
}

// EnvClaude é o ambiente do `claude` que roda na conta (id vazio = padrão): sem variável de outra conta nem chave de API.
func (s *Service) EnvClaude(id string) []string {
	return ambienteDoAgente(os.Environ(), api.ProviderAnthropic, s.Login(id).ClaudeConfigDir)
}
