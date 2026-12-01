// Package credencial grava senhas e chaves que o dono digita no cartão do Podium em ~/.config/credenciais/<servico>.env
// (segredos no Podium, 30/11/2026). O valor vai do app ao daemon e daqui direto para o arquivo: nunca entra em log, evento,
// fila, resposta ou mensagem de erro. Quem lê depois é o agente, pelo arquivo.
package credencial

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Limites do que se aceita (nomes e quantidade vêm do agente ou do dono; o valor, só do dono).
const (
	MaxServico   = 64
	MaxVariavel  = 64
	MaxVariaveis = 10
	MaxValor     = 16 << 10
	MaxMotivo    = 300
)

var (
	reServico  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	reVariavel = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	reLinhaVar = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)=`)
	// reSemAspas: valor que o shell (source) e os leitores de .env leem igual sem aspas.
	reSemAspas = regexp.MustCompile(`^[A-Za-z0-9_./:@+=,%^~-]+$`)
)

// Erros de validação. As mensagens citam só nomes (de serviço ou variável), nunca o valor.
var (
	ErrServico  = errors.New("serviço inválido: use letras minúsculas, números, - e _ (ex.: loja), até 64 caracteres")
	ErrVariavel = errors.New("nome de variável inválido: use MAIÚSCULAS, números e _ começando por letra (ex.: LOJA_TOKEN), até 64 caracteres")
	ErrSemVar   = errors.New("informe de 1 a 10 variáveis")
	ErrRepetida = errors.New("variável repetida")
	ErrLink     = errors.New("o arquivo da credencial é um link simbólico: grave à mão")
)

// ValidarServico confere o nome do serviço (vira nome de arquivo: sem barra, sem .., sem maiúscula).
func ValidarServico(s string) error {
	if len(s) > MaxServico || !reServico.MatchString(s) {
		return ErrServico
	}
	return nil
}

// ValidarNomes confere a lista de nomes de variáveis (1 a 10, sem repetição).
func ValidarNomes(nomes []string) error {
	if len(nomes) == 0 || len(nomes) > MaxVariaveis {
		return ErrSemVar
	}
	vistos := map[string]bool{}
	for _, n := range nomes {
		if len(n) > MaxVariavel || !reVariavel.MatchString(n) {
			return fmt.Errorf("%w: %q", ErrVariavel, limitar(n))
		}
		if vistos[n] {
			return fmt.Errorf("%w: %s", ErrRepetida, n)
		}
		vistos[n] = true
	}
	return nil
}

// limitar corta um nome inválido antes de ir para a mensagem de erro (é nome, não valor, mas pode ser grande).
func limitar(s string) string {
	if len(s) > MaxVariavel {
		return s[:MaxVariavel] + "…"
	}
	return s
}

// ValidarValor confere um valor sem citá-lo no erro. Recusa vazio, grande, quebra de linha (injetaria outra variável) e NUL.
func ValidarValor(nome, v string) error {
	switch {
	case v == "":
		return fmt.Errorf("o valor de %s está vazio", nome)
	case len(v) > MaxValor:
		return fmt.Errorf("o valor de %s passa de 16 KB", nome)
	case !utf8.ValidString(v):
		return fmt.Errorf("o valor de %s não é texto UTF-8", nome)
	case strings.ContainsAny(v, "\n\r\x00"):
		return fmt.Errorf("o valor de %s tem quebra de linha: cole só a chave, numa linha", nome)
	}
	if _, ok := citar(v); !ok {
		return fmt.Errorf("o valor de %s tem aspas simples e duplas junto com $, crase ou barra invertida: grave este à mão", nome)
	}
	return nil
}

// citar devolve o valor como fica no .env: cru quando é seguro; entre aspas simples (literal no shell e no dotenv) quando tem
// espaço ou caractere especial; entre aspas duplas quando tem aspa simples e nada que o shell expanda entre aspas duplas.
func citar(v string) (string, bool) {
	switch {
	case reSemAspas.MatchString(v):
		return v, true
	case !strings.Contains(v, "'"):
		return "'" + v + "'", true
	case !strings.ContainsAny(v, "\"$`\\"):
		return "\"" + v + "\"", true
	}
	return "", false
}

// Cofre grava as credenciais num diretório (o real é ~/.config/credenciais; os testes usam um temporário).
type Cofre struct {
	Dir   string
	Agora func() time.Time // padrão time.Now
	mu    sync.Mutex
}

// Caminho é o arquivo do serviço (já validado).
func (c *Cofre) Caminho(servico string) string { return filepath.Join(c.Dir, servico+".env") }

