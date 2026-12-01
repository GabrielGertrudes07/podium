package funcionario

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/agentbin"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Conversa com a entrega (plano 69). A sessão de chat nasce no clique em "Conversar" (custo zero quando o dono não conversa), é
// somente leitura (o launcher a reconhece por sessao_conversa_id) e fecha sozinha por inatividade, deixando o resumo no caderno.

const (
	// MaxSementeCaderno é quanto do caderno (as entradas mais novas) entra no prompt semente.
	MaxSementeCaderno = 6 << 10
	maxSementeEntrega = 16 << 10
	// MaxConversaResumo é o texto da conversa que vai ao resumo (cortado do começo: o fim é o que importa).
	MaxConversaResumo = 30 << 10
	// TentativasResumo: depois delas a conversa fecha sem resumo e o motivo fica na execução.
	TentativasResumo = 3
)

// Sessoes é o que a conversa precisa do gerenciador de sessões (o main liga o session.Manager; os testes, um falso).
type Sessoes interface {
	// Criar abre a sessão de chat com o id e o pedido dados e devolve o id.
	Criar(ctx context.Context, req api.CreateSessionRequest) (string, error)
	// Historico devolve os eventos do chat; erro se a sessão não está viva.
	Historico(ctx context.Context, id string) ([]api.ChatEvent, error)
	// Viva diz se a sessão existe e não foi encerrada. Só "não existe" ou "encerrada" dá (false, nil); falha ao consultar dá erro, e quem
	// chama não pode tratar isso como encerrada (resumiria uma conversa viva).
	Viva(ctx context.Context, id string) (bool, error)
	// HistoricoEncerrado devolve o histórico de uma conversa que já terminou, lido do arquivo de sessão do agente (não depende de a
	// sessão estar viva nem do anel em memória). Erro = não deu para ler.
	HistoricoEncerrado(ctx context.Context, id string) ([]api.ChatEvent, error)
	// Encerrar encerra a sessão (EncerrarPorAutomacao).
	Encerrar(ctx context.Context, id string) error
}

type conversasEstado struct {
	mu         sync.Mutex
	visto      map[string]time.Time // sessão → última atividade conhecida (base quando o histórico veio vazio)
	tentativas map[string]int
	emCurso    map[string]bool // conversas antigas cujo resumo já está rodando (plano 69d)
}

// EhConversa diz se a sessão é a conversa de alguma execução, ou fork (de qualquer profundidade) de uma (o launcher usa para o perfil
// somente leitura). Plano 69c: a marca é permanente (funcionario_conversa_marca) e herdada pelo fork (session.forked_from) e pela sessão
// renovada (session.renewed_from). Plano 69f: erro de banco falha FECHADO (= é conversa: somente leitura); liberar subiria com Bash/Write/Edit.
func (s *Service) EhConversa(sessaoID string) bool {
	_, ok, falhou := s.execucaoDaConversa(sessaoID)
	return ok || falhou
}

// execucaoDaConversa acha a execução a que a sessão (ou o ancestral de fork/renovação dela) está marcada como conversa. falhou = erro de
// banco (quem decide o perfil de segurança trata como conversa; quem só quer a execução trata como não achou).
func (s *Service) execucaoDaConversa(sessaoID string) (exec string, ok, falhou bool) {
	id := sessaoID
	for i := 0; i < 16 && id != ""; i++ { // 16 níveis de fork bastam; o limite protege de ciclo
		err := s.o.DB.QueryRow(`SELECT execucao_id FROM funcionario_conversa_marca WHERE sessao_id = ?`, id).Scan(&exec)
		if err == nil {
			return exec, true, false
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", false, true
		}
		var pai, renovada sql.NullString
		if err := s.o.DB.QueryRow(`SELECT forked_from, renewed_from FROM session WHERE id = ?`, id).Scan(&pai, &renovada); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", false, false // sessão que não existe no banco: nada a herdar
			}
			return "", false, true
		}
		if renovada.String != "" {
			if e, ok, falhou := s.execucaoDaConversa(renovada.String); ok || falhou {
				return e, ok, falhou
			}
		}
		id = pai.String
	}
	return "", false, false
}

