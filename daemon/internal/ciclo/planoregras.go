package ciclo

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 190: o plano em arquivo declara os arquivos que toca, os recursos compartilhados que o worktree não isola (porta fixa, banco de
// teste, daemon de teste, pasta de dados, conta/cota, servidor de homologação) e de quais planos depende. As regras (aplicadas ao abrir a
// executora, no automático e no criar_sessao, porque os dois passam por Preparar):
//   - plano do formato novo sem arquivos OU sem recursos declarados é SERIAL: não abre enquanto outra executora do esforço estiver viva;
//   - dois planos com o mesmo recurso não rodam juntos (o 2º espera);
//   - depende_de só abre com os planos citados concluídos;
//   - plano antigo (sem a seção "Recursos") abre como sempre; só registra um aviso no COORDENACAO.
//
// "Declarado" inclui a lista vazia explícita ("nenhum"). Quem espera recebe o motivo (409 plano_em_espera) e o COORDENACAO registra.

// CamposPlano é o que um NN-plano.md declara. Campos=false: plano antigo (sem a seção "## Recursos"), que nunca espera.
type CamposPlano struct {
	Campos                     bool
	Arquivos, Recursos         []string
	ArquivosDecl, RecursosDecl bool
	DependeDe                  []int
}

var (
	reSecaoPlano  = regexp.MustCompile(`^##\s+(.+?)\s*$`)
	reLinhaArqs   = regexp.MustCompile(`(?i)^Arquivos\s*:\s*(.+)$`)
	reNaoDeclarou = regexp.MustCompile(`(?i)^\(?\s*n[ãa]o declarad[oa]s?\s*\)?\.?$`)
	reNenhum      = regexp.MustCompile(`(?i)^\(?\s*(nenhum|nenhuma|vazio|-)\s*\)?\.?$`)
)

// NormalizarRecurso põe o recurso em forma comparável: minúsculas e espaços colapsados ("  Porta   17421 " == "porta 17421").
func NormalizarRecurso(r string) string { return strings.ToLower(strings.Join(strings.Fields(r), " ")) }

// itensDaSecao devolve os itens de uma seção ("- a", "- b" ou "a, b") e se ela declara algo (lista com itens ou "nenhum").
func itensDaSecao(linhas []string) (itens []string, declarou bool) {
	for _, l := range linhas {
		l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- "))
		switch {
		case l == "":
		case reNaoDeclarou.MatchString(l):
			return nil, false
		case reNenhum.MatchString(l):
			declarou = true
		default:
			declarou = true
			itens = append(itens, l)
		}
	}
	return itens, declarou
}

// lerCamposPlano lê as seções "Arquivos", "Recursos" e "Depende de" do markdown (e, no plano sem a seção Arquivos, a linha
// "Arquivos: a, b" do contexto). Sem a seção "Recursos" o plano é antigo: Campos=false.
func lerCamposPlano(md string) CamposPlano {
	var c CamposPlano
	secoes := map[string][]string{}
	atual := ""
	for _, l := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		t := strings.TrimRight(l, " \t")
		if m := reSecaoPlano.FindStringSubmatch(t); m != nil {
			atual = strings.ToLower(m[1])
			if _, ok := secoes[atual]; !ok {
				secoes[atual] = []string{}
			}
			continue
		}
		if atual != "" {
			secoes[atual] = append(secoes[atual], t)
		}
	}
	_, c.Campos = secoes["recursos"]
	if c.Campos {
		c.Recursos, c.RecursosDecl = itensDaSecao(secoes["recursos"])
		c.Arquivos, c.ArquivosDecl = itensDaSecao(secoes["arquivos"])
		deps, _ := itensDaSecao(secoes["depende de"])
		for _, d := range deps {
			for _, tok := range strings.FieldsFunc(d, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
				if n, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(tok), "plano")); err == nil && n > 0 {
					c.DependeDe = append(c.DependeDe, n)
				}
			}
		}
	}
	if !c.ArquivosDecl { // plano escrito à mão (ou antigo): "Arquivos: a, b" no contexto
		for _, l := range strings.Split(md, "\n") {
			if m := reLinhaArqs.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
				for _, a := range strings.Split(m[1], ",") {
					if a = strings.TrimSpace(a); a != "" {
						c.Arquivos = append(c.Arquivos, a)
						c.ArquivosDecl = true
					}
				}
			}
		}
	}
	return c
}

// LerCampos é lerCamposPlano para quem está fora do pacote (o MCP avisa a orquestradora de plano antigo ou em série).
func LerCampos(md string) CamposPlano { return lerCamposPlano(md) }

// Descricao diz, em uma frase, como o daemon vai tratar o plano ("" = declarado por inteiro).
func (c CamposPlano) Descricao() string {
	switch {
	case !c.Campos:
		return "plano antigo, sem as seções Recursos e Depende de: abre sem espera por recurso ou série (declare-as com criar_plano para o daemon coordenar)"
	case c.Serial():
		return "plano sem " + c.semDeclarar() + " declarados: roda em série (só abre quando nenhuma outra executora do esforço está viva)"
	}
	return ""
}

