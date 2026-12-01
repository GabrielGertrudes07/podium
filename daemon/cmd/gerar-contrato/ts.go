package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// Dicas são as decisões de forma do TypeScript que o Go não expressa (alias de enum num campo string, campo opcional
// sem omitempty, nome diferente). Vêm de dicas.txt; dica que aponta para algo que não existe mais é erro.
type Dicas struct {
	Nome        map[string]string // struct Go -> nome TS
	Ignorar     map[string]bool   // struct Go fora do TS
	Enums       []Enum
	Campo       map[string]string // "Struct.json" -> tipo TS
	Opcional    map[string]bool   // "Struct.json" -> true (opcional) / false (obrigatório)
	usadas      map[string]bool
	enumUsadoCt map[string]bool
}

// Enum é uma união de strings TS montada com constantes string do Go. Cada padrão é: o nome exato de uma constante; um
// prefixo terminado em * (todas as que começam assim); A..B (da constante A até a B, na ordem do fonte); ou +valor (um valor
// que o Go não tem como constante, acrescentado ao fim).
type Enum struct {
	Nome    string
	Padroes []string
}

type constante struct {
	Nome, Valor, Comentario string
}

type campo struct {
	JSON, Tipo, Doc, Fim string
	Opcional             bool
}

type estrutura struct {
	Go, Doc string
	Campos  []campo
}

// Resultado da leitura do pacote api.
type pacote struct {
	Constantes []constante
	Estruturas []estrutura
}

func limpaComentario(g *ast.CommentGroup) string {
	if g == nil {
		return ""
	}
	t := strings.TrimSpace(g.Text())
	t = strings.Join(strings.Fields(t), " ")
	return strings.ReplaceAll(t, "*/", "* /")
}

// lerPacote lê os .go (sem _test) de dir: types.go primeiro, depois os demais em ordem alfabética.
func lerPacote(dir string) (*pacote, error) {
	fset := token.NewFileSet()
	arquivos, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	var nomes []string
	for _, a := range arquivos {
		if strings.HasSuffix(a, "_test.go") {
			continue
		}
		nomes = append(nomes, a)
	}
	sort.SliceStable(nomes, func(i, j int) bool {
		ti, tj := filepath.Base(nomes[i]) == "types.go", filepath.Base(nomes[j]) == "types.go"
		if ti != tj {
			return ti
		}
		return nomes[i] < nomes[j]
	})
	p := &pacote{}
	for _, nome := range nomes {
		f, err := parser.ParseFile(fset, nome, nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			switch gd.Tok {
			case token.CONST:
				for _, sp := range gd.Specs {
					vs := sp.(*ast.ValueSpec)
					for i, n := range vs.Names {
						if !n.IsExported() || i >= len(vs.Values) {
							continue
						}
						bl, ok := vs.Values[i].(*ast.BasicLit)
						if !ok || bl.Kind != token.STRING {
							continue
						}
						v, err := strconv.Unquote(bl.Value)
						if err != nil {
							return nil, err
						}
						c := limpaComentario(vs.Comment)
						if c == "" {
							c = limpaComentario(vs.Doc)
						}
						p.Constantes = append(p.Constantes, constante{n.Name, v, c})
					}
				}
			case token.TYPE:
				for _, sp := range gd.Specs {
					ts := sp.(*ast.TypeSpec)
					st, ok := ts.Type.(*ast.StructType)
					if !ok || !ts.Name.IsExported() {
						continue
					}
					doc := limpaComentario(ts.Doc)
					if doc == "" && len(gd.Specs) == 1 {
						doc = limpaComentario(gd.Doc)
					}
					e := estrutura{Go: ts.Name.Name, Doc: doc}
					for _, fl := range st.Fields.List {
						if len(fl.Names) == 0 {
							return nil, fmt.Errorf("%s: campo embutido em %s não é suportado", nome, ts.Name.Name)
						}
						if fl.Tag == nil {
							continue
						}
						tag, _ := strconv.Unquote(fl.Tag.Value)
						j := reflect.StructTag(tag).Get("json")
						if j == "" || j == "-" {
							continue
						}
						partes := strings.Split(j, ",")
						tipo, err := tipoTS(fl.Type)
						if err != nil {
							return nil, fmt.Errorf("%s.%s: %w", ts.Name.Name, fl.Names[0].Name, err)
						}
						c := campo{JSON: partes[0], Tipo: tipo, Doc: limpaComentario(fl.Doc), Fim: limpaComentario(fl.Comment)}
						for _, o := range partes[1:] {
							if o == "omitempty" || o == "omitzero" {
								c.Opcional = true
							}
						}
						if _, ptr := fl.Type.(*ast.StarExpr); ptr && c.Opcional {
							c.Tipo = strings.TrimSuffix(c.Tipo, " | null") // omitempty: o ponteiro nulo some, nunca vai como null
						}
						e.Campos = append(e.Campos, c)
					}
					p.Estruturas = append(p.Estruturas, e)
				}
			}
		}
	}
	return p, nil
}

