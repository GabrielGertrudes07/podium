package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/renew"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 91.3 + plano 22: a rotação por contexto mora no daemon e é AUTOMÁTICA para toda sessão (com mãe, sem mãe, mãe encerrada ou
// orquestradora de topo): com o teto passado e o ESTADO gravado depois do aviso, a sessão nova abre sozinha e SÓ DEPOIS a antiga é
// encerrada (se a nova falhar, a antiga fica e o motivo é registrado). O dono é avisado ("continuou em nova sessão"), não consultado.
// Não rotaciona no meio do que é do dono: texto dele no campo (rascunho), pedido pendente (precisa_voce), turno em andamento.
// Sem ESTADO no prazo (PrazoHandover), o daemon gera um do histórico e segue. Orquestradora: rotacaomae.go.

const (
	// motivoRotacao prefixa o end_reason da sessão trocada: a mãe não é acordada por ele (a rotação é do daemon e fica registrada).
	motivoRotacao = "rotacionada: contexto cheio"
	// chaveRotacao é a Idempotency-Key da sessão nova: rot:<id da antiga>. Repetir a rotação devolve a mesma sessão nova.
	prefixoChaveRotacao = "rot:"
)

// RotacaoError é uma rotação que não pode acontecer agora (409): ainda não passou do teto, sem ESTADO gravado depois do aviso,
// sessão em turno, mãe encerrada… A sessão antiga fica como está.
type RotacaoError struct{ Msg string }

func (e *RotacaoError) Error() string { return e.Msg }

var reCaminhoPlano = regexp.MustCompile(`plano em (/\S+?\.md)`)

