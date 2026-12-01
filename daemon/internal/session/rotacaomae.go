package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 91.5 (H) + plano 22: a rotação da ORQUESTRADORA, automática. Passou do teto → ordem de handover em formato fixo
// (ESTADO_ATUAL-<id>.md) → ela para → o daemon confere as seções (sem handover em 15 min gera um mínimo) → a nova abre do resumo
// (mesmo modo, modelo, conta e pasta, sem perguntar ao dono; texto dele no campo adia), as executoras passam uma a uma por TrocarMae,
// os esforços vão junto e SÓ DEPOIS a antiga é encerrada. Falha no meio: o que já passou fica na nova, o resto fica na antiga, o dono
// é avisado e a antiga NÃO é encerrada (repetir a rotação continua de onde parou).

const (
	flagRotMarco   = "rot_troca_marco" // contexto (tokens) em que o dono foi perguntado pela última vez
	flagRotSecoes  = "rot_secoes"      // já lembrei a orquestradora das seções que faltam
	flagRotMinimo  = "rot_minimo"      // o daemon já gerou o handover mínimo
	flagRotFalhou  = "rot_mae_falhou"  // a troca falhou no meio: o daemon não tenta sozinho de novo (o dono repete)
	passoMarcoTrca = 25_000            // "Depois": pergunta de novo quando o contexto subir mais isto
)

// secoesHandover são as seções obrigatórias do handover da orquestradora (títulos de nível 2 do ESTADO_ATUAL).
var secoesHandover = []string{
	"Estado atual",
	"Planos pendentes e vivos",
	"Feito e validado",
	"Decisões do dono",
	"Pendências do dono",
}

var semAcentoHandover = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c")

func normalizaTitulo(s string) string {
	return semAcentoHandover.Replace(strings.ToLower(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), "# "))))
}

// secoesFaltando devolve as seções obrigatórias que o arquivo não tem como título (linha começando com #).
func secoesFaltando(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return append([]string(nil), secoesHandover...)
	}
	tem := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "#") {
			tem[normalizaTitulo(t)] = true
		}
	}
	var falta []string
	for _, s := range secoesHandover {
		ok := false
		for t := range tem {
			if strings.HasPrefix(t, normalizaTitulo(s)) {
				ok = true
				break
			}
		}
		if !ok {
			falta = append(falta, s)
		}
	}
	return falta
}

// ordemHandoverMae é a ordem à orquestradora: o formato fixo que o daemon confere.
func ordemHandoverMae(tokens, teto int64, path string) string {
	return fmt.Sprintf("Contexto em %d mil (teto %d mil). Grave o handover em %s (sem commit) com as seções: ## Estado atual; ## Planos pendentes e vivos (id, branch, PR, próximo passo); ## Feito e validado; ## Decisões do dono; ## Pendências do dono. Depois PARE: o daemon abre sozinho uma orquestradora nova, que leva as executoras e os esforços, e avisa o dono.", tokens/1000, teto/1000, path)
}

// prazoHandoverVencido: a ordem foi entregue há mais que PrazoHandover.
func (m *Manager) prazoHandoverVencido(flags map[string]string) bool {
	at, err := time.Parse(time.RFC3339, flags[flagRotSelf])
	return err == nil && time.Since(at) >= m.opt.PrazoHandover
}

// armarPrazoHandover agenda a checagem do prazo (a sessão pode ficar sem parar; o daemon não depende de ela parar para agir).
func (m *Manager) armarPrazoHandover(id string) {
	time.AfterFunc(m.opt.PrazoHandover+time.Second, func() {
		if m.fechando() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		m.rotacaoAoParar(ctx, id) // só age se ela está parada; parada depois, avaliarAoParar chega ao mesmo ponto
	})
}

