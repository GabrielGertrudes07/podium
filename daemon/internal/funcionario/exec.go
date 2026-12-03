package funcionario

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Executar dispara uma execução agora (gatilho manual, ou teste). Devolve a execução já gravada como "rodando" (o script roda em
// segundo plano; Execucao/Execucoes mostram o resultado). A mesma idemKey devolve a mesma execução, sem duplicar. Se o funcionário
// já está rodando, grava pulada_sobreposicao e devolve *SobreposicaoError ("rodando desde …").
func (s *Service) Executar(ctx context.Context, id string, teste bool, idemKey string) (Execucao, error) {
	f, err := s.Obter(ctx, id)
	if err != nil {
		return Execucao{}, err
	}
	gat := GatManual
	switch {
	case f.Estado == EstadoAposentado:
		return Execucao{}, inv("agente aposentado não executa")
	case teste:
		gat = GatTeste
	case f.Estado == EstadoRascunho:
		return Execucao{}, inv("agente em rascunho só executa em teste")
	}
	// A chave é única no banco inteiro: a Idempotency-Key do cliente vale por funcionário (a mesma chave em outro funcionário é outra execução).
	if idemKey == "" {
		idemKey = s.ids.novo(s.agora())
	}
	return s.iniciar(ctx, f, gat, "manual:"+id+":"+idemKey, s.agora())
}

// iniciar grava a execução e, se puder, lança o script. Tudo numa transação: checar "rodando" e inserir não se intercalam.
func (s *Service) iniciar(ctx context.Context, f Funcionario, gatilho, chave string, agendada time.Time) (Execucao, error) {
	// Avaliado antes da transação: com pool de 1 conexão, ler o SQLite por outro caminho com o tx aberto travaria.
	reinicioPendente := s.o.ReinicioPendente != nil && s.o.ReinicioPendente()
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return Execucao{}, err
	}
	defer tx.Rollback()

	for _, suf := range []string{"", ":" + ExecPuladaSobrepos, ":" + ExecAdiadaReinicio} {
		if e, err := scanExec(tx.QueryRowContext(ctx, `SELECT `+colsExec+` FROM funcionario_execucao WHERE chave = ?`, chave+suf)); err == nil {
			return e, nil // mesma chave: já registrada, sem duplicar
		}
	}
	var rodandoID, desde string
	err = tx.QueryRowContext(ctx, `SELECT id, COALESCE(iniciou_em,'') FROM funcionario_execucao WHERE funcionario_id = ? AND estado = 'rodando' LIMIT 1`, f.ID).Scan(&rodandoID, &desde)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Execucao{}, err
	}
	if err == nil {
		e, err := s.registrarTx(ctx, tx, f, gatilho, chave+":"+ExecPuladaSobrepos, agendada, ExecPuladaSobrepos, "já rodando desde "+desde)
		if err != nil {
			return Execucao{}, err
		}
		if err := tx.Commit(); err != nil {
			return Execucao{}, err
		}
		s.emitir("funcionario.execucao", f.ID, e.ID, e.Estado)
		return e, &SobreposicaoError{Desde: desde, ExecucaoID: rodandoID}
	}
	if reinicioPendente {
		e, err := s.registrarTx(ctx, tx, f, gatilho, chave+":"+ExecAdiadaReinicio, agendada, ExecAdiadaReinicio, "reinício do daemon pendente: nada novo começa")
		if err != nil {
			return Execucao{}, err
		}
		if err := tx.Commit(); err != nil {
			return Execucao{}, err
		}
		s.emitir("funcionario.execucao", f.ID, e.ID, e.Estado)
		return e, nil
	}
	e, err := s.registrarTx(ctx, tx, f, gatilho, chave, agendada, ExecRodando, "")
	if err != nil {
		return Execucao{}, err
	}
	if err := tx.Commit(); err != nil {
		return Execucao{}, err
	}
	s.emitir("funcionario.execucao", f.ID, e.ID, e.Estado)
	s.lancar(f, e)
	return e, nil
}