// Rotacionar abre a sessão nova (mesmo agente, modelo, effort, modo, conta, pasta, papel, esforço e plano; prompt de retomada do
// Rotation) e SÓ DEPOIS encerra a antiga. Idempotente pela chave rot:<id>: chamar de novo devolve a mesma sessão nova.
// Exige: sessão viva, parada no prompt, sem executoras sob ela e rotação "pronta" (ESTADO gravado depois do aviso). Mãe encerrada
// não impede: a nova nasce sem mãe.
func (m *Manager) Rotacionar(ctx context.Context, id string) (api.RotateResult, error) {
	m.rotMu.Lock() // uma rotação por vez no daemon (rara): serializa também a chamada repetida
	defer m.rotMu.Unlock()

	old, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.RotateResult{}, err
	}
	if old.EndedAt != nil {
		// já rotacionada (ou encerrada por outro motivo): a chamada repetida devolve a sessão nova, sem abrir outra
		if nova, ok := m.sucessora(ctx, id); ok {
			out, err := m.get(ctx, nova.ID)
			return api.RotateResult{OldID: id, NewID: nova.ID, Title: nova.Title, Replay: true, Session: out}, err
		}
		return api.RotateResult{}, ErrEnded
	}
	if old.Orchestrator {
		return m.rotacionarMae(ctx, old) // plano 91.5 (H): a orquestradora leva as executoras e os esforços para a nova
	}
	// mãe encerrada: a sessão nova nasce sem mãe (como a sessão comum); o dono não precisa decidir nada
	paiID := old.ParentID
	if paiID != nil && !m.temMae(ctx, old) {
		paiID = nil
	}
	rot, err := m.Rotation(ctx, id)
	if err != nil {
		return api.RotateResult{}, err
	}
	switch rot.State {
	case api.RotationOK:
		return api.RotateResult{}, &RotacaoError{fmt.Sprintf("a sessão ainda não passou do teto de contexto (%d de %d tokens): não há o que rotacionar", rot.ContextTokens, rot.Ceiling)}
	case api.RotationAvisada:
		return api.RotateResult{}, &RotacaoError{fmt.Sprintf("a sessão foi mandada gravar o estado em %s mas ainda não gravou: sem ESTADO gravado depois do aviso não há rotação", rot.HandoverPath)}
	}
	if old.Status != api.StatusParada {
		return api.RotateResult{}, &RotacaoError{"a sessão não está parada no prompt (" + old.Status + "): a rotação espera o fim do turno"}
	}
	if kids, err := m.aliveChildren(ctx, id); err != nil {
		return api.RotateResult{}, err
	} else if len(kids) > 0 {
		return api.RotateResult{}, &RotacaoError{"a sessão tem executoras vivas sob ela: encerre-as antes de rotacionar"}
	}

	defer m.iniciarTroca(id)() // plano 30: texto que chegaria à antiga espera e vai para a nova
	if err := m.confirmarParadaSobTrava(ctx, id); err != nil {
		return api.RotateResult{}, err // plano 53: a nova só abre com a antiga confirmadamente parada
	}

	creq := api.CreateSessionRequest{
		Title: tituloContinuacao(old.Title),
		Area:  old.Area, Agent: old.Agent, Model: old.Model, Effort: old.Effort, Account: old.Account, Folder: old.Folder,
		ParentID: paiID, Prompt: rot.ResumePrompt, Lean: old.Lean, Chrome: old.Chrome, Lab: m.st.IsLab(ctx, old.ID),
	}
	if old.NoSkills {
		f := false
		creq.Skills = &f
	}
	creq.Mode = api.ModeTerminal // a nova fica no modo da antiga (o padrão novo é chat; quem abriu em terminal de propósito continua nele)
	if old.Mode == api.ModeChat && m.opt.ChatEnabled {
		creq.Mode = api.ModeChat
	}
	// papel, esforço e plano: a nova assume o lugar da antiga no ciclo (a trava "o plano já tem executora viva" ignora a antiga)
	if es, err := m.st.EffortSessionOf(ctx, id); err == nil {
		if e, err := m.st.GetEffort(ctx, es.EffortID); err == nil && paiID != nil {
			creq.Papel, creq.Ciclo, creq.PlanN = es.Papel, e.Slug, es.PlanN
			// esforço de planos em arquivo (sem proposta aprovada): a sucessora cumpre o plano em arquivo; sem isto o ciclo
			// recusava "não tem proposta aprovada" e a rotação nunca acontecia (bug de 02/12/2026)
			creq.PlanoArquivo = es.Papel == api.PapelExecutar && e.Version == 0
			if es.Papel == api.PapelExecutar {
				if mt := reCaminhoPlano.FindStringSubmatch(old.FirstPrompt); mt != nil {
					creq.Prompt = ciclo.PromptDoPlano(mt[1], rot.ResumePrompt)
				}
			}
		}
	}
	// orçamento: o que sobrou (o plano não ganha dinheiro novo por rotacionar); esgotado ou sem orçamento, segue o padrão do papel
	if b, err := m.st.GetBudget(ctx, id); err == nil {
		if resta := round2(b.BudgetUSD - old.CostUSD); resta >= 1 {
			creq.BudgetUSD = &resta
		}
	}

	sum := sha256.Sum256([]byte(prefixoChaveRotacao + id))
	from := id
	nova, existed, err := m.create(ciclo.ComRotacao(ctx, id), creq, prefixoChaveRotacao+id, hex.EncodeToString(sum[:]), &from, nil)
	if err != nil {
		_ = m.st.AddEvent(ctx, id, "rotacao_falhou", mustJSON(map[string]string{"motivo": err.Error()}), store.Now())
		return api.RotateResult{}, fmt.Errorf("a sessão nova não abriu (a antiga continua viva): %w", err)
	}
	// SÓ DEPOIS de a nova estar de pé a antiga sai (o ESTADO e a pasta ficam)
	m.lifeMu.Lock()
	err = m.aindaParada(ctx, id)
	if err == nil {
		err = m.endAs(ctx, id, motivoRotacao+"; continua em "+nova.ID, "")
	}
	m.lifeMu.Unlock()
	var re *RotacaoError
	if errors.As(err, &re) {
		return api.RotateResult{}, err // voltou a trabalhar: a antiga fica, sem registro de falha (a nova é reaproveitada na repetição)
	}
	if err != nil {
		_ = m.st.AddEvent(ctx, id, "rotacao_falhou", mustJSON(map[string]string{"motivo": "a nova abriu (" + nova.ID + ") mas a antiga não encerrou: " + err.Error()}), store.Now())
		return api.RotateResult{}, fmt.Errorf("a sessão nova %s abriu, mas não consegui encerrar a antiga: %w", nova.ID, err)
	}
	// Plano 73d/73e: a integradora rotacionada leva o lote aberto para a sucessora (senão o lote fecha como falhou e o cartão de merge
	// não chega). Só DEPOIS de a antiga estar encerrada: se ela voltou a trabalhar ou o encerramento falhou, ela segue viva e o lote com ela.
	if err := m.st.TransferirLote(ctx, id, nova.ID); err != nil {
		log.Printf("podiumd: rotação de %s: não passei o lote à sucessora %s: %v", id, nova.ID, err)
	}
	m.limparFalhaTroca(id)
	_ = m.st.AddEvent(ctx, id, "rotacionada", mustJSON(map[string]string{"nova": nova.ID}), store.Now())
	m.emit(api.EventSessionRotated, api.SessionRotatedData{OldID: id, NewID: nova.ID, Title: nova.Title,
		Message: fmt.Sprintf("Sessão “%s” passou do teto de contexto e continua numa sessão nova (%s).", saneiaTitulo(old.Title), nova.ID)})
	return api.RotateResult{OldID: id, NewID: nova.ID, Title: nova.Title, Replay: existed, Session: nova}, nil
}

