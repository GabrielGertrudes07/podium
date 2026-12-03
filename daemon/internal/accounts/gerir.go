package accounts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

// ErrNotFound: conta inexistente (404).
var ErrNotFound = errors.New("conta não encontrada")

// ConflictError: o pedido bate com o estado atual (409): nome ou pasta repetidos, ou conta com sessão viva.
type ConflictError struct{ Msg string }

func (e *ConflictError) Error() string { return e.Msg }

func invalid(format string, a ...any) error {
	return &session.InvalidError{Msg: fmt.Sprintf(format, a...)}
}

const nomeMax = 60

// fold troca as letras acentuadas do português por ASCII para o id (slug) da conta.
var fold = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n")

var naoSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug devolve o id de uma conta a partir do nome ("" se o nome não tem letra nem número).
func Slug(name string) string {
	return strings.Trim(naoSlug.ReplaceAllString(fold.Replace(strings.ToLower(strings.TrimSpace(name))), "-"), "-")
}

func normProvider(p string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "claude", api.ProviderAnthropic:
		return api.ProviderAnthropic, nil
	case "codex", api.ProviderOpenAI:
		return api.ProviderOpenAI, nil
	}
	return "", invalid("provedor inválido: use claude ou codex")
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", invalid("o nome da conta é obrigatório")
	}
	if utf8.RuneCountInString(name) > nomeMax {
		return "", invalid("o nome da conta passa de %d caracteres", nomeMax)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", invalid("o nome da conta tem caractere de controle")
		}
	}
	if Slug(name) == "" {
		return "", invalid("o nome da conta precisa ter ao menos uma letra ou número")
	}
	return name, nil
}

func label(id string, e Entry) string {
	if e.Name != "" {
		return e.Name
	}
	return id
}

// nomeEmUso é a mensagem do 409 de nome repetido; diz de qual agente é a conta existente (o nome vale entre Claude e Codex).
func nomeEmUso(id string, e Entry) string {
	agente := "Claude"
	if e.provider() == api.ProviderOpenAI {
		agente = "Codex"
	}
	return fmt.Sprintf("já existe uma conta chamada %q (%s); o nome vale para os dois agentes, escolha outro", label(id, e), agente)
}

// dirOf devolve a pasta de dados do agente da conta ("" = padrão).
func dirOf(e Entry) string {
	if e.provider() == api.ProviderOpenAI {
		return e.CodexHome
	}
	return e.ClaudeConfigDir
}

// DefaultDir é a pasta padrão do agente do provedor (~/.claude ou ~/.codex), já expandida.
func DefaultDir(provider string) string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if provider == api.ProviderOpenAI {
		return filepath.Join(h, ".codex")
	}
	return filepath.Join(h, ".claude")
}

// efetiva é a pasta real usada pela conta (padrão resolvido).
func efetiva(e Entry) string {
	if d := dirOf(e); d != "" {
		return filepath.Clean(ExpandHome(d))
	}
	return DefaultDir(e.provider())
}

func (s *Service) folderKind(e Entry) string {
	d := dirOf(e)
	if d == "" {
		return api.FolderDefault
	}
	if s.DataDir != "" {
		d = filepath.Clean(ExpandHome(d)) + string(filepath.Separator)
		// a pasta própria é gravada com links resolvidos (no macOS /var vira /private/var): confere as duas formas
		bases := []string{filepath.Join(s.DataDir, "contas")}
		if r, err := filepath.EvalSymlinks(s.DataDir); err == nil {
			bases = append(bases, filepath.Join(r, "contas"))
		}
		for _, b := range bases {
			if strings.HasPrefix(d, b+string(filepath.Separator)) {
				return api.FolderOwn
			}
		}
	}
	return api.FolderCustom
}

