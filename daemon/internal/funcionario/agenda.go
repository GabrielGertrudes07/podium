package funcionario

import (
	"context"
	"fmt"
	"log"
	"time"
)

// Run é o agendador: um ticker de 1 min que dispara o que venceu (como os outros ticker do podiumd). Bloqueia até ctx acabar; ao
// acabar, mata os scripts vivos (as execuções interrompidas voltam pelo Reconciliar no próximo início) e espera o desfecho.
func (s *Service) Run(ctx context.Context) {
	s.mu.Lock()
	s.base = ctx
	s.mu.Unlock()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			s.Aguardar()
			return
		case <-tick.C:
			if err := s.Tick(ctx); err != nil {
				log.Printf("funcionarios: agendador: %v", err)
			}
		}
	}
}

// Tick dispara as execuções cuja proxima_execucao já venceu (exportado para os testes, que movem o relógio sem dormir).
func (s *Service) Tick(ctx context.Context) error {
	fs, err := s.vencidos(ctx)
	if err != nil {
		return err
	}
	for _, f := range fs {
		s.dispararAgenda(ctx, f)
	}
	if _, err := s.ExpirarAprovacoes(ctx); err != nil { // plano 142
		log.Printf("funcionarios: expirar pedidos de aprovação: %v", err)
	}
	if err := s.FecharConversasOciosas(ctx); err != nil { // plano 69
		log.Printf("funcionarios: conversas ociosas: %v", err)
	}
	return nil
}

