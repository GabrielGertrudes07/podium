// Package funcionario é o núcleo dos funcionários do Podium (plano 63): identidade fixa + agenda + histórico de execuções +
// caderno de memória, tudo dentro do podiumd. Fatia 1: só o tipo script (os tipos analista e leitor existem no esquema, mas são
// recusados até os planos 70 e 72) e nenhuma rota HTTP. Só o daemon escreve nas tabelas; cada execução é um processo novo.
package funcionario

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

var (
	// ErrIndisponivel: tipo analista/leitor (planos 70 e 72) ou conversa (plano 69), ainda não implementados.
	ErrIndisponivel = errors.New("ainda não disponível")
	// ErrNaoEncontrado: id sem funcionário (ou execução).
	ErrNaoEncontrado = errors.New("não encontrado")
)

// InvalidError é entrada inválida (a rota responderá 400).
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// SobreposicaoError: o funcionário já está rodando; Desde é o início da execução em andamento (RFC 3339 UTC).
type SobreposicaoError struct{ Desde, ExecucaoID string }

func (e *SobreposicaoError) Error() string {
	return "o agente já está rodando desde " + e.Desde
}

// Tipos, estados e gatilhos (os mesmos CHECKs da migration 4800).
const (
	TipoScript, TipoAnalista, TipoLeitor = "script", "analista", "leitor"

	EstadoRascunho, EstadoAtivo, EstadoPausado, EstadoAposentado = "rascunho", "ativo", "pausado", "aposentado"

	ExecAgendada       = "agendada"
	ExecRodando        = "rodando"
	ExecEntregue       = "entregue"
	ExecSemNovidade    = "sem_novidade"
	ExecFalhouTemp     = "falhou_temporaria"
	ExecFalhouDef      = "falhou_definitiva"
	ExecTetoEstourado  = "teto_estourado"
	ExecPrazoEstourado = "prazo_estourado"
	ExecPuladaSobrepos = "pulada_sobreposicao"
	ExecPuladaCota     = "pulada_cota"
	ExecAdiadaReinicio = "adiada_reinicio"
	ExecInterrompida   = "interrompida_reinicio"
	ExecPerdida        = "perdida"
	ExecCancelada      = "cancelada"

	GatAgenda, GatManual, GatTeste, GatRecuperacao = "agenda", "manual", "teste", "recuperacao"

	// Limites (bytes).
	MaxInstrucoes = 8 << 10
	MaxCursor     = 4 << 10
	MaxNotas      = 2 << 10
	MaxCaderno    = 2 << 10
	MaxEntrega    = 256 << 10
	// Caderno por funcionário: 50 entradas ou 32 KB, o que estourar primeiro.
	CadernoMaxEntradas = 50
	CadernoMaxBytes    = 32 << 10

	// FalhasParaPausar: falhas seguidas que pausam o funcionário.
	FalhasParaPausar = 3
	// ToleranciaAtraso: atraso normal do ticker de 1 min; acima disso a execução é recuperação (ou perdida).
	ToleranciaAtraso = 2 * time.Minute

	metaTetoGlobal  = "funcionario:teto_global_mes_usd"
	metaPausaGlobal = "funcionario:pausa_global"
)

// Funcionario é a linha da tabela funcionario ("" = NULL nos campos opcionais).
type Funcionario struct {
	ID, Nome, Papel, Instrucoes, Tipo, ComandoColeta, Modelo, Esforco, Conta, Pasta string
	PerfilLeitura                                                                   string
	PastasLeitura                                                                   []string
	AgendaCron, Fuso, PoliticaPerdida                                               string
	JanelaRecuperacaoS, PrazoS                                                      int
	TetoExecucaoUSD, TetoDiaUSD, TetoMesUSD                                         float64
	Aviso                                                                           string
	ConversaInatividadeS                                                            int
	Avatar, Cor                                                                     string
	Estado, MotivoPausa                                                             string
	Versao, FalhasSeguidas                                                          int
	ProximaExecucao, CriadoEm, AtualizadoEm                                         string
}

