package ciclo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 91.6 (C): a fila de planos abre sozinha. Quando o esforço está em executando, o daemon abre a executora de cada plano
// aprovado cujas dependências já concluíram, sem plano proibido em paralelo, dentro do máximo de vivas e do orçamento aprovado.
// Plano Crítico nunca abre sozinho (continua a pedido da orquestradora, com a confirmação do dono). A avaliação é por evento
// (aprovação do dono, executora concluída ou encerrada), nunca por relógio. A abertura passa pelo mesmo caminho do criar_sessao
// (Preparar + Vincular dentro de Manager.Create), então a trava de uma executora por plano vale contra a orquestradora abrindo o
// mesmo plano ao mesmo tempo: quem chegar depois recebe conflito e a fila segue.

// Decisões e tipos do motor de automações (os mesmos valores de automacao.Decisao e api.Auto*).
const (
	AutoExecutar  = "executar"
	AutoPerguntar = "perguntar"
	AutoNao       = "nao"
)

// Automatizador é o motor das ações automáticas (internal/automacao) como o ciclo o enxerga; o pacote automacao importa o ciclo,
// então a ligação é por interface, feita no main.
type Automatizador interface {
	// Pref devolve perguntar | sempre | nunca.
	Pref(ctx context.Context, tipo string) (string, error)
	// Decidir devolve AutoExecutar, AutoPerguntar ou AutoNao (e cria o item de fila na primeira vez).
	Decidir(ctx context.Context, tipo, sessao, alvo, esforco, porque string) (string, error)
	// Registrar deixa o porquê de uma ação feita (session_event, evento e COORDENACAO.md).
	Registrar(ctx context.Context, sessao, esforco, tipo, porque string) error
}

// MaxVivasPadrao é o limite de executoras vivas por orquestradora quando Options.MaxVivas não vem.
const MaxVivasPadrao = 8

// FilaOptions liga a fila de planos e a integradora depois de o Manager existir (ele nasce depois do ciclo). Chamar antes de o
// daemon servir pedidos.
type FilaOptions struct {
	Auto     Automatizador
	Abrir    func(ctx context.Context, req api.CreateSessionRequest, idem, bodyHash string) (api.Session, bool, error)
	Vivas    func(ctx context.Context, mae string) (int, error)
	MaxVivas int
	PR       func(ctx context.Context, sessionID string) (*api.GitPR, error)
	// Sobreposicao (plano 91.8, opcional): o aviso de arquivos que outras frentes da mesma pasta já tocam, para o caminho do plano
	// que vai abrir. "" = nada a avisar. Nunca bloqueia a abertura; o texto vai ao registro da abertura automática.
	Sobreposicao func(ctx context.Context, mae, pasta, plano string) string
	// Encerrar e PrazoDecisora: ver Options.
	Encerrar      func(ctx context.Context, id string) error
	PrazoDecisora time.Duration
	// Preflight e Enviar (plano 73): ver Options.
	Preflight func(ctx context.Context, sessionID string) (PreflightLote, error)
	Enviar    func(ctx context.Context, sessionID, texto string) error
	// Exec (plano 78): gh, git e pnpm da via rápida. nil = via rápida desligada.
	Exec ExecutarCmd
}

// LigarFila liga a abertura automática de planos e a integradora.
func (s *Service) LigarFila(o FilaOptions) {
	s.filaMu.Lock()
	defer s.filaMu.Unlock()
	s.opt.Auto, s.opt.Abrir, s.opt.Vivas, s.opt.MaxVivas, s.opt.PR, s.opt.Sobreposicao = o.Auto, o.Abrir, o.Vivas, o.MaxVivas, o.PR, o.Sobreposicao
	s.opt.Encerrar, s.opt.PrazoDecisora = o.Encerrar, o.PrazoDecisora
	s.opt.Preflight, s.opt.Enviar = o.Preflight, o.Enviar
	s.opt.Exec = o.Exec
}

func (s *Service) maxVivas() int {
	if s.opt.MaxVivas > 0 {
		return s.opt.MaxVivas
	}
	return MaxVivasPadrao
}

// Esperar bloqueia até as avaliações disparadas por eventos terminarem (testes e desligamento).
func (s *Service) Esperar() { s.wg.Wait() }

// agendarFila avalia a fila do esforço em segundo plano. Os ganchos rodam dentro de transições que seguram s.mu, e a abertura
// precisa dele (Preparar): por isso nunca avalia na hora.
func (s *Service) agendarFila(effortID string) {
	if s.opt.Auto == nil || s.opt.Abrir == nil {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.avaliarFila(context.Background(), effortID, false)
	}()
}