// AbrirConversa abre (ou devolve) a sessão de conversa da execução. Idempotente: com a conversa ainda viva, devolve a mesma.
func (s *Service) AbrirConversa(ctx context.Context, funcionarioID, execID string) (string, error) {
	if s.o.Sessoes == nil {
		return "", fmt.Errorf("conversa com o funcionário: %w", ErrIndisponivel)
	}
	s.mConversa.Lock()
	defer s.mConversa.Unlock()
	e, entrega, err := s.Execucao(ctx, execID)
	if err != nil {
		return "", err
	}
	if e.FuncionarioID != funcionarioID {
		return "", ErrNaoEncontrado
	}
	f, err := s.Obter(ctx, funcionarioID)
	if err != nil {
		return "", err
	}
	if e.SessaoConversaID != "" {
		viva, err := s.o.Sessoes.Viva(ctx, e.SessaoConversaID)
		if err != nil {
			return "", err
		}
		if viva {
			return e.SessaoConversaID, nil
		}
	}
	if entrega == "" {
		return "", inv("esta execução não tem entrega para conversar")
	}
	conta := e.Conta
	if conta == "" {
		conta = f.Conta
	}
	pasta := f.Pasta
	if f.Tipo == TipoLeitor {
		// plano 72b: a conversa do leitor abre na pasta própria, a mesma do claude -p (o transcript bifurcado mora nela); as pastas do dono
		// entram por --add-dir (ArgsConversa). Assim não carrega settings locais da pasta do dono nem cria .podium/artifacts nela.
		pasta = filepath.Join(s.o.DataDir, "funcionarios", f.ID, "analista")
	}
	if conta == "" || pasta == "" {
		return "", inv("o funcionário precisa de conta e pasta para conversar")
	}
	cad, err := s.Caderno(ctx, f.ID)
	if err != nil {
		return "", err
	}
	var resumidaAntes sql.NullString // plano 69f: o desfazer devolve a marca da conversa antiga
	if antiga := e.SessaoConversaID; antiga != "" {
		// Plano 69c: o vínculo vai trocar; a conversa antiga (encerrada) ainda sem resumo é resumida agora, senão ninguém mais a veria.
		if err := s.o.DB.QueryRowContext(ctx, `SELECT conversa_resumida_em FROM funcionario_execucao WHERE id = ?`, e.ID).Scan(&resumidaAntes); err == nil && !resumidaAntes.Valid {
			s.resumirAntigaAsync(e.ID, f.ID, antiga)
		}
	}
	id := api.NewUUIDv7()
	// O vínculo vai ANTES da criação: o launcher consulta EhConversa ao montar o comando.
	if _, err := s.o.DB.ExecContext(ctx, `INSERT OR IGNORE INTO funcionario_conversa_marca (sessao_id, execucao_id) VALUES (?, ?)`, id, e.ID); err != nil {
		return "", err
	}
	if _, err := s.o.DB.ExecContext(ctx, `UPDATE funcionario_execucao SET sessao_conversa_id = ?, conversa_resumida_em = NULL WHERE id = ?`, id, e.ID); err != nil {
		return "", err
	}
	desfazer := func() {
		_, _ = s.o.DB.ExecContext(context.Background(), `UPDATE funcionario_execucao SET sessao_conversa_id = ?, conversa_resumida_em = ? WHERE id = ?`, nulo(e.SessaoConversaID), resumidaAntes, e.ID)
	}
	req := api.CreateSessionRequest{
		Title: "Conversa — " + f.Nome, Area: "trabalho", Agent: api.AgentClaude, Model: "sonnet", Effort: "low",
		Account: conta, Folder: pasta, Prompt: sementeConversa(f, e, entrega, cad), Mode: api.ModeChat,
		Lean: true, NoWorktree: true, SemHerdarConectores: true, IDFixo: id,
	}
	// Plano 72: analista e leitor bifurcam o transcript do `claude -p`: a conversa enxerga o que o funcionário viu (inclusive o que leu).
	// Sem arquivo (execução antiga, ou conta sem transcript), a conversa nasce só com a semente, como no plano 69.
	if usaClaude(f) && e.AgenteSessaoID != "" && s.o.Transcript != nil {
		req.ForkArquivo = s.o.Transcript(conta, e.AgenteSessaoID)
	}
	got, err := s.o.Sessoes.Criar(ctx, req)
	if err != nil {
		desfazer()
		return "", err
	}
	s.conversas.mu.Lock()
	if s.conversas.visto == nil {
		s.conversas.visto = map[string]time.Time{}
	}
	s.conversas.visto[got] = s.agora()
	s.conversas.mu.Unlock()
	return got, nil
}