// tipoTS converte o tipo Go do campo no TS padrão; nomes de struct saem com o nome Go (renomeados depois, em emitir).
func tipoTS(e ast.Expr) (string, error) {
	switch t := e.(type) {
	case *ast.Ident:
		switch t.Name {
		case "string":
			return "string", nil
		case "bool":
			return "boolean", nil
		case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "float32", "float64":
			return "number", nil
		case "any":
			return "unknown", nil
		}
		return "\x00" + t.Name + "\x00", nil // referência a tipo do pacote: nome resolvido em emitir
	case *ast.StarExpr:
		i, err := tipoTS(t.X)
		return i + " | null", err
	case *ast.ArrayType:
		i, err := tipoTS(t.Elt)
		if strings.Contains(i, " | ") {
			i = "(" + i + ")"
		}
		return i + "[]", err
	case *ast.MapType:
		k, err := tipoTS(t.Key)
		if err != nil {
			return "", err
		}
		v, err := tipoTS(t.Value)
		return "Record<" + k + ", " + v + ">", err
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok {
			switch x.Name + "." + t.Sel.Name {
			case "time.Time":
				return "string", nil // RFC 3339 UTC
			case "json.RawMessage":
				return "unknown", nil
			}
		}
		return "", fmt.Errorf("tipo %T.%s sem mapeamento para TS", t.X, t.Sel.Name)
	case *ast.InterfaceType:
		return "unknown", nil
	}
	return "", fmt.Errorf("tipo Go %T sem mapeamento para TS", e)
}

func parseDicas(texto string) (*Dicas, error) {
	d := &Dicas{Nome: map[string]string{}, Ignorar: map[string]bool{}, Campo: map[string]string{}, Opcional: map[string]bool{}, usadas: map[string]bool{}}
	for n, linha := range strings.Split(texto, "\n") {
		if i := strings.Index(linha, " #"); i >= 0 {
			linha = linha[:i]
		}
		linha = strings.TrimSpace(linha)
		if linha == "" || strings.HasPrefix(linha, "#") {
			continue
		}
		f := strings.Fields(linha)
		erro := func(m string) error { return fmt.Errorf("dicas.txt:%d: %s: %q", n+1, m, linha) }
		switch f[0] {
		case "nome":
			if len(f) != 3 {
				return nil, erro("use: nome StructGo NomeTS")
			}
			d.Nome[f[1]] = f[2]
		case "ignorar":
			if len(f) != 2 {
				return nil, erro("use: ignorar StructGo")
			}
			d.Ignorar[f[1]] = true
		case "enum":
			if len(f) < 3 {
				return nil, erro("use: enum NomeTS Constante|Prefixo* ...")
			}
			d.Enums = append(d.Enums, Enum{Nome: f[1], Padroes: f[2:]})
		case "campo":
			if len(f) < 3 {
				return nil, erro("use: campo Struct.json tipo TS")
			}
			d.Campo[f[1]] = strings.Join(f[2:], " ")
		case "opcional", "obrigatorio":
			if len(f) != 2 {
				return nil, erro("use: opcional Struct.json")
			}
			d.Opcional[f[1]] = f[0] == "opcional"
		default:
			return nil, erro("diretiva desconhecida")
		}
	}
	return d, nil
}

func (d *Dicas) nomeTS(goNome string) string {
	if n, ok := d.Nome[goNome]; ok {
		return n
	}
	return goNome
}

func comentarioLinha(prefixo, texto string) string {
	if texto == "" {
		return ""
	}
	return prefixo + texto
}