// rotacaoMaeAoParar é o gatilho da orquestradora parada com a rotação pedida.
func (m *Manager) rotacaoMaeAoParar(ctx context.Context, x store.Session) {
	if x.Concluded {
		return // plano 53: a conclusão manda
	}
	flags, err := m.st.Flags(ctx, x.ID)
	if err != nil || flags[flagRotSelf] == "" || flags[flagRotFalhou] != "" {
		return // a ordem ainda não chegou a ela, ou a troca falhou antes (o dono repete)
	}
	rot, err := m.Rotation(ctx, x.ID)
	if err != nil || rot.State == api.RotationOK {
		return
	}
	vencido := m.prazoHandoverVencido(flags)
	faltam := secoesFaltando(rot.HandoverPath)
	if rot.State != api.RotationPronta || len(faltam) > 0 {
		if !vencido {
			if rot.State == api.RotationPronta && flags[flagRotSecoes] == "" { // gravou mas faltam seções: lembra uma vez
				if err := m.Input(ctx, x.ID, montarLinhaGuarda([]string{fmt.Sprintf("o handover em %s não tem as seções %s; complete-o com esses títulos (## nível 2) e PARE", rot.HandoverPath, `"`+strings.Join(faltam, `", "`)+`"`)})); err == nil {
					_ = m.st.SetFlag(ctx, x.ID, flagRotSecoes, store.Now())
				}
			}
			return
		}
		if flags[flagRotMinimo] == "" {
			if err := m.gerarHandoverMinimo(ctx, x, rot.HandoverPath, faltam); err != nil {
				log.Printf("podiumd: handover mínimo da orquestradora %s: %v", x.ID, err)
				return
			}
			_ = m.st.SetFlag(ctx, x.ID, flagRotMinimo, store.Now())
			m.emit(api.EventSessionRotation, api.SessionRotationData{SessionID: x.ID, ContextTokens: rot.ContextTokens, Ceiling: rot.Ceiling, HandoverPath: rot.HandoverPath,
				Message: fmt.Sprintf("A orquestradora “%s” não gravou o handover em %d min: o Podium gerou um resumo mínimo (filhas, PRs, esforços e coordenação) em %s.", saneiaTitulo(x.Title), int(m.opt.PrazoHandover.Minutes()), rot.HandoverPath)})
		}
		if rot, err = m.Rotation(ctx, x.ID); err != nil || rot.State != api.RotationPronta {
			return
		}
	}
	m.trocarMae(ctx, x, rot)
}

// trocarMae (plano 22): a troca da orquestradora é automática, sem pergunta e sem olhar a preferência do tipo trocar_orquestradora
// (o "nunca" que um cartão recusado gravava desligaria a troca sem o dono saber). Texto do dono no campo adia.
func (m *Manager) trocarMae(ctx context.Context, x store.Session, rot api.RotationInfo) {
	if m.opt.Automacao == nil || m.temRascunho(x.ID) {
		return
	}
	res, err := m.Rotacionar(ctx, x.ID)
	if err != nil {
		var re *RotacaoError
		if !errors.As(err, &re) {
			log.Printf("podiumd: troca da orquestradora %s: %v", x.ID, err)
			if fl, _ := m.st.Flags(ctx, x.ID); fl[flagRotFalhou] == "" { // falha no meio já avisou o dono e trava sozinha (rot_mae_falhou)
				m.registrarFalhaTroca(x, err)
			}
		}
		return
	}
	if res.Replay {
		return
	}
	slug := "" // o primeiro esforço (se houver) recebe a linha do COORDENACAO.md
	if len(res.Efforts) > 0 {
		slug = res.Efforts[0]
	}
	porque := fmt.Sprintf("A orquestradora %s estava com %d mil tokens", saneiaTitulo(x.Title), rot.ContextTokens/1000)
	if err := m.opt.Automacao.Registrar(ctx, res.NewID, slug, api.AutoTrocarOrquestradora, "troquei a orquestradora "+x.ID+" pela "+res.NewID+" sozinho: "+porque); err != nil {
		log.Printf("podiumd: troquei a orquestradora %s mas o registro falhou: %v", x.ID, err)
	}
}

