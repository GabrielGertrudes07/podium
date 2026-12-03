package funcionario

import (
	"context"
	"fmt"
	"math"
	"time"
)

// Tetos em dólar (plano 70, D4): execução, funcionário/dia, funcionário/mês e global/mês, dia e mês no fuso de São Paulo.
// O `--max-budget-usd` do claude corta a chamada, mas só DEPOIS de estourar (medido: teto de US$ 0,01 gastou US$ 0,08), por isso
// há uma estimativa antes de rodar: estimativa maior que o saldo, não roda.

const (
	// bytesPorToken é conservador (texto em português e logs rendem ~3 a 4 bytes por token).
	bytesPorToken = 3
	// sobraEntradaTokens: prompt de sistema e definições que o claude soma à entrada (medido ≈ 5 mil tokens).
	sobraEntradaTokens = 6000
	// saidaEstimadaTokens: relatório mais o raciocínio (medido: até ~4,7 mil tokens de saída).
	saidaEstimadaTokens = 6000

	ctxGlobal = "global"
)

// estimarUSD estima o custo de uma execução do analista (US$) a partir do tamanho do prompt e do preço do modelo (US$ por milhão).
func estimarUSD(precoIn, precoOut float64, bytesPrompt int) float64 {
	tokIn := float64(bytesPrompt)/bytesPorToken + sobraEntradaTokens
	return (tokIn*precoIn + saidaEstimadaTokens*precoOut) / 1e6
}

func (s *Service) saoPaulo() *time.Location {
	loc, _ := carregarFuso("America/Sao_Paulo")
	return loc
}

// inicioDia e inicioMes são o começo do dia e do mês corrente em São Paulo.
func (s *Service) inicioDia() time.Time {
	n := s.agora().In(s.saoPaulo())
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, s.saoPaulo())
}

func (s *Service) inicioMes() time.Time {
	n := s.agora().In(s.saoPaulo())
	return time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, s.saoPaulo())
}