// marcaSemente identifica a semente no histórico (frase fixa de sementeConversa).
const marcaSemente = "O dono vai conversar com você sobre este relatório"

// sementeConversa é o primeiro prompt da conversa: identidade, caderno recente e a entrega.
func sementeConversa(f Funcionario, e Execucao, entrega string, caderno []Entrada) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Você é %s (%s), um funcionário do Podium. Instruções que você segue:\n%s\n\n", f.Nome, f.Papel, f.Instrucoes)
	var cad []string
	total := 0
	for _, c := range caderno { // da mais nova para a mais antiga
		linha := "- " + c.CriadoEm + " (" + c.Origem + "): " + c.Texto
		if total+len(linha) > MaxSementeCaderno {
			break
		}
		total += len(linha)
		cad = append(cad, linha)
	}
	if len(cad) > 0 {
		b.WriteString("Seu caderno de memória (mais novas primeiro):\n" + strings.Join(cad, "\n") + "\n\n")
	}
	fmt.Fprintf(&b, "A entrega da execução %s está em %s. Texto dela:\n\n%s\n\n", e.ID, e.EntregaPath, cortarBytes(entrega, maxSementeEntrega))
	b.WriteString(marcaSemente + ": responda a dúvidas e explique os dados. Você só lê (com as ferramentas do seu perfil) e não age fora desta conversa. Diga \"pronto\" em uma linha para confirmar que entendeu.")
	return b.String()
}

// FecharConversasOciosas encerra as conversas sem mensagem há mais que o limite de cada funcionário. Chamada a cada tick do agendador.
func (s *Service) FecharConversasOciosas(ctx context.Context) error {
	if s.o.Sessoes == nil {
		return nil
	}
	rows, err := s.o.DB.QueryContext(ctx, `SELECT x.id, x.funcionario_id, x.sessao_conversa_id, x.conversa_resumida_em IS NOT NULL FROM funcionario_execucao x WHERE x.sessao_conversa_id IS NOT NULL AND (x.conversa_resumida_em IS NULL OR x.terminou_em > ?)`,
		fmtT(s.agora().Add(-30*24*time.Hour)))
	if err != nil {
		return err
	}
	type item struct {
		exec, func_, sessao string
		resumida            bool
	}
	var itens []item
	for rows.Next() {
		var i item
		if err := rows.Scan(&i.exec, &i.func_, &i.sessao, &i.resumida); err != nil {
			rows.Close()
			return err
		}
		itens = append(itens, i)
	}
	rows.Close()
	for _, i := range itens {
		viva, err := s.o.Sessoes.Viva(ctx, i.sessao)
		if err != nil {
			log.Printf("funcionarios: consultar a conversa %s: %v", i.sessao, err)
			continue // erro transitório não é "encerrada": tenta no próximo tick
		}
		if !viva {
			if i.resumida {
				continue
			}
			// Encerrada fora do ciclo (o dono ou o reinício do daemon): o resumo sai do que está no disco, uma vez (marca no banco).
			s.resumirEncerrada(ctx, i.exec, i.func_, i.sessao)
			continue
		}
		s.fecharSeOciosa(ctx, i.exec, i.func_, i.sessao, i.resumida)
	}
	return nil
}