// Gravar escreve as variáveis em <servico>.env (dir 700, arquivo 600, atômico por temporário + rename), preservando as outras
// linhas do arquivo, e atualiza o INDEX.md sem valor. Devolve o caminho e os nomes gravados, em ordem.
func (c *Cofre) Gravar(servico string, vars map[string]string) (string, []string, error) {
	if err := ValidarServico(servico); err != nil {
		return "", nil, err
	}
	nomes := make([]string, 0, len(vars))
	for n := range vars {
		nomes = append(nomes, n)
	}
	sort.Strings(nomes)
	if err := ValidarNomes(nomes); err != nil {
		return "", nil, err
	}
	linhas := make(map[string]string, len(vars))
	for _, n := range nomes {
		if err := ValidarValor(n, vars[n]); err != nil {
			return "", nil, err
		}
		q, _ := citar(vars[n])
		linhas[n] = n + "=" + q
	}
	if !filepath.IsAbs(c.Dir) {
		return "", nil, errors.New("a pasta de credenciais do daemon não está definida (HOME?); nada foi gravado")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return "", nil, fmt.Errorf("não consegui criar a pasta de credenciais: %w", semCaminhoNoErro(err))
	}
	if err := os.Chmod(c.Dir, 0o700); err != nil {
		return "", nil, fmt.Errorf("não consegui fechar a pasta de credenciais (700): %w", semCaminhoNoErro(err))
	}
	alvo := c.Caminho(servico)
	antigo, err := lerSemLink(alvo)
	if err != nil {
		return "", nil, err
	}
	if err := escreverAtomico(c.Dir, alvo, mesclar(antigo, nomes, linhas)); err != nil {
		return "", nil, err
	}
	if err := c.indexar(servico, nomes); err != nil {
		return alvo, nomes, fmt.Errorf("credencial gravada, mas o INDEX.md não foi atualizado: %w", err)
	}
	return alvo, nomes, nil
}

// lerSemLink lê o arquivo atual (vazio se não existe). Link simbólico é recusado: rename trocaria o link, e ler seguiria o alvo.
func lerSemLink(p string) ([]byte, error) {
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, semCaminhoNoErro(err)
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, ErrLink
	}
	return os.ReadFile(p)
}

// mesclar troca as linhas das variáveis gravadas (a primeira ocorrência; repetições somem) e mantém o resto como estava;
// as novas vão para o fim.
func mesclar(antigo []byte, nomes []string, linhas map[string]string) []byte {
	var out []string
	feito := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(string(antigo)))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		l := sc.Text()
		if m := reLinhaVar.FindStringSubmatch(l); m != nil {
			if nova, ok := linhas[m[1]]; ok {
				if !feito[m[1]] {
					out = append(out, nova)
					feito[m[1]] = true
				}
				continue
			}
		}
		out = append(out, l)
	}
	for _, n := range nomes {
		if !feito[n] {
			out = append(out, linhas[n])
		}
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

// escreverAtomico grava num temporário 600 na mesma pasta, sincroniza e renomeia por cima do alvo.
func escreverAtomico(dir, alvo string, b []byte) error {
	f, err := os.CreateTemp(dir, ".podium-credencial-*")
	if err != nil {
		return fmt.Errorf("não consegui gravar a credencial: %w", semCaminhoNoErro(err))
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return fmt.Errorf("não consegui gravar a credencial: %w", semCaminhoNoErro(err))
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return fmt.Errorf("não consegui gravar a credencial: %w", semCaminhoNoErro(err))
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("não consegui gravar a credencial: %w", semCaminhoNoErro(err))
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("não consegui gravar a credencial: %w", semCaminhoNoErro(err))
	}
	if err := os.Rename(tmp, alvo); err != nil {
		return fmt.Errorf("não consegui gravar a credencial: %w", semCaminhoNoErro(err))
	}
	ok = true
	return nil
}

// marcaPodium identifica, no INDEX.md, a linha que o Podium mantém para o serviço (as linhas escritas à mão nunca são tocadas).
const marcaPodium = "salva pelo Podium"

// indexar acrescenta ou atualiza a linha do Podium para o serviço no INDEX.md: "- servico: A, B — DD/MM/AAAA — salva pelo Podium".
// Nunca o valor. As variáveis já registradas pelo Podium para o serviço continuam na linha (o arquivo também as mantém).
func (c *Cofre) indexar(servico string, nomes []string) error {
	p := filepath.Join(c.Dir, "INDEX.md")
	antigo, err := lerSemLink(p)
	if err != nil {
		return err
	}
	agora := time.Now
	if c.Agora != nil {
		agora = c.Agora
	}
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.Local
	}
	prefixo := "- " + servico + ": "
	todas := map[string]bool{}
	for _, n := range nomes {
		todas[n] = true
	}
	var linhas []string
	pos := -1
	if len(antigo) > 0 {
		linhas = strings.Split(strings.TrimRight(string(antigo), "\n"), "\n")
	}
	for i, l := range linhas {
		if strings.HasPrefix(l, prefixo) && strings.HasSuffix(l, marcaPodium) {
			if pos < 0 {
				pos = i
			}
			vars, _, _ := strings.Cut(strings.TrimPrefix(l, prefixo), " — ")
			for _, v := range strings.Split(vars, ",") {
				if v = strings.TrimSpace(v); reVariavel.MatchString(v) {
					todas[v] = true
				}
			}
		}
	}
	lista := make([]string, 0, len(todas))
	for n := range todas {
		lista = append(lista, n)
	}
	sort.Strings(lista)
	nova := prefixo + strings.Join(lista, ", ") + " — " + agora().In(loc).Format("02/01/2006") + " — " + marcaPodium
	if pos >= 0 {
		out := linhas[:0:0]
		for i, l := range linhas {
			switch {
			case i == pos:
				out = append(out, nova)
			case strings.HasPrefix(l, prefixo) && strings.HasSuffix(l, marcaPodium):
				// linha duplicada do Podium para o mesmo serviço: some (já foi somada acima)
			default:
				out = append(out, l)
			}
		}
		linhas = out
	} else {
		linhas = append(linhas, nova)
	}
	return escreverAtomico(c.Dir, p, []byte(strings.Join(linhas, "\n")+"\n"))
}

// semCaminhoNoErro tira do erro do sistema o caminho (não é segredo, mas não precisa ir para a tela inteiro).
func semCaminhoNoErro(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	return err
}