// gasto soma o custo das execuções desde "desde"; funcID vazio = todos os funcionários.
func (s *Service) gasto(ctx context.Context, funcID string, desde time.Time) (float64, error) {
	var v float64
	err := s.o.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(custo_usd),0) FROM funcionario_execucao
		WHERE (? = '' OR funcionario_id = ?) AND COALESCE(iniciou_em, agendada_para) >= ?`, funcID, funcID, fmtT(desde)).Scan(&v)
	return v, err
}

// saldoMenor devolve o menor saldo (US$) entre os tetos de f e o global, e qual teto o limita (execucao, dia, mes, global). Sem teto
// nenhum: +Inf.
func (s *Service) saldoMenor(ctx context.Context, f Funcionario) (float64, string, error) {
	menor, qual := math.Inf(1), ""
	tenta := func(v float64, q string) {
		if v < menor {
			menor, qual = v, q
		}
	}
	if f.TetoExecucaoUSD > 0 {
		tenta(f.TetoExecucaoUSD, "execucao")
	}
	if f.TetoDiaUSD > 0 {
		g, err := s.gasto(ctx, f.ID, s.inicioDia())
		if err != nil {
			return 0, "", err
		}
		tenta(f.TetoDiaUSD-g, "dia")
	}
	if f.TetoMesUSD > 0 {
		g, err := s.gasto(ctx, f.ID, s.inicioMes())
		if err != nil {
			return 0, "", err
		}
		tenta(f.TetoMesUSD-g, "mes")
	}
	if tg, err := s.TetoGlobal(ctx); err != nil {
		return 0, "", err
	} else if tg > 0 {
		g, err := s.gasto(ctx, "", s.inicioMes())
		if err != nil {
			return 0, "", err
		}
		tenta(tg-g, ctxGlobal)
	}
	return menor, qual, nil
}

// pausarFuncionario pausa um funcionário ativo (true se mudou). A reativação é do dono.
func (s *Service) pausarFuncionario(ctx context.Context, id, motivo string) bool {
	res, err := s.o.DB.ExecContext(ctx, `UPDATE funcionario SET estado='pausado', motivo_pausa=?, proxima_execucao=NULL, atualizado_em=? WHERE id=? AND estado='ativo'`,
		motivo, fmtT(s.agora()), id)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		s.emitir("funcionario.estado", id, "", EstadoPausado)
		s.pedirRetomada(ctx, id, motivo) // plano 142: o dono pode retomar pela inbox
	}
	return n > 0
}

// pausarPorTeto pausa o funcionário (teto dia/mês) ou todos os ativos (teto global) e avisa.
func (s *Service) pausarPorTeto(ctx context.Context, f Funcionario, execID, qual string) {
	switch qual {
	case ctxGlobal:
		mes := s.inicioMes().Format("2006-01")
		_, _ = s.o.DB.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, metaPausaGlobal, mes)
		motivo := "teto global de gasto do mês atingido"
		rows, err := s.o.DB.QueryContext(ctx, `SELECT id FROM funcionario WHERE estado = 'ativo'`)
		if err != nil {
			return
		}
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		n := 0
		for _, id := range ids {
			if s.pausarFuncionario(ctx, id, motivo) {
				n++
			}
		}
		if n > 0 {
			s.avisarGlobal(ctx, execID, AvisoPausado, fmt.Sprintf("Teto global de gasto dos agentes atingido: %d agente(s) pausado(s) até você reativar", n))
		}
	default:
		nome := map[string]string{"dia": "do dia", "mes": "do mês", "execucao": "por execução"}[qual]
		if s.pausarFuncionario(ctx, f.ID, "teto de gasto "+nome+" atingido") {
			s.avisar(ctx, f, execID, AvisoPausado, fmt.Sprintf("%s foi pausado: teto de gasto %s atingido", f.Nome, nome))
		}
	}
}

// avisarGlobal avisa o dono de algo que não é de um funcionário só (ignora a preferência de aviso de cada um).
func (s *Service) avisarGlobal(ctx context.Context, execID, tipo, texto string) {
	if s.o.Avisar == nil {
		return
	}
	actx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_ = s.o.Avisar(actx, Aviso{Nome: "Agentes", ExecucaoID: execID, Tipo: tipo, Texto: texto})
}

// aposCusto confere os tetos depois de uma execução que custou: alertas do global em 50/80/100% (uma vez por mês cada) e pausa por
// teto de dia, mês ou global estourado.
func (s *Service) aposCusto(ctx context.Context, f Funcionario, execID string) {
	if tg, err := s.TetoGlobal(ctx); err == nil && tg > 0 {
		g, err := s.gasto(ctx, "", s.inicioMes())
		if err == nil {
			mes := s.inicioMes().Format("2006-01")
			for _, pct := range []int{50, 80, 100} {
				if g < tg*float64(pct)/100 {
					continue
				}
				res, err := s.o.DB.ExecContext(ctx, `INSERT OR IGNORE INTO meta(key, value) VALUES (?, ?)`, fmt.Sprintf("funcionario:alerta_global:%s:%d", mes, pct), fmtT(s.agora()))
				if err != nil {
					continue
				}
				if n, _ := res.RowsAffected(); n > 0 {
					s.avisarGlobal(ctx, execID, AvisoAlerta, fmt.Sprintf("Os agentes já gastaram US$ %.2f de US$ %.2f do teto do mês (%d%%)", g, tg, pct))
				}
			}
			if g >= tg {
				s.pausarPorTeto(ctx, f, execID, ctxGlobal)
				return
			}
		}
	}
	if f.TetoDiaUSD > 0 {
		if g, err := s.gasto(ctx, f.ID, s.inicioDia()); err == nil && g >= f.TetoDiaUSD {
			s.pausarPorTeto(ctx, f, execID, "dia")
			return
		}
	}
	if f.TetoMesUSD > 0 {
		if g, err := s.gasto(ctx, f.ID, s.inicioMes()); err == nil && g >= f.TetoMesUSD {
			s.pausarPorTeto(ctx, f, execID, "mes")
		}
	}
}