// Add cadastra uma conta. Nunca grava sozinho: só quando o dono pede (rota ou CLI). Pasta vazia = padrão do agente;
// own_folder cria <dados>/contas/<id> (700); dir aponta uma pasta existente (a padrão por extenso vira vazia).
func (s *Service) Add(ctx context.Context, n api.CreateAccountRequest) (api.Account, error) {
	name, err := validName(n.Name)
	if err != nil {
		return api.Account{}, err
	}
	prov, err := normProvider(n.Provider)
	if err != nil {
		return api.Account{}, err
	}
	if n.OwnFolder && strings.TrimSpace(n.Dir) != "" {
		return api.Account{}, invalid("escolha só uma: pasta própria (own_folder) ou uma pasta existente (dir)")
	}
	dir := strings.TrimSpace(n.Dir)
	if dir != "" {
		full := ExpandHome(dir)
		if !filepath.IsAbs(full) {
			return api.Account{}, invalid("a pasta precisa ser um caminho absoluto (ou começar com ~/)")
		}
		if st, err := os.Stat(full); err != nil || !st.IsDir() {
			return api.Account{}, invalid("a pasta %q não existe", dir)
		}
		dir = filepath.Clean(full)
	}
	var out Entry
	var id string
	err = s.Reg.Mutate(func(m map[string]Entry) error {
		for oid, o := range m {
			if strings.EqualFold(strings.TrimSpace(label(oid, o)), name) {
				return &ConflictError{Msg: nomeEmUso(oid, o)}
			}
		}
		id = Slug(name)
		for i := 2; ; i++ {
			if _, dup := m[id]; !dup {
				break
			}
			id = fmt.Sprintf("%s-%d", Slug(name), i)
		}
		e := Entry{Name: name, Provider: prov}
		if n.OwnFolder {
			if s.DataDir == "" {
				return invalid("este daemon não tem pasta de dados para criar a pasta da conta")
			}
			p, err := criarPasta(s.DataDir, id)
			if err != nil {
				return err
			}
			dir = p
		}
		if prov == api.ProviderOpenAI {
			e.CodexHome = dir
		} else {
			e.ClaudeConfigDir = dir
		}
		e = Normalize(e)
		// Duas contas na mesma pasta dividiriam o login e as sessões: recusa.
		for oid, o := range m {
			if o.provider() == prov && efetiva(o) == efetiva(e) {
				return &ConflictError{Msg: fmt.Sprintf("a conta %q já usa essa pasta", label(oid, o))}
			}
		}
		maior := -1
		for _, o := range m {
			if o.Order > maior {
				maior = o.Order
			}
		}
		e.Order = maior + 1
		m[id] = e
		out = e
		return nil
	})
	if err != nil {
		return api.Account{}, err
	}
	return s.one(ctx, id, out, 0, false), nil
}

// criarPasta cria <dados>/contas/<id> com modo 700 (a pasta de um nome já usado por uma conta removida é reaproveitada:
// o login e o histórico dela continuam lá). Devolve o caminho com links resolvidos, para a string ser estável.
func criarPasta(dataDir, id string) (string, error) {
	base := filepath.Join(dataDir, "contas")
	for _, d := range []string{base, filepath.Join(base, id)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return "", fmt.Errorf("criar a pasta da conta: %w", err)
		}
		if err := os.Chmod(d, 0o700); err != nil {
			return "", fmt.Errorf("proteger a pasta da conta: %w", err)
		}
	}
	p := filepath.Join(base, id)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p, nil
}

// Rename muda só o nome de exibição; o id não muda (sessões e custo guardam o id).
func (s *Service) Rename(ctx context.Context, id, name string) (api.Account, error) {
	name, err := validName(name)
	if err != nil {
		return api.Account{}, err
	}
	var out Entry
	err = s.Reg.Mutate(func(m map[string]Entry) error {
		e, ok := m[id]
		if !ok {
			return ErrNotFound
		}
		for oid, o := range m {
			if oid != id && strings.EqualFold(strings.TrimSpace(label(oid, o)), name) {
				return &ConflictError{Msg: nomeEmUso(oid, o)}
			}
		}
		e.Name = name
		m[id] = e
		out = e
		return nil
	})
	if err != nil {
		return api.Account{}, err
	}
	return s.one(ctx, id, out, s.live(ctx)[id], false), nil
}

// Remove tira a conta da lista. Recusa se houver sessão viva nela (409). A pasta de login NÃO é apagada: ela tem o
// login e o histórico do agente; recadastrar uma conta com o mesmo nome a reaproveita.
func (s *Service) Remove(ctx context.Context, id string) error {
	return s.Reg.Mutate(func(m map[string]Entry) error {
		e, ok := m[id]
		if !ok {
			return ErrNotFound
		}
		live, err := s.liveStrict(ctx)
		if err != nil {
			return &ConflictError{Msg: "não consegui contar as sessões vivas da conta: tente de novo em instantes"}
		}
		if n := live[id]; n > 0 {
			return &ConflictError{Msg: fmt.Sprintf("a conta %q tem %d sessão(ões) viva(s): encerre antes de remover", label(id, e), n)}
		}
		delete(m, id)
		return nil
	})
}

