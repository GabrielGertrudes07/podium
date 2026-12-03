// Package codex lê o arquivo de sessão ("rollout") do Codex, só para leitura, e o traduz em eventos
// da máquina de estados. Nada aqui lê a tela.
package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

type line struct {
	Type    string `json:"type"`
	Payload struct {
		Type string `json:"type"`
		Name string `json:"name"`
		ID   string `json:"id"`
		Cwd  string `json:"cwd"`
	} `json:"payload"`
}

// Translate converte uma linha do rollout em evento. ok=false: a linha não muda o status.
// Provado em 0.171.0: event_msg task_started / task_complete / turn_aborted e response_item de
// chamada de ferramenta. Aprovação de comando e agente em segundo plano NÃO têm evento provado no
// arquivo: ficam fora, nunca inferidos da tela.
func Translate(raw []byte) (status.Event, bool) {
	var l line
	if json.Unmarshal(raw, &l) != nil {
		return status.Event{}, false
	}
	switch l.Type {
	case "event_msg":
		switch l.Payload.Type {
		case "task_started":
			return status.Event{Kind: status.UserPrompt}, true
		case "task_complete", "turn_aborted":
			return status.Event{Kind: status.Stop}, true
		}
	case "response_item":
		switch l.Payload.Type {
		case "function_call", "custom_tool_call":
			return status.Event{Kind: status.PreTool, Tool: l.Payload.Name}, true
		case "function_call_output", "custom_tool_call_output":
			return status.Event{Kind: status.PostTool}, true
		}
	}
	return status.Event{}, false
}

// Options diz o que seguir.
type Options struct {
	Home    string        // CODEX_HOME (padrão ~/.codex)
	Folder  string        // pasta da sessão: casa com session_meta.cwd
	KnownID string        // id da conversa (resume): vazio = descobrir pelo arquivo novo
	Since   time.Time     // só arquivos criados/alterados a partir daqui (sessão nova)
	Poll    time.Duration // intervalo de leitura (padrão 250 ms)
}

var (
	claimMu sync.Mutex
	claimed = map[string]bool{} // arquivos já seguidos por alguma sessão
)

func claim(path string) bool {
	claimMu.Lock()
	defer claimMu.Unlock()
	if claimed[path] {
		return false
	}
	claimed[path] = true
	return true
}

func release(path string) {
	claimMu.Lock()
	delete(claimed, path)
	claimMu.Unlock()
}

func sameDir(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}

func home(h string) string {
	if h != "" {
		return h
	}
	d, _ := os.UserHomeDir()
	return filepath.Join(d, ".codex")
}

// find acha o rollout da sessão. Retorna o caminho, o id da conversa e o deslocamento inicial.
func find(o Options) (path, id string, off int64, ok bool) {
	root := filepath.Join(home(o.Home), "sessions")
	if o.KnownID != "" {
		m, _ := filepath.Glob(filepath.Join(root, "*", "*", "*", "rollout-*-"+o.KnownID+".jsonl"))
		for _, p := range m {
			if fi, err := os.Stat(p); err == nil && claim(p) {
				return p, o.KnownID, fi.Size(), true // resume: o que já está no arquivo é histórico
			}
		}
		return "", "", 0, false
	}
	m, _ := filepath.Glob(filepath.Join(root, "*", "*", "*", "rollout-*.jsonl"))
	var best string
	var bestID string
	var bestMod time.Time
	for _, p := range m {
		fi, err := os.Stat(p)
		if err != nil || fi.ModTime().Before(o.Since) {
			continue
		}
		meta, ok := readMeta(p)
		if !ok || !sameDir(meta.Payload.Cwd, o.Folder) {
			continue
		}
		claimMu.Lock()
		taken := claimed[p]
		claimMu.Unlock()
		if taken {
			continue
		}
		// o mais antigo ainda livre dentre os novos: sessões criadas em sequência na mesma pasta
		// pegam um arquivo cada, na ordem de criação
		if best == "" || fi.ModTime().Before(bestMod) {
			best, bestID, bestMod = p, meta.Payload.ID, fi.ModTime()
		}
	}
	if best != "" && claim(best) {
		return best, bestID, 0, true
	}
	return "", "", 0, false
}

func readMeta(p string) (line, bool) {
	f, err := os.Open(p)
	if err != nil {
		return line{}, false
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	b, err := r.ReadBytes('\n')
	if err != nil && len(b) == 0 {
		return line{}, false
	}
	var l line
	if json.Unmarshal(b, &l) != nil || l.Type != "session_meta" || l.Payload.ID == "" {
		return line{}, false
	}
	return l, true
}

// Follow segue o rollout até ctx acabar. onID recebe o id da conversa (uma vez, ao achar o arquivo);
// sink recebe os eventos traduzidos, na ordem do arquivo. Bloqueia: rode em goroutine.
func Follow(ctx context.Context, o Options, sink func(status.Event), onID func(string)) {
	poll := o.Poll
	if poll <= 0 {
		poll = 250 * time.Millisecond
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	var path string
	var off int64
	for path == "" {
		var id string
		var ok bool
		if path, id, off, ok = find(o); ok {
			if onID != nil {
				onID(id)
			}
			break
		}
		path = ""
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
	defer release(path)
	// Plano 249: sem mudança o intervalo cresce (poll → 2 s); qualquer linha nova volta ao poll.
	espera := poll
	timer := time.NewTimer(espera)
	defer timer.Stop()
	for {
		novo := drain(path, off, sink)
		espera = proximoIntervalo(espera, poll, novo != off)
		off = novo
		timer.Reset(espera)
		select {
		case <-ctx.Done():
			return // não entrega o que sobrou depois do fim do processo
		case <-timer.C:
		}
	}
}

// intervaloMaxRollout é o teto do backoff do poll do rollout (sessão parada acorda ≤ 1×/2 s).
const intervaloMaxRollout = 2 * time.Second

// proximoIntervalo: com mudança volta a base; sem mudança dobra até intervaloMaxRollout.
func proximoIntervalo(atual, base time.Duration, mudou bool) time.Duration {
	if mudou {
		return base
	}
	n := atual * 2
	if n > intervaloMaxRollout {
		n = intervaloMaxRollout
	}
	if n < base {
		n = base
	}
	return n
}

// drain lê as linhas completas a partir de off e devolve o novo deslocamento (linha parcial fica para depois).
func drain(path string, off int64, sink func(status.Event)) int64 {
	f, err := os.Open(path)
	if err != nil {
		return off
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return off
	}
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		b, err := r.ReadBytes('\n')
		if err != nil || !strings.HasSuffix(string(b), "\n") {
			return off // fim do arquivo ou linha ainda incompleta
		}
		off += int64(len(b))
		if sink == nil {
			continue
		}
		if e, ok := Translate(b); ok {
			sink(e)
		}
	}
}
