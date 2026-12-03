package funcionario

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Plano 139: passos da execução (trace). O leitor roda `claude -p --output-format stream-json --verbose`; cada chamada de ferramenta
// (tool_use) vira uma linha em funcionario_execucao_passo, com a duração entre o pedido e o retorno (tool_result) medida pelo instante em
// que cada linha do stream chegou ao daemon. O resumo é curto e mascarado: nunca o conteúdo bruto da ferramenta.
//
// Risco do plano: o formato de saída do claude pode mudar. O parse do result final é o mesmo de antes; se o stream não trouxer um evento
// result mas a saída inteira for o JSON único do formato antigo, vale esse JSON e o MOTIVO fica registrado como passo do tipo "aviso"
// (o fallback nunca é silencioso). Falha ao extrair passos nunca derruba a entrega.

const (
	PassoFerramenta = "ferramenta"
	PassoAviso      = "aviso"

	maxLinhaStream    = 32 << 20 // linha em memória até ser encolhida (retorno de ferramenta com página inteira); acima disso é descartada
	maxBytesStream    = 16 << 20 // total retido das linhas que não são o result
	encolherLinhaAcim = 16 << 10 // linhas maiores (páginas lidas, textos longos) são encolhidas na chegada
	maxResumoPasso    = 200
	maxErroPasso      = 200

	erroPassoPendente = "execução encerrada antes do retorno da ferramenta"
	avisoSemStream    = "a saída do claude não trouxe o evento result do stream-json; usei o JSON único do formato antigo (fallback): confira se o formato de saída do claude mudou"
)

// Passo é uma chamada de ferramenta (ou um aviso de fallback) de uma execução.
type Passo struct {
	Ordem     int
	Tipo      string
	Nome      string
	Resumo    string
	IniciouEm time.Time
	DuracaoMS int64
	CustoUSD  float64
	Erro      string
}

// linhaStream é uma linha do stdout do claude com o instante em que chegou.
type linhaStream struct {
	t time.Time
	b []byte
}

// capturaStream recebe o stdout do claude (io.Writer, sem nunca bloquear o processo), separa em linhas e carimba cada uma. Linhas grandes
// que não são o result são encolhidas na chegada, para que uma página lida não empurre o result para fora do limite.
type capturaStream struct {
	mu      sync.Mutex
	parcial []byte
	cortada bool // a linha em curso passou de maxLinhaStream: descarta até a quebra
	ls      []linhaStream
	total   int
	agora   func() time.Time
}

func (c *capturaStream) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.agora()
	n := len(p) // Write tem de devolver o tamanho recebido: um retorno menor encerra o io.Copy do exec com ErrShortWrite
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			c.acumular(p)
			break
		}
		c.acumular(p[:i])
		c.fecharLinha(t)
		p = p[i+1:]
	}
	return n, nil
}

func (c *capturaStream) acumular(p []byte) {
	if c.cortada {
		return
	}
	if len(c.parcial)+len(p) > maxLinhaStream {
		c.parcial, c.cortada = nil, true
		return
	}
	c.parcial = append(c.parcial, p...)
}

func (c *capturaStream) fecharLinha(t time.Time) {
	l := bytes.TrimSpace(c.parcial)
	if !c.cortada && len(l) > 0 {
		isResult := false
		if len(l) > encolherLinhaAcim { // o result nunca é encolhido (carrega o relatório); só as linhas grandes pagam para descobrir o tipo
			var t struct {
				Type string `json:"type"`
			}
			isResult = json.Unmarshal(l, &t) == nil && t.Type == "result"
			if !isResult {
				l = encolherLinha(l)
			}
		}
		if isResult || c.total+len(l) <= maxBytesStream || bytes.Contains(l, []byte(`"type":"result"`)) { // estourou o total: só o result ainda entra
			c.ls = append(c.ls, linhaStream{t: t, b: append([]byte(nil), l...)})
			c.total += len(l)
		}
	}
	c.parcial, c.cortada = c.parcial[:0], false
}

// linhas devolve as linhas completas; uma última sem quebra (o processo saiu sem "\n") também entra.
func (c *capturaStream) linhas() []linhaStream {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.parcial) > 0 && !c.cortada {
		c.fecharLinha(c.agora())
	}
	return append([]linhaStream(nil), c.ls...)
}

// encolherLinha corta toda string acima de 2 KB dentro do JSON da linha (texto de página lida, por exemplo). Se não for JSON, devolve o começo.
func encolherLinha(l []byte) []byte {
	var v any
	if json.Unmarshal(l, &v) != nil {
		return l[:encolherLinhaAcim]
	}
	b, err := json.Marshal(encolherValor(v))
	if err != nil {
		return l[:encolherLinhaAcim]
	}
	return b
}

