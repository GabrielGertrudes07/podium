package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Estados de uma execução. `timeout` e `desconhecido` NÃO são falha: o resultado no alvo é incerto e ninguém repete sozinho.
const (
	EstRodando      = "rodando"
	EstOK           = "ok"
	EstFalhou       = "falhou"
	EstTimeout      = "timeout"
	EstDesconhecido = "desconhecido"

	SaudeOK           = "ok"
	SaudeFalhou       = "falhou"
	SaudeNaoConfigura = "nao_configurada"

	OrigemBotao      = "botao"
	OrigemAutomatico = "automatico"

	// Checks do PR (mesmos valores de api.Checks*; o pacote não importa api só para isso).
	ChecksOK     = "ok"
	ChecksNenhum = "nenhum"

	// MaxRunsPorSessao é o teto de execuções já feitas que ficam em memória por sessão (só servem ao Aguardar).
	MaxRunsPorSessao = 50

	saidaMax = 4096
)

var (
	ErrSessaoEncerrada = errors.New("a sessão está encerrada: deploy só com a sessão viva")
	ErrSemMergeVerde   = errors.New("o PR da sessão ainda não está mergeado com checks verdes")
	ErrNaoAutorizada   = errors.New("sem autorização de deploy automático ativa nesta sessão")
	// ErrSemChecks: o PR não tem checks. O automático não dispara sozinho sem CI; o botão continua valendo.
	ErrSemChecks = errors.New("o PR não tem checks (sem CI): o deploy automático não dispara sozinho; use o botão Deploy")
	errJaFeito   = errors.New("já houve deploy deste PR nesta sessão")
)

// CheckoutError: o diretório de deploy não está no commit mergeado do PR (ou está sujo). Nada rodou; o dono arruma
// (git pull / limpar) e tenta de novo. O Podium não faz checkout nem pull na pasta do dono.
type CheckoutError struct{ Motivo string }

func (e *CheckoutError) Error() string { return e.Motivo }

// OcupadoError: a trava do alvo está com outra execução (ou a mesma sessão, já rodando).
type OcupadoError struct{ Chave, Sessao, Run string }

func (e *OcupadoError) Error() string {
	return fmt.Sprintf("a trava %q está ocupada pela sessão %s (execução %s); não enfileiro nem espero", e.Chave, e.Sessao, e.Run)
}

// Sessoes é o que o pacote precisa do resto do daemon (o servidor implementa; os testes usam uma falsa).
type Sessoes interface {
	// Viva: a sessão existe e não está encerrada.
	Viva(ctx context.Context, id string) (bool, error)
	// Registrar grava um evento na linha do tempo da sessão (melhor esforço).
	Registrar(ctx context.Context, id, tipo, dados string)
	// Alvo devolve a raiz do repositório e o [deploy] dele (ErrSemDeploy se não declara).
	Alvo(ctx context.Context, id string) (dir string, cfg Config, err error)
	// PR devolve o PR da sessão: número, se foi mergeado, estado dos checks e o commit de merge (vazio se desconhecido).
	PR(ctx context.Context, id string) (EstadoPR, error)
	// Verificar confere, SEM mexer na pasta, que o diretório de deploy está limpo e no commit de merge do PR (ou num que o
	// contém, depois de um fetch com timeout), lê o [deploy] da versão mergeada e devolve a raiz, o [deploy] e o commit
	// verificado (o que vai ao ar). Falha de verificação volta como *CheckoutError.
	Verificar(ctx context.Context, id, merge string) (dir string, cfg Config, commit string, err error)
}

// EstadoPR é o que o deploy precisa saber do PR da sessão.
type EstadoPR struct {
	Numero   int
	Mergeado bool
	Checks   string // ok | nenhum | falhando | pendente
	Commit   string // commit de merge no remoto (squash/merge/rebase: o que entrou na main)
}

type Options struct {
	Dir     string // pasta de estado (<dados>/deploy); criada se faltar
	Sessoes Sessoes
	Agora   func() time.Time
	// Graca: espera entre SIGTERM e SIGKILL no timeout (padrão 10s).
	Graca time.Duration
	// SaudeTentativas e SaudeIntervalo: só a checagem de saúde repete (é leitura); o deploy nunca.
	SaudeTentativas int
	SaudeIntervalo  time.Duration
	HTTP            *http.Client
}