func (s *Service) fecharSeOciosa(ctx context.Context, execID, funcID, sessao string, resumida bool) {
	f, err := s.Obter(ctx, funcID)
	if err != nil {
		return
	}
	limite := time.Duration(f.ConversaInatividadeS) * time.Second
	if limite <= 0 {
		limite = 3 * time.Hour
	}
	hist, err := s.o.Sessoes.Historico(ctx, sessao)
	if err != nil {
		return // não está viva neste processo (reinício em curso): o próximo tick vê de novo
	}
	ultima, texto, dono := analisarConversa(hist)
	s.conversas.mu.Lock()
	if s.conversas.visto == nil {
		s.conversas.visto = map[string]time.Time{}
	}
	base, ok := s.conversas.visto[sessao]
	if !ok {
		base = s.agora() // primeira vez que este processo vê a conversa: conta a partir de agora
		s.conversas.visto[sessao] = base
	}
	s.conversas.mu.Unlock()
	if ultima.After(base) {
		base = ultima
	}
	if s.agora().Sub(base) < limite {
		return
	}
	if !resumida {
		// Plano 69e: o mesmo emCurso do resumirAntigaAsync: um resumo por sessão (se o outro caminho está resumindo, o próximo tick vê de novo).
		if !s.tomarResumo(sessao) {
			return
		}
		ok := s.tratarResumo(ctx, f, execID, sessao, texto, dono, true)
		s.liberarResumo(sessao)
		if !ok {
			return
		}
	}
	if err := s.o.Sessoes.Encerrar(ctx, sessao); err != nil {
		log.Printf("funcionarios: encerrar a conversa %s: %v", sessao, err)
		return // segue viva (voltou a trabalhar?): o próximo tick tenta de novo
	}
	s.conversas.mu.Lock()
	delete(s.conversas.visto, sessao)
	s.conversas.mu.Unlock()
}

// resumirEncerrada trata a conversa que já terminou sem passar pelo ciclo: lê o histórico do disco e resume uma vez.
func (s *Service) resumirEncerrada(ctx context.Context, execID, funcID, sessao string) {
	if !s.tomarResumo(sessao) {
		return
	}
	defer s.liberarResumo(sessao)
	s.resumirEncerradaMarca(ctx, execID, funcID, sessao, true)
}

// tomarResumo reserva o resumo da sessão (plano 69e: tick e reabertura nunca resumem a mesma conversa ao mesmo tempo).
func (s *Service) tomarResumo(sessao string) bool {
	s.conversas.mu.Lock()
	defer s.conversas.mu.Unlock()
	if s.conversas.emCurso == nil {
		s.conversas.emCurso = map[string]bool{}
	}
	if s.conversas.emCurso[sessao] {
		return false
	}
	s.conversas.emCurso[sessao] = true
	return true
}

func (s *Service) liberarResumo(sessao string) {
	s.conversas.mu.Lock()
	delete(s.conversas.emCurso, sessao)
	s.conversas.mu.Unlock()
}