func encolherValor(v any) any {
	switch x := v.(type) {
	case string:
		return cortarBytes(x, 2<<10)
	case []any:
		for i := range x {
			x[i] = encolherValor(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = encolherValor(x[k])
		}
	}
	return v
}

// ---- parse ----

type blocoStream struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

type eventoStream struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	ToolUseID string `json:"tool_use_id"`
	Message   struct {
		ID    string `json:"id"`
		Usage struct {
			In           int `json:"input_tokens"`
			Out          int `json:"output_tokens"`
			CacheCriacao int `json:"cache_creation_input_tokens"`
			CacheLeitura int `json:"cache_read_input_tokens"`
		} `json:"usage"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// analiseStream é o que sai do stdout do claude: o result final (como antes), os passos e o aviso de fallback ("" = nenhum).
type analiseStream struct {
	sc           saidaClaude
	temResultado bool
	passos       []Passo
	aviso        string
}

type passoPendente struct {
	Passo
	id, msg  string
	voltou   bool
	textoErr string // texto bruto do erro (mascarado só no fim)
	temErro  bool
}

func resultadoValido(sc saidaClaude) bool { return sc.Subtype != "" || sc.Result != "" || sc.IsError }

// analisarStream lê as linhas do stream-json. fim é o instante em que o processo terminou (ou foi morto): passo sem retorno dura até ele.
// precoIn/precoOut (US$ por milhão de tokens) estimam o custo de cada turno do modelo; teto é o limite quando não há result com custo.
func analisarStream(linhas []linhaStream, fim time.Time, precoIn, precoOut, teto float64) analiseStream {
	var an analiseStream
	var pend []*passoPendente
	porID := map[string]*passoPendente{}
	negadas := map[string]bool{}
	turnoCusto := map[string]float64{}
	turnoN := map[string]int{}

	for _, l := range linhas {
		var ev eventoStream
		if json.Unmarshal(l.b, &ev) != nil {
			continue
		}
		switch ev.Type {
		case "result":
			var sc saidaClaude
			if json.Unmarshal(l.b, &sc) == nil && resultadoValido(sc) {
				an.sc, an.temResultado = sc, true
			}
		case "system":
			if ev.Subtype == "permission_denied" && ev.ToolUseID != "" {
				negadas[ev.ToolUseID] = true
			}
		case "assistant":
			var bl []blocoStream
			if json.Unmarshal(ev.Message.Content, &bl) != nil {
				continue
			}
			u := ev.Message.Usage
			if _, ok := turnoCusto[ev.Message.ID]; !ok { // o usage do turno repete em cada linha do mesmo message.id
				cache := float64(u.CacheLeitura) * 0.1 // leitura de cache custa ~10% da entrada
				turnoCusto[ev.Message.ID] = (float64(u.In+u.CacheCriacao)+cache)*precoIn/1e6 + float64(u.Out)*precoOut/1e6
			}
			for _, b := range bl {
				if b.Type != "tool_use" || porID[b.ID] != nil {
					continue
				}
				p := &passoPendente{id: b.ID, msg: ev.Message.ID}
				p.Tipo, p.Nome, p.IniciouEm = PassoFerramenta, b.Name, l.t
				p.Resumo = resumoDoPasso(b.Name, b.Input)
				pend = append(pend, p)
				porID[b.ID] = p
				turnoN[ev.Message.ID]++
			}
		case "user":
			var bl []blocoStream
			if json.Unmarshal(ev.Message.Content, &bl) != nil {
				continue
			}
			for _, b := range bl {
				p := porID[b.ToolUseID]
				if b.Type != "tool_result" || p == nil || p.voltou {
					continue
				}
				p.voltou = true
				if d := l.t.Sub(p.IniciouEm).Milliseconds(); d > 0 {
					p.DuracaoMS = d
				}
				if b.IsError {
					p.temErro, p.textoErr = true, textoDoResultado(b.Content)
				}
			}
		}
	}
	for _, d := range an.sc.PermissionDenials {
		if d.ToolUseID != "" {
			negadas[d.ToolUseID] = true
		}
	}

	limite := teto
	if an.temResultado && an.sc.TotalCostUSD > 0 {
		limite = an.sc.TotalCostUSD
	}
	var soma float64
	for _, p := range pend {
		p.CustoUSD = turnoCusto[p.msg] / float64(turnoN[p.msg])
		soma += p.CustoUSD
	}
	escala := 1.0
	if soma > limite && soma > 0 {
		escala = limite / soma
	}
	for _, p := range pend {
		p.CustoUSD *= escala
		switch {
		case !p.voltou:
			if d := fim.Sub(p.IniciouEm).Milliseconds(); d > 0 {
				p.DuracaoMS = d
			}
			p.Erro = erroPassoPendente
		case p.temErro && (negadas[p.id] || strings.Contains(p.textoErr, "requested permissions")):
			p.Erro = "negada por permissão: " + textoCurto(p.textoErr, maxErroPasso)
		case p.temErro:
			p.Erro = textoCurto(p.textoErr, maxErroPasso)
			if p.Erro == "" {
				p.Erro = "a ferramenta devolveu erro"
			}
		}
		p.Ordem = len(an.passos) + 1
		an.passos = append(an.passos, p.Passo)
	}

	if !an.temResultado {
		// Fallback explícito: a saída inteira é um JSON único (formato antigo) ou um array de eventos.
		var todo []byte
		for _, l := range linhas {
			todo = append(todo, l.b...)
			todo = append(todo, '\n')
		}
		if sc, ok := resultadoDoJSONUnico(todo); ok {
			an.sc, an.temResultado, an.aviso = sc, true, avisoSemStream
			an.passos = append(an.passos, Passo{Ordem: len(an.passos) + 1, Tipo: PassoAviso, Nome: "stream-json", IniciouEm: fim, Erro: "fallback para JSON único: " + avisoSemStream})
		}
	}
	return an
}

// resultadoDoJSONUnico lê `claude -p --output-format json` (objeto) ou `--output-format json --verbose` (array de eventos).
func resultadoDoJSONUnico(b []byte) (saidaClaude, bool) {
	b = bytes.TrimSpace(b)
	var sc saidaClaude
	if len(b) > 0 && b[0] == '[' {
		var arr []json.RawMessage
		if json.Unmarshal(b, &arr) != nil {
			return sc, false
		}
		for i := len(arr) - 1; i >= 0; i-- {
			var t struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(arr[i], &t) == nil && t.Type == "result" && json.Unmarshal(arr[i], &sc) == nil && resultadoValido(sc) {
				return sc, true
			}
		}
		return sc, false
	}
	if json.Unmarshal(b, &sc) == nil && resultadoValido(sc) {
		return sc, true
	}
	return saidaClaude{}, false
}

func textoDoResultado(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var bl []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &bl) == nil {
		var sb strings.Builder
		for _, b := range bl {
			sb.WriteString(b.Text)
			sb.WriteByte(' ')
		}
		return sb.String()
	}
	return ""
}

// textoCurto é uma linha só, mascarada e cortada.
func textoCurto(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	return cortarBytes(mascarar(s), n)
}

// resumoDoPasso é o que a ferramenta foi pedida a fazer, em uma linha: a busca, a URL (sem query nem fragmento: é onde mora o token), o
// caminho ou o padrão. Ferramenta desconhecida fica sem resumo: nunca o conteúdo bruto do input.
func resumoDoPasso(nome string, input json.RawMessage) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(input, &m) != nil {
		return ""
	}
	campo := map[string]string{"WebSearch": "query", "WebFetch": "url", "Read": "file_path", "Grep": "pattern", "Glob": "pattern"}[nome]
	if campo == "" {
		return ""
	}
	var v string
	if json.Unmarshal(m[campo], &v) != nil {
		return ""
	}
	if nome == "WebFetch" {
		if i := strings.IndexAny(v, "?#"); i >= 0 {
			v = v[:i] + "?…"
		}
	}
	return textoCurto(v, maxResumoPasso)
}

// ---- banco ----

func gravarPassosTx(ctx context.Context, tx *sql.Tx, execID string, ps []Passo) error {
	for i, p := range ps {
		if p.Ordem == 0 {
			p.Ordem = i + 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO funcionario_execucao_passo(execucao_id, ordem, tipo, nome, resumo, iniciou_em, duracao_ms, custo_usd, erro)
			VALUES (?,?,?,?,?,?,?,?,?)`, execID, p.Ordem, p.Tipo, p.Nome, p.Resumo, p.IniciouEm.UTC().Format(time.RFC3339Nano), p.DuracaoMS, p.CustoUSD, p.Erro); err != nil {
			return fmt.Errorf("gravar passo %d: %w", p.Ordem, err)
		}
	}
	return nil
}

// PassoInfo é um passo como a rota o devolve (iniciou_em em RFC 3339 UTC).
type PassoInfo struct {
	Ordem     int
	Tipo      string
	Nome      string
	Resumo    string
	IniciouEm string
	DuracaoMS int64
	CustoUSD  float64
	Erro      string
}

// Passos devolve os passos da execução em ordem; execução sem passos (script puro, analista) devolve lista vazia, não nula.
// ErrNaoEncontrado: a execução não existe.
func (s *Service) Passos(ctx context.Context, execID string) ([]PassoInfo, error) {
	var n int
	if err := s.o.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM funcionario_execucao WHERE id = ?`, execID).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNaoEncontrado
	}
	rows, err := s.o.DB.QueryContext(ctx, `SELECT ordem, tipo, nome, resumo, iniciou_em, duracao_ms, custo_usd, erro FROM funcionario_execucao_passo WHERE execucao_id = ? ORDER BY ordem`, execID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PassoInfo{}
	for rows.Next() {
		var p PassoInfo
		if err := rows.Scan(&p.Ordem, &p.Tipo, &p.Nome, &p.Resumo, &p.IniciouEm, &p.DuracaoMS, &p.CustoUSD, &p.Erro); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