// Execucao é a linha da tabela funcionario_execucao.
type Execucao struct {
	ID, FuncionarioID       string
	Versao                  int
	Chave, Gatilho          string
	AgendadaPara, IniciouEm string
	TerminouEm, Estado      string
	ClasseFalha, Motivo     string
	CustoUSD                float64
	TokensIn, TokensOut     int
	Conta, EntregaPath      string
	EntregaHash, Alertas    string
	AvisoFalhou             bool
	SessaoConversaID        string
	AgenteSessaoID          string
}

// Entrada é uma linha do caderno de memória.
type Entrada struct {
	ID, FuncionarioID, CriadoEm, Origem, ExecucaoID, Texto string
}

// Novo reúne os campos de criação (tipo script na fatia 1).
type Novo struct {
	Nome, Papel, Instrucoes, Tipo, ComandoColeta, Modelo, Esforco, Conta, Pasta string
	AgendaCron, Fuso, PoliticaPerdida, Aviso                                    string
	JanelaRecuperacaoS, PrazoS                                                  int
	TetoExecucaoUSD, TetoDiaUSD, TetoMesUSD                                     float64
	PerfilLeitura                                                               string   // leitor: "web" ou "local" (plano 72)
	PastasLeitura                                                               []string // leitor local: pastas que ele pode ler
	Avatar, Cor                                                                 string   // plano 131: identidade visual, vazio = padrão do app
}

// Edicao altera só os campos informados (ponteiro nil = não mexe). O tipo não muda. Cada edição soma 1 à versão e vale a partir da
// próxima execução (a que está rodando termina com a versão com que começou).
type Edicao struct {
	Nome, Papel, Instrucoes, ComandoColeta, Modelo, Esforco, Conta, Pasta *string
	AgendaCron, Fuso, PoliticaPerdida, Aviso                              *string
	JanelaRecuperacaoS, PrazoS                                            *int
	TetoExecucaoUSD, TetoDiaUSD, TetoMesUSD                               *float64
	PerfilLeitura                                                         *string
	PastasLeitura                                                         *[]string
	Avatar, Cor                                                           *string
}

// Aviso é o que o Service pede a Options.Avisar (a entrega push é do plano 66).
type Aviso struct {
	FuncionarioID, Nome, ExecucaoID string
	AprovacaoID                     string // plano 142: só no tipo aprovar; a chave do push é o id do pedido
	Tipo                            string // entregue, sem_novidade, alerta, falhou, nao_rodou, pausado, aprovar
	Texto                           string
}

// Tipos de aviso.
const (
	AvisoEntregue, AvisoSemNovidade, AvisoAlerta, AvisoFalhou, AvisoNaoRodou, AvisoPausado = "entregue", "sem_novidade", "alerta", "falhou", "nao_rodou", "pausado"
)

// Evento é o que o Service pede a Options.Emitir quando uma execução ou o estado do funcionário muda (vira evento WS no plano 65).
type Evento struct {
	Tipo, FuncionarioID, ExecucaoID, Estado string
}

// Options são as dependências injetáveis (tudo opcional, exceto DB e DataDir).
type Options struct {
	DB      *sql.DB
	DataDir string // as entregas ficam em <DataDir>/funcionarios/<id>/entregas/<execução>.md
	Relogio func() time.Time
	Avisar  func(ctx context.Context, a Aviso) error
	Emitir  func(e Evento)
	// ReinicioPendente: com true nada novo começa (grava adiada_reinicio).
	ReinicioPendente func() bool
	// CotaAcima80 informa se a conta passou de 80% da cota (cessão do plano 70; o tipo script não consome conta).
	CotaAcima80 func(conta string) (acima bool, motivo string)
	// Precos dá o preço do modelo em US$ por milhão de tokens (entrada, saída); ok=false: modelo sem preço (recusado no analista). nil = tabela embutida do custo.
	Precos func(modelo string) (in, out float64, ok bool)
	// ClaudeBin resolve o binário do claude do analista (nil = "claude" no PATH). EnvConta dá o ambiente da conta (CLAUDE_CONFIG_DIR); nil = ambiente mínimo.
	ClaudeBin func() (string, error)
	EnvConta  func(conta string) []string
	// AprovacaoTTL é o prazo de um pedido de aprovação (plano 142); 0 = PrazoAprovacao (24 h).
	AprovacaoTTL time.Duration
	// Graca é o tempo entre SIGTERM e SIGKILL no prazo estourado (padrão 10 s).
	Graca time.Duration
	// Sessoes cria e encerra as sessões de conversa (plano 69). Nil: a conversa devolve ErrIndisponivel.
	Sessoes Sessoes
	// Claude é o caminho do binário que resume a conversa ("" = o claude do PATH). Os testes apontam Claude para um falso.
	Claude string
	// Transcript devolve o arquivo de sessão do `claude -p` (a conta e o id do agente) para a conversa bifurcar (plano 72); "" = não achou.
	Transcript func(conta, agenteSessaoID string) string
}