// rearmarMarcoMae roda na vigia: o dono disse "Depois" e o contexto subiu mais passoMarcoTrca desde a última pergunta → nova ordem de
// handover (o antigo está velho) e nova pergunta. Devolve true se rearmou (as marcas rot_* foram limpas; o chamador recarrega).
func (m *Manager) rearmarMarcoMae(ctx context.Context, id string, tokens int64, flags map[string]string) bool {
	marco, err := strconv.ParseInt(flags[flagRotMarco], 10, 64)
	if err != nil || tokens < marco+passoMarcoTrca {
		return false
	}
	_ = m.st.ClearFlags(ctx, id, "rot_")
	_ = m.st.SetFlag(ctx, id, flagRotMarco, strconv.FormatInt(tokens, 10)) // não rearma de novo até mais um passo
	for k := range flags {
		if strings.HasPrefix(k, "rot_") {
			delete(flags, k)
		}
	}
	flags[flagRotMarco] = strconv.FormatInt(tokens, 10)
	return true
}

// gerarHandoverMinimo escreve (ou completa, sem tocar no que a orquestradora gravou) o handover com o que o daemon sabe.
func (m *Manager) gerarHandoverMinimo(ctx context.Context, x store.Session, path string, faltam []string) error {
	falta := map[string]bool{}
	for _, s := range faltam {
		falta[s] = true
	}
	var b strings.Builder
	if prev, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(prev))) > 0 {
		b.WriteString(strings.TrimRight(string(prev), "\n"))
		b.WriteString("\n\n")
	}
	b.WriteString("<!-- Gerado pelo Podium: a orquestradora não gravou estas seções no prazo; é só o que o daemon sabe. -->\n\n")
	filhas, _ := m.aliveChildren(ctx, x.ID)
	var efs []store.Effort
	efs, _ = m.st.ListEffortsOf(ctx, x.ID)
	sec := func(nome string, corpo func()) {
		if falta[nome] {
			b.WriteString("## " + nome + "\n\n")
			corpo()
			b.WriteString("\n")
		}
	}
	sec("Estado atual", func() {
		fmt.Fprintf(&b, "Handover mínimo gerado pelo daemon. A orquestradora %q (%s) estava com %d mil tokens de contexto.\n", saneiaTitulo(x.Title), x.ID, x.ContextTokens/1000)
		for _, e := range efs {
			fmt.Fprintf(&b, "- Esforço %s (%s): %s\n", e.Slug, e.Title, e.State)
		}
		for _, e := range efs {
			if dir, err := ciclo.PastaDoEsforco(x.Folder, "", e.Slug); err == nil {
				if l := ultimasLinhas(filepath.Join(dir, ciclo.NomeCoordenacao), 8); l != "" {
					fmt.Fprintf(&b, "\nÚltimas linhas do COORDENACAO.md de %s:\n%s\n", e.Slug, l)
				}
			}
		}
	})
	sec("Planos pendentes e vivos", func() {
		if len(filhas) == 0 {
			b.WriteString("Nenhuma executora viva.\n")
		}
		for _, f := range filhas {
			etapa, pr := "sem relato", ""
			if d, err := m.st.LastReportData(ctx, f.ID); err == nil && d != "" {
				var ev api.ChildEvent
				if json.Unmarshal([]byte(d), &ev) == nil && ev.Report != nil {
					etapa, pr = ev.Report.Etapa, ev.Report.PR
				}
			}
			plano := ""
			if es, err := m.st.EffortSessionOf(ctx, f.ID); err == nil && es.PlanN > 0 {
				plano = fmt.Sprintf("plano %d, ", es.PlanN)
			}
			fmt.Fprintf(&b, "- %s (%s): %sestado %s; último relato: %s", saneiaTitulo(f.Title), f.ID, plano, f.Status, limpaLinha(etapa))
			if pr != "" {
				b.WriteString("; PR " + limpaLinha(pr))
			}
			b.WriteString("\n")
		}
	})
	sec("Feito e validado", func() { b.WriteString("(não gravado: confira os PRs reportados acima e o git log.)\n") })
	sec("Decisões do dono", func() { b.WriteString("(não gravado: releia a conversa da sessão anterior e o COORDENACAO.md.)\n") })
	sec("Pendências do dono", func() { b.WriteString("(não gravado: veja a fila \"Precisa de você\".)\n") })
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func ultimasLinhas(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	ls := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, "\n")
}

