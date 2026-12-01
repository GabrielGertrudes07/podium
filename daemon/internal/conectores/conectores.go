// Package conectores descobre os conectores (servidores MCP) que o Claude Code enxerga numa pasta e monta o que o launcher
// precisa para abrir a sessão SÓ com os que o dono ligou (plano 25).
//
// Mecanismo provado com o claude 2.1.332 (ver o Resultado do plano 25): `--settings` com `allowedMcpServers` é uma lista de
// permitidos que vale para TODAS as fontes (usuário, projeto, plugin e conectores claude.ai); servidor stdio entra por
// `serverName`, servidor remoto por `serverUrl` (com qualquer entrada serverUrl na lista, remoto só passa por URL). Só o ÚLTIMO
// `--settings` da linha de comando vale, então o launcher mescla isto no arquivo de hooks em vez de somar uma segunda opção.
//
// Segredo: a descoberta lê só nome, URL/comando e estado do `claude mcp list`. env e headers nunca são lidos. O comando de stdio é
// descartado já no parse; a URL do remoto fica só na memória do daemon (nunca na API nem no banco: o banco guarda nome + Ref, um hash
// curto) e é resolvida de novo pela descoberta na hora de abrir a sessão.
package conectores

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// NomePodium é o nome do servidor MCP do próprio Podium (orchestrator.ServerName): entra sempre, nunca é listado nem desligado.
const NomePodium = "podium"

// nomeChrome é o servidor MCP embutido da integração com o Chrome (flag --chrome da sessão).
const nomeChrome = "claude-in-chrome"

// Tipos de servidor.
const (
	TipoStdio  = "stdio"
	TipoRemoto = "remoto"
)

// Item é um conector descoberto. Alvo (só a URL do remoto, que pode ter chave) vive só na memória do daemon: nunca sai pela API
// nem vai para o banco (o que se grava é Ref). Em stdio o comando (que pode ter chave) nem é guardado: o Alvo fica vazio.
type Item struct {
	ID     string
	Nome   string
	Origem string
	Estado string
	Aviso  string
	Tipo   string
	Alvo   string
}

// Regra é o que o launcher precisa de um conector ligado. Alvo é a URL do remoto, resolvida na hora de abrir a sessão (nunca vem do banco).
type Regra struct {
	Nome   string
	Origem string
	Tipo   string
	Alvo   string
}

var naoAlfa = regexp.MustCompile(`[^a-z0-9]+`)

// ID é o identificador estável (seguro em caminho de URL) de um conector: origem + nome legível + 6 hex do nome exato.
func ID(origem, nome string) string {
	h := sha1.Sum([]byte(origem + "\x00" + nome))
	slug := strings.Trim(naoAlfa.ReplaceAllString(strings.ToLower(nome), "-"), "-")
	if len(slug) > 60 {
		slug = strings.Trim(slug[:60], "-")
	}
	if slug == "" {
		slug = "x"
	}
	return origem + "-" + slug + "-" + hex.EncodeToString(h[:3])
}

// Ref é o identificador do alvo que vai para o banco no lugar da URL: 16 hex do SHA-256. Serve só para saber, ao abrir a sessão, se o
// servidor de mesmo nome ainda aponta para o mesmo lugar. Stdio não tem Ref ("" sempre): o comando nunca é gravado nem resumido.
func Ref(tipo, alvo string) string {
	if tipo != TipoRemoto || alvo == "" {
		return ""
	}
	h := sha256.Sum256([]byte(alvo))
	return hex.EncodeToString(h[:8])
}

// IDValido diz se s tem a forma de um id de conector (barra o resto antes de procurar).
func IDValido(s string) bool { return len(s) > 0 && len(s) <= 120 && idOK.MatchString(s) }

var idOK = regexp.MustCompile(`^[a-z0-9][a-z0-9.\-]*$`)

var httpErro = regexp.MustCompile(`HTTP (\d{3})`)