// lancar roda a execução (já gravada como rodando) em segundo plano. Também é o caminho da execução liberada por aprovação (plano 142).
func (s *Service) lancar(f Funcionario, e Execucao) {
	s.mu.Lock()
	ectx, cancel := context.WithCancel(s.base)
	s.cancelar[e.ID] = &execVivo{cancel: cancel}
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		s.rodar(ectx, f, e)
	}()
}

// registrarTx insere uma linha de execução; os estados finais (pulada, adiada, perdida) já nascem terminados.
func (s *Service) registrarTx(ctx context.Context, tx *sql.Tx, f Funcionario, gatilho, chave string, agendada time.Time, estado, motivo string) (Execucao, error) {
	agora := fmtT(s.agora())
	id := s.ids.novo(s.agora())
	var inicio, fim any
	if estado == ExecRodando {
		inicio = agora
	} else {
		fim = agora
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO funcionario_execucao(id, funcionario_id, versao, chave, gatilho, agendada_para, iniciou_em, terminou_em, estado, motivo, conta)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id, f.ID, f.Versao, chave, gatilho, fmtT(agendada), inicio, fim, estado, motivo, f.Conta); err != nil {
		return Execucao{}, err
	}
	return scanExec(tx.QueryRowContext(ctx, `SELECT `+colsExec+` FROM funcionario_execucao WHERE id = ?`, id))
}

// registrarFinal grava uma execução que já nasce terminada (perdida) fora de iniciar.
func (s *Service) registrarFinal(ctx context.Context, f Funcionario, gatilho, chave string, agendada time.Time, estado, motivo string) (Execucao, error) {
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err != nil {
		return Execucao{}, err
	}
	defer tx.Rollback()
	e, err := s.registrarTx(ctx, tx, f, gatilho, chave, agendada, estado, motivo)
	if err != nil {
		return e, err
	}
	if err := tx.Commit(); err != nil {
		return e, err
	}
	s.emitir("funcionario.execucao", f.ID, e.ID, e.Estado)
	return e, nil
}

// Cancelar interrompe uma execução em andamento (mata o grupo de processos) e a marca cancelada.
func (s *Service) Cancelar(ctx context.Context, execID string) error {
	e, _, err := s.Execucao(ctx, execID)
	if err != nil {
		return err
	}
	if e.Estado == ExecAguardando { // cancelar uma execução que espera aprovação é recusar o pedido dela (plano 142)
		var apID string
		if err := s.o.DB.QueryRowContext(ctx, `SELECT id FROM funcionario_aprovacao WHERE execucao_id = ? AND estado = 'pendente'`, execID).Scan(&apID); err != nil {
			return inv("a execução já terminou (%s)", e.Estado)
		}
		_, err := s.Decidir(ctx, apID, DecRecusar)
		return err
	}
	if e.Estado != ExecRodando && e.Estado != ExecAgendada {
		return inv("a execução já terminou (%s)", e.Estado)
	}
	s.mu.Lock()
	v := s.cancelar[execID]
	if v != nil {
		v.cancelada = true
	}
	s.mu.Unlock()
	if v == nil { // rodando no banco mas sem processo vivo (ou apenas agendada)
		_, err := s.o.DB.ExecContext(ctx, `UPDATE funcionario_execucao SET estado='cancelada', terminou_em=?, motivo='cancelada pelo dono' WHERE id=? AND estado IN ('rodando','agendada')`, fmtT(s.agora()), execID)
		return err
	}
	v.cancel()
	return nil
}

func (s *Service) cancelarDoFuncionario(ctx context.Context, id string) {
	rows, err := s.o.DB.QueryContext(ctx, `SELECT id FROM funcionario_execucao WHERE funcionario_id = ? AND estado = 'rodando'`, id)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var x string
		if rows.Scan(&x) == nil {
			ids = append(ids, x)
		}
	}
	rows.Close()
	for _, x := range ids {
		_ = s.Cancelar(ctx, x)
	}
}