// jsonLista grava a lista como o banco guarda: "" = não declarado, "[]" = vazio explícito.
func jsonLista[T any](v []T, declarou bool) string {
	if !declarou {
		return ""
	}
	if v == nil {
		v = []T{}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (c CamposPlano) paraBanco(p *store.EffortPlano) {
	p.Campos = c.Campos
	p.Arquivos = jsonLista(c.Arquivos, c.ArquivosDecl)
	p.Recursos = jsonLista(c.Recursos, c.RecursosDecl)
	p.DependeDe = jsonLista(c.DependeDe, len(c.DependeDe) > 0)
}

// camposDoBanco é o inverso de paraBanco.
func camposDoBanco(p store.EffortPlano) CamposPlano {
	c := CamposPlano{Campos: p.Campos}
	if p.Arquivos != "" {
		c.ArquivosDecl = json.Unmarshal([]byte(p.Arquivos), &c.Arquivos) == nil
	}
	if p.Recursos != "" {
		c.RecursosDecl = json.Unmarshal([]byte(p.Recursos), &c.Recursos) == nil
	}
	if p.DependeDe != "" {
		_ = json.Unmarshal([]byte(p.DependeDe), &c.DependeDe)
	}
	return c
}

// Serial: plano do formato novo sem arquivos ou sem recursos declarados.
func (c CamposPlano) Serial() bool { return c.Campos && (!c.ArquivosDecl || !c.RecursosDecl) }

func (c CamposPlano) semDeclarar() string {
	var f []string
	if !c.ArquivosDecl {
		f = append(f, "arquivos")
	}
	if !c.RecursosDecl {
		f = append(f, "recursos")
	}
	return strings.Join(f, " e ")
}

// regrasDoPlano devolve o motivo da espera ("" = pode abrir) e se o plano é antigo (sem os campos). ses são as sessões do esforço;
// subst é a sessão que está sendo rotacionada (não conta como viva).
func (s *Service) regrasDoPlano(ctx context.Context, e store.Effort, pa store.EffortPlano, ses []store.EffortSessionRow, subst string) (motivo string, antigo bool, err error) {
	cur := camposDoBanco(pa)
	if !cur.Campos {
		return "", true, nil
	}
	concluida := map[int]bool{}
	vivas := map[int]bool{}
	for _, x := range ses {
		if x.Papel != api.PapelExecutar || x.SessionID == subst {
			continue
		}
		switch {
		case x.Concluded:
			concluida[x.PlanN] = true
		case !x.Ended:
			vivas[x.PlanN] = true
		}
	}
	vivas[pa.N] = false
	for _, d := range cur.DependeDe {
		ok := concluida[d]
		if !ok {
			if dp, err := s.st.EffortPlanoN(ctx, e.ID, d); err == nil && statusDoArquivo(dp.Path) == "concluido" {
				ok = true
			}
		}
		if !ok {
			return fmt.Sprintf("depende do plano %d, que ainda não concluiu", d), false, nil
		}
	}
	var rodando []int
	for n, v := range vivas {
		if v {
			rodando = append(rodando, n)
		}
	}
	sort.Ints(rodando)
	if cur.Serial() && len(rodando) > 0 {
		return fmt.Sprintf("não declara %s, então roda em série (sozinho no esforço), e o plano %d está rodando; declare arquivos e recursos (lista vazia explícita vale) para poder rodar em paralelo", cur.semDeclarar(), rodando[0]), false, nil
	}
	meus := map[string]string{}
	for _, r := range cur.Recursos {
		meus[NormalizarRecurso(r)] = r
	}
	for _, n := range rodando {
		op, err := s.st.EffortPlanoN(ctx, e.ID, n)
		if err != nil {
			continue
		}
		oc := camposDoBanco(op)
		if oc.Serial() {
			return fmt.Sprintf("o plano %d roda em série (não declara %s) e está rodando", n, oc.semDeclarar()), false, nil
		}
		for _, r := range oc.Recursos {
			if _, ok := meus[NormalizarRecurso(r)]; ok {
				return fmt.Sprintf("o recurso %q já está em uso pelo plano %d, que está rodando", NormalizarRecurso(r), n), false, nil
			}
		}
	}
	return "", false, nil
}

// aplicarRegrasDoPlano aplica regrasDoPlano na abertura: espera vira 409 plano_em_espera (com o motivo, também no COORDENACAO);
// plano antigo abre e deixa um aviso no COORDENACAO.
func (s *Service) aplicarRegrasDoPlano(ctx context.Context, e store.Effort, pa store.EffortPlano, ses []store.EffortSessionRow, subst string) error {
	motivo, antigo, err := s.regrasDoPlano(ctx, e, pa, ses, subst)
	if err != nil {
		return err
	}
	if motivo != "" {
		s.coordenarEvento(ctx, e.ID, EvPlanoEspera, pa.N, motivo)
		return &ConflictError{Code: CodePlanoEspera, Msg: fmt.Sprintf("o plano %d espera: %s. Abra de novo quando liberar (esperar_filhas avisa quando a outra executora termina)", pa.N, motivo)}
	}
	if antigo {
		s.coordenarEvento(ctx, e.ID, EvPlanoSemCampos, pa.N, "plano antigo, sem as seções Recursos e Depende de: abriu como sempre, sem espera por recurso ou série; declare-as (criar_plano recursos=[...] depende_de=[...]) para o daemon coordenar")
	}
	return nil
}