// gerarTS monta o docs/types.ts: enums, interfaces e, ao fim, o bloco escrito à mão (manual).
func gerarTS(p *pacote, d *Dicas, manual string) (string, error) {
	var b strings.Builder
	b.WriteString("// GERADO por daemon/cmd/gerar-contrato a partir de daemon/internal/api. NÃO edite à mão: rode `go generate ./internal/api`.\n")
	b.WriteString("// O que o Go não expressa (uniões de eventos, tipos só do TS) fica em docs/types.manual.ts e entra no fim deste arquivo.\n")
	b.WriteString("// Contrato: docs/API.md (v1). O teste de contrato (daemon/internal/fake/contract_test.go) confere campos e enums contra o Go.\n\n")

	existe := map[string]bool{}
	for _, e := range p.Estruturas {
		existe[e.Go] = true
	}
	for k := range d.Nome {
		if !existe[k] {
			return "", fmt.Errorf("dicas.txt: nome %s não é uma struct do pacote", k)
		}
	}
	for k := range d.Ignorar {
		if !existe[k] {
			return "", fmt.Errorf("dicas.txt: ignorar %s não é uma struct do pacote", k)
		}
	}

	// enums
	usadas := map[string]bool{}
	for _, en := range d.Enums {
		membros, err := membrosDoEnum(p.Constantes, en)
		if err != nil {
			return "", err
		}
		comComentario := false
		for _, m := range membros {
			if m.Comentario != "" {
				comComentario = true
			}
		}
		if comComentario || len(membros) > 8 {
			fmt.Fprintf(&b, "export type %s =\n", en.Nome)
			for i, m := range membros {
				fim := ""
				if i == len(membros)-1 {
					fim = ";"
				}
				fmt.Fprintf(&b, "  | %q%s%s\n", m.Valor, fim, comentarioLinha(" // ", m.Comentario))
			}
		} else {
			var vs []string
			for _, m := range membros {
				vs = append(vs, strconv.Quote(m.Valor))
			}
			fmt.Fprintf(&b, "export type %s = %s;\n", en.Nome, strings.Join(vs, " | "))
		}
		b.WriteString("\n")
		usadas[en.Nome] = true
	}

	for _, e := range p.Estruturas {
		if d.Ignorar[e.Go] {
			continue
		}
		if e.Doc != "" {
			fmt.Fprintf(&b, "/** %s */\n", e.Doc)
		}
		fmt.Fprintf(&b, "export interface %s {\n", d.nomeTS(e.Go))
		for _, c := range e.Campos {
			chave := e.Go + "." + c.JSON
			tipo := c.Tipo
			if t, ok := d.Campo[chave]; ok {
				tipo = t
				d.usadas[chave] = true
			}
			// referências a tipos do pacote
			for strings.Contains(tipo, "\x00") {
				i := strings.Index(tipo, "\x00")
				j := strings.Index(tipo[i+1:], "\x00") + i + 1
				nome := tipo[i+1 : j]
				if !existe[nome] {
					return "", fmt.Errorf("%s.%s: tipo %s não é struct do pacote (use `campo %s tipo`)", e.Go, c.JSON, nome, chave)
				}
				if d.Ignorar[nome] {
					return "", fmt.Errorf("%s.%s usa %s, que está em `ignorar`", e.Go, c.JSON, nome)
				}
				tipo = tipo[:i] + d.nomeTS(nome) + tipo[j+1:]
			}
			opt := c.Opcional
			if o, ok := d.Opcional[chave]; ok {
				opt = o
				d.usadas[chave] = true
			}
			if c.Doc != "" {
				fmt.Fprintf(&b, "  /** %s */\n", c.Doc)
			}
			q := ""
			if opt {
				q = "?"
			}
			fmt.Fprintf(&b, "  %s%s: %s;%s\n", c.JSON, q, tipo, comentarioLinha(" // ", c.Fim))
		}
		b.WriteString("}\n\n")
	}
	campos := map[string]bool{}
	for _, e := range p.Estruturas {
		for _, c := range e.Campos {
			campos[e.Go+"."+c.JSON] = true
		}
	}
	for k := range d.Campo {
		if !campos[k] {
			return "", fmt.Errorf("dicas.txt: campo %s não existe no Go", k)
		}
	}
	for k := range d.Opcional {
		if !campos[k] {
			return "", fmt.Errorf("dicas.txt: opcional/obrigatorio %s não existe no Go", k)
		}
	}
	b.WriteString("// ---- bloco escrito à mão (docs/types.manual.ts) ----\n\n")
	b.WriteString(strings.TrimLeft(manual, "\n"))
	if !strings.HasSuffix(manual, "\n") {
		b.WriteString("\n")
	}
	return b.String(), nil
}

func membrosDoEnum(todas []constante, en Enum) ([]constante, error) {
	var membros []constante
	for _, pad := range en.Padroes {
		switch {
		case strings.HasPrefix(pad, "+"):
			membros = append(membros, constante{Valor: pad[1:]})
		case strings.Contains(pad, ".."):
			ab := strings.SplitN(pad, "..", 2)
			i, j := -1, -1
			for k, c := range todas {
				if c.Nome == ab[0] {
					i = k
				}
				if c.Nome == ab[1] {
					j = k
				}
			}
			if i < 0 || j < i {
				return nil, fmt.Errorf("dicas.txt: enum %s: intervalo %q inválido", en.Nome, pad)
			}
			membros = append(membros, todas[i:j+1]...)
		default:
			achou := false
			for _, c := range todas {
				if c.Nome == pad || (strings.HasSuffix(pad, "*") && strings.HasPrefix(c.Nome, strings.TrimSuffix(pad, "*"))) {
					membros = append(membros, c)
					achou = true
				}
			}
			if !achou {
				return nil, fmt.Errorf("dicas.txt: enum %s: nenhuma constante string casa com %q", en.Nome, pad)
			}
		}
	}
	vistos := map[string]bool{}
	for _, m := range membros {
		if vistos[m.Valor] {
			return nil, fmt.Errorf("dicas.txt: enum %s repete o valor %q", en.Nome, m.Valor)
		}
		vistos[m.Valor] = true
	}
	return membros, nil
}
