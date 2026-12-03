package ciclo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 190: planos declaram arquivos, recursos e dependências. Plano do formato novo sem arquivos OU sem recursos roda em série;
// o mesmo recurso em dois planos não roda junto; depende_de segura até concluir; plano antigo (sem as seções) abre como sempre.

// mdPlano190 escreve o NN-plano.md no formato novo. arquivos/recursos/dep: "" = "(não declarado)", "nenhum" = lista vazia explícita.
func mdPlano190(n int, arquivos, recursos, dep string) string {
	sec := func(nome, v string) string {
		if v == "" {
			v = "(não declarado)"
		} else if v != "nenhum" {
			var b strings.Builder
			for _, it := range strings.Split(v, ",") {
				b.WriteString("- " + strings.TrimSpace(it) + "\n")
			}
			v = strings.TrimSpace(b.String())
		}
		return "## " + nome + "\n\n" + v + "\n\n"
	}
	return "# Plano " + string(rune('0'+n/10)) + string(rune('0'+n%10)) + " — Frente\n\nEsforço: x\n\n## Contexto\n\nalgo\n\n" +
		sec("Arquivos", arquivos) + sec("Recursos", recursos) + sec("Depende de", dep) +
		"## Itens\n\n- [ ] a\n\n## Pronto quando\n\n- [cmd] go test ./...\n"
}

func (e *env) abrePlanoArq(ctx context.Context, slug string, n int) (api.Session, error) {
	s, _, err := e.svc.opt.Abrir(ctx, api.CreateSessionRequest{ParentID: &e.mae, Papel: api.PapelExecutar, Ciclo: slug, PlanN: n, PlanoArquivo: true}, "t:"+slug+string(rune('0'+n)), "h")
	return s, err
}

