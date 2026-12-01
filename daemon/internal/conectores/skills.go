package conectores

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

const descricaoMax = 300

var nomeSkillOK = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:\-]{0,79}$`)

// Skills lista as skills que o Claude Code enxerga numa sessão: as do usuário (<config>/skills), as do projeto (.claude/skills da
// pasta e das pastas acima, até o home) e as dos plugins instalados (<install>/skills, nomeadas plugin:skill). configDir "" = ~/.claude.
// Só nome e descrição saem; o corpo do SKILL.md nunca é lido além do cabeçalho.
type Skills struct {
	TTL time.Duration // padrão 20 s

	mu    sync.Mutex
	cache map[string]skillsCache
}

type skillsCache struct {
	em   time.Time
	list []api.Skill
}

// Listar devolve as skills de (configDir, folder) em ordem alfabética, sem repetir nome (projeto > usuário > plugin).
func (s *Skills) Listar(configDir, folder string) []api.Skill {
	ttl := s.TTL
	if ttl <= 0 {
		ttl = 20 * time.Second
	}
	k := configDir + "\x00" + folder
	s.mu.Lock()
	if c, ok := s.cache[k]; ok && time.Since(c.em) < ttl {
		out := append([]api.Skill(nil), c.list...)
		s.mu.Unlock()
		return out
	}
	s.mu.Unlock()
	out := ListarSkills(configDir, folder)
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[string]skillsCache{}
	}
	s.cache[k] = skillsCache{em: time.Now(), list: out}
	s.mu.Unlock()
	return append([]api.Skill(nil), out...)
}

// ListarSkills é Skills.Listar sem cache.
func ListarSkills(configDir, folder string) []api.Skill {
	if configDir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			configDir = filepath.Join(h, ".claude")
		}
	}
	var out []api.Skill
	vistos := map[string]bool{}
	add := func(lista []api.Skill) {
		for _, sk := range lista {
			if !vistos[sk.Nome] {
				vistos[sk.Nome] = true
				out = append(out, sk)
			}
		}
	}
	if folder != "" {
		d := folder
		home, _ := os.UserHomeDir()
		for i := 0; i < 12; i++ {
			add(lerPastaDeSkills(filepath.Join(d, ".claude", "skills"), "", api.SkillOrigemProjeto))
			up := filepath.Dir(d)
			if up == d || d == home {
				break
			}
			d = up
		}
	}
	if configDir != "" {
		add(lerPastaDeSkills(filepath.Join(configDir, "skills"), "", api.SkillOrigemUsuario))
		for _, p := range pluginsInstalados(configDir) {
			add(lerPastaDeSkills(filepath.Join(p.caminho, "skills"), p.nome+":", api.SkillOrigemPlugin))
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Nome) < strings.ToLower(out[j].Nome) })
	return out
}

type pluginInst struct{ nome, caminho string }

// pluginsInstalados lê <config>/plugins/installed_plugins.json (v1 e v2). Só nome e caminho de instalação.
func pluginsInstalados(configDir string) []pluginInst {
	b, err := os.ReadFile(filepath.Join(configDir, "plugins", "installed_plugins.json"))
	if err != nil {
		return nil
	}
	var raw struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	var out []pluginInst
	for id, v := range raw.Plugins {
		nome := id
		if i := strings.Index(id, "@"); i > 0 {
			nome = id[:i]
		}
		var lista []struct {
			InstallPath string `json:"installPath"`
		}
		if json.Unmarshal(v, &lista) != nil {
			var um struct {
				InstallPath string `json:"installPath"`
			}
			if json.Unmarshal(v, &um) != nil || um.InstallPath == "" {
				continue
			}
			lista = append(lista, um)
		}
		for _, l := range lista {
			if l.InstallPath != "" {
				out = append(out, pluginInst{nome: nome, caminho: l.InstallPath})
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].nome < out[j].nome })
	return out
}

func lerPastaDeSkills(dir, prefixo, origem string) []api.Skill {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []api.Skill
	for _, e := range ents {
		sub := filepath.Join(dir, e.Name())
		if st, err := os.Stat(sub); err != nil || !st.IsDir() { // segue link simbólico para a pasta
			continue
		}
		f, err := os.Open(filepath.Join(sub, "SKILL.md"))
		if err != nil {
			continue
		}
		cab := make([]byte, 8192)
		n, _ := f.Read(cab)
		_ = f.Close()
		fm := cabecalho(string(cab[:n]))
		if strings.EqualFold(fm["user-invocable"], "false") {
			continue
		}
		nome := fm["name"]
		if nome == "" {
			nome = e.Name()
		}
		nome = prefixo + nome
		if !nomeSkillOK.MatchString(nome) {
			continue
		}
		out = append(out, api.Skill{Nome: nome, Descricao: cortar(fm["description"], descricaoMax), Origem: origem})
	}
	return out
}

// cabecalho lê o frontmatter YAML simples do SKILL.md (chave: valor; valor em bloco `>` ou `|` vira uma linha).
func cabecalho(txt string) map[string]string {
	out := map[string]string{}
	txt = strings.ReplaceAll(txt, "\r\n", "\n")
	if !strings.HasPrefix(txt, "---\n") {
		return out
	}
	txt = txt[4:]
	if i := strings.Index(txt, "\n---"); i >= 0 {
		txt = txt[:i]
	}
	linhas := strings.Split(txt, "\n")
	for i := 0; i < len(linhas); i++ {
		ln := linhas[i]
		if ln == "" || ln[0] == ' ' || ln[0] == '\t' || ln[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if v == ">" || v == "|" || v == ">-" || v == "|-" || v == ">+" || v == "|+" {
			var partes []string
			for i+1 < len(linhas) && (linhas[i+1] == "" || linhas[i+1][0] == ' ' || linhas[i+1][0] == '\t') {
				i++
				if t := strings.TrimSpace(linhas[i]); t != "" {
					partes = append(partes, t)
				}
			}
			v = strings.Join(partes, " ")
		}
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		out[strings.ToLower(k)] = v
	}
	return out
}

func cortar(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max-1]) + "…"
}
