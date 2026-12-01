package session

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Plano 62: tarefa de segundo plano pendente. O agente roda o preflight com `run_in_background` (ou arma um
// Monitor) e encerra o turno esperando o aviso; para o dono isso é "esperando segundo plano", não "parada".
// A detecção vem SÓ do arquivo de sessão do Claude (jsonl), nunca da tela:
//
//	assistant  tool_use Bash com input.run_in_background=true, ou tool_use Monitor     → tarefa pendente
//	user       tool_result da tarefa sem backgroundTaskId/taskId (falhou ao iniciar)   → descarta
//	queue-op   <task-notification> com o tool-use-id (ou o task-id) da tarefa           → terminou (completed,
//	           failed, killed, stopped, stream ended, Monitor expirado), salvo "Monitor event:" (o Monitor segue vivo)
//	assistant  tool_use TaskStop {task_id}                                             → descarta

// maxBgLabel limita o texto do que se espera (aparece na tela).
const maxBgLabel = 60

// bgTask é uma tarefa de fundo ainda sem notificação de fim.
type bgTask struct {
	ToolUseID string
	TaskID    string
	Kind      string // "Bash" | "Monitor"
	Label     string
}

// bgState é o estado puro do detector: alimentado linha a linha do jsonl.
type bgState struct {
	pend  map[string]*bgTask // por tool_use id
	ended map[string]bool    // task-ids cujo fim chegou antes de o tool_result dizer qual é o id (corrida)
}

func newBgState() *bgState { return &bgState{pend: map[string]*bgTask{}, ended: map[string]bool{}} }

var reTagNotif = func(tag string) *regexp.Regexp {
	return regexp.MustCompile(`<` + tag + `>\s*([^<]*?)\s*</` + tag + `>`)
}

var (
	reNotifToolUse = reTagNotif("tool-use-id")
	reNotifTask    = reTagNotif("task-id")
	reNotifSummary = reTagNotif("summary")
	reNotifEvent   = reTagNotif("event")
)

// monitorExpirou diz se o aviso é o de expiração do Monitor: o claude o entrega como "Monitor event:" (igual
// aos eventos comuns), mas com o texto "[Monitor expired after ...", sem <tool-use-id>, e depois dele o
// Monitor não existe mais (jsonl real de 30/11, plano 98).
func monitorExpirou(txt string) bool {
	m := reNotifEvent.FindStringSubmatch(txt)
	return m != nil && strings.HasPrefix(m[1], "[Monitor expired")
}

// feed aplica uma linha do jsonl. Linha que não interessa (a maioria) é ignorada sem erro.
func (s *bgState) feed(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' {
		return
	}
	if !bytes.Contains(line, []byte("tool_use")) && !bytes.Contains(line, []byte("tool_result")) && !bytes.Contains(line, []byte("task-notification")) {
		return // atalho: a imensa maioria das linhas (anexos, snapshots) não tem nada disso
	}
	var o struct {
		Type    string `json:"type"`
		Content string `json:"content"` // queue-operation
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		ToolUseResult json.RawMessage `json:"toolUseResult"`
	}
	if json.Unmarshal(line, &o) != nil {
		return
	}
	if o.Type == "queue-operation" {
		s.notif(o.Content)
		return
	}
	var texto string
	if json.Unmarshal(o.Message.Content, &texto) == nil {
		if o.Type == "user" {
			s.notif(texto) // a notificação entregue como mensagem do usuário
		}
		return
	}
	var blocks []struct {
		Type      string          `json:"type"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Input     json.RawMessage `json:"input"`
		ToolUseID string          `json:"tool_use_id"`
		IsError   bool            `json:"is_error"`
		Text      string          `json:"text"`
	}
	if json.Unmarshal(o.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch {
		case o.Type == "assistant" && b.Type == "tool_use":
			s.toolUse(b.ID, b.Name, b.Input)
		case o.Type == "user" && b.Type == "tool_result":
			s.toolResult(b.ToolUseID, b.IsError, o.ToolUseResult)
		case o.Type == "user" && b.Type == "text":
			s.notif(b.Text)
		}
	}
}

func (s *bgState) toolUse(id, name string, raw json.RawMessage) {
	var in struct {
		Command     string `json:"command"`
		Description string `json:"description"`
		Background  any    `json:"run_in_background"`
		TaskID      string `json:"task_id"`
	}
	_ = json.Unmarshal(raw, &in)
	switch name {
	case "Bash":
		// o valor chega como true (ou "true", em alguns relatos de ferramenta)
		if b, ok := in.Background.(bool); !(ok && b) && in.Background != "true" {
			return
		}
		s.pend[id] = &bgTask{ToolUseID: id, Kind: "Bash", Label: rotuloBg(in.Description, in.Command)}
	case "Monitor":
		s.pend[id] = &bgTask{ToolUseID: id, Kind: "Monitor", Label: rotuloBg(in.Description, in.Command)}
	case "TaskStop":
		if in.TaskID == "" {
			return
		}
		for k, t := range s.pend {
			if t.TaskID == in.TaskID {
				delete(s.pend, k)
			}
		}
	}
}

func (s *bgState) toolResult(id string, isErr bool, top json.RawMessage) {
	t := s.pend[id]
	if t == nil {
		return
	}
	var r struct {
		BackgroundTaskID string `json:"backgroundTaskId"`
		TaskID           string `json:"taskId"`
	}
	// toolUseResult vem como objeto; quando a ferramenta falha vem texto (não decodifica: sem id)
	_ = json.Unmarshal(top, &r)
	id2 := r.BackgroundTaskID
	if id2 == "" {
		id2 = r.TaskID
	}
	if isErr || id2 == "" || s.ended[id2] {
		delete(s.pend, id) // não chegou a iniciar (ou o fim já chegou antes): nada a esperar
		return
	}
	t.TaskID = id2
}

// notif trata o texto de uma <task-notification>: a tarefa terminou. Exceção: "Monitor event:", que é um
// evento do Monitor que continua vivo, salvo o aviso de expiração (o Monitor acabou). O aviso pode vir só
// com o task-id (expiração) ou só com o tool-use-id; um id desconhecido (tarefa de antes do resume) não cria
// nada, só fica anotado para o caso de o tool_result chegar depois.
func (s *bgState) notif(txt string) {
	if !strings.Contains(txt, "<task-notification>") {
		return
	}
	tu := reNotifToolUse.FindStringSubmatch(txt)
	tk := reNotifTask.FindStringSubmatch(txt)
	if tu == nil && tk == nil {
		return
	}
	if sm := reNotifSummary.FindStringSubmatch(txt); sm != nil && strings.HasPrefix(sm[1], "Monitor event:") && !monitorExpirou(txt) {
		return
	}
	if tu != nil {
		delete(s.pend, tu[1])
	}
	if tk != nil {
		for k, t := range s.pend {
			if t.TaskID == tk[1] {
				delete(s.pend, k)
			}
		}
		if len(s.ended) < 1024 { // teto: conversa enorme não faz o mapa crescer sem fim
			s.ended[tk[1]] = true
		}
	}
}

// pendentes devolve as tarefas pendentes em ordem estável.
func (s *bgState) pendentes() []bgTask {
	out := make([]bgTask, 0, len(s.pend))
	for _, t := range s.pend {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ToolUseID < out[j].ToolUseID })
	return out
}

// rotuloBg é o texto curto do que se espera: a descrição que o agente deu; sem ela, o começo do comando.
// Segredos são mascarados; nunca passa de maxBgLabel runas.
func rotuloBg(desc, cmd string) string {
	t := strings.TrimSpace(desc)
	if t == "" {
		t = strings.TrimSpace(cmd)
	}
	t = strings.Join(strings.Fields(MaskSecrets(t)), " ")
	if utf8.RuneCountInString(t) > maxBgLabel {
		r := []rune(t)
		t = string(r[:maxBgLabel-1]) + "…"
	}
	return t
}

// bgTracker lê o jsonl da conversa de forma incremental (só o que foi anexado desde a última leitura). O
// começo é o tamanho do arquivo quando o processo subiu: tarefas de um processo anterior morreram com ele.
type bgTracker struct {
	mu      sync.Mutex
	path    func() string
	off     int64
	baseOK  bool
	partial []byte
	st      *bgState
}

func newBgTracker(path func() string) *bgTracker {
	t := &bgTracker{path: path, st: newBgState()}
	if p := path(); p != "" {
		if fi, err := os.Stat(p); err == nil {
			t.off, t.baseOK = fi.Size(), true
		}
	}
	return t
}

// Refresh lê o que foi anexado ao jsonl e devolve as tarefas ainda pendentes.
func (t *bgTracker) Refresh() []bgTask {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.path()
	if p == "" {
		return t.st.pendentes()
	}
	f, err := os.Open(p)
	if err != nil {
		return t.st.pendentes()
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return t.st.pendentes()
	}
	if fi.Size() < t.off { // arquivo trocado/truncado: recomeça
		t.off, t.partial = 0, nil
	}
	if _, err := f.Seek(t.off, io.SeekStart); err != nil {
		return t.st.pendentes()
	}
	buf, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil && len(buf) == 0 {
		return t.st.pendentes()
	}
	t.off += int64(len(buf))
	data := append(t.partial, buf...)
	t.partial = nil
	for {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		t.st.feed(data[:i])
		data = data[i+1:]
	}
	t.partial = append([]byte(nil), data...) // linha ainda sem \n: espera o resto
	return t.st.pendentes()
}

// Pendentes devolve o que a última leitura achou, sem reler o arquivo.
func (t *bgTracker) Pendentes() []bgTask {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.st.pendentes()
}

// rotuloEspera junta os rótulos para a tela: "preflight" ou "preflight +2".
func rotuloEspera(ts []bgTask) string {
	if len(ts) == 0 {
		return ""
	}
	r := ts[0].Label
	if r == "" {
		r = ts[0].Kind
	}
	if len(ts) > 1 {
		r += " +" + strconv.Itoa(len(ts)-1)
	}
	return r
}