func (s *Service) lerEntrega(e Execucao) string {
	if e.EntregaPath == "" {
		return ""
	}
	b, err := os.ReadFile(e.EntregaPath)
	if err != nil {
		return ""
	}
	return string(b)
}

// ---- script ----

// resultado é o desfecho de uma execução, antes de ir para o banco.
type resultado struct {
	estado, classe, motivo, alertas string
	path, hash                      string
	caderno                         string
	cursor                          string
	temCursor                       bool
	// Analista (plano 70).
	coleta              string  // saída do script que vai ao modelo
	sessao, conta       string  // agente_sessao_id (o 72 bifurca) e conta usada
	custo               float64 // US$ gastos, mesmo quando a execução falha
	tokensIn, tokensOut int
	pausar              string  // teto que estourou antes de rodar: dia, mes ou global pausam; execucao só registra
	passos              []Passo // plano 139: chamadas de ferramenta (e aviso de fallback) gravadas junto do desfecho
}

// limitado guarda até max bytes e descarta o resto (sem nunca bloquear o processo filho).
type limitado struct {
	max    int
	buf    bytes.Buffer
	cortou bool
}

func (l *limitado) Write(p []byte) (int, error) {
	if falta := l.max - l.buf.Len(); falta > 0 {
		if len(p) > falta {
			l.buf.Write(p[:falta])
			l.cortou = true
		} else {
			l.buf.Write(p)
		}
	} else if len(p) > 0 {
		l.cortou = true
	}
	return len(p), nil
}

func (s *Service) rodar(ctx context.Context, f Funcionario, e Execucao) {
	var r resultado
	if usaClaude(f) {
		r = s.executarAnalista(ctx, f, e)
	} else {
		r = s.executarScript(ctx, f, e)
	}
	bg := context.Background()
	s.mu.Lock()
	v := s.cancelar[e.ID]
	cancelada := v != nil && v.cancelada
	delete(s.cancelar, e.ID)
	s.mu.Unlock()
	if r.estado == ExecInterrompida && cancelada {
		r.estado, r.motivo = ExecCancelada, "cancelada pelo dono"
	}
	s.finalizar(bg, f, e, r)
}

func killGrupo(pid int, sig syscall.Signal) { _ = syscall.Kill(-pid, sig) }