// Execucao é uma rodada de deploy.
type Execucao struct {
	ID       string `json:"id"`
	Sessao   string `json:"sessao"`
	Alvo     string `json:"alvo"`
	Origem   string `json:"origem"` // botao | automatico
	Commit   string `json:"commit,omitempty"`
	Estado   string `json:"estado"`
	Codigo   *int   `json:"codigo,omitempty"`
	Saida    string `json:"saida,omitempty"` // fim da saída, já sem segredo
	Saude    string `json:"saude,omitempty"` // ok | falhou | nao_configurada
	Mensagem string `json:"mensagem,omitempty"`
	Inicio   string `json:"inicio"`
	Fim      string `json:"fim,omitempty"`
}

// NoAr é o que está no ar no alvo: o último deploy cujo comando saiu com 0.
type NoAr struct {
	Commit string `json:"commit"`
	Em     string `json:"em"`
	Saude  string `json:"saude"`
	Sessao string `json:"sessao"`
}

type estadoAlvo struct {
	Ultima *Execucao `json:"ultima,omitempty"`
	NoAr   *NoAr     `json:"no_ar,omitempty"`
}

type travaArq struct {
	Sessao string `json:"sessao"`
	Run    string `json:"run"`
	PID    int    `json:"pid"`
	Inicio string `json:"inicio"`
}

// Autorizacao é a permissão explícita, por sessão, de "deploy automático após merge verde". Vive só em memória:
// expira quando a sessão encerra e não sobrevive a reinício do daemon.
type Autorizacao struct {
	Alvo       string `json:"alvo"`
	Automatico bool   `json:"automatico"`
	Desde      string `json:"desde"`
}

// Visao é o que o cartão da sessão mostra.
type Visao struct {
	Configurado bool         `json:"configurado"`
	Erro        string       `json:"erro,omitempty"` // [deploy] inválido ou ilegível
	Alvo        string       `json:"alvo,omitempty"`
	Saude       string       `json:"saude_config,omitempty"`
	Autorizacao *Autorizacao `json:"autorizacao,omitempty"`
	Trava       *TravaInfo   `json:"trava,omitempty"`
	NoAr        *NoAr        `json:"no_ar,omitempty"`
	Ultima      *Execucao    `json:"ultima,omitempty"`
}

// TravaInfo mostra quem segura a trava do alvo.
type TravaInfo struct {
	Sessao  string `json:"sessao"`
	Run     string `json:"run"`
	Propria bool   `json:"propria"` // a sessão consultada é a dona
}

type run struct {
	ex  Execucao
	pid int
	fim chan struct{}
	seq int // ordem de criação (para o teto de runs)
}

type Service struct {
	o       Options
	mu      sync.Mutex
	rodando map[string]*run // chave da trava → execução em curso
	runs    map[string]*run // id → execução (em curso ou já feita; só para Aguardar)
	auth    map[string]Autorizacao
	feitos  map[string]int    // sessão → PR do último deploy disparado (botão ou automático)
	avisos  map[string]string // sessão → "pr|motivo" do último aviso de recusa recuperável da vigia (não repete)
	seq     int
}

func New(o Options) (*Service, error) {
	if o.Dir == "" {
		return nil, errors.New("deploy: falta a pasta de estado")
	}
	if o.Sessoes == nil {
		return nil, errors.New("deploy: faltam as sessões")
	}
	if o.Agora == nil {
		o.Agora = time.Now
	}
	if o.Graca <= 0 {
		o.Graca = 10 * time.Second
	}
	if o.SaudeTentativas <= 0 {
		o.SaudeTentativas = 5
	}
	if o.SaudeIntervalo <= 0 {
		o.SaudeIntervalo = 3 * time.Second
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 10 * time.Second}
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	s := &Service{o: o, rodando: map[string]*run{}, runs: map[string]*run{}, auth: map[string]Autorizacao{}, feitos: map[string]int{}, avisos: map[string]string{}}
	s.reconciliar()
	return s, nil
}

func (s *Service) agora() string { return s.o.Agora().UTC().Format(time.RFC3339) }

func (s *Service) arq(prefixo, chave string) string {
	return filepath.Join(s.o.Dir, prefixo+"-"+chave+".json")
}