func TestRegrasDePlanoComRecursosEDependencias(t *testing.T) {
	const slug = "regras"
	antigo := "# Plano 01 — Antigo\n\n## Contexto\n\nArquivos: daemon/x/\n\n## Pronto quando\n\n- x\n"
	tabela := []struct {
		nome    string
		planos  map[string]string
		abre    []int // planos abertos em ordem; o último é o que o caso examina
		espera  bool  // o último fica em espera (conflito com motivo)
		motivo  string
		antes   func(e *env, ctx context.Context, abertas map[int]string)
		aviso   bool // COORDENACAO registra aviso de plano sem campos
		semErro bool
	}{
		{nome: "plano sem recursos vira serial enquanto outra executora vive",
			planos: map[string]string{"01-a.md": mdPlano190(1, "daemon/a/", "nenhum", "nenhum"), "02-b.md": mdPlano190(2, "daemon/b/", "", "nenhum")},
			abre:   []int{1, 2}, espera: true, motivo: "série"},
		{nome: "plano sem arquivos também é serial",
			planos: map[string]string{"01-a.md": mdPlano190(1, "daemon/a/", "nenhum", "nenhum"), "02-b.md": mdPlano190(2, "", "nenhum", "nenhum")},
			abre:   []int{1, 2}, espera: true, motivo: "série"},
		{nome: "plano serial abre sozinho (nenhuma outra viva)",
			planos: map[string]string{"02-b.md": mdPlano190(2, "daemon/b/", "", "nenhum")},
			abre:   []int{2}},
		{nome: "plano em série segura quem chega depois dele",
			planos: map[string]string{"01-a.md": mdPlano190(1, "", "nenhum", "nenhum"), "02-b.md": mdPlano190(2, "daemon/b/", "nenhum", "nenhum")},
			abre:   []int{1, 2}, espera: true, motivo: "série"},
		{nome: "lista vazia explícita vale: dois planos declarados rodam juntos",
			planos: map[string]string{"01-a.md": mdPlano190(1, "daemon/a/", "nenhum", "nenhum"), "02-b.md": mdPlano190(2, "daemon/b/", "nenhum", "nenhum")},
			abre:   []int{1, 2}},
		{nome: "mesmo recurso em dois planos não roda junto",
			planos: map[string]string{"01-a.md": mdPlano190(1, "daemon/a/", "porta 17421, Daemon de teste", "nenhum"), "02-b.md": mdPlano190(2, "daemon/b/", "  PORTA   17421 ", "nenhum")},
			abre:   []int{1, 2}, espera: true, motivo: "porta 17421"},
		{nome: "recursos diferentes rodam juntos",
			planos: map[string]string{"01-a.md": mdPlano190(1, "daemon/a/", "porta 17421", "nenhum"), "02-b.md": mdPlano190(2, "daemon/b/", "porta 17422", "nenhum")},
			abre:   []int{1, 2}},
		{nome: "mesmo recurso libera quando a primeira concluiu",
			planos: map[string]string{"01-a.md": mdPlano190(1, "daemon/a/", "banco de teste", "nenhum"), "02-b.md": mdPlano190(2, "daemon/b/", "banco de teste", "nenhum")},
			abre:   []int{1, 2}, antes: func(e *env, ctx context.Context, ab map[int]string) { _ = e.st.SetConcluded(ctx, ab[1], true) }},
		{nome: "depende_de segura até o plano citado concluir",
			planos: map[string]string{"01-a.md": mdPlano190(1, "daemon/a/", "nenhum", "nenhum"), "02-b.md": mdPlano190(2, "daemon/b/", "nenhum", "1")},
			abre:   []int{1, 2}, espera: true, motivo: "depende do plano 1"},
		{nome: "depende_de libera depois de concluído",
			planos: map[string]string{"01-a.md": mdPlano190(1, "daemon/a/", "nenhum", "nenhum"), "02-b.md": mdPlano190(2, "daemon/b/", "nenhum", "1")},
			abre:   []int{1, 2}, antes: func(e *env, ctx context.Context, ab map[int]string) { _ = e.st.SetConcluded(ctx, ab[1], true) }},
		{nome: "depende_de de plano que nunca abriu segura",
			planos: map[string]string{"01-a.md": mdPlano190(1, "daemon/a/", "nenhum", "nenhum"), "02-b.md": mdPlano190(2, "daemon/b/", "nenhum", "1")},
			abre:   []int{2}, espera: true, motivo: "depende do plano 1"},
		{nome: "plano antigo sem campos segue abrindo, mesmo com outra executora viva, e avisa",
			planos: map[string]string{"01-a.md": antigo, "02-b.md": strings.Replace(antigo, "Plano 01", "Plano 02", 1)},
			abre:   []int{1, 2}, aviso: true},
	}
	for _, c := range tabela {
		t.Run(c.nome, func(t *testing.T) {
			e := novoEnv(t)
			e.pastaSo(slug, c.planos)
			e.ligaAuto(nil, 8)
			ctx := context.Background()
			abertas := map[int]string{}
			for i, n := range c.abre {
				if i == len(c.abre)-1 && c.antes != nil {
					c.antes(e, ctx, abertas)
				}
				s, err := e.abrePlanoArq(ctx, slug, n)
				if i < len(c.abre)-1 {
					if err != nil {
						t.Fatalf("plano %d devia abrir: %v", n, err)
					}
					abertas[n] = s.ID
					continue
				}
				if c.espera {
					if err == nil {
						t.Fatalf("plano %d devia ficar em espera (%s)", n, c.motivo)
					}
					if code(err) != CodePlanoEspera || !strings.Contains(err.Error(), c.motivo) {
						t.Fatalf("erro = %v (código %q), queria espera com %q", err, code(err), c.motivo)
					}
					return
				}
				if err != nil {
					t.Fatalf("plano %d devia abrir: %v", n, err)
				}
			}
			if c.aviso {
				b, _ := os.ReadFile(filepath.Join(e.pasta, PastaPodium, "esforcos", slug, NomeCoordenacao))
				if !strings.Contains(string(b), EvPlanoSemCampos) {
					t.Fatalf("COORDENACAO sem aviso de plano sem campos:\n%s", b)
				}
			}
		})
	}
}
