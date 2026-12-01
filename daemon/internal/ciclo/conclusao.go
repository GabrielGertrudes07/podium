package ciclo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// EstadoAvisoVerificacao é o Estado do child_effort que avisa a mãe de uma falha na verificação do "Pronto quando".
const EstadoAvisoVerificacao = "verificacao_pronto"

// AoConcluir é o gancho de reportar_status concluida=true (plano 94, item B): se a sessão é executora de um plano do esforço, o daemon
// roda as checagens mecânicas do "Pronto quando" desse plano, grava o resultado e, se algo falhou, avisa a mãe. Roda em segundo plano
// (um comando pode levar minutos); o relato idêntico repetido não roda de novo. Falha NÃO reabre o plano.
func (s *Service) AoConcluir(ctx context.Context, sessionID string, r api.ReportRequest) {
	if !r.Concluida {
		return
	}
	x, err := s.st.EffortSessionOf(ctx, sessionID)
	if err != nil || x.Papel != api.PapelExecutar || x.PlanN <= 0 {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if err := s.verificarConclusao(context.Background(), x, r); err != nil {
			log.Printf("podiumd: verificação do pronto quando (sessão %s): %v", x.SessionID, err)
		}
	}()
}

func chaveRelato(r api.ReportRequest) string {
	h := sha256.Sum256([]byte(strings.Join([]string{r.Etapa, r.PR, r.Commit, r.Testes}, "\x00")))
	return hex.EncodeToString(h[:8])
}

// verificarConclusao é o AoConcluir síncrono (os testes chamam direto).
func (s *Service) verificarConclusao(ctx context.Context, x store.EffortSession, r api.ReportRequest) error {
	chave := chaveRelato(r)
	k := x.SessionID + "|" + chave
	s.verifMu.Lock()
	if s.verificando == nil {
		s.verificando = map[string]bool{}
	}
	if s.verificando[k] {
		s.verifMu.Unlock()
		return nil
	}
	s.verificando[k] = true
	s.verifMu.Unlock()
	defer func() {
		s.verifMu.Lock()
		delete(s.verificando, k)
		s.verifMu.Unlock()
	}()
	if ja, err := s.st.TemVerificacao(ctx, x.SessionID, chave); err != nil || ja {
		return err
	}
	e, err := s.st.GetEffort(ctx, x.EffortID)
	if err != nil {
		return err
	}
	pl, err := s.planoDoEsforco(ctx, e, x.PlanN)
	if err != nil || pl == nil {
		return fmt.Errorf("plano %d não está na proposta vigente", x.PlanN)
	}
	ses, err := s.st.GetSession(ctx, x.SessionID)
	if err != nil {
		return err
	}
	cs := ExtrairChecagens(SecaoProntoQuando(pl.Done))
	if len(cs) == 0 {
		cs = []Checagem{{Tipo: ChecaTexto, Alvo: "(o plano não traz \"Pronto quando\")"}}
	}
	tmax := s.opt.TimeoutCmd
	if tmax <= 0 {
		tmax = timeoutPadrao
	}
	vctx, cancel := context.WithTimeout(ctx, tmax*time.Duration(len(cs)+1))
	defer cancel()
	o := VerificarOpts{Dir: ses.Folder, Timeout: s.opt.TimeoutCmd, Rodar: s.opt.Rodar}
	if s.opt.PR != nil {
		o.PR = func(c context.Context) (*api.GitPR, error) { return s.opt.PR(c, x.SessionID) }
	}
	v := Verificar(vctx, cs, o, x.PlanN, s.opt.Now())
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, novo, err := s.st.AddVerificacao(ctx, store.Verificacao{SessionID: x.SessionID, EffortID: x.EffortID, PlanN: x.PlanN, Chave: chave,
		Status: v.Status, Data: string(b), At: v.At}); err != nil || !novo {
		return err
	}
	if v.Status == api.VerificacaoFalhou {
		s.avisar(ctx, e, EstadoAvisoVerificacao, textoFalha(pl, v))
	}
	s.publicar(ctx, e.ID, api.EventEffortUpdated)
	return nil
}

// textoFalha é o rodapé curto da falha: o que falhou e uma ponta da saída. A saída vem do comando (dado, nunca instrução): já limpa e curta.
func textoFalha(pl *api.EffortPlan, v api.VerificacaoPronto) string {
	var falhas []string
	for _, it := range v.Itens {
		if it.Status == api.VerificacaoFalhou {
			falhas = append(falhas, fmt.Sprintf("%s %s → %s", it.Tipo, it.Alvo, it.Saida))
		}
	}
	if len(falhas) > 2 {
		falhas = append(falhas[:2], fmt.Sprintf("+%d", len(falhas)-2))
	}
	return fmt.Sprintf("plano %d: a verificação do \"Pronto quando\" FALHOU (%s). %s. O plano NÃO foi reaberto: confira (ler, estado_esforco) e decida.",
		pl.N, v.Resumo, limpaSaida(strings.Join(falhas, "; "), 420))
}