func lerJSON(p string, v any) error {
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func gravarJSON(p string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func vivo(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// reconciliar roda na subida do daemon: execução que ficou "rodando" sem este daemon acompanhar vira `desconhecido`
// (não `falhou`: o comando pode ter terminado). A trava só cai quando o pid morrer (veja travar).
func (s *Service) reconciliar() {
	arqs, _ := filepath.Glob(filepath.Join(s.o.Dir, "estado-*.json"))
	for _, p := range arqs {
		var e estadoAlvo
		if lerJSON(p, &e) != nil || e.Ultima == nil || e.Ultima.Estado != EstRodando {
			continue
		}
		e.Ultima.Estado = EstDesconhecido
		e.Ultima.Mensagem = "o daemon reiniciou durante o deploy: confira o alvo; não repeti nada"
		e.Ultima.Fim = s.agora()
		_ = gravarJSON(p, e)
		s.registrar(e.Ultima.Sessao, "deploy_concluido", e.Ultima)
	}
}

func (s *Service) registrar(sessao, tipo string, dados any) {
	b, _ := json.Marshal(dados)
	s.o.Sessoes.Registrar(context.WithoutCancel(context.Background()), sessao, tipo, string(b))
}

// ---- autorização ----

// Autorizar liga "deploy automático após merge verde nesta sessão". Exige sessão viva e [deploy] válido.
func (s *Service) Autorizar(ctx context.Context, sessao string) (Autorizacao, error) {
	if v, err := s.o.Sessoes.Viva(ctx, sessao); err != nil {
		return Autorizacao{}, err
	} else if !v {
		return Autorizacao{}, ErrSessaoEncerrada
	}
	_, cfg, err := s.o.Sessoes.Alvo(ctx, sessao)
	if err != nil {
		return Autorizacao{}, err
	}
	a := Autorizacao{Alvo: cfg.Alvo, Automatico: true, Desde: s.agora()}
	s.mu.Lock()
	s.auth[sessao] = a
	delete(s.feitos, sessao)
	delete(s.avisos, sessao)
	s.mu.Unlock()
	s.registrar(sessao, "deploy_autorizado", map[string]any{"alvo": cfg.Alvo, "automatico": true})
	return a, nil
}

// Revogar desliga a autorização (idempotente).
func (s *Service) Revogar(sessao string) bool {
	s.mu.Lock()
	_, had := s.auth[sessao]
	delete(s.auth, sessao)
	delete(s.feitos, sessao)
	delete(s.avisos, sessao)
	s.mu.Unlock()
	if had {
		s.registrar(sessao, "deploy_autorizacao_revogada", map[string]any{})
	}
	return had
}

// SessaoEncerrada expira a autorização da sessão. Não toca em execução em curso (veja Executar).
func (s *Service) SessaoEncerrada(sessao string) {
	s.mu.Lock()
	_, had := s.auth[sessao]
	delete(s.auth, sessao)
	delete(s.feitos, sessao)
	delete(s.avisos, sessao)
	s.mu.Unlock()
	if had {
		s.registrar(sessao, "deploy_autorizacao_expirada", map[string]any{"motivo": "sessão encerrada"})
	}
}

// Autorizada confere a autorização E que a sessão ainda vive (sem depender só do gancho de encerramento).
func (s *Service) Autorizada(ctx context.Context, sessao string) (Autorizacao, bool) {
	s.mu.Lock()
	a, ok := s.auth[sessao]
	s.mu.Unlock()
	if !ok {
		return Autorizacao{}, false
	}
	if v, err := s.o.Sessoes.Viva(ctx, sessao); err == nil && !v {
		s.SessaoEncerrada(sessao)
		return Autorizacao{}, false
	}
	return a, true
}

// ---- execução ----

// Executar dispara um deploy a pedido explícito (botão). Recusa: sessão encerrada, sem [deploy], PR não mergeado verde,
// trava ocupada. Devolve assim que o comando começou; Aguardar espera o fim.
func (s *Service) Executar(ctx context.Context, sessao string) (Execucao, error) {
	return s.executar(ctx, sessao, OrigemBotao)
}

func (s *Service) executar(ctx context.Context, sessao, origem string) (Execucao, error) {
	if v, err := s.o.Sessoes.Viva(ctx, sessao); err != nil {
		return Execucao{}, err
	} else if !v {
		return Execucao{}, ErrSessaoEncerrada
	}
	// o [deploy] solto só serve para recusar cedo (sem [deploy] / inválido); quem manda é o da versão mergeada (Verificar)
	if _, _, err := s.o.Sessoes.Alvo(ctx, sessao); err != nil {
		return Execucao{}, err
	}
	if origem == OrigemAutomatico {
		if _, ok := s.Autorizada(ctx, sessao); !ok {
			return Execucao{}, ErrNaoAutorizada
		}
	}
	pr, err := s.o.Sessoes.PR(ctx, sessao)
	if err != nil {
		return Execucao{}, err
	}
	if !pr.Mergeado || (pr.Checks != ChecksOK && pr.Checks != ChecksNenhum) {
		return Execucao{}, ErrSemMergeVerde
	}
	if pr.Checks == ChecksNenhum && origem == OrigemAutomatico {
		return Execucao{}, ErrSemChecks
	}
	dir, cfg, commit, err := s.o.Sessoes.Verificar(ctx, sessao, pr.Commit)
	if err != nil {
		return Execucao{}, err
	}
	// reserva o PR antes de iniciar (atômico com a conferência da vigia): botão e vigia nunca disparam o mesmo PR duas vezes
	s.mu.Lock()
	if origem == OrigemAutomatico && pr.Numero > 0 && s.feitos[sessao] == pr.Numero {
		s.mu.Unlock()
		return Execucao{}, errJaFeito
	}
	anterior, tinha := s.feitos[sessao]
	if pr.Numero > 0 {
		s.feitos[sessao] = pr.Numero
	}
	s.mu.Unlock()
	ex, err := s.iniciar(ctx, sessao, origem, dir, cfg, commit)
	if err != nil && pr.Numero > 0 {
		s.mu.Lock()
		if s.feitos[sessao] == pr.Numero {
			if tinha {
				s.feitos[sessao] = anterior
			} else {
				delete(s.feitos, sessao)
			}
		}
		s.mu.Unlock()
	}
	return ex, err
}

func (s *Service) iniciar(ctx context.Context, sessao, origem, dir string, cfg Config, commit string) (Execucao, error) {
	chave := cfg.Chave()
	s.mu.Lock()
	s.seq++
	r := &run{fim: make(chan struct{}), seq: s.seq, ex: Execucao{ID: fmt.Sprintf("d%d-%d", s.o.Agora().UnixNano(), s.seq), Sessao: sessao, Alvo: cfg.Alvo,
		Origem: origem, Commit: commit, Estado: EstRodando, Inicio: s.agora()}}
	orfa, err := s.travar(chave, r)
	if err != nil {
		s.mu.Unlock()
		var oc *OcupadoError
		if errors.As(err, &oc) {
			s.registrar(sessao, "deploy_recusado", map[string]any{"alvo": cfg.Alvo, "motivo": err.Error()})
		}
		return Execucao{}, err
	}
	s.rodando[chave] = r
	s.runs[r.ex.ID] = r
	s.podarRuns(sessao)
	s.mu.Unlock()
	if orfa != nil {
		s.registrar(orfa.Sessao, "deploy_trava_orfa", map[string]any{"trava": chave, "run": orfa.Run, "liberada_para": sessao})
	}

	cmd := exec.Command("sh", "-c", cfg.Comando)
	cmd.Dir = dir
	cmd.Env = envLimpo(os.Environ())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	saida := &cauda{max: saidaMax}
	cmd.Stdout, cmd.Stderr = saida, saida
	cmd.WaitDelay = s.o.Graca
	if err := cmd.Start(); err != nil {
		ex := r.ex
		ex.Estado, ex.Mensagem, ex.Fim = EstFalhou, "não consegui iniciar o comando: "+err.Error(), s.agora()
		s.encerrarRun(chave, r, ex, nil)
		s.registrar(sessao, "deploy_concluido", ex)
		return ex, nil
	}
	s.mu.Lock()
	r.pid = cmd.Process.Pid
	_ = gravarJSON(s.arq("trava", chave), travaArq{Sessao: sessao, Run: r.ex.ID, PID: r.pid, Inicio: r.ex.Inicio})
	s.salvarUltima(chave, r.ex)
	snap := r.ex
	s.mu.Unlock()
	s.registrar(sessao, "deploy_iniciado", map[string]any{"run": snap.ID, "alvo": cfg.Alvo, "origem": origem, "commit": snap.Commit})
	go s.acompanhar(chave, dir, cfg, r, cmd, saida)
	return snap, nil
}

// podarRuns (com s.mu) mantém só as MaxRunsPorSessao execuções mais recentes da sessão. Só sai o que já terminou:
// execução em curso nunca é esquecida.
func (s *Service) podarRuns(sessao string) {
	var feitas []*run
	for _, r := range s.runs {
		if r.ex.Sessao != sessao {
			continue
		}
		select {
		case <-r.fim:
			feitas = append(feitas, r)
		default:
		}
	}
	if len(feitas) <= MaxRunsPorSessao {
		return
	}
	sort.Slice(feitas, func(i, j int) bool { return feitas[i].seq < feitas[j].seq })
	for _, r := range feitas[:len(feitas)-MaxRunsPorSessao] {
		delete(s.runs, r.ex.ID)
	}
}

// travar toma a trava do alvo (com s.mu). Devolve a trava órfã que precisou soltar, se houve.
// Ocupada = execução em memória OU arquivo de trava cujo pid ainda vive (deploy de um daemon anterior).
// Trava de sessão morta NÃO é órfã enquanto o comando roda: soltá-la deixaria dois deploys juntos.
func (s *Service) travar(chave string, r *run) (*travaArq, error) {
	if cur := s.rodando[chave]; cur != nil {
		return nil, &OcupadoError{Chave: chave, Sessao: cur.ex.Sessao, Run: cur.ex.ID}
	}
	var orfa *travaArq
	p := s.arq("trava", chave)
	var t travaArq
	if err := lerJSON(p, &t); err == nil {
		if vivo(t.PID) {
			return nil, &OcupadoError{Chave: chave, Sessao: t.Sessao, Run: t.Run}
		}
		orfa = &t
		var e estadoAlvo
		if lerJSON(s.arq("estado", chave), &e) == nil && e.Ultima != nil && e.Ultima.ID == t.Run && e.Ultima.Estado == EstRodando {
			e.Ultima.Estado, e.Ultima.Fim = EstDesconhecido, s.agora()
			e.Ultima.Mensagem = "a trava ficou órfã (o daemon caiu no meio?): resultado desconhecido; confira o alvo"
			_ = gravarJSON(s.arq("estado", chave), e)
		}
		_ = os.Remove(p)
	}
	// reserva a trava antes de largar s.mu (pid 0 até o comando nascer; sem pid vivo ela vira órfã se o daemon cair aqui)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, &OcupadoError{Chave: chave, Sessao: "desconhecida"}
	}
	b, _ := json.Marshal(travaArq{Sessao: r.ex.Sessao, Run: r.ex.ID, Inicio: r.ex.Inicio})
	_, _ = f.Write(b)
	_ = f.Close()
	return orfa, nil
}

func (s *Service) salvarUltima(chave string, ex Execucao) { // com s.mu
	var e estadoAlvo
	_ = lerJSON(s.arq("estado", chave), &e)
	e.Ultima = &ex
	_ = gravarJSON(s.arq("estado", chave), e)
}

// acompanhar espera o comando (com timeout), checa a saúde, grava o estado e solta a trava. Nunca roda o comando de novo.
func (s *Service) acompanhar(chave, dir string, cfg Config, r *run, cmd *exec.Cmd, saida *cauda) {
	feito := make(chan error, 1)
	go func() { feito <- cmd.Wait() }()
	timer := time.NewTimer(cfg.Timeout)
	defer timer.Stop()
	var werr error
	estourou := false
	select {
	case werr = <-feito:
	case <-timer.C:
		estourou = true
		_ = syscall.Kill(-r.pid, syscall.SIGTERM)
		select {
		case werr = <-feito:
		case <-time.After(s.o.Graca):
			_ = syscall.Kill(-r.pid, syscall.SIGKILL)
			select {
			case werr = <-feito:
			case <-time.After(s.o.Graca):
			}
		}
	}
	ex := r.ex
	ex.Saida = Redigir(strings.TrimSpace(saida.String()))
	switch {
	case estourou:
		ex.Estado = EstTimeout
		ex.Mensagem = fmt.Sprintf("estourou %s e foi interrompido: NÃO sei se o deploy chegou ao alvo; não repeti nada", cfg.Timeout)
	case werr != nil:
		ex.Estado = EstFalhou
		var ee *exec.ExitError
		if errors.As(werr, &ee) {
			c := ee.ExitCode()
			ex.Codigo = &c
			ex.Mensagem = fmt.Sprintf("o comando saiu com código %d", c)
		} else {
			ex.Mensagem = "o comando falhou: " + werr.Error()
		}
	default:
		ex.Estado = EstOK
		c := 0
		ex.Codigo = &c
	}
	switch {
	case ex.Estado == EstFalhou:
		ex.Saude = ""
	case cfg.Saude == "":
		ex.Saude = SaudeNaoConfigura
	default:
		ex.Saude = s.checarSaude(cfg, dir)
		if ex.Saude == SaudeFalhou && ex.Estado == EstOK {
			ex.Mensagem = "o comando terminou, mas a checagem de saúde falhou"
		}
	}
	ex.Fim = s.agora()
	var noar *NoAr
	if ex.Estado == EstOK {
		noar = &NoAr{Commit: ex.Commit, Em: ex.Fim, Saude: ex.Saude, Sessao: ex.Sessao}
	}
	// o evento vai antes de soltar a trava e fechar r.fim: quem espera o fim já enxerga o evento.
	s.registrar(ex.Sessao, "deploy_concluido", ex)
	s.encerrarRun(chave, r, ex, noar)
}

// encerrarRun grava o resultado, solta a trava e acorda quem espera.
func (s *Service) encerrarRun(chave string, r *run, ex Execucao, noar *NoAr) {
	s.mu.Lock()
	var e estadoAlvo
	_ = lerJSON(s.arq("estado", chave), &e)
	r.ex = ex
	e.Ultima = &ex
	if noar != nil {
		e.NoAr = noar
	}
	_ = gravarJSON(s.arq("estado", chave), e)
	_ = os.Remove(s.arq("trava", chave))
	delete(s.rodando, chave)
	close(r.fim)
	s.podarRuns(ex.Sessao)
	s.mu.Unlock()
}

// Aguardar espera o fim da execução (para testes e para quem quiser o resultado). Devolve o estado final.
func (s *Service) Aguardar(ctx context.Context, ex Execucao) (Execucao, error) {
	s.mu.Lock()
	r := s.runs[ex.ID]
	s.mu.Unlock()
	if r == nil {
		return ex, nil
	}
	select {
	case <-r.fim:
	case <-ctx.Done():
		return ex, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return r.ex, nil
}

// ---- saúde ----

// checarSaude tenta algumas vezes (é leitura, repetir é seguro; o deploy nunca repete).
func (s *Service) checarSaude(cfg Config, dir string) string {
	for i := 0; i < s.o.SaudeTentativas; i++ {
		if i > 0 {
			time.Sleep(s.o.SaudeIntervalo)
		}
		if s.saudeUmaVez(cfg, dir) {
			return SaudeOK
		}
	}
	return SaudeFalhou
}

func (s *Service) saudeUmaVez(cfg Config, dir string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if cfg.EhURL() {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.Saude, nil)
		if err != nil {
			return false
		}
		resp, err := s.o.HTTP.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode >= 200 && resp.StatusCode < 300
	}
	cmd := exec.CommandContext(ctx, "sh", "-c", cfg.Saude)
	cmd.Dir = dir
	cmd.Env = envLimpo(os.Environ())
	cmd.WaitDelay = 2 * time.Second
	return cmd.Run() == nil
}

// ---- consulta ----

// Visao monta o cartão da sessão: [deploy], autorização, trava e "No ar".
func (s *Service) Visao(ctx context.Context, sessao string) Visao {
	_, cfg, err := s.o.Sessoes.Alvo(ctx, sessao)
	if err != nil {
		if errors.Is(err, ErrSemDeploy) {
			return Visao{}
		}
		return Visao{Erro: err.Error()}
	}
	v := Visao{Configurado: true, Alvo: cfg.Alvo, Saude: cfg.Saude}
	if a, ok := s.Autorizada(ctx, sessao); ok {
		v.Autorizacao = &a
	}
	chave := cfg.Chave()
	s.mu.Lock()
	defer s.mu.Unlock()
	var e estadoAlvo
	_ = lerJSON(s.arq("estado", chave), &e)
	v.NoAr, v.Ultima = e.NoAr, e.Ultima
	if cur := s.rodando[chave]; cur != nil {
		ultima := cur.ex // cópia: o ponteiro para r.ex escaparia do lock e correria com encerrarRun (r.ex = ex)
		v.Ultima = &ultima
		v.Trava = &TravaInfo{Sessao: cur.ex.Sessao, Run: cur.ex.ID, Propria: cur.ex.Sessao == sessao}
	} else {
		var t travaArq
		if lerJSON(s.arq("trava", chave), &t) == nil && vivo(t.PID) {
			v.Trava = &TravaInfo{Sessao: t.Sessao, Run: t.Run, Propria: t.Sessao == sessao}
		}
	}
	return v
}

// ---- automático ----

// Vigiar olha, a cada intervalo, as sessões com deploy automático autorizado e dispara quando o PR fica mergeado com checks
// verdes. No máximo um automático por (sessão, PR); falha NÃO tenta de novo sozinha (o dono decide pelo botão).
func (s *Service) Vigiar(ctx context.Context, intervalo time.Duration) {
	t := time.NewTicker(intervalo)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.VarrerAutomaticos(ctx)
		}
	}
}

