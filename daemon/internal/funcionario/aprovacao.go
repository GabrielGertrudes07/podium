package funcionario

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// Plano 142: aprovação humana dos agentes. Dois casos de uso:
//
//  1. estimativa_teto: a estimativa de custo de uma execução passa do teto POR EXECUÇÃO. A execução vai a aguardando_aprovacao (não
//     gasta, não conta falha, não bloqueia a próxima) e o dono libera uma vez ou recusa.
//  2. retomar_pausa: o agente foi pausado por teto (dia, mês, global ou estouros seguidos); o dono pede para retomar daqui.
//
// A máquina de estados do pedido é pendente → aprovado | recusado | expirado, decidida por um UPDATE condicional (só quem encontra
// "pendente" ganha). O id do pedido é a chave de idempotência: repetir a mesma decisão devolve o mesmo resultado sem nova execução;
// decisão contrária depois de decidido é conflito; depois de expirar, erro claro. Tudo vive no banco: o reinício mantém os pendentes e
// expira os vencidos.

// Estado de execução novo, tipos e estados de pedido, decisões, tipos de item da inbox e aviso.
const (
	ExecAguardando = "aguardando_aprovacao"

	AprovTetoExecucao = "estimativa_teto"
	AprovRetomarPausa = "retomar_pausa"

	AprovPendente, AprovAprovado, AprovRecusado, AprovExpirado = "pendente", "aprovado", "recusado", "expirado"

	DecAprovar, DecRecusar = "aprovar", "recusar"

	InboxAprovacao, InboxAlerta, InboxFalha, InboxPausa = "aprovacao", "alerta", "falha", "pausa"

	// AvisoAprovar: um pedido novo espera o dono (push só com o tipo e a chave do pedido; ver AvisarPush).
	AvisoAprovar = "aprovar"

	// PrazoAprovacao é o prazo padrão do pedido (conservador: um dia). Options.AprovacaoTTL troca.
	PrazoAprovacao = 24 * time.Hour
	// margemLiberada soma à estimativa (que o aviso arredonda a 4 casas) para a execução liberada não ser barrada pela mesma estimativa.
	margemLiberada = 0.0001
	// janelaInbox: alertas e falhas mais velhos que isto saem da inbox.
	janelaInbox = 7 * 24 * time.Hour
)

var (
	// ErrPedidoExpirado: a decisão chegou depois do prazo (rota 410).
	ErrPedidoExpirado = errors.New("o pedido de aprovação expirou")
	// reEstimativa lê a estimativa e o saldo do motivo do teto estourado (mensagem de executarAnalista).
	reEstimativa = regexp.MustCompile(`estimativa de US\$ ([0-9]+(?:\.[0-9]+)?) maior que o saldo de US\$ (-?[0-9]+(?:\.[0-9]+)?)`)
)

// JaDecididoError: o pedido já foi decidido de outro jeito (rota 409).
type JaDecididoError struct{ Estado string }

func (e *JaDecididoError) Error() string { return "o pedido já foi decidido: " + e.Estado }

// Aprovacao é uma linha de funcionario_aprovacao. ExecucaoID vazio no pedido de retomada.
type Aprovacao struct {
	ID, Tipo, FuncionarioID, FuncionarioNome, ExecucaoID string
	Motivo, Estado                                       string
	EstimativaUSD, TetoUSD                               float64
	CriadoEm, ExpiraEm, DecididoEm                       string
}

// Decisao é o resultado de Decidir. Repetido: a decisão já estava tomada (idempotência), nada novo aconteceu. Execucao: a execução
// liberada (rodando) ou recusada (cancelada), quando o pedido tem uma.
type Decisao struct {
	Aprovacao Aprovacao
	Execucao  *Execucao
	Repetido  bool
}

// ItemInbox é uma linha da inbox. Aprovacao só vem no tipo "aprovacao".
type ItemInbox struct {
	Tipo, FuncionarioID, FuncionarioNome, ExecucaoID, Texto, Quando string
	Aprovacao                                                       *Aprovacao
}

