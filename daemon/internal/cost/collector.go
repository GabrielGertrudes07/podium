package cost

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Collector lê as transcrições (somente leitura) e grava o uso por mensagem no mesa.db.
// Incremental por offset de arquivo e idempotente: o id da mensagem é a chave, reler não duplica.
type Collector struct {
	Store  *Store
	Prices *Prices
	// ClaudeRoots são pastas "projects" do Claude (a busca é recursiva por *.jsonl, inclusive subagentes).
	ClaudeRoots []string
	// CodexRoots são pastas "sessions" do Codex (rollout-*.jsonl).
	CodexRoots []string
	// RootsFn, se definida, devolve as pastas a cada passada (plano 53: contas cadastradas depois de o daemon subir
	// passam a ser lidas sem reiniciar) e vale no lugar de ClaudeRoots e CodexRoots.
	RootsFn func() (claude, codex []string)
	// AccountRootsFn (plano 66) devolve, por id de conta cadastrada, as pastas de transcrição dela (<claude_config_dir>/projects,
	// <codex_home>/sessions). É a fonte da conta de cada arquivo: lida a cada passada, então cadastrar, renomear ou remover
	// conta recalcula o histórico sem reler nada. Nil = sem atribuição por pasta (o vínculo do Podium segue valendo).
	AccountRootsFn func() map[string][]string

	// FullEvery (plano 244) é de quanto em quanto tempo uma passada ignora o cache de stat e confere todos os arquivos
	// (rede de segurança contra arquivo reescrito com mesmo tamanho e mtime). Zero = 6 h.
	FullEvery time.Duration
	// Now é o relógio (teste); nil = time.Now.
	Now func() time.Time

	acct []acctRoot // mapa desta passada (mais específica primeiro)

	// Plano 244: (mtime, size, inode, conta) de cada arquivo já conferido. Passada sem mudança não abre nem consulta o banco.
	seen     map[string]statKey
	lastFull time.Time
	fullNow  bool // true na passada completa de segurança
	// Opens conta arquivos abertos para leitura (teste e medição).
	Opens int
}

type statKey struct {
	mtime   int64
	size    int64
	ino     uint64
	account string
}

// Result resume uma passada do coletor.
type Result struct {
	Files    int      // arquivos com conteúdo novo
	Added    int      // mensagens novas (ou promovidas de origem monitor)
	Skipped  int      // linhas corrompidas puladas e registradas
	Touched  []string // session_ref com mensagens novas (para cost.updated)
	Unpriced map[string]int
}

// Roots junta as pastas de transcrições: os padrões do usuário (~/.claude/projects, ~/.codex/sessions) mais as
// das contas cadastradas (<claude_config_dir>/projects, <codex_home>/sessions). Só entra pasta que existe, e sem
// duplicar: o caminho é resolvido com EvalSymlinks (duas contas apontando para a mesma pasta leem uma vez só).
func Roots(home string, claudeExtra, codexExtra []string) (claude, codex []string) {
	return uniqDirs(append([]string{filepath.Join(home, ".claude", "projects")}, claudeExtra...)),
		uniqDirs(append([]string{filepath.Join(home, ".codex", "sessions")}, codexExtra...))
}

func uniqDirs(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range in {
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			continue
		}
		rp, err := filepath.EvalSymlinks(p)
		if err != nil {
			rp = p
		}
		if !seen[rp] {
			seen[rp] = true
			out = append(out, rp)
		}
	}
	return out
}

// Run faz uma passada completa. Erro de um arquivo não impede os demais (o primeiro erro é devolvido).
func (c *Collector) Run() (Result, error) {
	res := Result{Unpriced: map[string]int{}}
	touched := map[string]bool{}
	var firstErr error
	note := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	claudeRoots, codexRoots := c.ClaudeRoots, c.CodexRoots
	if c.RootsFn != nil {
		claudeRoots, codexRoots = c.RootsFn()
	}
	note(c.syncAccounts())
	c.beginPass()
	for _, root := range claudeRoots {
		note(walkJSONL(root, func(p string) bool { return true }, func(p string) {
			note(c.ingest(p, "claude", &res, touched))
		}))
	}
	for _, root := range codexRoots {
		note(walkJSONL(root, func(p string) bool { return strings.HasPrefix(filepath.Base(p), "rollout-") }, func(p string) {
			note(c.ingest(p, "codex", &res, touched))
		}))
	}
	for ref := range touched {
		res.Touched = append(res.Touched, ref)
	}
	return res, firstErr
}

func (c *Collector) beginPass() {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	every := c.FullEvery
	if every <= 0 {
		every = 6 * time.Hour
	}
	c.fullNow = c.seen == nil || now().Sub(c.lastFull) >= every
	if c.fullNow {
		c.seen = map[string]statKey{}
		c.lastFull = now()
	}
}