func (s *Service) executarScript(ctx context.Context, f Funcionario, e Execucao) resultado {
	falha := func(classe, motivo string) resultado {
		return resultado{estado: ExecFalhouDef, classe: classe, motivo: motivo}
	}
	if st, err := os.Stat(f.Pasta); err != nil || !st.IsDir() {
		return falha("inicio", "a pasta do agente não existe: "+f.Pasta)
	}
	coleta := filepath.Join(f.Pasta, "coleta")
	if err := os.MkdirAll(coleta, 0o700); err != nil {
		return falha("inicio", "não consegui criar a pasta coleta: "+err.Error())
	}
	cursorPath, cadernoPath := filepath.Join(coleta, "cursor.json"), filepath.Join(coleta, "caderno.txt")
	_ = os.Remove(cadernoPath)
	if cur, _, _ := s.Estado(ctx, f.ID); cur != "" {
		_ = os.WriteFile(cursorPath, []byte(cur), 0o600)
	} else {
		_ = os.Remove(cursorPath)
	}

	out, errb := &limitado{max: MaxEntrega}, &limitado{max: 4 << 10}
	cmd := exec.Command("/bin/sh", "-c", f.ComandoColeta)
	cmd.Dir = f.Pasta
	cmd.Env = ambienteMinimo(f, e)
	cmd.Stdout, cmd.Stderr = out, errb
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second // processo neto que segura o pipe depois de o sh sair não trava a execução
	if err := cmd.Start(); err != nil {
		return falha("inicio", "não consegui iniciar o script: "+err.Error())
	}
	pid := cmd.Process.Pid
	feito := make(chan error, 1)
	go func() { feito <- cmd.Wait() }()

	prazo := time.NewTimer(time.Duration(f.PrazoS) * time.Second)
	defer prazo.Stop()
	var motivoMorte string // "" = terminou sozinho
	var err error
	select {
	case err = <-feito:
	case <-prazo.C:
		motivoMorte = ExecPrazoEstourado
	case <-ctx.Done():
		motivoMorte = ExecInterrompida
	}
	if motivoMorte != "" {
		killGrupo(pid, syscall.SIGTERM)
		select {
		case err = <-feito:
		case <-time.After(s.o.Graca):
		}
		killGrupo(pid, syscall.SIGKILL)
		if err == nil {
			select {
			case err = <-feito:
			case <-time.After(5 * time.Second):
			}
		}
	}
	killGrupo(pid, syscall.SIGKILL) // sobras (processos que o script deixou para trás) morrem junto

	switch motivoMorte {
	case ExecPrazoEstourado:
		return resultado{estado: ExecPrazoEstourado, classe: "prazo", motivo: fmt.Sprintf("passou do prazo de %d s; o grupo de processos foi encerrado", f.PrazoS)}
	case ExecInterrompida:
		return resultado{estado: ExecInterrompida, classe: "reinicio", motivo: "o daemon parou durante a execução"}
	}
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return falha("inicio", "falha ao esperar o script: "+err.Error())
	}
	dica := strings.TrimSpace(mascarar(cortarBytes(errb.buf.String(), 500)))
	switch code {
	case 0, 4, 3:
	case 75:
		return resultado{estado: ExecFalhouTemp, classe: "temporaria", motivo: comDica("o script pediu nova tentativa (código 75)", dica)}
	case -1:
		return falha("sinal", comDica("o script foi morto por um sinal", dica))
	default:
		return falha("definitiva", comDica(fmt.Sprintf("o script saiu com código %d", code), dica))
	}

	r := resultado{estado: ExecEntregue}
	if code == 3 {
		r.estado = ExecSemNovidade
	}
	if code == 4 {
		r.alertas = comDica("o script sinalizou alerta (código 4)", dica)
	}
	saida := out.buf.String()
	if code != 3 {
		if tipo, linha, ok := acharSegredo(saida); ok {
			return falha("segredo", fmt.Sprintf("a saída parece conter um segredo (%s, linha %d): execução descartada, nada foi gravado", tipo, linha))
		}
	}
	if b, err := os.ReadFile(cadernoPath); err == nil {
		t := strings.TrimSpace(cortarBytes(string(b), MaxCaderno))
		if tipo, linha, ok := acharSegredo(t); ok {
			return falha("segredo", fmt.Sprintf("o caderno.txt parece conter um segredo (%s, linha %d): execução descartada", tipo, linha))
		}
		r.caderno = t
	}
	if b, err := os.ReadFile(cursorPath); err == nil {
		c := strings.TrimSpace(string(b))
		switch {
		case len(c) > MaxCursor:
			r.alertas = comDica(r.alertas, "o cursor passou de 4 KB e foi ignorado")
		default:
			if tipo, linha, ok := acharSegredo(c); ok {
				return falha("segredo", fmt.Sprintf("o cursor.json parece conter um segredo (%s, linha %d): execução descartada", tipo, linha))
			}
			r.cursor, r.temCursor = c, true
		}
	}
	if usaClaude(f) { // a coleta vai ao modelo; quem grava a entrega é o analista
		if code != 3 {
			r.coleta = saida
		}
		return r
	}
	if code != 3 {
		if out.cortou {
			saida += "\n\n[saída cortada em 256 KB]\n"
			r.alertas = comDica(r.alertas, "a saída passou de 256 KB e foi cortada")
		}
		path, hash, err := s.gravarEntrega(f.ID, e.ID, saida)
		if err != nil {
			return falha("entrega", "não consegui gravar a entrega: "+err.Error())
		}
		r.path, r.hash = path, hash
	}
	return r
}

