package store

import (
	"context"
	"database/sql"
	"errors"
)

// Plano 59B: esforço e ciclo. Só o daemon escreve. As regras de transição ficam no pacote ciclo; aqui só gravação e leitura.

// Effort é uma linha de effort.
type Effort struct {
	ID, OrchestratorID, Slug, Title, State string
	Version                                int
	PendingKind                            string
	CriticoOK                              bool
	BudgetBeforeUSD                        float64
	CreatedAt, UpdatedAt                   string
}

// EffortProposal é uma proposta gravada (body = JSON de api.EffortProposal).
type EffortProposal struct {
	EffortID  string
	Version   int
	Kind      string
	Body      string
	CreatedAt string
}

// EffortApproval é uma decisão do dono.
type EffortApproval struct {
	ID        int64
	EffortID  string
	Version   int
	Decision  string
	DecidedBy string
	Note      string
	At        string
}

// EffortSession liga uma sessão ao esforço.
type EffortSession struct {
	SessionID, EffortID, Papel, CreatedAt string
	PlanN                                 int
}

const effortCols = `id,orchestrator_id,slug,title,state,version,pending_kind,critico_ok,budget_before_usd,created_at,updated_at`

func scanEffort(sc interface{ Scan(...any) error }) (Effort, error) {
	var e Effort
	var ok int
	err := sc.Scan(&e.ID, &e.OrchestratorID, &e.Slug, &e.Title, &e.State, &e.Version, &e.PendingKind, &ok, &e.BudgetBeforeUSD, &e.CreatedAt, &e.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	e.CriticoOK = ok != 0
	return e, err
}

// InsertEffort cria o esforço. Já existindo (orquestradora, slug), devolve o existente com created=false. A criação é um único
// INSERT OR IGNORE sobre UNIQUE(orchestrator_id, slug): duas chamadas simultâneas geram uma linha só (a perdedora lê a vencedora).
func (s *Store) InsertEffort(ctx context.Context, e Effort) (Effort, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return e, false, err
	}
	defer tx.Rollback() //nolint:errcheck
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO effort(`+effortCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		e.ID, e.OrchestratorID, e.Slug, e.Title, e.State, e.Version, e.PendingKind, boolInt(e.CriticoOK), e.BudgetBeforeUSD, e.CreatedAt, e.UpdatedAt)
	if err != nil {
		return e, false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		return e, true, tx.Commit()
	}
	old, err := scanEffort(tx.QueryRowContext(ctx, `SELECT `+effortCols+` FROM effort WHERE orchestrator_id=? AND slug=?`, e.OrchestratorID, e.Slug))
	if err != nil {
		return e, false, err
	}
	return old, false, nil
}

// GetEffort lê um esforço por id.
func (s *Store) GetEffort(ctx context.Context, id string) (Effort, error) {
	return scanEffort(s.db.QueryRowContext(ctx, `SELECT `+effortCols+` FROM effort WHERE id=?`, id))
}

// GetEffortBySlug lê o esforço de uma orquestradora pelo nome.
func (s *Store) GetEffortBySlug(ctx context.Context, orch, slug string) (Effort, error) {
	return scanEffort(s.db.QueryRowContext(ctx, `SELECT `+effortCols+` FROM effort WHERE orchestrator_id=? AND slug=?`, orch, slug))
}

// ListEfforts lista do mais novo ao mais antigo; state != "" filtra.
func (s *Store) ListEfforts(ctx context.Context, state string) ([]Effort, error) {
	if state != "" {
		return s.listEfforts(ctx, ` WHERE state=?`, state)
	}
	return s.listEfforts(ctx, ``)
}

// ListEffortsOf lista os esforços de uma orquestradora, do mais novo ao mais antigo.
func (s *Store) ListEffortsOf(ctx context.Context, orch string) ([]Effort, error) {
	return s.listEfforts(ctx, ` WHERE orchestrator_id=?`, orch)
}

func (s *Store) listEfforts(ctx context.Context, where string, args ...any) ([]Effort, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+effortCols+` FROM effort`+where+` ORDER BY created_at DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Effort
	for rows.Next() {
		e, err := scanEffort(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// UpdateEffortState troca o estado só se o atual for um de from (a transição é atômica: quem perdeu a corrida recebe false).
func (s *Store) UpdateEffortState(ctx context.Context, id string, from []string, to, pendingKind string, version int, now string) (bool, error) {
	q := `UPDATE effort SET state=?, pending_kind=?, version=?, updated_at=? WHERE id=? AND state IN (`
	args := []any{to, pendingKind, version, now, id}
	for i, f := range from {
		if i > 0 {
			q += ","
		}
		q += "?"
		args = append(args, f)
	}
	res, err := s.db.ExecContext(ctx, q+`)`, args...)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SetEffortCriticoOK grava a confirmação do dono para planos Críticos.
func (s *Store) SetEffortCriticoOK(ctx context.Context, id string, ok bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE effort SET critico_ok=? WHERE id=?`, boolInt(ok), id)
	return err
}

// SetEffortBudgetBefore guarda o orçamento total de antes do corte (previsto × corte).
func (s *Store) SetEffortBudgetBefore(ctx context.Context, id string, usd float64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE effort SET budget_before_usd=? WHERE id=?`, usd, id)
	return err
}

// AddEffortProposal grava a proposta; a versão é única por esforço (a repetição devolve false sem sobrescrever).
func (s *Store) AddEffortProposal(ctx context.Context, p EffortProposal) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO effort_proposal(effort_id,version,kind,body,created_at) VALUES (?,?,?,?,?)`,
		p.EffortID, p.Version, p.Kind, p.Body, p.CreatedAt)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// EffortProposalAt lê uma versão (ErrNotFound se não existe).
func (s *Store) EffortProposalAt(ctx context.Context, id string, version int) (EffortProposal, error) {
	p := EffortProposal{EffortID: id, Version: version}
	err := s.db.QueryRowContext(ctx, `SELECT kind,body,created_at FROM effort_proposal WHERE effort_id=? AND version=?`, id, version).Scan(&p.Kind, &p.Body, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// AddEffortApproval grava a decisão do dono.
func (s *Store) AddEffortApproval(ctx context.Context, a EffortApproval) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO effort_approval(effort_id,version,decision,decided_by,note,at) VALUES (?,?,?,?,?,?)`,
		a.EffortID, a.Version, a.Decision, a.DecidedBy, a.Note, a.At)
	return err
}

// EffortApprovals lista as decisões, da mais antiga à mais nova.
func (s *Store) EffortApprovals(ctx context.Context, id string) ([]EffortApproval, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,effort_id,version,decision,decided_by,note,at FROM effort_approval WHERE effort_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EffortApproval
	for rows.Next() {
		var a EffortApproval
		if err := rows.Scan(&a.ID, &a.EffortID, &a.Version, &a.Decision, &a.DecidedBy, &a.Note, &a.At); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// LinkEffortSession liga a sessão ao esforço (repetir não duplica nem troca o vínculo).
func (s *Store) LinkEffortSession(ctx context.Context, x EffortSession) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO effort_session(session_id,effort_id,papel,plan_n,created_at) VALUES (?,?,?,?,?)`,
		x.SessionID, x.EffortID, x.Papel, x.PlanN, x.CreatedAt)
	return err
}

// EffortSessionOf devolve o vínculo da sessão (ErrNotFound se ela não é de nenhum esforço).
func (s *Store) EffortSessionOf(ctx context.Context, sessionID string) (EffortSession, error) {
	x := EffortSession{SessionID: sessionID}
	err := s.db.QueryRowContext(ctx, `SELECT effort_id,papel,plan_n,created_at FROM effort_session WHERE session_id=?`, sessionID).Scan(&x.EffortID, &x.Papel, &x.PlanN, &x.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

// EffortSessionRow é o vínculo mais o que a sessão tem de custo e de ciclo de vida (junção com session).
type EffortSessionRow struct {
	EffortSession
	Title     string
	CostUSD   float64
	Ended     bool
	Concluded bool
	Status    string
}

// EffortSessions lista as sessões do esforço com custo e estado.
func (s *Store) EffortSessions(ctx context.Context, id string) ([]EffortSessionRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT es.session_id, es.papel, es.plan_n, es.created_at, x.title, x.cost_usd, x.ended_at IS NOT NULL, x.concluded, x.status
		FROM effort_session es JOIN session x ON x.id = es.session_id WHERE es.effort_id=? ORDER BY es.created_at, es.session_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EffortSessionRow
	for rows.Next() {
		var r EffortSessionRow
		var ended, concl int
		r.EffortID = id
		if err := rows.Scan(&r.SessionID, &r.Papel, &r.PlanN, &r.EffortSession.CreatedAt, &r.Title, &r.CostUSD, &ended, &concl, &r.Status); err != nil {
			return nil, err
		}
		r.Ended, r.Concluded = ended != 0, concl != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListEffortsBySlug lista os esforços de qualquer orquestradora com o nome (a adoção confere se outra orquestradora é a dona).
func (s *Store) ListEffortsBySlug(ctx context.Context, slug string) ([]Effort, error) {
	return s.listEfforts(ctx, ` WHERE slug=?`, slug)
}

// EffortPlano é um plano em arquivo do esforço (plano 52).
type EffortPlano struct {
	EffortID  string
	N         int
	Title     string
	Done      string
	Path      string
	CreatedAt string
	// Plano 190 (migration 9971): o que o .md declara. Arquivos/Recursos: JSON de lista ("" = não declarado, "[]" = vazio explícito);
	// DependeDe: JSON de lista de números ("" = não declarado); Campos: o .md é do formato novo (seção "Recursos").
	Arquivos, Recursos, DependeDe string
	Campos                        bool
}

// UpsertEffortPlano registra o plano em arquivo. O número é único por esforço: o primeiro arquivo vence; o mesmo arquivo registrado
// de novo só atualiza título e "Pronto quando". Devolve true se gravou ou atualizou (false: o número já é de outro arquivo).
func (s *Store) UpsertEffortPlano(ctx context.Context, p EffortPlano) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO effort_plano(effort_id,n,title,done,path,created_at,arquivos,recursos,depende_de,campos) VALUES (?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(effort_id,n) DO UPDATE SET title=excluded.title, done=excluded.done, arquivos=excluded.arquivos, recursos=excluded.recursos,
			depende_de=excluded.depende_de, campos=excluded.campos WHERE effort_plano.path=excluded.path`,
		p.EffortID, p.N, p.Title, p.Done, p.Path, p.CreatedAt, p.Arquivos, p.Recursos, p.DependeDe, boolInt(p.Campos))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// EffortPlanos lista os planos em arquivo do esforço, por número.
func (s *Store) EffortPlanos(ctx context.Context, effortID string) ([]EffortPlano, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT effort_id,n,title,done,path,created_at,arquivos,recursos,depende_de,campos FROM effort_plano WHERE effort_id=? ORDER BY n`, effortID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EffortPlano
	for rows.Next() {
		var p EffortPlano
		var campos int
		if err := rows.Scan(&p.EffortID, &p.N, &p.Title, &p.Done, &p.Path, &p.CreatedAt, &p.Arquivos, &p.Recursos, &p.DependeDe, &campos); err != nil {
			return nil, err
		}
		p.Campos = campos != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// EffortPlanoN lê um plano em arquivo (ErrNotFound se o número não está registrado).
func (s *Store) EffortPlanoN(ctx context.Context, effortID string, n int) (EffortPlano, error) {
	p := EffortPlano{EffortID: effortID, N: n}
	var campos int
	err := s.db.QueryRowContext(ctx, `SELECT title,done,path,created_at,arquivos,recursos,depende_de,campos FROM effort_plano WHERE effort_id=? AND n=?`, effortID, n).Scan(&p.Title, &p.Done, &p.Path, &p.CreatedAt, &p.Arquivos, &p.Recursos, &p.DependeDe, &campos)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	p.Campos = campos != 0
	return p, err
}