// sucessora é a sessão que nasceu da rotação de id (a que usou a chave rot:<id>).
func (m *Manager) sucessora(ctx context.Context, id string) (store.Session, bool) {
	if ok, _ := m.st.HasIdempotencyKey(ctx, prefixoChaveRotacao+id); !ok {
		return store.Session{}, false
	}
	all, err := m.st.ListSessions(ctx)
	if err != nil {
		return store.Session{}, false
	}
	for _, c := range all {
		if c.RenewedFrom != nil && *c.RenewedFrom == id {
			return c, true
		}
	}
	return store.Session{}, false
}

// RotacionarPorAutomacao é o Executor dos tipos rotacionar e continuar_sessao (itens antigos da fila ainda podem ser aprovados).
func (m *Manager) RotacionarPorAutomacao(ctx context.Context, id string) error {
	_, err := m.Rotacionar(ctx, id)
	return err
}

var reSufixoContinuacao = regexp.MustCompile(`\s*\(continuação(?: (\d+))?\)$`)

// tituloContinuacao é o título da sessão nova: o mesmo com o sufixo "(continuação)" e, nas trocas seguintes, o contador
// "(continuação 2)", "(continuação 3)"… (o título não cresce a cada troca).
func tituloContinuacao(antigo string) string {
	t, n := strings.TrimSpace(antigo), 1
	if mt := reSufixoContinuacao.FindStringSubmatch(t); mt != nil {
		n = 2
		if mt[1] != "" {
			if v, err := strconv.Atoi(mt[1]); err == nil {
				n = v + 1
			}
		}
		t = strings.TrimSpace(reSufixoContinuacao.ReplaceAllString(t, ""))
	}
	if n > 1 {
		return fmt.Sprintf("%s (continuação %d)", clipRunes(t, 170), n)
	}
	return clipRunes(t, 170) + " (continuação)"
}

// rotacaoAoParar roda quando a sessão fica parada (e a cada varredura): com a rotação pronta, abre a sessão nova SOZINHA, seja filha,
// sem mãe ou de mãe encerrada. Nunca sem o ESTADO gravado depois do aviso (ou gerado pelo daemon depois do prazo) e nunca por cima
// de texto do dono no campo (adia até ele enviar ou apagar).
func (m *Manager) rotacaoAoParar(ctx context.Context, id string) {
	if m.fechando() || m.opt.Automacao == nil {
		return
	}
	x, err := m.st.GetSession(ctx, id)
	if err == nil && x.EndedAt != nil {
		m.limparRascunho(id) // sessão encerrada não deixa estado para trás
		m.limparFalhaTroca(id)
	}
	if err != nil || x.EndedAt != nil || x.Status != api.StatusParada {
		return // em turno ou com pedido pendente ao dono (precisa_voce): troca logo depois, quando voltar a parar
	}
	if x.Concluded {
		return // plano 53: a filha reportou concluida=true; a conclusão manda (a mãe a encerra), não abre sessão nova por contexto
	}
	if m.trocaAdiadaPorFalha(id) {
		return // a nova não abriu na última tentativa: espera o backoff (ou o dono repetir) em vez de insistir a cada varredura
	}
	if x.Orchestrator {
		m.rotacaoMaeAoParar(ctx, x)
		return
	}
	rot, err := m.Rotation(ctx, id)
	if err != nil || rot.State == api.RotationOK {
		return
	}
	if rot.State != api.RotationPronta {
		// avisada: a sessão ainda não gravou. Sem ESTADO no prazo o daemon gera um do histórico (só depois de a ordem ter chegado a ela)
		flags, err := m.st.Flags(ctx, id)
		if err != nil || flags[flagRotSelf] == "" || !m.prazoHandoverVencido(flags) {
			return
		}
		if m.temRascunho(id) {
			return
		}
		if m.tentarCompact(ctx, x, rot, flags) {
			return // plano 133: sem ESTADO utilizável o /compact é a exceção; falhou ou não reduziu: segue para o resumo do histórico e a rotação
		}
		m.registrarRotacaoPadrao(ctx, id, flags)
		if err := m.gerarEstadoDoHistorico(ctx, x, rot); err != nil {
			log.Printf("podiumd: ESTADO gerado do histórico da sessão %s: %v", id, err)
			return
		}
		if rot, err = m.Rotation(ctx, id); err != nil || rot.State != api.RotationPronta {
			return
		}
	}
	if m.temRascunho(id) {
		return // o dono tem texto no campo: espera ele enviar (a mensagem vai para a nova) ou apagar
	}
	fl, _ := m.st.Flags(ctx, id)
	if m.tentarCompact(ctx, x, rot, fl) {
		return // plano 133: depuração longa (ESTADO já gravado): /compact em vez de trocar
	}
	m.registrarRotacaoPadrao(ctx, id, fl)
	m.rotacionarSozinha(ctx, x, rot)
}