// Inbox é o que precisa do dono: pedidos pendentes primeiro, depois pausas, depois alertas e falhas dos últimos 7 dias.
type Inbox struct {
	Itens     []ItemInbox
	Pendentes int
}

func (s *Service) ttlAprovacao() time.Duration {
	if s.o.AprovacaoTTL > 0 {
		return s.o.AprovacaoTTL
	}
	return PrazoAprovacao
}

const colsAprov = `a.id, a.tipo, a.funcionario_id, COALESCE(f.nome,''), COALESCE(a.execucao_id,''), a.motivo, a.estado, a.estimativa_usd, a.teto_usd, a.criado_em, a.expira_em, COALESCE(a.decidido_em,'')`

func scanAprov(r scanner) (Aprovacao, error) {
	var a Aprovacao
	err := r.Scan(&a.ID, &a.Tipo, &a.FuncionarioID, &a.FuncionarioNome, &a.ExecucaoID, &a.Motivo, &a.Estado, &a.EstimativaUSD, &a.TetoUSD, &a.CriadoEm, &a.ExpiraEm, &a.DecididoEm)
	return a, err
}

func (s *Service) obterAprov(ctx context.Context, id string) (Aprovacao, error) {
	a, err := scanAprov(s.o.DB.QueryRowContext(ctx, `SELECT `+colsAprov+` FROM funcionario_aprovacao a JOIN funcionario f ON f.id = a.funcionario_id WHERE a.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNaoEncontrado
	}
	return a, err
}

// estimativaDoMotivo extrai a estimativa e o saldo do motivo do analista ("estimativa de US$ 0.0123 maior que o saldo de US$ 0.0005 ...").
// Sem o formato esperado, ok=false e a execução segue como teto_estourado de sempre (nunca abre pedido sem saber o valor).
func estimativaDoMotivo(motivo string) (est, saldo float64, ok bool) {
	m := reEstimativa.FindStringSubmatch(motivo)
	if m == nil {
		return 0, 0, false
	}
	est, e1 := strconv.ParseFloat(m[1], 64)
	saldo, e2 := strconv.ParseFloat(m[2], 64)
	return est, saldo, e1 == nil && e2 == nil
}

// tentarPedidoTeto transforma o desfecho "estimativa maior que o teto por execução" em execução aguardando aprovação + pedido, numa
// transação só. true = tratado (o chamador não grava mais nada). false = segue como teto_estourado; r.motivo pode ganhar o aviso de que
// já há pedido pendente (um por funcionário, para uma agenda diária não empilhar pedidos).
func (s *Service) tentarPedidoTeto(ctx context.Context, f Funcionario, e Execucao, r *resultado) bool {
	if r.estado != ExecTetoEstourado || r.pausar != "execucao" || r.custo != 0 || e.Gatilho == GatTeste {
		return false
	}
	est, saldo, ok := estimativaDoMotivo(r.motivo)
	if !ok {
		return false
	}
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario_aprovacao WHERE funcionario_id = ? AND tipo = ? AND estado = 'pendente'`, f.ID, AprovTetoExecucao).Scan(&n); err != nil {
		return false
	}
	if n > 0 {
		r.motivo += "; já há um pedido de aprovação pendente deste funcionário"
		return false
	}
	agora := s.agora()
	res, err := tx.ExecContext(ctx, `UPDATE funcionario_execucao SET estado = ?, terminou_em = NULL, classe_falha = 'teto_execucao', motivo = ?, custo_usd = 0
		WHERE id = ? AND estado = 'rodando'`, ExecAguardando, r.motivo, e.ID)
	if err != nil {
		return false
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return true // já terminou por outro caminho (cancelada): não cria pedido
	}
	id := s.ids.novo(agora)
	if _, err := tx.ExecContext(ctx, `INSERT INTO funcionario_aprovacao(id, tipo, funcionario_id, execucao_id, motivo, estado, estimativa_usd, teto_usd, criado_em, expira_em)
		VALUES (?,?,?,?,?, 'pendente', ?,?,?,?)`, id, AprovTetoExecucao, f.ID, e.ID, r.motivo, est, saldo, fmtT(agora), fmtT(agora.Add(s.ttlAprovacao()))); err != nil {
		return false
	}
	if err := tx.Commit(); err != nil {
		return false
	}
	s.emitir("funcionario.execucao", f.ID, e.ID, ExecAguardando)
	s.avisarAprovacao(ctx, f, e.ID, id, fmt.Sprintf("%s: a execução precisa da sua aprovação (estimativa de US$ %.4f, teto de US$ %.4f)", f.Nome, est, saldo))
	return true
}

// pedirRetomada abre (no máximo um pendente por funcionário) o pedido de retomar um agente que acabou de ser pausado por teto.
func (s *Service) pedirRetomada(ctx context.Context, funcID, motivo string) {
	agora := s.agora()
	_, _ = s.o.DB.ExecContext(ctx, `INSERT OR IGNORE INTO funcionario_aprovacao(id, tipo, funcionario_id, motivo, estado, criado_em, expira_em)
		VALUES (?,?,?,?, 'pendente', ?,?)`, s.ids.novo(agora), AprovRetomarPausa, funcID, motivo, fmtT(agora), fmtT(agora.Add(s.ttlAprovacao())))
}

// fecharRetomada fecha o pedido de retomada pendente de um funcionário que o dono reativou por outro caminho (a rota de estado).
func (s *Service) fecharRetomada(ctx context.Context, funcID string) {
	_, _ = s.o.DB.ExecContext(ctx, `UPDATE funcionario_aprovacao SET estado = 'aprovado', decidido_em = ? WHERE funcionario_id = ? AND tipo = ? AND estado = 'pendente'`,
		fmtT(s.agora()), funcID, AprovRetomarPausa)
}

// avisarAprovacao é o avisar do pedido: respeita aviso "nunca" do funcionário e leva o id do pedido (a chave do push).
func (s *Service) avisarAprovacao(ctx context.Context, f Funcionario, execID, aprovID, texto string) {
	if s.o.Avisar == nil || f.Aviso == "nunca" {
		return
	}
	actx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.o.Avisar(actx, Aviso{FuncionarioID: f.ID, Nome: f.Nome, ExecucaoID: execID, AprovacaoID: aprovID, Tipo: AvisoAprovar, Texto: texto}); err != nil && execID != "" {
		_, _ = s.o.DB.ExecContext(ctx, `UPDATE funcionario_execucao SET aviso_falhou = 1 WHERE id = ?`, execID)
	}
}

// ExpirarAprovacoes marca como expirados os pedidos pendentes vencidos (e cancela as execuções que esperavam). Devolve quantos.
// Roda na subida (Reconciliar), a cada tick e antes de listar a inbox.
func (s *Service) ExpirarAprovacoes(ctx context.Context) (int, error) {
	rows, err := s.o.DB.QueryContext(ctx, `SELECT a.id FROM funcionario_aprovacao a WHERE a.estado = 'pendente' AND a.expira_em <= ?`, fmtT(s.agora()))
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	n := 0
	for _, id := range ids {
		ok, err := s.expirarUma(ctx, id)
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	return n, nil
}

func (s *Service) expirarUma(ctx context.Context, id string) (bool, error) {
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	agora := fmtT(s.agora())
	res, err := tx.ExecContext(ctx, `UPDATE funcionario_aprovacao SET estado = 'expirado', decidido_em = ? WHERE id = ? AND estado = 'pendente' AND expira_em <= ?`, agora, id, agora)
	if err != nil {
		return false, err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return false, nil
	}
	var funcID string
	var execID sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT funcionario_id, execucao_id FROM funcionario_aprovacao WHERE id = ?`, id).Scan(&funcID, &execID); err != nil {
		return false, err
	}
	cancelou := false
	if execID.Valid {
		r2, err := tx.ExecContext(ctx, `UPDATE funcionario_execucao SET estado = 'cancelada', terminou_em = ?, motivo = 'o pedido de aprovação expirou sem decisão'
			WHERE id = ? AND estado = ?`, agora, execID.String, ExecAguardando)
		if err != nil {
			return false, err
		}
		k, _ := r2.RowsAffected()
		cancelou = k > 0
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	if cancelou {
		s.emitir("funcionario.execucao", funcID, execID.String, ExecCancelada)
	}
	return true, nil
}

// Decidir aprova ou recusa um pedido. Idempotente pelo id do pedido (ver o comentário do arquivo). Erros: ErrNaoEncontrado,
// ErrPedidoExpirado, *JaDecididoError, *SobreposicaoError (aprovar com o funcionário rodando: o pedido fica pendente), *InvalidError
// (funcionário aposentado, teto ainda estourado, reinício do daemon pendente).
func (s *Service) Decidir(ctx context.Context, id, decisao string) (Decisao, error) {
	if decisao != DecAprovar && decisao != DecRecusar {
		return Decisao{}, inv("decisão inválida: use %q ou %q", DecAprovar, DecRecusar)
	}
	// Um só processo escreve no banco: o mutex serializa as decisões (duas simultâneas: a 2ª encontra o pedido já decidido); o UPDATE
	// condicional abaixo é a garantia de fato, o mutex só evita trabalho em dobro.
	s.aprovMu.Lock()
	defer s.aprovMu.Unlock()

	for tentativa := 0; ; tentativa++ {
		d, err := s.decidirUma(ctx, id, decisao)
		if errors.Is(err, errPerdeuCorrida) && tentativa < 2 {
			continue // o pedido mudou entre a leitura e o UPDATE (expirou): relê e responde pelo estado novo
		}
		return d, err
	}
}

func (s *Service) decidirUma(ctx context.Context, id, decisao string) (Decisao, error) {
	ap, err := s.obterAprov(ctx, id)
	if err != nil {
		return Decisao{}, err
	}
	switch ap.Estado {
	case AprovExpirado:
		return Decisao{}, ErrPedidoExpirado
	case AprovAprovado, AprovRecusado:
		if (ap.Estado == AprovAprovado) != (decisao == DecAprovar) {
			return Decisao{}, &JaDecididoError{Estado: ap.Estado}
		}
		return s.decisaoRepetida(ctx, ap), nil
	}
	if !parseT(ap.ExpiraEm).After(s.agora()) {
		if _, err := s.expirarUma(ctx, id); err != nil {
			return Decisao{}, err
		}
		return Decisao{}, ErrPedidoExpirado
	}
	switch {
	case decisao == DecRecusar:
		return s.recusar(ctx, ap)
	case ap.Tipo == AprovRetomarPausa:
		return s.aprovarRetomada(ctx, ap)
	default:
		return s.aprovarExecucao(ctx, ap)
	}
}

func (s *Service) decisaoRepetida(ctx context.Context, ap Aprovacao) Decisao {
	d := Decisao{Aprovacao: ap, Repetido: true}
	if ap.ExecucaoID != "" {
		if e, _, err := s.Execucao(ctx, ap.ExecucaoID); err == nil {
			d.Execucao = &e
		}
	}
	return d
}

func (s *Service) recusar(ctx context.Context, ap Aprovacao) (Decisao, error) {
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return Decisao{}, err
	}
	defer tx.Rollback()
	agora := fmtT(s.agora())
	res, err := tx.ExecContext(ctx, `UPDATE funcionario_aprovacao SET estado = 'recusado', decidido_em = ? WHERE id = ? AND estado = 'pendente'`, agora, ap.ID)
	if err != nil {
		return Decisao{}, err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return Decisao{}, errPerdeuCorrida
	}
	if ap.ExecucaoID != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE funcionario_execucao SET estado = 'cancelada', terminou_em = ?, motivo = 'recusada pelo dono'
			WHERE id = ? AND estado = ?`, agora, ap.ExecucaoID, ExecAguardando); err != nil {
			return Decisao{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Decisao{}, err
	}
	d := s.decisaoRepetida(ctx, ap)
	d.Repetido = false
	d.Aprovacao.Estado, d.Aprovacao.DecididoEm = AprovRecusado, agora
	if d.Execucao != nil {
		s.emitir("funcionario.execucao", ap.FuncionarioID, ap.ExecucaoID, ExecCancelada)
	}
	return d, nil
}

// errPerdeuCorrida: o pedido deixou de estar pendente entre a leitura e o UPDATE (expirou); Decidir relê e responde pelo estado novo.
var errPerdeuCorrida = errors.New("o pedido mudou de estado durante a decisão")

func (s *Service) aprovarExecucao(ctx context.Context, ap Aprovacao) (Decisao, error) {
	f, err := s.Obter(ctx, ap.FuncionarioID)
	if err != nil {
		return Decisao{}, err
	}
	if f.Estado == EstadoAposentado {
		return Decisao{}, inv("funcionário aposentado não executa")
	}
	if s.o.ReinicioPendente != nil && s.o.ReinicioPendente() {
		return Decisao{}, inv("reinício do daemon pendente: nada novo começa; decida depois do reinício")
	}
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return Decisao{}, err
	}
	defer tx.Rollback()
	var rodandoID, desde string
	switch err := tx.QueryRowContext(ctx, `SELECT id, COALESCE(iniciou_em,'') FROM funcionario_execucao WHERE funcionario_id = ? AND estado = 'rodando' LIMIT 1`, f.ID).Scan(&rodandoID, &desde); {
	case err == nil:
		return Decisao{}, &SobreposicaoError{Desde: desde, ExecucaoID: rodandoID} // o pedido continua pendente
	case !errors.Is(err, sql.ErrNoRows):
		return Decisao{}, err
	}
	agora := fmtT(s.agora())
	res, err := tx.ExecContext(ctx, `UPDATE funcionario_aprovacao SET estado = 'aprovado', decidido_em = ? WHERE id = ? AND estado = 'pendente'`, agora, ap.ID)
	if err != nil {
		return Decisao{}, err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return Decisao{}, errPerdeuCorrida
	}
	res, err = tx.ExecContext(ctx, `UPDATE funcionario_execucao SET estado = 'rodando', iniciou_em = ?, terminou_em = NULL, classe_falha = '', motivo = 'liberada pelo dono (aprovação)'
		WHERE id = ? AND estado = ?`, agora, ap.ExecucaoID, ExecAguardando)
	if err != nil {
		return Decisao{}, err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return Decisao{}, fmt.Errorf("a execução %s não está mais aguardando aprovação", ap.ExecucaoID)
	}
	e, err := scanExec(tx.QueryRowContext(ctx, `SELECT `+colsExec+` FROM funcionario_execucao WHERE id = ?`, ap.ExecucaoID))
	if err != nil {
		return Decisao{}, err
	}
	if err := tx.Commit(); err != nil {
		return Decisao{}, err
	}
	s.emitir("funcionario.execucao", f.ID, e.ID, ExecRodando)
	// Liberar é uma vez só: o teto liberado vale para ESTA execução (cópia do funcionário); o configurado não muda. Dia, mês e global
	// continuam valendo (limiteExecucao).
	if lib := ap.EstimativaUSD + margemLiberada; lib > f.TetoExecucaoUSD {
		f.TetoExecucaoUSD = lib
	}
	s.lancar(f, e)
	ap.Estado, ap.DecididoEm = AprovAprovado, agora
	return Decisao{Aprovacao: ap, Execucao: &e}, nil
}

func (s *Service) aprovarRetomada(ctx context.Context, ap Aprovacao) (Decisao, error) {
	f, err := s.Obter(ctx, ap.FuncionarioID)
	if err != nil {
		return Decisao{}, err
	}
	if f.Estado == EstadoAposentado {
		return Decisao{}, inv("funcionário aposentado não volta")
	}
	if f.Estado == EstadoPausado {
		// Retomar com o teto ainda estourado só pausaria de novo na próxima execução: diga o porquê e deixe o pedido pendente.
		saldo, qual, err := s.saldoMenor(ctx, f)
		if err != nil {
			return Decisao{}, err
		}
		if saldo <= 0 {
			return Decisao{}, inv("o teto %s continua estourado: aumente o teto ou espere o próximo período para retomar", nomeTeto(qual))
		}
	}
	agora := s.agora()
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return Decisao{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE funcionario_aprovacao SET estado = 'aprovado', decidido_em = ? WHERE id = ? AND estado = 'pendente'`, fmtT(agora), ap.ID)
	if err != nil {
		return Decisao{}, err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return Decisao{}, errPerdeuCorrida
	}
	reativou := false
	if f.Estado == EstadoPausado {
		f.Estado = EstadoAtivo
		res, err := tx.ExecContext(ctx, `UPDATE funcionario SET estado = 'ativo', motivo_pausa = '', falhas_seguidas = 0, proxima_execucao = ?, atualizado_em = ? WHERE id = ? AND estado = 'pausado'`,
			nulo(proxima(f, agora)), fmtT(agora), f.ID)
		if err != nil {
			return Decisao{}, err
		}
		k, _ := res.RowsAffected()
		reativou = k > 0
	}
	if err := tx.Commit(); err != nil {
		return Decisao{}, err
	}
	if reativou {
		s.emitir("funcionario.estado", f.ID, "", EstadoAtivo)
	}
	ap.Estado, ap.DecididoEm = AprovAprovado, fmtT(agora)
	return Decisao{Aprovacao: ap}, nil
}

// Inbox lista o que precisa do dono. Expira os pedidos vencidos antes.
func (s *Service) Inbox(ctx context.Context) (Inbox, error) {
	if _, err := s.ExpirarAprovacoes(ctx); err != nil {
		return Inbox{}, err
	}
	var out Inbox
	rows, err := s.o.DB.QueryContext(ctx, `SELECT `+colsAprov+` FROM funcionario_aprovacao a JOIN funcionario f ON f.id = a.funcionario_id
		WHERE a.estado = 'pendente' ORDER BY a.criado_em, a.id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		a, err := scanAprov(rows)
		if err != nil {
			rows.Close()
			return out, err
		}
		a2 := a
		out.Itens = append(out.Itens, ItemInbox{Tipo: InboxAprovacao, FuncionarioID: a.FuncionarioID, FuncionarioNome: a.FuncionarioNome, ExecucaoID: a.ExecucaoID,
			Texto: a.Motivo, Quando: a.CriadoEm, Aprovacao: &a2})
		out.Pendentes++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	rows, err = s.o.DB.QueryContext(ctx, `SELECT id, nome, motivo_pausa, atualizado_em FROM funcionario WHERE estado = 'pausado' ORDER BY atualizado_em DESC, id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var it ItemInbox
		it.Tipo = InboxPausa
		if err := rows.Scan(&it.FuncionarioID, &it.FuncionarioNome, &it.Texto, &it.Quando); err != nil {
			rows.Close()
			return out, err
		}
		out.Itens = append(out.Itens, it)
	}
	rows.Close()

	rows, err = s.o.DB.QueryContext(ctx, `SELECT x.id, x.funcionario_id, f.nome, x.estado, x.motivo, x.alertas, COALESCE(x.terminou_em,'') FROM funcionario_execucao x
		JOIN funcionario f ON f.id = x.funcionario_id
		WHERE x.gatilho != ? AND x.terminou_em IS NOT NULL AND x.terminou_em >= ? AND
		  (x.estado IN ('falhou_temporaria','falhou_definitiva','prazo_estourado','teto_estourado') OR (x.estado = 'entregue' AND x.alertas != ''))
		ORDER BY x.terminou_em DESC, x.id DESC LIMIT 50`, GatTeste, fmtT(s.agora().Add(-janelaInbox)))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var it ItemInbox
		var estado, motivo, alertas string
		if err := rows.Scan(&it.ExecucaoID, &it.FuncionarioID, &it.FuncionarioNome, &estado, &motivo, &alertas, &it.Quando); err != nil {
			return out, err
		}
		if estado == ExecEntregue {
			it.Tipo, it.Texto = InboxAlerta, alertas
		} else {
			it.Tipo, it.Texto = InboxFalha, motivo
		}
		out.Itens = append(out.Itens, it)
	}
	return out, rows.Err()
}
