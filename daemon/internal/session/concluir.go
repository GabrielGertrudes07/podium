package session

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 29, item A: a filha que reportou concluida=true e parou se encerra sozinha depois de uma graça curta
// (o relatório final precisa aparecer). Só encerra a sessão: a pasta/worktree com o trabalho NÃO é tocada.
// Só vale para filha executora (tem mãe e não é orquestradora); sessão avulsa nunca se auto-encerra.

// motivoConcluida é o end_reason da filha que se fechou sozinha.
const motivoConcluida = "concluída: a própria sessão reportou concluida=true e parou"

// agendarConclusao arma um relógio de ConcluirGrace; ao vencer, concluirSeCabe decide. Idempotente: pode
// ser chamado a cada relato e a cada parada. Se o daemon reiniciar, a varredura do watcher cobre.
func (m *Manager) agendarConclusao(id string) {
	time.AfterFunc(m.opt.ConcluirGrace, func() {
		if m.fechando() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m.concluirSeCabe(ctx, id, time.Now())
	})
}

func (m *Manager) fechando() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closing
}

// Automacao é a parte do motor das ações automáticas (plano 91.1) que o encerramento usa.
type Automacao interface {
	Decidir(ctx context.Context, p automacao.Pedido) (automacao.Decisao, error)
	Registrar(ctx context.Context, sessao, esforco, tipo, porque string) error
}

// relatoPR é o último relato da filha que diz "PR pronto/integração" (plano 91.2). Vive em memória: o reinício do daemon o perde e o
// efeito é só voltar ao caminho seguro (a mãe é acordada e o encerramento por PR não acontece).
type relatoPR struct {
	PR, Etapa string
	Integra   bool // a etapa diz que espera a integradora
}

var (
	reEtapaPR      = regexp.MustCompile(`\b(pr|pull request)\b`)
	reEtapaPRPron  = regexp.MustCompile(`abert|pront|cri[ao]d|public|revis|merge`)
	reNumeroPRPull = regexp.MustCompile(`pull/(\d+)`)
	reNumeroPR     = regexp.MustCompile(`\d+`)
)

// relatoDePR classifica um relato (função pura): vale como "PR pronto/integração" quando traz PR e a etapa fala de PR pronto/aberto
// ou de integração, ou quando a etapa só diz que espera a integradora (sem PR, serve ao aviso, nunca ao encerramento).
func relatoDePR(pr, etapa string) (relatoPR, bool) {
	e := strings.ToLower(etapa)
	integra := strings.Contains(e, "integra")
	pronto := integra || (reEtapaPR.MatchString(e) && reEtapaPRPron.MatchString(e))
	if !integra && (pr == "" || !pronto) {
		return relatoPR{}, false
	}
	return relatoPR{PR: pr, Etapa: etapa, Integra: integra}, true
}

// numeroPR extrai o número do PR de "42", "#42" ou ".../pull/42" (0 = não deu).
func numeroPR(s string) int {
	m := reNumeroPRPull.FindStringSubmatch(s)
	if m == nil {
		m = reNumeroPR.FindStringSubmatch(s)
	}
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[len(m)-1])
	return n
}

// confirmarPR pergunta ao gh se o PR relatado existe e está aberto (ou mergeado). Qualquer outra resposta devolve o motivo de NÃO encerrar.
func (m *Manager) confirmarPR(ctx context.Context, x store.Session, rel relatoPR) (string, string) {
	fn := m.opt.PRState
	if fn == nil && m.opt.Git != nil {
		fn = m.opt.Git.PRState
	}
	if fn == nil {
		return "", "sem como consultar o PR no gh neste daemon"
	}
	cctx, cancel := context.WithTimeout(ctx, m.opt.PRTimeout)
	defer cancel()
	info, err := fn(cctx, x.Folder)
	switch {
	case err != nil:
		return "", "não consegui confirmar o PR com o gh: " + err.Error()
	case info == nil:
		return "", "o gh não achou PR para a branch da pasta da sessão"
	}
	if n := numeroPR(rel.PR); n > 0 && info.Number != n {
		return "", fmt.Sprintf("o PR da branch (#%d) não é o relatado (#%d)", info.Number, n)
	}
	if info.State != "aberto" && info.State != "mergeado" {
		return "", fmt.Sprintf("o PR #%d está %s", info.Number, info.State)
	}
	return fmt.Sprintf("relato %q com PR %s; o gh confirma o PR #%d %s", rel.Etapa, rel.PR, info.Number, info.State), ""
}

func (m *Manager) esforcoDe(ctx context.Context, id string) string {
	es, err := m.st.EffortSessionOf(ctx, id)
	if err != nil {
		return ""
	}
	e, err := m.st.GetEffort(ctx, es.EffortID)
	if err != nil {
		return ""
	}
	return e.Slug
}

func (m *Manager) naoEncerrou(ctx context.Context, id, motivo string) {
	log.Printf("podiumd: não encerrei a sessão %s por PR pronto: %s", id, motivo)
	_ = m.st.AddEvent(ctx, id, "auto_encerrar_nao", mustJSON(map[string]string{"motivo": motivo}), store.Now())
}