// ParseLista lê a saída de `claude mcp list`. Cada linha de servidor é `nome: alvo [(HTTP|SSE)] - estado`. dir serve para
// separar os servidores do .mcp.json da pasta dos do usuário.
func ParseLista(saida, dir string) []Item {
	projeto := nomesDoMcpJSON(dir)
	var out []Item
	vistos := map[string]bool{}
	for _, ln := range strings.Split(saida, "\n") {
		ln = strings.TrimSpace(ln)
		i := strings.Index(ln, ": ")
		j := strings.LastIndex(ln, " - ")
		if ln == "" || i <= 0 || j <= i {
			continue
		}
		nome := strings.TrimSpace(ln[:i])
		alvo := strings.TrimSpace(ln[i+2 : j])
		estado := strings.TrimSpace(ln[j+3:])
		if nome == "" || vistos[nome] || nome == NomePodium {
			continue
		}
		vistos[nome] = true
		it := Item{Nome: nome}
		alvo = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(alvo, "(HTTP)"), "(SSE)"))
		if strings.HasPrefix(alvo, "http://") || strings.HasPrefix(alvo, "https://") {
			it.Tipo = TipoRemoto
			it.Alvo = alvo
		} else {
			it.Tipo = TipoStdio // o comando pode ter segredo (--api-key=...) e ninguém o usa: não guarda nem em memória
		}
		switch {
		case strings.HasPrefix(nome, "claude.ai "):
			it.Origem = api.ConectorOrigemClaudeAI
		case strings.HasPrefix(nome, "plugin:"):
			it.Origem = api.ConectorOrigemPlugin
		case projeto[nome]:
			it.Origem = api.ConectorOrigemProjeto
		default:
			it.Origem = api.ConectorOrigemUsuario
		}
		switch {
		case strings.Contains(estado, "Connected"):
			it.Estado = api.ConectorOK
		case strings.Contains(estado, "Needs authentication"):
			it.Estado = api.ConectorPrecisaLogin
			it.Aviso = "Precisa entrar na conta do serviço."
		case strings.Contains(estado, "Pending approval"):
			it.Estado = api.ConectorOK
			it.Aviso = "Ainda não aprovado no Claude Code; ao ligar aqui, o Podium o aprova nesta sessão."
		default: // "✘ Failed to connect — ..." e o que vier: o detalhe do erro pode ter URL e corpo de resposta, não sai daqui
			it.Estado = api.ConectorErro
			it.Aviso = "Falhou ao conectar."
			if m := httpErro.FindStringSubmatch(estado); m != nil {
				it.Aviso = "Falhou ao conectar (HTTP " + m[1] + ")."
			}
		}
		it.ID = ID(it.Origem, it.Nome)
		out = append(out, it)
	}
	return out
}

// nomesDoMcpJSON devolve os nomes dos servidores do .mcp.json da pasta e das pastas acima (o Claude Code os herda). Só os nomes:
// command, args, env e headers não são guardados.
func nomesDoMcpJSON(dir string) map[string]bool {
	out := map[string]bool{}
	if dir == "" {
		return out
	}
	d := dir
	for i := 0; i < 12; i++ {
		if b, err := os.ReadFile(filepath.Join(d, ".mcp.json")); err == nil {
			var v struct {
				Servers map[string]json.RawMessage `json:"mcpServers"`
			}
			if json.Unmarshal(b, &v) == nil {
				for n := range v.Servers {
					out[n] = true
				}
			}
		}
		up := filepath.Dir(d)
		if up == d {
			break
		}
		d = up
	}
	return out
}

// Descobridor roda `claude mcp list` (~15 s, saúde de cada servidor) com cache curto: o primeiro pedido espera; depois a lista
// velha é devolvida na hora e renovada em segundo plano.
type Descobridor struct {
	// Rodar executa `claude mcp list` na pasta dir com o login da conta. Obrigatório.
	Rodar func(ctx context.Context, account, dir string) ([]byte, error)
	TTL   time.Duration    // padrão 90 s
	Agora func() time.Time // só testes

	mu    sync.Mutex
	cache map[string]*entrada
}

type entrada struct {
	itens      []Item
	em         time.Time
	erro       error         // erro da última carga que falhou (para quem esperou)
	carregando chan struct{} // fechado quando a carga em curso termina
}

func (d *Descobridor) agora() time.Time {
	if d.Agora != nil {
		return d.Agora()
	}
	return time.Now()
}

func (d *Descobridor) ttl() time.Duration {
	if d.TTL > 0 {
		return d.TTL
	}
	return 90 * time.Second
}

func chave(account, dir string) string { return account + "\x00" + dir }