func comDica(msg, dica string) string {
	switch {
	case dica == "":
		return msg
	case msg == "":
		return dica
	}
	return msg + ": " + dica
}

// ambienteMinimo é tudo que o script enxerga: nada de credencial nem variável do daemon.
func ambienteMinimo(f Funcionario, e Execucao) []string {
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	}
	lang := os.Getenv("LANG")
	if lang == "" {
		lang = "pt_BR.UTF-8"
	}
	return []string{"PATH=" + path, "HOME=" + os.Getenv("HOME"), "LANG=" + lang, "TZ=" + f.Fuso,
		"PODIUM_FUNCIONARIO_ID=" + f.ID, "PODIUM_FUNCIONARIO_PASTA=" + f.Pasta, "PODIUM_EXECUCAO_ID=" + e.ID}
}

// configDaConta filtra o ambiente de uma conta (EnvConta) por lista permitida: só CLAUDE_CONFIG_DIR passa. Qualquer outra variável que o
// daemon tenha herdado (GH_TOKEN, ANTHROPIC_*, PODIUM_*, tokens) fica de fora.
func configDaConta(env []string) []string {
	var out []string
	for _, e := range env {
		if strings.HasPrefix(e, "CLAUDE_CONFIG_DIR=") {
			out = append(out, e)
		}
	}
	return out
}

func (s *Service) gravarEntrega(funcID, execID, texto string) (path, hash string, err error) {
	dir := filepath.Join(s.o.DataDir, "funcionarios", funcID, "entregas")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	path = filepath.Join(dir, execID+".md")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(texto), 0o600); err != nil {
		return "", "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", "", err
	}
	h := sha256.Sum256([]byte(texto))
	return path, hex.EncodeToString(h[:]), nil
}

