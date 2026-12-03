package funcionario

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// Versões da configuração (plano 157): um snapshot a cada edição que mudou algo; restaurar cria uma versão NOVA, nunca apaga história.
// Sem backfill na migration: quem ainda não tem versão ganha a 1 (configuração atual) na primeira leitura ou edição (garantirBase).

// OrigemEdicao e OrigemRestaurar são os valores de funcionario_versao.origem (restaurar vira "restaurar:N").
const (
	OrigemEdicao  = "edicao"
	OrigemBase    = "base"
	marcaSegredo  = "[segredo]"
	origemRestPre = "restaurar:"
)

// Config é o snapshot da configuração de um funcionário. Só campos de configuração; nada de estado, cursor, entrega ou custo gasto.
// Conta é o nome da conta (não há token no funcionário); texto livre passa pela máscara de segredo.
type Config struct {
	Nome               string   `json:"nome"`
	Papel              string   `json:"papel"`
	Instrucoes         string   `json:"instrucoes"`
	ComandoColeta      string   `json:"comando_coleta"`
	Modelo             string   `json:"modelo"`
	Esforco            string   `json:"esforco"`
	Conta              string   `json:"conta"`
	Pasta              string   `json:"pasta"`
	PerfilLeitura      string   `json:"perfil_leitura"`
	PastasLeitura      []string `json:"pastas_leitura"`
	AgendaCron         string   `json:"agenda_cron"`
	Fuso               string   `json:"fuso"`
	PoliticaPerdida    string   `json:"politica_perdida"`
	JanelaRecuperacaoS int      `json:"janela_recuperacao_s"`
	PrazoS             int      `json:"prazo_s"`
	TetoExecucaoUSD    float64  `json:"teto_execucao_usd"`
	TetoDiaUSD         float64  `json:"teto_dia_usd"`
	TetoMesUSD         float64  `json:"teto_mes_usd"`
	Aviso              string   `json:"aviso"`
	Avatar             string   `json:"avatar"`
	Cor                string   `json:"cor"`
}

// Versao é uma linha do histórico.
type Versao struct {
	FuncionarioID string
	Numero        int
	Config        Config
	Origem        string
	CriadoEm      string
	Resumo        string // campos que mudaram em relação à versão anterior ("" na primeira)
}

func configDe(f Funcionario) Config {
	p := f.PastasLeitura
	if p == nil {
		p = []string{}
	}
	return Config{Nome: f.Nome, Papel: f.Papel, Instrucoes: mascarar(f.Instrucoes), ComandoColeta: mascarar(f.ComandoColeta), Modelo: f.Modelo,
		Esforco: f.Esforco, Conta: f.Conta, Pasta: f.Pasta, PerfilLeitura: f.PerfilLeitura, PastasLeitura: p, AgendaCron: f.AgendaCron, Fuso: f.Fuso,
		PoliticaPerdida: f.PoliticaPerdida, JanelaRecuperacaoS: f.JanelaRecuperacaoS, PrazoS: f.PrazoS, TetoExecucaoUSD: f.TetoExecucaoUSD,
		TetoDiaUSD: f.TetoDiaUSD, TetoMesUSD: f.TetoMesUSD, Aviso: f.Aviso, Avatar: f.Avatar, Cor: f.Cor}
}

func (c Config) json() string { b, _ := json.Marshal(c); return string(b) }

// mudou lista os campos que diferem (nomes JSON), na ordem do struct.
func (c Config) diferencas(o Config) []string {
	var a, b map[string]any
	ja, _ := json.Marshal(c)
	jo, _ := json.Marshal(o)
	_ = json.Unmarshal(ja, &a)
	_ = json.Unmarshal(jo, &b)
	var out []string
	for _, k := range camposConfig {
		if fmt.Sprint(a[k]) != fmt.Sprint(b[k]) {
			out = append(out, k)
		}
	}
	return out
}

var camposConfig = func() []string {
	var m map[string]any
	b, _ := json.Marshal(Config{})
	_ = json.Unmarshal(b, &m)
	// ordem estável: a do struct, recuperada pelo decoder de tokens
	dec := json.NewDecoder(strings.NewReader(string(b)))
	var ks []string
	_, _ = dec.Token()
	for dec.More() {
		t, _ := dec.Token()
		ks = append(ks, t.(string))
		var skip json.RawMessage
		_ = dec.Decode(&skip)
	}
	return ks
}()

// semSegredo diz se algum texto do snapshot foi mascarado (restaurar recusa: escreveria "[segredo]" na configuração).
func (c Config) mascarada() bool {
	return strings.Contains(c.Instrucoes, marcaSegredo) || strings.Contains(c.ComandoColeta, marcaSegredo)
}

type execQ interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// registrarVersao grava o snapshot de f como a próxima versão se diferir da última (ou se não houver nenhuma). Devolve true se gravou.
// Roda dentro da transação do chamador; o número é MAX+1 na mesma transação (a conexão única e o BEGIN IMMEDIATE serializam).
func (s *Service) registrarVersao(ctx context.Context, q execQ, f Funcionario, origem string) (bool, error) {
	c := configDe(f)
	var ultimo sql.NullString
	var num sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT snapshot, numero FROM funcionario_versao WHERE funcionario_id=? ORDER BY numero DESC LIMIT 1`, f.ID).Scan(&ultimo, &num)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if err == nil && ultimo.String == c.json() {
		return false, nil
	}
	if err == sql.ErrNoRows {
		origem = OrigemBase
	}
	_, err = q.ExecContext(ctx, `INSERT INTO funcionario_versao(funcionario_id, numero, snapshot, origem, criado_em) VALUES (?,?,?,?,?)`,
		f.ID, num.Int64+1, c.json(), origem, fmtT(s.agora()))
	return err == nil, err
}

// basePrevia grava a versão 1 só se o funcionário não tem nenhuma, lendo a linha atual DENTRO da transação (um f lido antes pode estar velho
// diante de edições concorrentes, e uma "base" velha viraria versão duplicada).
func (s *Service) basePrevia(ctx context.Context, tx *sql.Tx, id string) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario_versao WHERE funcionario_id=?`, id).Scan(&n); err != nil || n > 0 {
		return err
	}
	atual, err := scanFunc(tx.QueryRowContext(ctx, `SELECT `+colsFunc+` FROM funcionario WHERE id = ?`, id))
	if err != nil {
		return err
	}
	_, err = s.registrarVersao(ctx, tx, atual, OrigemBase)
	return err
}