// Invalidar esquece a lista de (conta, pasta): a próxima leitura roda o `claude mcp list` de novo (depois de um login).
func (d *Descobridor) Invalidar(account, dir string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.cache, chave(account, dir))
}

// InvalidarTudo esquece todas as listas.
func (d *Descobridor) InvalidarTudo() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cache = nil
}

// Listar devolve os conectores de (conta, pasta). Lista velha sai na hora e é renovada ao fundo; sem lista nenhuma espera a carga
// (ou ctx). Falha da carga com lista velha disponível devolve a velha.
func (d *Descobridor) Listar(ctx context.Context, account, dir string) ([]Item, error) {
	k := chave(account, dir)
	for {
		d.mu.Lock()
		if d.cache == nil {
			d.cache = map[string]*entrada{}
		}
		e := d.cache[k]
		if e == nil {
			e = &entrada{}
			d.cache[k] = e
		}
		fresca := e.itens != nil && d.agora().Sub(e.em) < d.ttl()
		if fresca {
			out := clonar(e.itens)
			d.mu.Unlock()
			return out, nil
		}
		if e.carregando == nil {
			e.carregando = make(chan struct{})
			go d.carregar(account, dir, k, e)
		}
		if e.itens != nil { // velha: serve já, a renovação corre ao fundo
			out := clonar(e.itens)
			d.mu.Unlock()
			return out, nil
		}
		espera := e.carregando
		d.mu.Unlock()
		select {
		case <-espera:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		d.mu.Lock()
		e2 := d.cache[k]
		if e2 == nil { // invalidada durante a espera: tenta de novo (carga nova)
			d.mu.Unlock()
			continue
		}
		if e2.itens != nil {
			out := clonar(e2.itens)
			d.mu.Unlock()
			return out, nil
		}
		err := e2.erro
		recarga := err == nil && e2.carregando != nil // outra carga já começou (invalidação no meio)
		d.mu.Unlock()
		if recarga {
			continue
		}
		if err == nil {
			err = errors.New("não consegui listar os conectores")
		}
		return nil, err
	}
}

func (d *Descobridor) carregar(account, dir, k string, e *entrada) {
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	b, err := d.Rodar(ctx, account, dir)
	d.mu.Lock()
	defer d.mu.Unlock()
	cur := d.cache[k]
	if cur != e { // foi invalidada durante a carga: o resultado é de antes do login
		if e.carregando != nil {
			close(e.carregando)
		}
		return
	}
	if err != nil {
		e.erro = err
	} else {
		e.erro = nil
		e.itens = ParseLista(string(b), dir)
		if e.itens == nil {
			e.itens = []Item{}
		}
		e.em = d.agora()
	}
	ch := e.carregando
	e.carregando = nil
	close(ch)
}

func clonar(in []Item) []Item {
	out := make([]Item, len(in))
	copy(out, in)
	return out
}

// Achar devolve o conector pelo id.
func Achar(itens []Item, id string) (Item, bool) {
	for _, it := range itens {
		if it.ID == id {
			return it, true
		}
	}
	return Item{}, false
}

// Permitidos monta a lista `allowedMcpServers` e os nomes de `enabledMcpjsonServers` (aprova o .mcp.json do que o dono ligou, para
// o terminal não abrir o diálogo de aprovação). Sempre entram o MCP do Podium e, com --chrome, o do Chrome.
func Permitidos(regras []Regra, chrome bool) (permitidos []map[string]string, mcpJSON []string) {
	permitidos = []map[string]string{{"serverName": NomePodium}}
	if chrome {
		permitidos = append(permitidos, map[string]string{"serverName": nomeChrome})
	}
	vistos := map[string]bool{}
	for _, r := range regras {
		var e map[string]string
		if r.Tipo == TipoRemoto && r.Alvo != "" {
			e = map[string]string{"serverUrl": r.Alvo}
		} else {
			e = map[string]string{"serverName": r.Nome}
		}
		for _, v := range e {
			if vistos[v] {
				e = nil
			}
			vistos[v] = true
		}
		if e != nil {
			permitidos = append(permitidos, e)
		}
		if r.Origem == api.ConectorOrigemProjeto {
			mcpJSON = append(mcpJSON, r.Nome)
		}
	}
	return permitidos, mcpJSON
}