func walkJSONL(root string, accept func(string) bool, fn func(string)) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return nil // pasta ilegível: pula, não derruba a passada
		}
		if !d.IsDir() && strings.HasSuffix(p, ".jsonl") && accept(p) {
			fn(p)
		}
		return nil
	})
}

type fileState struct {
	offset     int64
	sessionRef string
	model      string
	cwd        string
}

type msgRow struct {
	id, uuid, agent, ref, ts, cwd, model string
	u                                    Usage
	sidechain                            bool
}

func (c *Collector) ingest(path, agent string, res *Result, touched map[string]bool) error {
	st, err := os.Stat(path)
	if err != nil {
		return nil // sumiu entre a listagem e a leitura
	}
	account := c.accountOf(path)
	key := statKey{mtime: st.ModTime().UnixNano(), size: st.Size(), ino: inodeOf(st), account: account}
	if !c.fullNow && c.seen[path] == key {
		return nil // nada mudou desde a última conferência
	}
	var fsx fileState
	var sref, mdl, cwd sql.NullString
	var head sql.NullString
	err = c.Store.DB.QueryRow(`SELECT offset, session_ref, model, cwd, head FROM cost_file WHERE path=?`, path).Scan(&fsx.offset, &sref, &mdl, &cwd, &head)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	fsx.sessionRef, fsx.model, fsx.cwd = sref.String, mdl.String, cwd.String
	size := st.Size()
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	c.Opens++
	defer f.Close()
	// Arquivo reescrito: ficou menor ou os primeiros bytes (já lidos) mudaram. Relê do começo; o id da mensagem
	// evita duplicar.
	if fsx.offset > size || (fsx.offset > 0 && head.Valid && head.String != headHash(f, fsx.offset)) {
		fsx = fileState{}
	}
	if fsx.offset == size {
		c.seen[path] = key
		return nil
	}
	if _, err := f.Seek(fsx.offset, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(f, 256<<10)

	tx, err := c.Store.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A mesma mensagem pode aparecer em várias linhas (um bloco por linha) e em mais de uma transcrição (sessão
	// bifurcada copia o histórico, às vezes com uso zerado ou parcial). A chave é a mensagem e vale a versão com
	// MAIS tokens, seja qual for a ordem de leitura.
	ins, err := tx.Prepare(`INSERT INTO cost_message(id,agent,session_ref,ts,cwd,model,tokens_in,tokens_out,cache_read,cache_write_5m,cache_write_1h,cost_usd,priced,sidechain,origin,src)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,'transcript',?)
		ON CONFLICT(id) DO UPDATE SET agent=excluded.agent, session_ref=excluded.session_ref, ts=excluded.ts, cwd=excluded.cwd,
		  model=excluded.model, tokens_in=excluded.tokens_in, tokens_out=excluded.tokens_out, cache_read=excluded.cache_read,
		  cache_write_5m=excluded.cache_write_5m, cache_write_1h=excluded.cache_write_1h, cost_usd=excluded.cost_usd,
		  priced=excluded.priced, sidechain=excluded.sidechain, src=COALESCE(cost_message.src, excluded.src)
		WHERE (excluded.tokens_in+excluded.tokens_out+excluded.cache_read+excluded.cache_write_5m+excluded.cache_write_1h) > (cost_message.tokens_in+cost_message.tokens_out+cost_message.cache_read+cost_message.cache_write_5m+cost_message.cache_write_1h)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	// A origem (arquivo) é gravada uma vez, na primeira transcrição que trouxe a mensagem. Preenche também a mensagem que
	// já existia sem origem (base anterior ao plano 66) quando a releitura traz os mesmos tokens e o upsert acima não a toca.
	setSrc, err := tx.Prepare(`UPDATE cost_message SET src=? WHERE id=? AND src IS NULL`)
	if err != nil {
		return err
	}
	defer setSrc.Close()
	// Linha importada do monitor (id "mon:<uuid>", sem divisão 5m/1h): quando a transcrição ainda existe, a
	// mensagem verdadeira a substitui; se a transcrição trouxer MENOS (cópia zerada), o valor do monitor fica.
	monTot, err := tx.Prepare(`SELECT m.id, m.tokens_in+m.tokens_out+m.cache_read+m.cache_write_5m+m.cache_write_1h
		FROM cost_alias a JOIN cost_message m ON m.id=a.id WHERE a.uuid=? AND m.origin='monitor'`)
	if err != nil {
		return err
	}
	defer monTot.Close()
	aliasIns, err := tx.Prepare(`INSERT OR IGNORE INTO cost_alias(uuid,id) VALUES (?,?)`)
	if err != nil {
		return err
	}
	defer aliasIns.Close()
	monDel, err := tx.Prepare(`DELETE FROM cost_message WHERE id=?`)
	if err != nil {
		return err
	}
	defer monDel.Close()
	skip, err := tx.Prepare(`INSERT OR IGNORE INTO cost_skip(path,offset,reason,at) VALUES (?,?,?,?)`)
	if err != nil {
		return err
	}
	defer skip.Close()

	nm := newNames(c.Store.DB, path, agent)
	off := fsx.offset
	added := 0
	for {
		line, rerr := r.ReadBytes('\n')
		if len(line) == 0 || line[len(line)-1] != '\n' {
			break // linha incompleta (ainda sendo escrita): lê no próximo ciclo
		}
		lineOff := off
		off += int64(len(line))
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if line[0] != '{' || line[len(line)-1] != '}' {
			if _, err := skip.Exec(path, lineOff, "linha truncada ou fora do formato", nowUTC()); err != nil {
				return err
			}
			res.Skipped++
			continue
		}
		var row *msgRow
		var bad string
		if agent == "claude" {
			nm.scanClaude(line)
			row, bad = parseClaudeLine(line)
		} else {
			row, bad = parseCodexLine(line, &fsx)
			nm.scanCodex(line, fsx.sessionRef)
		}
		if bad != "" {
			if _, err := skip.Exec(path, lineOff, bad, nowUTC()); err != nil {
				return err
			}
			res.Skipped++
			continue
		}
		if row == nil {
			continue
		}
		if row.model == "<synthetic>" || row.model == "" {
			continue // mensagem sintética do cliente: sem chamada ao modelo
		}
		total := row.u.In + row.u.Out + row.u.CacheRead + row.u.CacheWrite5m + row.u.CacheWrite1h
		if total == 0 {
			continue // sem uso (cópia zerada): não há o que contar
		}
		if row.uuid != "" {
			var mid string
			var mt int64
			switch err := monTot.QueryRow(row.uuid).Scan(&mid, &mt); {
			case err == nil && mt > total:
				continue // o monitor tinha mais: mantém o valor importado
			case err == nil:
				if _, err := monDel.Exec(mid); err != nil {
					return err
				}
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
		}
		usd, priced := c.Prices.Cost(row.model, row.u)
		if !priced {
			res.Unpriced[row.model]++
		}
		pr := 0
		if priced {
			pr = 1
		}
		sc := 0
		if row.sidechain {
			sc = 1
		}
		cur, err := ins.Exec(row.id, row.agent, row.ref, row.ts, row.cwd, row.model, row.u.In, row.u.Out, row.u.CacheRead,
			row.u.CacheWrite5m, row.u.CacheWrite1h, usd, pr, sc, path)
		if err != nil {
			return err
		}
		if _, err := setSrc.Exec(path, row.id); err != nil {
			return err
		}
		if n, _ := cur.RowsAffected(); n > 0 {
			added++
			touched[row.ref] = true
		}
		// Todo uuid visto numa transcrição aponta para a mensagem: se o import do monitor rodar DEPOIS (ou de novo),
		// ele reconhece a linha por aqui, mesmo que o monitor a tenha visto em outra sessão (bifurcada).
		if row.uuid != "" {
			if _, err := aliasIns.Exec(row.uuid, row.id); err != nil {
				return err
			}
		}
		if rerr != nil {
			break
		}
	}
	if err := nm.flush(tx); err != nil {
		return err
	}
	acc := sql.NullString{String: account, Valid: account != ""}
	if _, err := tx.Exec(`INSERT INTO cost_file(path,agent,offset,session_ref,model,cwd,updated_at,head,account) VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(path) DO UPDATE SET offset=excluded.offset, session_ref=excluded.session_ref, model=excluded.model, cwd=excluded.cwd, updated_at=excluded.updated_at, head=excluded.head, account=excluded.account`,
		path, agent, off, fsx.sessionRef, fsx.model, fsx.cwd, nowUTC(), headHash(f, off), acc); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	c.seen[path] = key
	if added > 0 || off != fsx.offset {
		res.Files++
	}
	res.Added += added
	return nil
}

type claudeLine struct {
	Type        string `json:"type"`
	UUID        string `json:"uuid"`
	RequestID   string `json:"requestId"`
	SessionID   string `json:"sessionId"`
	Timestamp   string `json:"timestamp"`
	Cwd         string `json:"cwd"`
	IsSidechain bool   `json:"isSidechain"`
	Message     *struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *struct {
			InputTokens   int64 `json:"input_tokens"`
			OutputTokens  int64 `json:"output_tokens"`
			CacheRead     int64 `json:"cache_read_input_tokens"`
			CacheCreation int64 `json:"cache_creation_input_tokens"`
			CC            *struct {
				H1 int64 `json:"ephemeral_1h_input_tokens"`
				M5 int64 `json:"ephemeral_5m_input_tokens"`
			} `json:"cache_creation"`
		} `json:"usage"`
	} `json:"message"`
}

var markUsage = []byte(`"usage"`)

// parseClaudeLine devolve (nil,"") para linhas que não são uso, e (nil,motivo) para linha corrompida.
func parseClaudeLine(line []byte) (*msgRow, string) {
	if !bytes.Contains(line, markUsage) {
		return nil, ""
	}
	var d claudeLine
	if err := json.Unmarshal(line, &d); err != nil {
		return nil, "JSON inválido"
	}
	if d.Type != "assistant" || d.Message == nil || d.Message.Usage == nil || d.UUID == "" {
		return nil, ""
	}
	ts, ok := normTS(d.Timestamp)
	if !ok {
		return nil, "carimbo de tempo inválido"
	}
	u := d.Message.Usage
	w5, w1 := u.CacheCreation, int64(0)
	if u.CC != nil {
		w5, w1 = u.CC.M5, u.CC.H1
	}
	// O Claude grava UMA LINHA POR BLOCO de conteúdo (uuid diferente) com o mesmo message.id, o mesmo requestId e o
	// mesmo uso. A mensagem de verdade é (message.id, requestId); sem isso o custo dobra.
	id := "u:" + d.UUID
	if d.Message.ID != "" {
		id = "m:" + d.Message.ID + ":" + d.RequestID
	}
	return &msgRow{id: id, uuid: d.UUID, agent: "claude", ref: d.SessionID, ts: ts, cwd: d.Cwd, model: d.Message.Model,
		u: Usage{In: u.InputTokens, Out: u.OutputTokens, CacheRead: u.CacheRead, CacheWrite5m: w5, CacheWrite1h: w1}, sidechain: d.IsSidechain}, ""
}

type codexLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexUsage struct {
	Input      int64 `json:"input_tokens"`
	Cached     int64 `json:"cached_input_tokens"`
	CacheWrite int64 `json:"cache_write_input_tokens"`
	Output     int64 `json:"output_tokens"`
}

// parseCodexLine atualiza o estado do arquivo (sessão, modelo, pasta) e devolve uso por resposta.
// No Codex, input_tokens inclui os tokens em cache: separamos para ficar igual ao Claude.
func parseCodexLine(line []byte, st *fileState) (*msgRow, string) {
	var l codexLine
	if err := json.Unmarshal(line, &l); err != nil {
		return nil, "JSON inválido"
	}
	switch l.Type {
	case "session_meta":
		var p struct {
			ID  string `json:"id"`
			Cwd string `json:"cwd"`
		}
		if json.Unmarshal(l.Payload, &p) == nil {
			if p.ID != "" {
				st.sessionRef = p.ID
			}
			if st.cwd == "" {
				st.cwd = p.Cwd
			}
		}
	case "turn_context":
		var p struct {
			Model string `json:"model"`
			Cwd   string `json:"cwd"`
		}
		if json.Unmarshal(l.Payload, &p) == nil {
			if p.Model != "" {
				st.model = p.Model
			}
			if p.Cwd != "" {
				st.cwd = p.Cwd
			}
		}
	case "token_usage_record":
		var p struct {
			SessionID  string     `json:"session_id"`
			ResponseID string     `json:"response_id"`
			Usage      codexUsage `json:"usage"`
		}
		if err := json.Unmarshal(l.Payload, &p); err != nil {
			return nil, "JSON inválido"
		}
		if p.ResponseID == "" {
			return nil, ""
		}
		ts, ok := normTS(l.Timestamp)
		if !ok {
			return nil, "carimbo de tempo inválido"
		}
		ref := st.sessionRef
		if ref == "" {
			ref = p.SessionID
		}
		in := p.Usage.Input - p.Usage.Cached - p.Usage.CacheWrite
		if in < 0 {
			in = 0
		}
		model := st.model
		if model == "" {
			model = "desconhecido" // uso antes de qualquer turn_context: guarda sem preço em vez de perder
		}
		return &msgRow{id: "codex:" + p.ResponseID, agent: "codex", ref: ref, ts: ts, cwd: st.cwd, model: model,
			u: Usage{In: in, Out: p.Usage.Output, CacheRead: p.Usage.Cached, CacheWrite5m: p.Usage.CacheWrite}}, ""
	}
	return nil, ""
}

// headHash é o SHA-256 dos primeiros min(n,256) bytes do arquivo ("" se não der para ler). Serve para notar que um
// arquivo foi reescrito por cima mesmo ficando maior que o offset salvo.
func headHash(f *os.File, n int64) string {
	if n > 256 {
		n = 256
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, 0); err != nil {
		return ""
	}
	h := sha256.Sum256(buf)
	return hex.EncodeToString(h[:])
}