// resumirAntigaAsync resume, fora do lock de AbrirConversa, a conversa antiga que está sendo trocada (plano 69d). Usa o contexto base do
// serviço (o do clique acaba com a resposta HTTP), roda uma vez por conversa e não mexe na marca da execução: ela já pertence à conversa nova.
func (s *Service) resumirAntigaAsync(execID, funcID, sessao string) {
	if !s.tomarResumo(sessao) {
		return
	}
	s.mu.Lock()
	base := s.base
	s.mu.Unlock()
	if base == nil { // sem contexto base não há como rodar o resumo: falha com motivo, nunca em silêncio (nem panic)
		s.liberarResumo(sessao)
		s.anotarMotivo(context.Background(), execID, "conversa encerrada sem resumo: serviço sem contexto base")
		return
	}
	go func() {
		defer s.liberarResumo(sessao)
		// nova tentativa simples: falhaResumo conta e, na última, anota o motivo na execução
		for i := 0; i < TentativasResumo; i++ {
			if s.resumirEncerradaMarca(base, execID, funcID, sessao, false) {
				return
			}
			select {
			case <-base.Done():
				return
			case <-time.After(esperaNovaTentativa):
			}
		}
	}()
}

// esperaNovaTentativa é a pausa entre as tentativas do resumo da conversa antiga (variável para os testes).
var esperaNovaTentativa = 5 * time.Second

// resumirEncerradaMarca devolve true quando terminou (resumiu, desistiu com motivo ou não há o que fazer) e false quando vale tentar de novo.
func (s *Service) resumirEncerradaMarca(ctx context.Context, execID, funcID, sessao string, marca bool) bool {
	f, err := s.Obter(ctx, funcID)
	if err != nil {
		s.anotarMotivo(context.Background(), execID, "conversa encerrada sem resumo: "+err.Error())
		return true
	}
	hist, err := s.o.Sessoes.HistoricoEncerrado(ctx, sessao)
	if err != nil {
		// sem arquivo legível não há o que resumir; tenta algumas vezes (o arquivo pode demorar) e desiste com motivo
		return s.falhaResumo(ctx, execID, sessao, err, marca)
	}
	_, texto, dono := analisarConversa(hist)
	return s.tratarResumo(ctx, f, execID, sessao, texto, dono, marca)
}

// falhaResumo conta a tentativa; na última anota o motivo e marca a conversa como tratada. Devolve true quando desistiu.
func (s *Service) falhaResumo(ctx context.Context, execID, sessao string, err error, marca bool) bool {
	s.conversas.mu.Lock()
	if s.conversas.tentativas == nil {
		s.conversas.tentativas = map[string]int{}
	}
	s.conversas.tentativas[sessao]++
	n := s.conversas.tentativas[sessao]
	s.conversas.mu.Unlock()
	if n < TentativasResumo {
		log.Printf("funcionarios: resumo da conversa %s falhou (%d/%d): %v", sessao, n, TentativasResumo, err)
		return false
	}
	s.anotarMotivo(ctx, execID, fmt.Sprintf("conversa encerrada sem resumo: %d tentativas falharam (%v)", n, err))
	if marca {
		s.marcarResumida(ctx, execID, sessao)
	}
	s.conversas.mu.Lock()
	delete(s.conversas.tentativas, sessao)
	s.conversas.mu.Unlock()
	return true
}

// marcarResumida só marca se a execução ainda aponta para a sessão resumida (plano 69e): reaberta no meio, a conversa nova não é marcada.
func (s *Service) marcarResumida(ctx context.Context, execID, sessao string) {
	if _, err := s.o.DB.ExecContext(ctx, `UPDATE funcionario_execucao SET conversa_resumida_em = ? WHERE id = ? AND sessao_conversa_id = ? AND conversa_resumida_em IS NULL`, fmtT(s.agora()), execID, sessao); err != nil {
		log.Printf("funcionarios: marcar a conversa da execução %s como resumida: %v", execID, err)
	}
}