// VarrerAutomaticos é uma passada da vigia (separada para os testes).
func (s *Service) VarrerAutomaticos(ctx context.Context) {
	s.mu.Lock()
	ids := make([]string, 0, len(s.auth))
	for id := range s.auth {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		if _, ok := s.Autorizada(ctx, id); !ok {
			continue
		}
		pr, err := s.o.Sessoes.PR(ctx, id)
		if err != nil || !pr.Mergeado || pr.Numero <= 0 || (pr.Checks != ChecksOK && pr.Checks != ChecksNenhum) {
			continue
		}
		s.mu.Lock()
		ja := s.feitos[id] == pr.Numero
		s.mu.Unlock()
		if ja {
			continue
		}
		_, err = s.executar(ctx, id, OrigemAutomatico)
		var oc *OcupadoError
		var ce *CheckoutError
		switch {
		case err == nil, errors.Is(err, errJaFeito):
			continue
		case errors.As(err, &oc), errors.Is(err, ErrSemMergeVerde):
			continue // nada rodou: tenta na próxima passada
		case errors.As(err, &ce):
			// recuperável (o dono dá git pull / limpa a árvore): tenta na próxima passada e avisa uma vez por motivo
			s.avisarRecusa(id, pr.Numero, err)
			continue
		}
		s.mu.Lock()
		s.feitos[id] = pr.Numero
		s.mu.Unlock()
		s.registrar(id, "deploy_recusado", map[string]any{"origem": OrigemAutomatico, "pr": pr.Numero, "motivo": err.Error()})
	}
}