// AoEncerrar é o gancho de uma sessão que acabou de ser encerrada: se era executora de um plano, a vaga e as dependências mudam.
func (s *Service) AoEncerrar(ctx context.Context, sessionID string) {
	x, err := s.st.EffortSessionOf(ctx, sessionID)
	if err != nil {
		return
	}
	if x.Papel == api.PapelDecidir { // plano 91.10: a vaga da decisora abre a próxima da fila de gatilhos
		s.aoEncerrarDecisora(x)
		return
	}
	if x.Papel == api.PapelRevisar && s.opt.Auto != nil && s.opt.Abrir != nil { // plano 73: a integradora do lote acabou: fecha o lote e abre o próximo
		if _, ok, _ := s.st.LoteDaSessao(ctx, sessionID); ok {
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.avaliarIntegradoraAuto(context.Background(), x.EffortID, false)
			}()
		}
		return
	}
	if x.Papel != api.PapelExecutar {
		return
	}
	s.agendarEstado(x.EffortID)
	s.agendarFila(x.EffortID)
}

// AoReportar é o gancho de reportar_status de uma sessão: concluída libera dependências e vaga; um PR informado pode completar a
// rodada (integradora).
func (s *Service) AoReportar(ctx context.Context, sessionID string, concluida bool, pr string) {
	x, err := s.st.EffortSessionOf(ctx, sessionID)
	if err != nil {
		return
	}
	if x.Papel == api.PapelRevisar { // plano 73: a integradora do lote informa o preflight
		if s.opt.Auto != nil && s.opt.Preflight != nil {
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.avaliarMergeLote(context.Background(), sessionID)
			}()
		}
		return
	}
	if x.Papel != api.PapelExecutar {
		return
	}
	if concluida {
		s.coordenarEvento(ctx, x.EffortID, EvPlanoConcluido, x.PlanN, "sessão "+sessionID)
		s.agendarFila(x.EffortID)
	}
	if strings.TrimSpace(pr) != "" {
		s.coordenarEvento(ctx, x.EffortID, EvPRInformado, x.PlanN, strings.TrimSpace(pr))
	}
	if (strings.TrimSpace(pr) != "" || concluida) && s.opt.Auto != nil && s.opt.Abrir != nil {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.avaliarIntegradoraAuto(context.Background(), x.EffortID, false)
		}()
	}
}

// AbrirAprovado é o que roda quando o dono aprova a primeira pergunta de abrir_planos: avalia a fila (a preferência já virou
// sempre). O porquê fica a cargo do motor, que registra o pedido aprovado.
func (s *Service) AbrirAprovado(ctx context.Context, effortID string) error {
	s.avaliarFila(ctx, effortID, true)
	return nil
}

// elegivel devolve os planos que podem abrir agora, na ordem do número. Plano que já teve executora (viva, concluída ou
// encerrada sem concluir) não volta sozinho: reabrir um plano encerrado é decisão da orquestradora ou do dono.
func (s *Service) elegiveis(ctx context.Context, e store.Effort, ef api.Effort, tentados map[int]bool) []api.EffortPlan {
	if ef.Proposal == nil {
		return nil
	}
	comprometido := 0.0
	for _, pl := range ef.Proposal.Plans {
		if pl.State != "pendente" {
			comprometido += pl.BudgetUSD
		}
	}
	var out []api.EffortPlan
	for _, pl := range ef.Proposal.Plans {
		if pl.State != "pendente" || tentados[pl.N] || pl.Risk == api.RiscoPlanoCritico {
			continue
		}
		if ef.BudgetUSD > 0 && comprometido+pl.BudgetUSD > ef.BudgetUSD+1e-9 {
			continue
		}
		if err := s.podeAbrirExecutora(ctx, e, pl); err != nil {
			var cf *ConflictError
			if !errors.As(err, &cf) {
				log.Printf("podiumd: fila de planos de %s: plano %d: %v", e.Slug, pl.N, err)
			}
			continue
		}
		out = append(out, pl)
		comprometido += pl.BudgetUSD // os próximos desta rodada contam com o que este vai gastar
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N < out[j].N })
	return out
}

func listaN(pls []api.EffortPlan) string {
	var n []string
	for _, p := range pls {
		n = append(n, strconv.Itoa(p.N))
	}
	return strings.Join(n, ", ")
}