// finalizar grava o desfecho: execução, cursor, caderno e falhas seguidas numa transação só; depois pausa (3 falhas) e avisa.
func (s *Service) finalizar(ctx context.Context, f Funcionario, e Execucao, r resultado) {
	// Plano 142: estimativa acima do teto por execução vira pedido de aprovação (não gasta, não conta falha, não pausa).
	if s.tentarPedidoTeto(ctx, f, e, &r) {
		return
	}
	agora := fmtT(s.agora())
	pausou, pausouTeto, nTeto := false, false, 0
	tx, err := s.o.DB.BeginTx(ctx, nil)
	if err == nil {
		defer tx.Rollback()
		var res sql.Result
		res, err = tx.ExecContext(ctx, `UPDATE funcionario_execucao SET estado=?, terminou_em=?, classe_falha=?, motivo=?, entrega_path=?, entrega_hash=?, alertas=?,
			custo_usd=?, tokens_in=?, tokens_out=?, agente_sessao_id=? WHERE id=? AND estado='rodando'`,
			r.estado, agora, r.classe, r.motivo, r.path, r.hash, r.alertas, r.custo, r.tokensIn, r.tokensOut, nulo(r.sessao), e.ID)
		if err == nil {
			if n, _ := res.RowsAffected(); n == 0 {
				return // já terminou por outro caminho (cancelada): não sobrescreve nem conta falha
			}
		}
	}
	if err == nil && len(r.passos) > 0 {
		err = gravarPassosTx(ctx, tx, e.ID, r.passos)
	}
	if err == nil && r.caderno != "" && (r.estado == ExecEntregue || r.estado == ExecSemNovidade) {
		err = s.anotarTx(ctx, tx, f.ID, "execucao", e.ID, r.caderno)
	}
	if err == nil && r.temCursor {
		_, err = tx.ExecContext(ctx, `INSERT INTO funcionario_estado(funcionario_id, cursor, atualizado_em) VALUES (?,?,?)
			ON CONFLICT(funcionario_id) DO UPDATE SET cursor = excluded.cursor, atualizado_em = excluded.atualizado_em`, f.ID, r.cursor, agora)
	}
	if err == nil && e.Gatilho != GatTeste {
		switch r.estado {
		case ExecEntregue, ExecSemNovidade:
			_, err = tx.ExecContext(ctx, `UPDATE funcionario SET falhas_seguidas = 0 WHERE id = ?`, f.ID)
		case ExecTetoEstourado:
			// Teto de gasto não é falha técnica: não entra em falhas_seguidas. Pausa depois de FalhasParaPausar estouros seguidos, com mensagem própria.
			var n int
			n, err = s.tetosSeguidosTx(ctx, tx, f.ID)
			if err == nil && n >= FalhasParaPausar {
				var res sql.Result
				res, err = tx.ExecContext(ctx, `UPDATE funcionario SET estado='pausado', motivo_pausa=?, proxima_execucao=NULL, atualizado_em=? WHERE id = ? AND estado='ativo'`,
					fmt.Sprintf("teto de gasto estourado %d vezes seguidas; a última: %s", n, r.motivo), agora, f.ID)
				if err == nil {
					if k, _ := res.RowsAffected(); k > 0 {
						pausouTeto, nTeto = true, n
					}
				}
			}
		case ExecFalhouTemp, ExecFalhouDef, ExecPrazoEstourado:
			var n int
			var estado string
			if err = tx.QueryRowContext(ctx, `SELECT falhas_seguidas + 1, estado FROM funcionario WHERE id = ?`, f.ID).Scan(&n, &estado); err == nil {
				if n >= FalhasParaPausar && estado == EstadoAtivo {
					pausou = true
					_, err = tx.ExecContext(ctx, `UPDATE funcionario SET falhas_seguidas = ?, estado='pausado', motivo_pausa=?, proxima_execucao=NULL, atualizado_em=? WHERE id = ?`,
						n, fmt.Sprintf("%d falhas seguidas; a última: %s", n, r.motivo), agora, f.ID)
				} else {
					_, err = tx.ExecContext(ctx, `UPDATE funcionario SET falhas_seguidas = ? WHERE id = ?`, n, f.ID)
				}
			}
		}
	}
	if err == nil && (r.estado == ExecEntregue || r.estado == ExecSemNovidade) {
		// Sem proxima_execucao (ex.: execução manual logo depois de reativar), calcula agora; com ela, o ticker é quem a faz andar.
		var atual sql.NullString
		_ = tx.QueryRowContext(ctx, `SELECT proxima_execucao FROM funcionario WHERE id = ?`, f.ID).Scan(&atual)
		if !atual.Valid {
			if cur, e2 := scanFunc(tx.QueryRowContext(ctx, `SELECT `+colsFunc+` FROM funcionario WHERE id = ?`, f.ID)); e2 == nil {
				if p := proxima(cur, s.agora()); p != "" {
					_, err = tx.ExecContext(ctx, `UPDATE funcionario SET proxima_execucao = ? WHERE id = ?`, p, f.ID)
				}
			}
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		// O desfecho não chegou ao banco: o próximo Reconciliar marca a execução como interrompida. Sem segredo no log: só o erro do SQLite.
		fmt.Fprintf(os.Stderr, "funcionario: gravar desfecho da execução %s: %v\n", e.ID, err)
		return
	}
	s.emitir("funcionario.execucao", f.ID, e.ID, r.estado)

	if r.estado == ExecEntregue && e.Gatilho != GatTeste {
		s.dispararEncadeados(ctx, f, e, r.path) // plano 156: "quando A entregar, rodar B"
	}

	switch r.estado {
	case ExecEntregue:
		if r.alertas != "" {
			s.avisar(ctx, f, e.ID, AvisoAlerta, f.Nome+": entrega pronta com alerta — "+r.alertas)
		} else {
			s.avisar(ctx, f, e.ID, AvisoEntregue, f.Nome+": entrega pronta")
		}
	case ExecSemNovidade:
		s.avisar(ctx, f, e.ID, AvisoSemNovidade, f.Nome+": sem novidade")
	case ExecFalhouTemp, ExecFalhouDef, ExecPrazoEstourado:
		s.avisar(ctx, f, e.ID, AvisoFalhou, f.Nome+": a execução falhou — "+r.motivo)
	case ExecTetoEstourado:
		s.avisar(ctx, f, e.ID, AvisoFalhou, f.Nome+": teto de gasto — "+r.motivo)
	case ExecPuladaCota:
		s.avisar(ctx, f, e.ID, AvisoNaoRodou, f.Nome+": não rodou — "+r.motivo)
	}
	if usaClaude(f) && e.Gatilho != GatTeste {
		switch r.pausar {
		case "dia", "mes", ctxGlobal:
			s.pausarPorTeto(ctx, f, e.ID, r.pausar)
		}
		if r.custo > 0 {
			s.aposCusto(ctx, f, e.ID)
		}
	}
	if pausouTeto {
		s.emitir("funcionario.estado", f.ID, "", EstadoPausado)
		s.pedirRetomada(ctx, f.ID, fmt.Sprintf("teto de gasto estourado %d vezes seguidas; a última: %s", nTeto, r.motivo))
		s.avisar(ctx, f, e.ID, AvisoPausado, fmt.Sprintf("%s foi pausado: teto de gasto estourado %d vezes seguidas", f.Nome, nTeto))
	}
	if pausou {
		s.emitir("funcionario.estado", f.ID, "", EstadoPausado)
		s.avisar(ctx, f, e.ID, AvisoPausado, fmt.Sprintf("%s foi pausado depois de %d falhas seguidas", f.Nome, FalhasParaPausar))
	}
}

// tetosSeguidosTx conta, da execução mais recente para trás (testes e pulos de sobreposição/reinício à parte), quantas terminaram em
// teto_estourado até a primeira que não terminou assim. Para em FalhasParaPausar.
func (s *Service) tetosSeguidosTx(ctx context.Context, tx *sql.Tx, funcID string) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT estado FROM funcionario_execucao WHERE funcionario_id = ? AND gatilho != ?
		AND estado NOT IN (?,?,?,?,?,?) ORDER BY COALESCE(iniciou_em, agendada_para) DESC, id DESC LIMIT ?`,
		funcID, GatTeste, ExecRodando, ExecPuladaSobrepos, ExecAdiadaReinicio, ExecAgendada, ExecCancelada, ExecAguardando, FalhasParaPausar)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var est string
		if err := rows.Scan(&est); err != nil {
			return 0, err
		}
		if est != ExecTetoEstourado {
			break
		}
		n++
	}
	return n, rows.Err()
}

// avisar chama Options.Avisar conforme a preferência do funcionário; falha do aviso só marca aviso_falhou (nunca muda o estado).
func (s *Service) avisar(ctx context.Context, f Funcionario, execID, tipo, texto string) {
	if s.o.Avisar == nil || f.Aviso == "nunca" {
		return
	}
	if f.Aviso == "so_alerta" && (tipo == AvisoEntregue || tipo == AvisoSemNovidade) {
		return
	}
	actx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.o.Avisar(actx, Aviso{FuncionarioID: f.ID, Nome: f.Nome, ExecucaoID: execID, Tipo: tipo, Texto: texto}); err != nil {
		_, _ = s.o.DB.ExecContext(ctx, `UPDATE funcionario_execucao SET aviso_falhou = 1 WHERE id = ?`, execID)
	}
}