// loginState diz se o agente está logado na pasta da conta, sem ler segredo nenhum:
// Claude = o item do Keychain existe (consulta só os atributos, sem -w); Codex = auth.json existe na pasta.
func (s *Service) loginState(ctx context.Context, e Entry) string {
	if e.provider() == api.ProviderOpenAI {
		if _, err := os.Stat(filepath.Join(efetiva(e), "auth.json")); err == nil {
			return api.LoginOK
		} else if errors.Is(err, os.ErrNotExist) {
			return api.LoginOut
		}
		return api.LoginUnknown
	}
	return keychainLogin(ctx, dirOf(e))
}

// keychainLogin consulta o item "Claude Code-credentials[-hash]" só pelos atributos (sem ler a senha).
func keychainLogin(ctx context.Context, dir string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, securityBin, "find-generic-password", "-s", KeychainService(ExpandHome(dir)))
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 44 { // errSecItemNotFound
			return api.LoginOut
		}
		return api.LoginUnknown
	}
	return api.LoginOK
}

// Suggestions lista o que há neste Mac para o app oferecer: as pastas padrão (~/.claude, ~/.codex) e as apontadas por
// CLAUDE_CONFIG_DIR / CODEX_HOME. Só leitura: nada é gravado nem copiado. Path "~/.claude" e "~/.codex" = pasta padrão
// (cadastra sem dir); qualquer outro é absoluto (cadastra com dir).
func (s *Service) Suggestions(ctx context.Context) []api.AccountSuggestion {
	m := s.Reg.Snapshot()
	registered := func(prov, dir string) bool {
		for _, e := range m {
			if e.provider() == prov && efetiva(e) == dir {
				return true
			}
		}
		return false
	}
	var out []api.AccountSuggestion
	vistas := map[string]bool{}
	add := func(prov, nome, padrao, env string) {
		def := DefaultDir(prov)
		cands := []string{def}
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			cands = append(cands, filepath.Clean(ExpandHome(v)))
		}
		for _, dir := range cands {
			if dir == "" || vistas[prov+dir] {
				continue
			}
			vistas[prov+dir] = true
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				continue
			}
			path, nm, dirEntry := padrao, nome, ""
			if dir != def {
				path, nm, dirEntry = dir, nome+" ("+filepath.Base(dir)+")", dir
			}
			login := s.loginState(ctx, Entry{Provider: prov, ClaudeConfigDir: dirEntry, CodexHome: dirEntry})
			if login == api.LoginOut {
				continue // pasta sem credencial (ex.: ~/.codex só com tmp/ criado por `codex --version`) não é conta detectada
			}
			out = append(out, api.AccountSuggestion{Provider: prov, Name: nm, Path: path, Login: login, Registered: registered(prov, dir)})
		}
	}
	add(api.ProviderAnthropic, "Claude", "~/.claude", "CLAUDE_CONFIG_DIR")
	add(api.ProviderOpenAI, "Codex", "~/.codex", "CODEX_HOME")
	return out
}

// Roots devolve as pastas de transcrições das contas, para o coletor de custo: <claude_config_dir>/projects e
// <codex_home>/sessions de cada conta, mais as pastas padrão (sem duplicar; o coletor resolve links).
func (s *Service) Roots() (claude, codex []string) {
	for _, e := range s.Reg.Snapshot() {
		if e.provider() == api.ProviderOpenAI {
			codex = append(codex, filepath.Join(efetiva(e), "sessions"))
		} else {
			claude = append(claude, filepath.Join(efetiva(e), "projects"))
		}
	}
	return claude, codex
}

// RootsByAccount devolve, por id de conta, as pastas de transcrições dela (<claude_config_dir>/projects ou
// <codex_home>/sessions), as mesmas de Roots. O coletor de custo usa para dizer de qual conta é cada transcrição
// (plano 66); lido a cada passada, então cadastrar, renomear ou remover conta vale sem reiniciar. A conta sem pasta
// própria (login padrão) aponta para ~/.claude/projects ou ~/.codex/sessions.
func (s *Service) RootsByAccount() map[string][]string {
	out := map[string][]string{}
	for id, e := range s.Reg.Snapshot() {
		if e.provider() == api.ProviderOpenAI {
			out[id] = []string{filepath.Join(efetiva(e), "sessions")}
		} else {
			out[id] = []string{filepath.Join(efetiva(e), "projects")}
		}
	}
	return out
}

// Login devolve a conta como o launcher precisa (pastas de login); conta inexistente = pastas padrão.
func (s *Service) Login(id string) Entry {
	e, _ := s.Reg.Get(id)
	return e
}