// Service é o núcleo. Seguro para uso concorrente.
type Service struct {
	o   Options
	ids gerador

	mConversa sync.Mutex // AbrirConversa: dois cliques seguidos não criam duas sessões
	conversas conversasEstado

	aprovMu   sync.Mutex // Decidir: uma decisão por vez (plano 142)
	reservaMu sync.Mutex // serializa "conferir saldo + reservar teto" das execuções de analista (plano 70b)
	mu        sync.Mutex
	base      context.Context // contexto das execuções (o de Run; cancelar mata os scripts vivos)
	cancelar  map[string]*execVivo
	wg        sync.WaitGroup
}

type execVivo struct {
	cancel    context.CancelFunc
	cancelada bool
}

// New cria o Service. Não toca no banco: Reconciliar e Run fazem isso.
func New(o Options) *Service {
	if o.Relogio == nil {
		o.Relogio = time.Now
	}
	if o.Precos == nil {
		if p, err := cost.DefaultPrices(); err == nil {
			o.Precos = func(m string) (float64, float64, bool) {
				pr, ok := p.Modelos[m]
				if !ok || pr.SemPreco {
					return 0, 0, false
				}
				return pr.In, pr.Out, true
			}
		}
	}
	if o.Graca <= 0 {
		o.Graca = 10 * time.Second
	}
	return &Service{o: o, base: context.Background(), cancelar: map[string]*execVivo{}}
}

func (s *Service) agora() time.Time { return s.o.Relogio().UTC().Truncate(time.Second) }

func fmtT(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func parseT(v string) time.Time {
	t, _ := time.Parse(time.RFC3339, v)
	return t
}

func nulo(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (s *Service) emitir(tipo, func_, exec, estado string) {
	if s.o.Emitir != nil {
		s.o.Emitir(Evento{Tipo: tipo, FuncionarioID: func_, ExecucaoID: exec, Estado: estado})
	}
}

// Rodando devolve quantas execuções estão em andamento neste processo.
func (s *Service) Rodando() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.cancelar)
}

// Aguardar bloqueia até as execuções em andamento terminarem (testes e desligamento ordenado).
func (s *Service) Aguardar() { s.wg.Wait() }

const colsFunc = `id, nome, papel, instrucoes, tipo, comando_coleta, modelo, esforco, conta, pasta, COALESCE(perfil_leitura,''), pastas_leitura,
 COALESCE(agenda_cron,''), fuso, politica_perdida, janela_recuperacao_s, prazo_s, teto_execucao_usd, teto_dia_usd, teto_mes_usd, aviso,
 conversa_inatividade_s, avatar, cor, estado, motivo_pausa, versao, falhas_seguidas, COALESCE(proxima_execucao,''), criado_em, atualizado_em`

type scanner interface{ Scan(...any) error }

func scanFunc(r scanner) (Funcionario, error) {
	var f Funcionario
	var pastas string
	err := r.Scan(&f.ID, &f.Nome, &f.Papel, &f.Instrucoes, &f.Tipo, &f.ComandoColeta, &f.Modelo, &f.Esforco, &f.Conta, &f.Pasta, &f.PerfilLeitura, &pastas,
		&f.AgendaCron, &f.Fuso, &f.PoliticaPerdida, &f.JanelaRecuperacaoS, &f.PrazoS, &f.TetoExecucaoUSD, &f.TetoDiaUSD, &f.TetoMesUSD, &f.Aviso,
		&f.ConversaInatividadeS, &f.Avatar, &f.Cor, &f.Estado, &f.MotivoPausa, &f.Versao, &f.FalhasSeguidas, &f.ProximaExecucao, &f.CriadoEm, &f.AtualizadoEm)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNaoEncontrado
	}
	_ = json.Unmarshal([]byte(pastas), &f.PastasLeitura)
	return f, err
}