// avaliarFila abre o que estiver elegível. semRegistro: o motor já registra a aprovação do dono (não registrar duas vezes).
func (s *Service) avaliarFila(ctx context.Context, effortID string, semRegistro bool) {
	if s.opt.Auto == nil || s.opt.Abrir == nil {
		return
	}
	s.filaMu.Lock()
	defer s.filaMu.Unlock()
	e, err := s.st.GetEffort(ctx, effortID)
	if err != nil || e.State != api.EffortExecutando {
		return
	}
	mae, err := s.st.GetSession(ctx, e.OrchestratorID)
	if err != nil {
		return
	}
	tentados := map[int]bool{}
	decidido := false
	for {
		ef, err := s.montar(ctx, e)
		if err != nil {
			log.Printf("podiumd: fila de planos de %s: %v", e.Slug, err)
			return
		}
		cand := s.elegiveis(ctx, e, ef, tentados)
		if len(cand) == 0 {
			return
		}
		if mae.EndedAt != nil { // sem orquestradora viva ninguém acompanha as executoras: não abre, e deixa dito
			if pref, err := s.opt.Auto.Pref(ctx, api.AutoAbrirPlanos); err == nil && pref == "sempre" {
				_ = s.opt.Auto.Registrar(ctx, mae.ID, e.Slug, api.AutoAbrirPlanos,
					fmt.Sprintf("não abri o(s) plano(s) %s: a orquestradora do esforço está encerrada", listaN(cand)))
			}
			return
		}
		if s.opt.Vivas != nil {
			vivas, err := s.opt.Vivas(ctx, mae.ID)
			if err != nil || vivas >= s.maxVivas() {
				return // o encerramento de uma executora reavalia
			}
		}
		pl := cand[0]
		if !decidido {
			d, err := s.opt.Auto.Decidir(ctx, api.AutoAbrirPlanos, mae.ID, e.ID, e.Slug,
				fmt.Sprintf("o esforço %q tem o(s) plano(s) %s pronto(s) para abrir (dependências concluídas, sem plano proibido em paralelo, dentro do orçamento aprovado)", e.Title, listaN(cand)))
			if err != nil {
				log.Printf("podiumd: fila de planos de %s: %v", e.Slug, err)
				return
			}
			if d != AutoExecutar {
				return
			}
			decidido = true
		}
		tentados[pl.N] = true
		sess, aviso, err := s.abrirPlano(ctx, e, ef, pl, mae)
		if err != nil {
			var cf *ConflictError
			if !errors.As(err, &cf) { // conflito = a orquestradora abriu o mesmo plano agora: segue
				log.Printf("podiumd: fila de planos de %s: não abri o plano %d: %v", e.Slug, pl.N, err)
			}
			continue
		}
		if !semRegistro {
			_ = s.opt.Auto.Registrar(ctx, mae.ID, e.Slug, api.AutoAbrirPlanos,
				fmt.Sprintf("abri a executora do plano %d (%s), sessão %s: dependências %v concluídas, orçamento do esforço US$ %.2f", pl.N, pl.Title, sess.ID, pl.DependsOn, ef.BudgetUSD)+aviso)
		}
	}
}

// abrirPlano gera o NN-plano.md (se ainda não existe um idêntico; nunca sobrescreve) e cria a sessão pelo caminho do criar_sessao.
func (s *Service) abrirPlano(ctx context.Context, e store.Effort, ef api.Effort, pl api.EffortPlan, mae store.Session) (api.Session, string, error) {
	dir, err := PastaDoEsforco(mae.Folder, s.opt.DataDir, e.Slug)
	if err != nil {
		return api.Session{}, "", err
	}
	path, _, err := GravarPlano(dir, PlanoDaProposta(ef, pl))
	if err != nil {
		return api.Session{}, "", err
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	aviso := ""
	if s.opt.Sobreposicao != nil { // plano 91.8: o mesmo aviso do criar_sessao; só informa, a abertura segue
		if t := s.opt.Sobreposicao(ctx, mae.ID, mae.Folder, path); t != "" {
			aviso = "\n" + t
		}
	}
	out, _, err := s.criarFilha(ctx, mae, api.CreateSessionRequest{Prompt: PromptDoPlano(path, ""), Papel: api.PapelExecutar, Ciclo: e.Slug, PlanN: pl.N},
		fmt.Sprintf("auto:%s:%d", e.ID, pl.N))
	return out, aviso, err
}

// criarFilha abre uma executora da mãe com os padrões do criar_sessao (agente, conta, pasta e área da mãe; enxuta, sem skills).
func (s *Service) criarFilha(ctx context.Context, mae store.Session, req api.CreateSessionRequest, idem string) (api.Session, bool, error) {
	skills := false
	id := mae.ID
	req.Agent, req.Folder, req.Account, req.Area, req.ParentID = mae.Agent, mae.Folder, mae.Account, mae.Area, &id
	req.Lean, req.Skills = true, &skills
	sum := sha256.Sum256([]byte(idem))
	return s.opt.Abrir(ctx, req, idem, hex.EncodeToString(sum[:]))
}