// concluirSeCabe encerra a filha se, agora, ela: está viva, é executora, parada há pelo menos ConcluirGrace, e (reportou concluida OU
// reportou PR pronto/integração que o gh confirma aberto/mergeado) e não voltou a trabalhar. A ação passa por automacao.Decidir
// (preferência do dono) e deixa o porquê registrado. Devolve se encerrou.
func (m *Manager) concluirSeCabe(ctx context.Context, id string, now time.Time) bool {
	x, err := m.st.GetSession(ctx, id)
	if err != nil || x.EndedAt != nil || x.ParentID == nil || x.Orchestrator || x.Status != api.StatusParada {
		return false
	}
	v, temRelato := m.prRelato.Load(id)
	rel, _ := v.(relatoPR)
	if !x.Concluded && !(temRelato && rel.PR != "") {
		return false
	}
	since := x.StoppedAt
	if since == "" {
		since = x.UpdatedAt
	}
	t0, err := time.Parse(time.RFC3339, since)
	if err != nil || now.Sub(t0) < m.opt.ConcluirGrace {
		return false
	}
	if x.Concluded && m.conferirAntesDeEncerrar(ctx, x, since) { // plano 195: devolve à executora ou escala à mãe; não encerra
		return false
	}
	porque := "a sessão reportou concluida=true e parou"
	if !x.Concluded {
		p, motivo := m.confirmarPR(ctx, x, rel)
		if motivo != "" {
			m.naoEncerrou(ctx, id, motivo)
			return false
		}
		porque = p
	}
	esforco := m.esforcoDe(ctx, id)
	decisora := false // plano 91.10: a decisora é do daemon; encerra sem perguntar ao dono (o ciclo registra a decisão dela)
	if es, err := m.st.EffortSessionOf(ctx, id); err == nil {
		decisora = es.Papel == api.PapelDecidir
	}
	if m.opt.Automacao != nil && !decisora {
		dec, err := m.opt.Automacao.Decidir(ctx, automacao.Pedido{Tipo: api.AutoEncerrarConcluida, Sessao: *x.ParentID, Alvo: id, Esforco: esforco,
			Porque: fmt.Sprintf("a filha %q terminou: %s", x.Title, porque)})
		if err != nil {
			log.Printf("podiumd: automação encerrar_concluida da sessão %s: %v", id, err)
			return false
		}
		if dec != automacao.Executar {
			return false // perguntar: o dono decide (o Executor encerra); nunca: preferência do dono
		}
	}
	if !m.encerrarSeParada(ctx, id) {
		return false
	}
	if m.opt.Automacao != nil && !decisora {
		if err := m.opt.Automacao.Registrar(ctx, *x.ParentID, esforco, api.AutoEncerrarConcluida, fmt.Sprintf("encerrei a filha %q (%s): %s", x.Title, id, porque)); err != nil {
			log.Printf("podiumd: encerrei a sessão %s mas o registro do porquê falhou: %v", id, err)
		}
	}
	return true
}

// encerrarSeParada encerra a filha (a pasta/worktree fica) se continua viva, parada e sem executora viva sob ela.
func (m *Manager) encerrarSeParada(ctx context.Context, id string) bool {
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	x, err := m.st.GetSession(ctx, id)
	if err != nil || x.EndedAt != nil || x.Status != api.StatusParada {
		return false // voltou a trabalhar enquanto a decisão rodava
	}
	return m.endAs(ctx, id, motivoConcluida, StopConcluido) == nil // erro: ainda tem executora viva sob ela, fica para o dono/mãe
}

// LigarAutomacao liga, depois de New e antes de servir, o motor das ações automáticas e a escrita no COORDENACAO.md (o motor nasce
// depois do Manager, porque a fila dele depende dos dois).
func (m *Manager) LigarAutomacao(a Automacao, coordenar func(ctx context.Context, sessionID, esforco, linha string) error) {
	m.opt.Automacao, m.opt.Coordenar = a, coordenar
}

// EncerrarPorAutomacao é o Executor do tipo encerrar_concluida: o dono aprovou, então encerra a filha se ela continua viva e parada.
func (m *Manager) EncerrarPorAutomacao(ctx context.Context, id string) error {
	if !m.encerrarSeParada(ctx, id) {
		return errors.New("a sessão já não está parada e viva: nada a encerrar")
	}
	return nil
}

// ScanConcluded encerra as filhas que concluíram e já passaram da graça. now é injetado (testável).
// Devolve quantas encerrou.
func (m *Manager) ScanConcluded(ctx context.Context, now time.Time) (int, error) {
	cands, err := m.st.ConcludedCandidates(ctx, now.UTC().Add(-m.opt.ConcluirGrace).Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range cands {
		if m.concluirSeCabe(ctx, c.ID, now) {
			n++
		}
	}
	return n, nil
}

// aoParar roda quando uma sessão passa a "parada" (fora da trava do apply): se ela é mãe com avisos na fila,
// tenta entregá-los; se é filha que já tinha reportado concluida, arma a graça.
func (m *Manager) aoParar(id string) {
	if m.fechando() {
		return
	}
	if m.push.temPendente(id) {
		go m.tentarAviso(id)
	}
	go m.avaliarAoParar(id) // plano 59A: aviso de orçamento/contexto que esperava a sessão (ou a mãe) parar
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if x, err := m.st.GetSession(ctx, id); err == nil && x.ParentID != nil && !x.Orchestrator {
			if _, rel := m.prRelato.Load(id); x.Concluded || rel {
				m.agendarConclusao(id)
			}
		}
	}()
}