// avisarRecusa registra a recusa recuperável uma vez por (PR, motivo): a vigia repete a tentativa a cada passada, o aviso não.
func (s *Service) avisarRecusa(sessao string, pr int, err error) {
	k := fmt.Sprintf("%d|%s", pr, err.Error())
	s.mu.Lock()
	igual := s.avisos[sessao] == k
	s.avisos[sessao] = k
	s.mu.Unlock()
	if !igual {
		s.registrar(sessao, "deploy_recusado", map[string]any{"origem": OrigemAutomatico, "pr": pr, "motivo": err.Error()})
	}
}

// ---- utilitários ----

// envLimpo tira do ambiente do comando o que é do Podium (tokens, sob launchd).
func envLimpo(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, "PODIUM_") || strings.HasPrefix(kv, "XPC_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// cauda guarda só o fim da saída (teto de bytes), seguro para escrita concorrente de stdout e stderr.
type cauda struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (c *cauda) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.buf.Write(p)
	if c.buf.Len() > c.max*2 {
		b := c.buf.Bytes()
		keep := append([]byte(nil), b[len(b)-c.max:]...)
		c.buf.Reset()
		c.buf.Write(keep)
	}
	return len(p), nil
}

func (c *cauda) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.buf.Bytes()
	if len(b) > c.max {
		return "…" + string(b[len(b)-c.max:])
	}
	return string(b)
}