const colsExec = `id, funcionario_id, versao, chave, gatilho, COALESCE(agendada_para,''), COALESCE(iniciou_em,''), COALESCE(terminou_em,''), estado,
 classe_falha, motivo, custo_usd, tokens_in, tokens_out, conta, entrega_path, entrega_hash, alertas, aviso_falhou, COALESCE(sessao_conversa_id,''), COALESCE(agente_sessao_id,'')`

func scanExec(r scanner) (Execucao, error) {
	var e Execucao
	var av int
	err := r.Scan(&e.ID, &e.FuncionarioID, &e.Versao, &e.Chave, &e.Gatilho, &e.AgendadaPara, &e.IniciouEm, &e.TerminouEm, &e.Estado,
		&e.ClasseFalha, &e.Motivo, &e.CustoUSD, &e.TokensIn, &e.TokensOut, &e.Conta, &e.EntregaPath, &e.EntregaHash, &e.Alertas, &av, &e.SessaoConversaID, &e.AgenteSessaoID)
	e.AvisoFalhou = av != 0
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNaoEncontrado
	}
	return e, err
}

func inv(format string, a ...any) error { return &InvalidError{Msg: fmt.Sprintf(format, a...)} }

// carregarFuso devolve o fuso; sem banco de zonas no sistema, o de São Paulo cai em UTC-3 fixo (sem horário de verão desde 2019).
func carregarFuso(nome string) (*time.Location, error) {
	loc, err := time.LoadLocation(nome)
	if err != nil {
		if nome == "America/Sao_Paulo" {
			return time.FixedZone("America/Sao_Paulo", -3*3600), nil
		}
		return nil, inv("fuso %q desconhecido", nome)
	}
	return loc, nil
}

func (s *Service) validarCampos(n *Novo) error {
	n.Nome = strings.TrimSpace(n.Nome)
	if n.Nome == "" || len(n.Nome) > 80 {
		return inv("o nome é obrigatório (até 80 caracteres)")
	}
	if len(n.Instrucoes) > MaxInstrucoes {
		return inv("as instruções passam de 8 KB")
	}
	if n.Tipo == TipoScript || n.Tipo == TipoAnalista {
		if strings.TrimSpace(n.ComandoColeta) == "" {
			return inv("o tipo %s precisa do comando de coleta", n.Tipo)
		}
		if !strings.HasPrefix(n.Pasta, "/") {
			return inv("a pasta do agente precisa ser um caminho absoluto")
		}
	}
	if n.Tipo == TipoLeitor {
		if err := s.validarLeitor(n); err != nil {
			return err
		}
	}
	if n.Tipo == TipoAnalista || n.Tipo == TipoLeitor {
		if strings.TrimSpace(n.Modelo) == "" {
			return inv("o %s precisa de um modelo", n.Tipo)
		}
		if _, _, ok := s.precoModelo(n.Modelo); !ok {
			return inv("o modelo %q não tem preço na tabela: sem preço não há como garantir o teto de gasto", n.Modelo)
		}
		if n.TetoExecucaoUSD <= 0 {
			return inv("o %s precisa de teto de gasto por execução", n.Tipo)
		}
	}
	if n.AgendaCron != "" {
		if _, err := ParseCron(n.AgendaCron); err != nil {
			return &InvalidError{Msg: err.Error()}
		}
	}
	if _, err := carregarFuso(n.Fuso); err != nil {
		return err
	}
	if n.PoliticaPerdida != "recuperar_uma" && n.PoliticaPerdida != "pular" {
		return inv("política de execução perdida inválida (recuperar_uma ou pular)")
	}
	if n.Aviso != "sempre" && n.Aviso != "so_alerta" && n.Aviso != "nunca" {
		return inv("aviso inválido (sempre, so_alerta ou nunca)")
	}
	if n.PrazoS < 1 || n.PrazoS > 24*3600 {
		return inv("o prazo precisa estar entre 1 s e 24 h")
	}
	if n.JanelaRecuperacaoS < 0 || n.TetoExecucaoUSD < 0 || n.TetoDiaUSD < 0 || n.TetoMesUSD < 0 {
		return inv("janela e tetos não podem ser negativos")
	}
	return nil
}