// garantirBase dá a versão 1 (configuração atual) a quem ainda não tem nenhuma.
func (s *Service) garantirBase(ctx context.Context, id string) error {
	var n int
	if err := s.o.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario_versao WHERE funcionario_id=?`, id).Scan(&n); err != nil || n > 0 {
		return err
	}
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	f, err := scanFunc(tx.QueryRowContext(ctx, `SELECT `+colsFunc+` FROM funcionario WHERE id = ?`, id))
	if err != nil {
		return err
	}
	if _, err := s.registrarVersao(ctx, tx, f, OrigemBase); err != nil {
		return err
	}
	return tx.Commit()
}

func scanVersao(r scanner) (Versao, error) {
	var v Versao
	var snap string
	if err := r.Scan(&v.FuncionarioID, &v.Numero, &snap, &v.Origem, &v.CriadoEm); err != nil {
		if err == sql.ErrNoRows {
			return v, ErrNaoEncontrado
		}
		return v, err
	}
	_ = json.Unmarshal([]byte(snap), &v.Config)
	return v, nil
}

// Versoes lista o histórico (da mais nova à mais antiga), cada uma com o resumo do que mudou desde a anterior.
func (s *Service) Versoes(ctx context.Context, id string) ([]Versao, error) {
	if _, err := s.Obter(ctx, id); err != nil {
		return nil, err
	}
	if err := s.garantirBase(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.o.DB.QueryContext(ctx, `SELECT funcionario_id, numero, snapshot, origem, criado_em FROM funcionario_versao WHERE funcionario_id=? ORDER BY numero`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var asc []Versao
	for rows.Next() {
		v, err := scanVersao(rows)
		if err != nil {
			return nil, err
		}
		if n := len(asc); n > 0 {
			v.Resumo = strings.Join(asc[n-1].Config.diferencas(v.Config), ", ")
		}
		asc = append(asc, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Versao, len(asc))
	for i, v := range asc {
		out[len(asc)-1-i] = v
	}
	return out, nil
}

// VersaoN devolve a versão n (ErrNaoEncontrado se não existe).
func (s *Service) VersaoN(ctx context.Context, id string, n int) (Versao, error) {
	if _, err := s.Obter(ctx, id); err != nil {
		return Versao{}, err
	}
	if err := s.garantirBase(ctx, id); err != nil {
		return Versao{}, err
	}
	return scanVersao(s.o.DB.QueryRowContext(ctx, `SELECT funcionario_id, numero, snapshot, origem, criado_em FROM funcionario_versao WHERE funcionario_id=? AND numero=?`, id, n))
}

// Restaurar aplica a configuração da versão n como uma edição normal: cria uma versão NOVA (a história fica) e vale a partir da próxima
// execução. Se a configuração atual já é a da versão n, nada muda e nada é criado.
func (s *Service) Restaurar(ctx context.Context, id string, n int) (Funcionario, error) {
	v, err := s.VersaoN(ctx, id, n)
	if err != nil {
		return Funcionario{}, err
	}
	c := v.Config
	if c.mascarada() {
		return Funcionario{}, inv("a versão %d tem texto com segredo mascarado e não pode ser restaurada; edite o campo à mão", n)
	}
	e := Edicao{Nome: &c.Nome, Papel: &c.Papel, Instrucoes: &c.Instrucoes, ComandoColeta: &c.ComandoColeta, Modelo: &c.Modelo, Esforco: &c.Esforco,
		Conta: &c.Conta, Pasta: &c.Pasta, AgendaCron: &c.AgendaCron, Fuso: &c.Fuso, PoliticaPerdida: &c.PoliticaPerdida, Aviso: &c.Aviso,
		JanelaRecuperacaoS: &c.JanelaRecuperacaoS, PrazoS: &c.PrazoS, TetoExecucaoUSD: &c.TetoExecucaoUSD, TetoDiaUSD: &c.TetoDiaUSD, TetoMesUSD: &c.TetoMesUSD,
		PerfilLeitura: &c.PerfilLeitura, PastasLeitura: &c.PastasLeitura, Avatar: &c.Avatar, Cor: &c.Cor}
	return s.editar(ctx, id, e, fmt.Sprintf("%s%d", origemRestPre, n))
}

// versionarEdicao grava, na transação da edição, o snapshot do que acabou de ser gravado (só se mudou em relação à última versão).
func (s *Service) versionarEdicao(ctx context.Context, tx *sql.Tx, id, origem string) error {
	novo, err := scanFunc(tx.QueryRowContext(ctx, `SELECT `+colsFunc+` FROM funcionario WHERE id = ?`, id))
	if err != nil {
		return err
	}
	_, err = s.registrarVersao(ctx, tx, novo, origem)
	return err
}
