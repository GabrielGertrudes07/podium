package funcionario

import (
	"context"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/push"
)

// Plano 66: o Service convive com push, sono do Mac, reinício e saúde.

// JanelaSono é a antecedência com que uma execução agendada já segura o Mac acordado.
const JanelaSono = 2 * time.Minute

// kindAviso liga o tipo do aviso ao Kind do push (texto fixo). sem_novidade não gera push.
var kindAviso = map[string]push.Kind{
	AvisoEntregue: push.FuncionarioEntregou,
	AvisoAlerta:   push.FuncionarioAlerta,
	AvisoFalhou:   push.FuncionarioFalhou,
	AvisoPausado:  push.FuncionarioPausado,
	AvisoNaoRodou: push.FuncionarioNaoRodou,
	AvisoAprovar:  push.FuncionarioAprovar,
}

// AvisarPush devolve o Options.Avisar real: só o Kind e a chave do evento (a execução) chegam ao push; nome, texto e erro ficam no app.
// A preferência de aviso (sempre/so_alerta/nunca) já foi aplicada pelo Service antes de chamar.
func AvisarPush(notify func(k push.Kind, chave string)) func(context.Context, Aviso) error {
	return func(_ context.Context, a Aviso) error {
		if k, ok := kindAviso[a.Tipo]; ok && notify != nil {
			chave := a.ExecucaoID
			if a.AprovacaoID != "" { // o pedido de aprovação é a chave (o de retomada nem tem execução)
				chave = a.AprovacaoID
			}
			notify(k, "func-"+a.Tipo+"-"+chave)
		}
		return nil
	}
}

// Ocupantes conta o que deve segurar o Mac acordado: execuções rodando mais as que vencem em até JanelaSono.
// Sem execução nem agenda próxima, 0.
func (s *Service) Ocupantes(ctx context.Context) (int, error) {
	n := s.Rodando()
	var prox int
	ate := s.agora().Add(JanelaSono).Truncate(time.Second)
	if err := s.o.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario WHERE estado = 'ativo' AND proxima_execucao IS NOT NULL AND proxima_execucao <= ?`,
		fmtT(ate)).Scan(&prox); err != nil {
		return 0, err
	}
	return n + prox, nil
}

// OcupantesReinicio é o ponto de extensão do Vigia (reinicio.Extra): só execuções rodando seguram o reinício.
func (s *Service) OcupantesReinicio(context.Context) (int, string) {
	n := s.Rodando()
	if n == 0 {
		return 0, ""
	}
	return n, "agente rodando"
}

// Saude calcula o bloco de saúde. Erro de leitura devolve o que conseguiu (zeros nos demais).
func (s *Service) Saude(ctx context.Context) api.SaudeFuncionarios {
	var out api.SaudeFuncionarios
	_ = s.o.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario WHERE estado = 'ativo'`).Scan(&out.Ativos)
	if r, err := s.Resumo(ctx); err == nil {
		out.Atrasados, out.Rodando = r.Atrasados, r.Rodando
	} else {
		out.Rodando = s.Rodando()
	}
	var mes string
	if err := s.o.DB.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, metaPausaGlobal).Scan(&mes); err == nil {
		out.PausaGlobal = mes == s.inicioMes().Format("2006-01")
	}
	return out
}