// rotacionarSozinha abre a nova e, quando a sessão é filha de uma mãe viva, registra o porquê no motor de automações.
func (m *Manager) rotacionarSozinha(ctx context.Context, x store.Session, rot api.RotationInfo) {
	res, err := m.Rotacionar(ctx, x.ID)
	if err != nil {
		var re *RotacaoError
		if !errors.As(err, &re) { // 409 esperado (voltou a trabalhar etc.) não é falha
			log.Printf("podiumd: rotação da sessão %s: %v", x.ID, err)
			m.registrarFalhaTroca(x, err)
		}
		return
	}
	if res.Replay || x.ParentID == nil || !m.temMae(ctx, x) {
		return // outra chamada já rotacionou e registrou, ou não há mãe para registrar
	}
	porque := fmt.Sprintf("a filha %q chegou a %d mil tokens de contexto (teto %d mil) e gravou o estado em %s", saneiaTitulo(x.Title), rot.ContextTokens/1000, rot.Ceiling/1000, rot.HandoverPath)
	if err := m.opt.Automacao.Registrar(ctx, *x.ParentID, m.esforcoDe(ctx, x.ID), api.AutoRotacionar, fmt.Sprintf("rotacionei a filha %q (%s) para a sessão %s: %s", saneiaTitulo(x.Title), x.ID, res.NewID, porque)); err != nil {
		log.Printf("podiumd: rotacionei a sessão %s mas o registro do porquê falhou: %v", x.ID, err)
	}
}

// gerarEstadoDoHistorico grava o ESTADO da sessão que não o gravou no prazo: o resumo mecânico do histórico (título, primeiro pedido,
// últimos pedidos do dono, arquivos e PRs citados), sem agente e sem custo. Registra o motivo e avisa o dono.
func (m *Manager) gerarEstadoDoHistorico(ctx context.Context, x store.Session, rot api.RotationInfo) error {
	var b strings.Builder
	if prev, err := os.ReadFile(rot.HandoverPath); err == nil && len(strings.TrimSpace(string(prev))) > 0 {
		b.WriteString(strings.TrimRight(string(prev), "\n"))
		b.WriteString("\n\n")
	}
	b.WriteString("# Estado gerado pelo Podium\n\n")
	fmt.Fprintf(&b, "A sessão não gravou o ESTADO em %d min depois do aviso de contexto cheio; este é o resumo mecânico do histórico dela. Confira o repositório (git status e git log) antes de agir.\n\n", int(m.opt.PrazoHandover.Minutes()))
	b.WriteString(MaskSecrets(renew.Mechanical(x.Title, x.FirstPrompt, m.conversation(x))))
	b.WriteString("\n")
	if err := os.WriteFile(rot.HandoverPath, []byte(b.String()), 0o600); err != nil {
		return err
	}
	_ = m.st.AddEvent(ctx, x.ID, "estado_gerado", mustJSON(map[string]string{"motivo": "sem ESTADO no prazo", "arquivo": rot.HandoverPath}), store.Now())
	m.emit(api.EventSessionRotation, api.SessionRotationData{SessionID: x.ID, ContextTokens: rot.ContextTokens, Ceiling: rot.Ceiling, HandoverPath: rot.HandoverPath,
		Message: fmt.Sprintf("A sessão “%s” não gravou o estado em %d min: o Podium gerou um resumo do histórico em %s e continua numa sessão nova.", saneiaTitulo(x.Title), int(m.opt.PrazoHandover.Minutes()), rot.HandoverPath)})
	return nil
}
