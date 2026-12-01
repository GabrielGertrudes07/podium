package funcionario

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

// Métodos que a API HTTP (plano 65) precisa além do núcleo do plano 63.

// EsquecerCursor apaga só o cursor do funcionário ("começar do zero" na coleta). Notas, caderno e histórico ficam.
func (s *Service) EsquecerCursor(ctx context.Context, id string) error {
	if _, err := s.Obter(ctx, id); err != nil {
		return err
	}
	_, err := s.o.DB.ExecContext(ctx, `UPDATE funcionario_estado SET cursor = '', atualizado_em = ? WHERE funcionario_id = ?`, fmtT(s.agora()), id)
	return err
}

// TetoGlobal devolve o teto mensal global (US$; 0 = sem teto).
func (s *Service) TetoGlobal(ctx context.Context) (float64, error) {
	var v string
	err := s.o.DB.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, metaTetoGlobal).Scan(&v)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	f, _ := strconv.ParseFloat(v, 64)
	return f, nil
}

// DefinirTetoGlobal grava o teto mensal global (US$ ≥ 0; 0 = sem teto).
func (s *Service) DefinirTetoGlobal(ctx context.Context, usd float64) error {
	if usd < 0 || usd != usd {
		return inv("o teto global não pode ser negativo")
	}
	_, err := s.o.DB.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		metaTetoGlobal, strconv.FormatFloat(usd, 'f', -1, 64))
	return err
}

// ResumoGeral é o que o painel mostra no topo: gasto do mês, teto global, atrasados e quantos estão rodando.
type ResumoGeral struct {
	GastoMesUSD, TetoGlobalMesUSD float64
	Atrasados, Rodando            int
}

// Resumo calcula o ResumoGeral. Atrasado = ativo cuja proxima_execucao venceu há mais que a tolerância do ticker.
func (s *Service) Resumo(ctx context.Context) (ResumoGeral, error) {
	var r ResumoGeral
	var err error
	if r.GastoMesUSD, err = s.TotalMes(ctx); err != nil {
		return r, err
	}
	if r.TetoGlobalMesUSD, err = s.TetoGlobal(ctx); err != nil {
		return r, err
	}
	limite := s.agora().Add(-ToleranciaAtraso)
	if err = s.o.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario WHERE estado = 'ativo' AND proxima_execucao IS NOT NULL AND proxima_execucao < ?`,
		fmtT(limite.Truncate(time.Second))).Scan(&r.Atrasados); err != nil {
		return r, err
	}
	r.Rodando = s.Rodando()
	return r, nil
}
