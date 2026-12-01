package conectores

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

func escreve(t *testing.T, caminho, txt string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(caminho), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caminho, []byte(txt), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListarSkillsDeUsuarioProjetoEPlugin(t *testing.T) {
	cfg, proj := t.TempDir(), t.TempDir()
	escreve(t, filepath.Join(cfg, "skills", "depurar", "SKILL.md"), "---\nname: depurar\ndescription: Acha a causa raiz.\n---\ncorpo SEGREDO-CORPO\n")
	escreve(t, filepath.Join(cfg, "skills", "bloco", "SKILL.md"), "---\nname: bloco\ndescription: >\n  Descrição em\n  duas linhas.\n---\n")
	escreve(t, filepath.Join(cfg, "skills", "oculta", "SKILL.md"), "---\nname: oculta\ndescription: Não se digita.\nuser-invocable: false\n---\n")
	escreve(t, filepath.Join(cfg, "skills", "sem-cabecalho", "SKILL.md"), "só texto\n")
	escreve(t, filepath.Join(proj, ".claude", "skills", "entregar", "SKILL.md"), "---\nname: entregar\ndescription: Fecha a tarefa.\n---\n")
	escreve(t, filepath.Join(proj, ".claude", "skills", "depurar", "SKILL.md"), "---\nname: depurar\ndescription: Versão do projeto.\n---\n") // projeto ganha do usuário
	inst := t.TempDir()
	escreve(t, filepath.Join(inst, "skills", "revisar", "SKILL.md"), "---\nname: revisar\ndescription: Revisa o diff.\n---\n")
	escreve(t, filepath.Join(cfg, "plugins", "installed_plugins.json"), `{"version":2,"plugins":{"util@mkt":[{"installPath":"`+inst+`"}]}}`)

	got := ListarSkills(cfg, proj)
	var nomes []string
	for _, s := range got {
		nomes = append(nomes, s.Origem+":"+s.Nome)
		if strings.Contains(s.Descricao, "SEGREDO-CORPO") {
			t.Error("o corpo do SKILL.md vazou para a descrição")
		}
	}
	want := []string{"usuario:bloco", "projeto:depurar", "projeto:entregar", "usuario:sem-cabecalho", "plugin:util:revisar"}
	if !reflect.DeepEqual(nomes, want) {
		t.Fatalf("skills = %v\nquer     %v", nomes, want)
	}
	for _, s := range got {
		if s.Nome == "bloco" && s.Descricao != "Descrição em duas linhas." {
			t.Errorf("bloco >: %q", s.Descricao)
		}
		if s.Nome == "depurar" && s.Descricao != "Versão do projeto." {
			t.Errorf("projeto devia ganhar: %q", s.Descricao)
		}
	}
	// sem pasta e sem config: lista vazia, sem pânico
	if l := ListarSkills(t.TempDir(), ""); len(l) != 0 {
		t.Errorf("vazio: %v", l)
	}
	var _ []api.Skill = got
}

func TestSkillsDescricaoLongaECache(t *testing.T) {
	cfg := t.TempDir()
	escreve(t, filepath.Join(cfg, "skills", "longa", "SKILL.md"), "---\nname: longa\ndescription: "+strings.Repeat("ã", 500)+"\n---\n")
	s := &Skills{}
	l := s.Listar(cfg, "")
	if len(l) != 1 || len([]rune(l[0].Descricao)) > 300 {
		t.Fatalf("descrição longa: %d itens, %d runas", len(l), len([]rune(l[0].Descricao)))
	}
	escreve(t, filepath.Join(cfg, "skills", "nova", "SKILL.md"), "---\nname: nova\ndescription: x\n---\n")
	if l2 := s.Listar(cfg, ""); len(l2) != 1 {
		t.Errorf("dentro do TTL devia vir do cache, veio %d itens", len(l2))
	}
}