func (s *Service) vencidos(ctx context.Context) ([]Funcionario, error) {
	rows, err := s.o.DB.QueryContext(ctx, `SELECT `+colsFunc+` FROM funcionario WHERE estado = 'ativo' AND proxima_execucao IS NOT NULL AND proxima_execucao <= ? ORDER BY proxima_execucao`, fmtT(s.agora()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Funcionario
	for rows.Next() {
		f, err := scanFunc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// janela é quanto uma execução atrasada ainda pode ser recuperada: o configurado, ou metade do período (no máximo 2 h).
func janela(f Funcionario, slot time.Time) time.Duration {
	if f.JanelaRecuperacaoS > 0 {
		return time.Duration(f.JanelaRecuperacaoS) * time.Second
	}
	j := 2 * time.Hour
	if ag, err := ParseCron(f.AgendaCron); err == nil {
		if loc, err := carregarFuso(f.Fuso); err == nil {
			if p := ag.Proxima(slot, loc); !p.IsZero() && p.Sub(slot)/2 < j {
				j = p.Sub(slot) / 2
			}
		}
	}
	return j
}

func chaveSlot(f Funcionario, slot time.Time) string {
	return fmt.Sprintf("func:%s:%d:%s", f.ID, f.Versao, fmtT(slot))
}

// dispararAgenda trata o horário vencido de f: roda (no horário), recupera uma vez (atrasado dentro da janela) ou grava perdida + alarme.
// Vários horários vencidos de uma vez (daemon parado) contam como UM só: a proxima_execucao salta para depois de agora.
// Devolve true se uma execução (agenda ou recuperação) foi lançada ou adiada.
func (s *Service) dispararAgenda(ctx context.Context, f Funcionario) bool {
	slot := parseT(f.ProximaExecucao)
	agora := s.agora()
	prox := proxima(f, agora)
	r, err := s.o.DB.ExecContext(ctx, `UPDATE funcionario SET proxima_execucao = ? WHERE id = ? AND proxima_execucao = ?`, nulo(prox), f.ID, f.ProximaExecucao)
	if err != nil {
		log.Printf("funcionarios: avançar agenda de %s: %v", f.ID, err)
		return false
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return false // outra volta já tratou este horário
	}
	atraso := agora.Sub(slot)
	switch {
	case atraso <= ToleranciaAtraso:
		_, _ = s.iniciar(ctx, f, GatAgenda, chaveSlot(f, slot), slot)
		return true
	case f.PoliticaPerdida == "recuperar_uma" && atraso <= janela(f, slot):
		_, _ = s.iniciar(ctx, f, GatRecuperacao, chaveSlot(f, slot)+":rec", slot)
		return true
	}
	s.perdida(ctx, f, slot, atraso)
	return false
}

func (s *Service) perdida(ctx context.Context, f Funcionario, slot time.Time, atraso time.Duration) {
	motivo := fmt.Sprintf("não rodou no horário %s (atraso de %s, fora da janela de recuperação)", fmtT(slot), atraso.Round(time.Minute))
	e, err := s.registrarFinal(ctx, f, GatAgenda, chaveSlot(f, slot)+":"+ExecPerdida, slot, ExecPerdida, motivo)
	if err != nil {
		log.Printf("funcionarios: registrar execução perdida de %s: %v", f.ID, err)
		return
	}
	s.avisar(ctx, f, e.ID, AvisoNaoRodou, f.Nome+": não rodou — "+motivo)
}

// Reconciliar roda uma vez na subida do daemon, ANTES de Run: execução "rodando" que ficou para trás vira interrompida_reinicio;
// o horário que ela (ou uma adiada) tinha, se ainda estiver na janela, roda UMA vez como recuperação; horários vencidos enquanto o
// daemon estava parado seguem a mesma regra (dentro da janela: recuperação; fora: perdida + alarme, uma por funcionário).
func (s *Service) Reconciliar(ctx context.Context) error {
	// Plano 142: pedido pendente sobrevive ao reinício (a execução aguardando não é "rodando"); o que venceu com o daemon parado expira agora.
	if _, err := s.ExpirarAprovacoes(ctx); err != nil {
		return err
	}
	agora := fmtT(s.agora())
	if _, err := s.o.DB.ExecContext(ctx, `UPDATE funcionario_execucao SET estado='interrompida_reinicio', terminou_em=?, classe_falha='reinicio',
		motivo='o daemon reiniciou durante a execução' WHERE estado='rodando'`, agora); err != nil {
		return err
	}
	fs, err := s.ativos(ctx)
	if err != nil {
		return err
	}
	for _, f := range fs {
		ran := false
		if f.ProximaExecucao != "" && parseT(f.ProximaExecucao).Before(s.agora().Add(time.Second)) {
			ran = s.dispararAgenda(ctx, f)
		}
		if ran || f.AgendaCron == "" {
			continue
		}
		s.recuperarInterrompida(ctx, f)
	}
	return nil
}

func (s *Service) ativos(ctx context.Context) ([]Funcionario, error) {
	rows, err := s.o.DB.QueryContext(ctx, `SELECT `+colsFunc+` FROM funcionario WHERE estado = 'ativo' AND tipo = 'script'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Funcionario
	for rows.Next() {
		f, err := scanFunc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// recuperarInterrompida: o horário da última execução de agenda interrompida (ou adiada) que ainda cabe na janela e ainda não foi
// recuperado roda uma vez, com gatilho recuperacao. Uma recuperação nunca gera outra.
func (s *Service) recuperarInterrompida(ctx context.Context, f Funcionario) {
	rows, err := s.o.DB.QueryContext(ctx, `SELECT agendada_para, versao FROM funcionario_execucao WHERE funcionario_id = ? AND gatilho = 'agenda'
		AND estado IN ('interrompida_reinicio','adiada_reinicio') ORDER BY agendada_para DESC LIMIT 5`, f.ID)
	if err != nil {
		return
	}
	type cand struct {
		slot   time.Time
		versao int
	}
	var cs []cand
	for rows.Next() {
		var a string
		var v int
		if rows.Scan(&a, &v) == nil {
			cs = append(cs, cand{parseT(a), v})
		}
	}
	rows.Close()
	agora := s.agora()
	for _, c := range cs {
		if f.PoliticaPerdida != "recuperar_uma" || agora.Sub(c.slot) > janela(f, c.slot) {
			continue
		}
		ff := f
		ff.Versao = c.versao // a chave do horário é a da versão com que ele estava marcado
		chave := chaveSlot(ff, c.slot) + ":rec"
		var existe int
		_ = s.o.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario_execucao WHERE chave = ?`, chave).Scan(&existe)
		if existe > 0 {
			continue
		}
		_, _ = s.iniciar(ctx, f, GatRecuperacao, chave, c.slot)
		return
	}
}

// SetBase fixa o contexto das execuções antes do Reconciliar (que roda antes de Run): sem isso, o que o Reconciliar dispara nunca é
// cancelado no desligamento e o script sobrevive ao daemon.
func (s *Service) SetBase(ctx context.Context) {
	s.mu.Lock()
	s.base = ctx
	s.mu.Unlock()
}