// rotacionarMae é o Rotacionar da orquestradora (rotMu já preso). Pré-condições: viva, parada, rotação "pronta" (handover gravado
// depois do aviso). Pode ter executoras vivas: elas passam para a nova.
func (m *Manager) rotacionarMae(ctx context.Context, old store.Session) (api.RotateResult, error) {
	id := old.ID
	rot, err := m.Rotation(ctx, id)
	if err != nil {
		return api.RotateResult{}, err
	}
	switch rot.State {
	case api.RotationOK:
		return api.RotateResult{}, &RotacaoError{fmt.Sprintf("a orquestradora ainda não passou do teto de contexto (%d de %d tokens): não há o que trocar", rot.ContextTokens, rot.Ceiling)}
	case api.RotationAvisada:
		return api.RotateResult{}, &RotacaoError{"a orquestradora foi mandada gravar o handover em " + rot.HandoverPath + " mas ainda não gravou: sem handover não há troca"}
	}
	if old.Status != api.StatusParada {
		return api.RotateResult{}, &RotacaoError{"a orquestradora não está parada no prompt (" + old.Status + "): a troca espera o fim do turno"}
	}
	filhas, err := m.aliveChildren(ctx, id)
	if err != nil {
		return api.RotateResult{}, err
	}
	defer m.iniciarTroca(id)() // plano 30: texto e avisos que chegariam à antiga esperam e vão para a nova
	prompt := rot.ResumePrompt + fmt.Sprintf(" Você é a orquestradora nova: substitui a anterior (%s). As %d executoras vivas dela passam para você nos próximos segundos (cada uma chega como aviso) e os esforços também; use listar_filhas/esperar_filhas e confira o estado real antes de agir.", id, len(filhas))
	creq := api.CreateSessionRequest{
		Title: tituloContinuacao(old.Title),
		Area:  old.Area, Agent: old.Agent, Model: old.Model, Effort: old.Effort, Account: old.Account, Folder: old.Folder,
		Orchestrator: true, Prompt: prompt, Lean: old.Lean, Chrome: old.Chrome, Lab: m.st.IsLab(ctx, old.ID),
	}
	if old.NoSkills {
		f := false
		creq.Skills = &f
	}
	creq.Mode = api.ModeTerminal // mesmo modo da antiga (chat continua chat; terminal de propósito continua terminal)
	if old.Mode == api.ModeChat && m.opt.ChatEnabled {
		creq.Mode = api.ModeChat
	}
	if b, err := m.st.GetBudget(ctx, id); err == nil {
		if resta := round2(b.BudgetUSD - old.CostUSD); resta >= 1 {
			creq.BudgetUSD = &resta
		}
	}
	sum := sha256.Sum256([]byte(prefixoChaveRotacao + id))
	from := id
	nova, _, err := m.create(ctx, creq, prefixoChaveRotacao+id, hex.EncodeToString(sum[:]), &from, nil)
	if err != nil {
		_ = m.st.AddEvent(ctx, id, "rotacao_falhou", mustJSON(map[string]string{"motivo": err.Error()}), store.Now())
		return api.RotateResult{}, fmt.Errorf("a orquestradora nova não abriu (a antiga continua viva): %w", err)
	}
	if m.aposNovaMae != nil {
		m.aposNovaMae(ctx, nova.ID)
	}
	falha := func(motivo string, movidas []string) (api.RotateResult, error) {
		_ = m.st.SetFlag(ctx, id, flagRotFalhou, store.Now())
		_ = m.st.AddEvent(ctx, id, "rotacao_falhou", mustJSON(map[string]any{"motivo": motivo, "nova": nova.ID, "movidas": movidas}), store.Now())
		m.emit(api.EventSessionRotation, api.SessionRotationData{SessionID: id, ContextTokens: rot.ContextTokens, Ceiling: rot.Ceiling, HandoverPath: rot.HandoverPath,
			Message: fmt.Sprintf("A troca da orquestradora “%s” falhou no meio (%s): %d executoras já estão na nova (%s) e o resto continua na antiga, que NÃO foi encerrada. Repita a rotação para continuar de onde parou.", saneiaTitulo(old.Title), motivo, len(movidas), nova.ID)})
		return api.RotateResult{}, fmt.Errorf("troca da orquestradora falhou no meio (a antiga continua viva com o resto): %s", motivo)
	}
	// filhas: uma a uma por TrocarMae (a que já foi levada com o esforço de uma irmã é pulada)
	var movidas []string
	for _, f := range filhas {
		cur, err := m.st.GetSession(ctx, f.ID)
		if err != nil {
			return falha("ler a executora "+f.ID+": "+err.Error(), movidas)
		}
		if cur.EndedAt != nil {
			continue
		}
		if cur.ParentID != nil && *cur.ParentID == nova.ID {
			movidas = append(movidas, f.ID)
			continue
		}
		if cur.Orchestrator { // sub-orquestradora: TrocarMae é só de executora; só o vínculo muda
			m.lifeMu.Lock()
			err = m.st.Reparent(ctx, []string{cur.ID}, nova.ID, store.Now())
			m.lifeMu.Unlock()
			if err == nil {
				if out, e := m.get(ctx, cur.ID); e == nil {
					m.emit(api.EventSessionUpdated, out)
				}
			}
		} else {
			_, err = m.TrocarMae(ctx, cur.ID, nova.ID)
		}
		if err != nil {
			return falha(fmt.Sprintf("mover %q (%s): %v", saneiaTitulo(cur.Title), cur.ID, err), movidas)
		}
		movidas = append(movidas, cur.ID)
	}
	// esforços (os que sobraram: sem executora viva); slug repetido na nova ganha sufixo
	efs, renom, err := m.st.TransferEfforts(ctx, id, nova.ID, store.Now())
	if err != nil {
		return falha("transferir os esforços: "+err.Error(), movidas)
	}
	m.AvisarPedidoDono(ctx, nova.ID) // plano 94: pedido do dono que esperava na caixa vai para a mãe nova (o esforço mudou de dono; o pedido não é copiado)
	var slugs []string
	for _, e := range efs {
		slugs = append(slugs, e.Slug)
	}
	for _, r := range renom { // a pasta do esforço acompanha o slug novo (melhor esforço; o conteúdo nunca é apagado)
		de := filepath.Join(old.Folder, ciclo.PastaPodium, "esforcos", r.SlugAntigo)
		para := filepath.Join(old.Folder, ciclo.PastaPodium, "esforcos", r.Slug)
		if _, err := os.Stat(de); err == nil {
			if _, err := os.Stat(para); err != nil {
				if err := os.Rename(de, para); err != nil {
					log.Printf("podiumd: esforço %s virou %s mas a pasta não acompanhou: %v", r.SlugAntigo, r.Slug, err)
				}
			}
		}
	}
	// SÓ DEPOIS de tudo passar a antiga sai (o ESTADO e a pasta ficam)
	m.lifeMu.Lock()
	err = m.aindaParada(ctx, id)
	if err == nil {
		err = m.endAs(ctx, id, motivoRotacao+"; continua em "+nova.ID, "")
	}
	m.lifeMu.Unlock()
	var re *RotacaoError
	if errors.As(err, &re) {
		return api.RotateResult{}, err // voltou a trabalhar: a antiga e o que sobrou ficam; a repetição reaproveita a nova (chave rot:<id>)
	}
	if err != nil {
		return falha("a nova e as executoras estão de pé, mas a antiga não encerrou: "+err.Error(), movidas)
	}
	m.limparFalhaTroca(id)
	_ = m.st.AddEvent(ctx, id, "rotacionada", mustJSON(map[string]any{"nova": nova.ID, "movidas": movidas, "esforcos": slugs}), store.Now())
	m.emit(api.EventSessionRotated, api.SessionRotatedData{OldID: id, NewID: nova.ID, Title: nova.Title,
		Message: fmt.Sprintf("Orquestradora “%s” trocada: a nova (%s) continua do resumo, com %d executoras e %d esforços.", saneiaTitulo(old.Title), nova.ID, len(movidas), len(slugs))})
	out, _ := m.get(ctx, nova.ID)
	return api.RotateResult{OldID: id, NewID: nova.ID, Title: nova.Title, Session: out, MovedChildren: movidas, Efforts: slugs}, nil
}