// Criar grava um funcionário em rascunho (só o dono cria).
func (s *Service) Criar(ctx context.Context, n Novo) (Funcionario, error) {
	switch n.Tipo {
	case TipoScript, TipoAnalista, TipoLeitor:
	default:
		return Funcionario{}, inv("tipo inválido (script, analista ou leitor)")
	}
	if n.Fuso == "" {
		n.Fuso = "America/Sao_Paulo"
	}
	if n.PoliticaPerdida == "" {
		n.PoliticaPerdida = "recuperar_uma"
	}
	if n.Aviso == "" {
		n.Aviso = "so_alerta"
	}
	if n.PrazoS == 0 {
		n.PrazoS = 300
	}
	if (n.Tipo == TipoAnalista || n.Tipo == TipoLeitor) && n.TetoExecucaoUSD == 0 {
		n.TetoExecucaoUSD = TetoExecucaoPadrao
	}
	if err := s.validarCampos(&n); err != nil {
		return Funcionario{}, err
	}
	agora := fmtT(s.agora())
	id := s.ids.novo(s.agora())
	_, err := s.o.DB.ExecContext(ctx, `INSERT INTO funcionario(id, nome, papel, instrucoes, tipo, comando_coleta, modelo, esforco, conta, pasta, perfil_leitura, pastas_leitura, agenda_cron, fuso,
		politica_perdida, janela_recuperacao_s, prazo_s, teto_execucao_usd, teto_dia_usd, teto_mes_usd, aviso, avatar, cor, estado, versao, criado_em, atualizado_em)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?, 'rascunho', 1, ?, ?)`,
		id, n.Nome, n.Papel, n.Instrucoes, n.Tipo, n.ComandoColeta, n.Modelo, n.Esforco, n.Conta, n.Pasta, nulo(n.PerfilLeitura), pastasJSON(n.PastasLeitura), nulo(n.AgendaCron), n.Fuso,
		n.PoliticaPerdida, n.JanelaRecuperacaoS, n.PrazoS, n.TetoExecucaoUSD, n.TetoDiaUSD, n.TetoMesUSD, n.Aviso, n.Avatar, n.Cor, agora, agora)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Funcionario{}, inv("já existe um agente com o nome %q", n.Nome)
		}
		return Funcionario{}, err
	}
	s.emitir("funcionario.criado", id, "", EstadoRascunho)
	return s.Obter(ctx, id)
}

// Obter devolve um funcionário.
func (s *Service) Obter(ctx context.Context, id string) (Funcionario, error) {
	return scanFunc(s.o.DB.QueryRowContext(ctx, `SELECT `+colsFunc+` FROM funcionario WHERE id = ?`, id))
}