// tratarResumo resume (se o dono falou) e marca a execução no banco. Caderno e marca vão na mesma transação: sem duplicar nem perder.
// Devolve false quando deve tentar de novo no próximo tick.
func (s *Service) tratarResumo(ctx context.Context, f Funcionario, execID, sessao, texto string, dono, marca bool) bool {
	marcar := func() {
		if marca {
			s.marcarResumida(ctx, execID, sessao)
		}
	}
	if !dono {
		marcar()
		return true
	}
	// Plano 69c: o resumo roda na conta da conversa (a da execução), não na atual do funcionário.
	fr := f
	var contaExec string
	if err := s.o.DB.QueryRowContext(ctx, `SELECT COALESCE(conta,'') FROM funcionario_execucao WHERE id = ?`, execID).Scan(&contaExec); err == nil && contaExec != "" {
		fr.Conta = contaExec
	}
	resumo, err := s.resumir(ctx, fr, texto)
	if err != nil {
		return s.falhaResumo(ctx, execID, sessao, err, marca)
	}
	resumo = strings.TrimSpace(resumo)
	if resumo == "" || len(resumo) > MaxCaderno {
		s.anotarMotivo(ctx, execID, "conversa encerrada sem resumo: resumo vazio ou grande demais")
		marcar()
		return true
	}
	if tipo, linha, ok := acharSegredo(resumo); ok { // a conversa é dado hostil: o resumo não pode levar credencial para o caderno
		s.anotarMotivo(ctx, execID, fmt.Sprintf("conversa encerrada sem resumo: o resumo parecia conter segredo (%s, linha %d)", tipo, linha))
		marcar()
		return true
	}
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	defer tx.Rollback()
	// Plano 69f: a marca da sessão é reivindicada na mesma transação do caderno; já preenchida = outro caminho resumiu esta conversa.
	r, err := tx.ExecContext(ctx, `UPDATE funcionario_conversa_marca SET resumido_em = ? WHERE sessao_id = ? AND resumido_em IS NULL`, fmtT(s.agora()), sessao)
	if err != nil {
		return false
	}
	if n, _ := r.RowsAffected(); n == 0 {
		var existe int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM funcionario_conversa_marca WHERE sessao_id = ?`, sessao).Scan(&existe); err != nil {
			return false
		}
		if existe > 0 { // já resumida: nada a gravar; só fecha a marca da execução, se for o caso
			tx.Rollback()
			marcar()
			return true
		}
	}
	if err := s.anotarTx(ctx, tx, f.ID, "conversa", execID, resumo); err != nil {
		tx.Rollback() // solta a única conexão do SQLite do daemon antes de anotar o motivo (senão anotarMotivo espera para sempre)
		s.anotarMotivo(ctx, execID, "conversa encerrada sem resumo: "+err.Error())
		marcar()
		return true
	}
	if marca {
		if _, err := tx.ExecContext(ctx, `UPDATE funcionario_execucao SET conversa_resumida_em = ? WHERE id = ? AND sessao_conversa_id = ?`, fmtT(s.agora()), execID, sessao); err != nil {
			return false
		}
	}
	if err := tx.Commit(); err != nil {
		return false
	}
	s.conversas.mu.Lock()
	delete(s.conversas.tentativas, sessao)
	s.conversas.mu.Unlock()
	return true
}

func (s *Service) anotarMotivo(ctx context.Context, execID, motivo string) {
	_, err := s.o.DB.ExecContext(ctx, `UPDATE funcionario_execucao SET motivo = CASE WHEN motivo = '' THEN ? ELSE motivo || '; ' || ? END WHERE id = ?`, motivo, motivo, execID)
	if err != nil {
		log.Printf("funcionarios: registrar motivo da conversa: %v", err)
	}
}

// analisarConversa devolve a hora da última mensagem, o texto da conversa (≤ 30 KB, cortado do começo) e se o dono escreveu algo.
// A semente do daemon (e, na conversa bifurcada do claude -p, tudo que veio antes dela: o prompt da execução e o relatório) não conta
// como fala do dono. Sem semente reconhecível, vale o comportamento do plano 69: só a 1ª mensagem de usuário é pulada.
func analisarConversa(hist []api.ChatEvent) (ultima time.Time, texto string, dono bool) {
	var b strings.Builder
	viuSemente := false
	ate := indiceSemente(hist) // mensagens até aqui (inclusive) são preparo, não conversa
	for i, ev := range hist {
		if ev.Kind != "message" {
			continue
		}
		if t, err := time.Parse(time.RFC3339, ev.TS); err == nil && t.After(ultima) {
			ultima = t
		}
		var partes []string
		for _, bl := range ev.Blocks {
			if bl.Type == "text" && strings.TrimSpace(bl.Text) != "" {
				partes = append(partes, bl.Text)
			}
		}
		if len(partes) == 0 {
			continue
		}
		if i <= ate {
			continue
		}
		quem := "Funcionário"
		if ev.Role == "user" {
			if ate < 0 && !viuSemente {
				viuSemente = true
				continue
			}
			quem, dono = "Dono", true
		}
		b.WriteString(quem + ": " + strings.Join(partes, "\n") + "\n\n")
	}
	texto = b.String()
	if len(texto) > MaxConversaResumo {
		texto = texto[len(texto)-MaxConversaResumo:]
		for len(texto) > 0 && texto[0]&0xC0 == 0x80 { // não começa no meio de um caractere
			texto = texto[1:]
		}
	}
	return
}

// indiceSemente acha a mensagem de usuário que é a semente da conversa (sementeConversa); -1 se não houver.
func indiceSemente(hist []api.ChatEvent) int {
	for i, ev := range hist {
		if ev.Kind != "message" || ev.Role != "user" {
			continue
		}
		for _, bl := range ev.Blocks {
			if bl.Type == "text" && strings.HasPrefix(bl.Text, "Você é ") && strings.Contains(bl.Text, marcaSemente) {
				return i
			}
		}
	}
	return -1
}

const promptResumo = "Abaixo está uma conversa entre o dono e um funcionário do Podium sobre um relatório. Escreva, em português do Brasil e em no máximo 1500 caracteres, " +
	"um resumo para o caderno do funcionário: o que o dono perguntou, o que ficou decidido ou pedido e o que o funcionário deve lembrar nas próximas execuções. " +
	"Responda só com o resumo, sem título nem introdução.\n\n"

// resumir roda `claude -p --model haiku --tools "" --max-budget-usd 0.05` sobre o texto da conversa.
func (s *Service) resumir(ctx context.Context, f Funcionario, texto string) (string, error) {
	bin, err := agentbin.Resolve("claude", s.o.Claude)
	if err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "-p", "--model", "haiku", "--tools", "", "--strict-mcp-config", "--setting-sources", "local", "--disable-slash-commands", "--max-budget-usd", "0.05")
	cmd.Dir = os.TempDir()
	cmd.Env = ambienteResumo()
	if s.o.EnvConta != nil {
		cmd.Env = append(cmd.Env, configDaConta(s.o.EnvConta(f.Conta))...)
	}
	cmd.Stdin = strings.NewReader(promptResumo + texto)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		// o claude escreve a causa no stdout (ex.: orçamento estourado) e no stderr: os dois entram na mensagem
		return "", fmt.Errorf("claude: %w: %s %s", err, cortarBytes(strings.TrimSpace(errb.String()), 300), cortarBytes(strings.TrimSpace(out.String()), 300))
	}
	r := strings.TrimSpace(out.String())
	if r == "" {
		return "", errors.New("resumo vazio")
	}
	return cortarBytes(r, MaxCaderno), nil
}

// ambienteResumo é o ambiente mínimo do claude do resumo (plano 69f): nada do ambiente do daemon (ANTHROPIC_*, CLAUDE_*, PODIUM_*); a
// conta entra por EnvConta.
func ambienteResumo() []string {
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	}
	lang := os.Getenv("LANG")
	if lang == "" {
		lang = "pt_BR.UTF-8"
	}
	return []string{"PATH=" + path, "HOME=" + os.Getenv("HOME"), "LANG=" + lang}
}