// Listar devolve todos os funcionários por nome (o rascunho e o aposentado também).
func (s *Service) Listar(ctx context.Context) ([]Funcionario, error) {
	rows, err := s.o.DB.QueryContext(ctx, `SELECT `+colsFunc+` FROM funcionario ORDER BY nome`)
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

// proxima calcula a próxima execução de f depois de t ("" sem agenda ou fora do estado ativo).
func proxima(f Funcionario, t time.Time) string {
	if f.AgendaCron == "" || f.Estado != EstadoAtivo {
		return ""
	}
	ag, err := ParseCron(f.AgendaCron)
	if err != nil {
		return ""
	}
	loc, err := carregarFuso(f.Fuso)
	if err != nil {
		return ""
	}
	p := ag.Proxima(t, loc)
	if p.IsZero() {
		return ""
	}
	return fmtT(p)
}

// Editar altera campos (versão +1; vale a partir da próxima execução) e recalcula a próxima execução.
func (s *Service) Editar(ctx context.Context, id string, e Edicao) (Funcionario, error) {
	return s.editar(ctx, id, e, OrigemEdicao)
}

func (s *Service) editar(ctx context.Context, id string, e Edicao, origem string) (Funcionario, error) {
	f, err := s.Obter(ctx, id)
	if err != nil {
		return f, err
	}
	if f.Estado == EstadoAposentado {
		return f, inv("agente aposentado não se edita")
	}
	n := Novo{Nome: f.Nome, Papel: f.Papel, Instrucoes: f.Instrucoes, Tipo: f.Tipo, ComandoColeta: f.ComandoColeta, Modelo: f.Modelo, Esforco: f.Esforco,
		Conta: f.Conta, Pasta: f.Pasta, AgendaCron: f.AgendaCron, Fuso: f.Fuso, PoliticaPerdida: f.PoliticaPerdida, Aviso: f.Aviso,
		JanelaRecuperacaoS: f.JanelaRecuperacaoS, PrazoS: f.PrazoS, TetoExecucaoUSD: f.TetoExecucaoUSD, TetoDiaUSD: f.TetoDiaUSD, TetoMesUSD: f.TetoMesUSD,
		PerfilLeitura: f.PerfilLeitura, PastasLeitura: f.PastasLeitura, Avatar: f.Avatar, Cor: f.Cor}
	str := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	str(&n.Nome, e.Nome)
	str(&n.Papel, e.Papel)
	str(&n.Instrucoes, e.Instrucoes)
	str(&n.ComandoColeta, e.ComandoColeta)
	str(&n.Modelo, e.Modelo)
	str(&n.Esforco, e.Esforco)
	str(&n.Conta, e.Conta)
	str(&n.Pasta, e.Pasta)
	str(&n.AgendaCron, e.AgendaCron)
	str(&n.Fuso, e.Fuso)
	str(&n.PoliticaPerdida, e.PoliticaPerdida)
	str(&n.Aviso, e.Aviso)
	str(&n.PerfilLeitura, e.PerfilLeitura)
	str(&n.Avatar, e.Avatar)
	str(&n.Cor, e.Cor)
	if e.PastasLeitura != nil {
		n.PastasLeitura = *e.PastasLeitura
	}
	if e.JanelaRecuperacaoS != nil {
		n.JanelaRecuperacaoS = *e.JanelaRecuperacaoS
	}
	if e.PrazoS != nil {
		n.PrazoS = *e.PrazoS
	}
	if e.TetoExecucaoUSD != nil {
		n.TetoExecucaoUSD = *e.TetoExecucaoUSD
	}
	if e.TetoDiaUSD != nil {
		n.TetoDiaUSD = *e.TetoDiaUSD
	}
	if e.TetoMesUSD != nil {
		n.TetoMesUSD = *e.TetoMesUSD
	}
	if err := s.validarCampos(&n); err != nil {
		return f, err
	}
	agora := s.agora()
	novo := f
	novo.AgendaCron, novo.Fuso = n.AgendaCron, n.Fuso
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return f, err
	}
	defer tx.Rollback()
	// versão 1 = a configuração de antes (quem ainda não tem histórico), na mesma transação da edição
	if err = s.basePrevia(ctx, tx, id); err != nil {
		return f, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE funcionario SET nome=?, papel=?, instrucoes=?, comando_coleta=?, modelo=?, esforco=?, conta=?, pasta=?, perfil_leitura=?, pastas_leitura=?, agenda_cron=?, fuso=?,
		politica_perdida=?, janela_recuperacao_s=?, prazo_s=?, teto_execucao_usd=?, teto_dia_usd=?, teto_mes_usd=?, aviso=?, avatar=?, cor=?, versao=versao+1, proxima_execucao=?, atualizado_em=? WHERE id=?`,
		n.Nome, n.Papel, n.Instrucoes, n.ComandoColeta, n.Modelo, n.Esforco, n.Conta, n.Pasta, nulo(n.PerfilLeitura), pastasJSON(n.PastasLeitura), nulo(n.AgendaCron), n.Fuso,
		n.PoliticaPerdida, n.JanelaRecuperacaoS, n.PrazoS, n.TetoExecucaoUSD, n.TetoDiaUSD, n.TetoMesUSD, n.Aviso, n.Avatar, n.Cor, nulo(proxima(novo, agora)), fmtT(agora), id)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return f, inv("já existe um agente com o nome %q", n.Nome)
		}
		return f, err
	}
	if err := s.versionarEdicao(ctx, tx, id, origem); err != nil {
		return f, err
	}
	if err := tx.Commit(); err != nil {
		return f, err
	}
	s.emitir("funcionario.editado", id, "", f.Estado)
	return s.Obter(ctx, id)
}

// MudarEstado: rascunho→ativo, ativo↔pausado, qualquer→aposentado (definitivo). Ativar zera as falhas seguidas e calcula a próxima execução.
func (s *Service) MudarEstado(ctx context.Context, id, estado, motivo string) (Funcionario, error) {
	f, err := s.Obter(ctx, id)
	if err != nil {
		return f, err
	}
	ok := false
	switch estado {
	case EstadoAtivo:
		ok = f.Estado == EstadoRascunho || f.Estado == EstadoPausado
	case EstadoPausado:
		ok = f.Estado == EstadoAtivo
	case EstadoAposentado:
		ok = f.Estado != EstadoAposentado
	default:
		return f, inv("estado inválido")
	}
	if !ok {
		return f, inv("não dá para ir de %s para %s", f.Estado, estado)
	}
	agora := s.agora()
	f.Estado = estado
	prox := proxima(f, agora)
	falhas := f.FalhasSeguidas
	if estado == EstadoAtivo {
		falhas = 0
		motivo = ""
	}
	if estado == EstadoAposentado {
		s.cancelarDoFuncionario(ctx, id)
	}
	_, err = s.o.DB.ExecContext(ctx, `UPDATE funcionario SET estado=?, motivo_pausa=?, falhas_seguidas=?, proxima_execucao=?, atualizado_em=? WHERE id=?`,
		estado, motivo, falhas, nulo(prox), fmtT(agora), id)
	if err != nil {
		return f, err
	}
	if estado == EstadoAtivo {
		s.fecharRetomada(ctx, id) // reativar na mão encerra o pedido de retomada pendente (plano 142)
	}
	s.emitir("funcionario.estado", id, "", estado)
	return s.Obter(ctx, id)
}

// TotalMes soma o custo (US$) das execuções do mês corrente em São Paulo (só pesa a partir do analista; o script custa 0).
func (s *Service) TotalMes(ctx context.Context) (float64, error) {
	loc, _ := carregarFuso("America/Sao_Paulo")
	n := s.agora().In(loc)
	ini := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, loc)
	var v float64
	err := s.o.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(custo_usd),0) FROM funcionario_execucao WHERE COALESCE(iniciou_em, agendada_para) >= ?`, fmtT(ini)).Scan(&v)
	return v, err
}

// Execucoes lista o histórico, da mais nova para a mais antiga; antes é o id da última execução já vista ("" = do começo).
func (s *Service) Execucoes(ctx context.Context, id, antes string, limite int) ([]Execucao, error) {
	if limite <= 0 || limite > 200 {
		limite = 50
	}
	rows, err := s.o.DB.QueryContext(ctx, `SELECT `+colsExec+` FROM funcionario_execucao WHERE funcionario_id = ? AND (? = '' OR id < ?) ORDER BY id DESC LIMIT ?`, id, antes, antes, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Execucao
	for rows.Next() {
		e, err := scanExec(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Execucao devolve uma execução com o texto da entrega ("" se não houve).
func (s *Service) Execucao(ctx context.Context, execID string) (Execucao, string, error) {
	e, err := scanExec(s.o.DB.QueryRowContext(ctx, `SELECT `+colsExec+` FROM funcionario_execucao WHERE id = ?`, execID))
	if err != nil {
		return e, "", err
	}
	return e, s.lerEntrega(e), nil
}
